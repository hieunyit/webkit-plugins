package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"time"
)

// A minimal D-Bus client for the task launcher (docs/architecture/managed-scripts.md 4.4, D10). The launcher is the
// only CronHub process that talks to systemd, and it needs a handful of manager calls only, so the runner binary keeps
// to the standard library instead of a D-Bus dependency. It speaks the D-Bus 1 wire format over systemd's private
// socket (/run/systemd/private): a direct, root-only connection with EXTERNAL authentication, no bus daemon and no
// Hello. Only the types the manager calls use are supported: y b n q i u x t s o g a ( ) { } v.

// dbusVariant is a value with its signature (type "v").
type dbusVariant struct {
	Sig   string
	Value any
}

// dbusObjectPath marks a string as type "o" when it is encoded as a variant.
type dbusObjectPath string

const (
	dbusMethodCall   = 1
	dbusMethodReturn = 2
	dbusError        = 3
	dbusSignal       = 4

	dbusFieldPath        = 1
	dbusFieldInterface   = 2
	dbusFieldMember      = 3
	dbusFieldErrorName   = 4
	dbusFieldReplySerial = 5
	dbusFieldDestination = 6
	dbusFieldSignature   = 8

	// dbusMaxMessage bounds one message read from systemd (a list of every loaded unit on a large host stays far below).
	dbusMaxMessage = 16 << 20
	dbusMaxDepth   = 32
)

var errDBusUnsupported = errors.New("unsupported D-Bus type")

// --- encoding ------------------------------------------------------------------------------------------------------

type dbusEncoder struct {
	buf   bytes.Buffer
	order binary.ByteOrder
	// base is the offset of buf[0] in the message, for alignment of a body that follows a header.
	base int
}

func newDBusEncoder(base int) *dbusEncoder {
	return &dbusEncoder{order: binary.LittleEndian, base: base}
}

func (e *dbusEncoder) align(n int) {
	for (e.base+e.buf.Len())%n != 0 {
		e.buf.WriteByte(0)
	}
}

func (e *dbusEncoder) u32(v uint32) {
	e.align(4)
	var b [4]byte
	e.order.PutUint32(b[:], v)
	e.buf.Write(b[:])
}

// encode appends one value of the single complete type sig.
func (e *dbusEncoder) encode(sig string, v any, depth int) error {
	if depth > dbusMaxDepth || sig == "" {
		return errDBusUnsupported
	}
	switch sig[0] {
	case 'y':
		b, ok := v.(byte)
		if !ok {
			return fmt.Errorf("D-Bus y: want byte, got %T", v)
		}
		e.buf.WriteByte(b)
	case 'b':
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("D-Bus b: want bool, got %T", v)
		}
		var n uint32
		if b {
			n = 1
		}
		e.u32(n)
	case 'n', 'q':
		var n uint16
		switch x := v.(type) {
		case int16:
			n = uint16(x)
		case uint16:
			n = x
		default:
			return fmt.Errorf("D-Bus %c: got %T", sig[0], v)
		}
		e.align(2)
		var b [2]byte
		e.order.PutUint16(b[:], n)
		e.buf.Write(b[:])
	case 'i', 'u':
		var n uint32
		switch x := v.(type) {
		case int32:
			n = uint32(x)
		case uint32:
			n = x
		default:
			return fmt.Errorf("D-Bus %c: got %T", sig[0], v)
		}
		e.u32(n)
	case 'x', 't':
		var n uint64
		switch x := v.(type) {
		case int64:
			n = uint64(x)
		case uint64:
			n = x
		default:
			return fmt.Errorf("D-Bus %c: got %T", sig[0], v)
		}
		e.align(8)
		var b [8]byte
		e.order.PutUint64(b[:], n)
		e.buf.Write(b[:])
	case 's', 'o':
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case dbusObjectPath:
			s = string(x)
		default:
			return fmt.Errorf("D-Bus %c: got %T", sig[0], v)
		}
		if strings.IndexByte(s, 0) >= 0 {
			return errors.New("D-Bus string contains NUL")
		}
		e.u32(uint32(len(s)))
		e.buf.WriteString(s)
		e.buf.WriteByte(0)
	case 'g':
		s, ok := v.(string)
		if !ok || len(s) > 255 {
			return fmt.Errorf("D-Bus g: got %T", v)
		}
		e.buf.WriteByte(byte(len(s)))
		e.buf.WriteString(s)
		e.buf.WriteByte(0)
	case 'v':
		vv, ok := v.(dbusVariant)
		if !ok {
			return fmt.Errorf("D-Bus v: got %T", v)
		}
		if n, err := dbusTypeLen(vv.Sig); err != nil || n != len(vv.Sig) {
			return errDBusUnsupported
		}
		if err := e.encode("g", vv.Sig, depth+1); err != nil {
			return err
		}
		return e.encode(vv.Sig, vv.Value, depth+1)
	case 'a':
		elem, err := dbusElem(sig)
		if err != nil {
			return err
		}
		items, ok := v.([]any)
		if !ok {
			return fmt.Errorf("D-Bus a: got %T", v)
		}
		e.u32(0)
		lenAt := e.buf.Len() - 4
		e.align(dbusAlignment(elem[0]))
		start := e.buf.Len()
		for _, item := range items {
			if err := e.encode(elem, item, depth+1); err != nil {
				return err
			}
		}
		n := e.buf.Len() - start
		if n > 1<<26 {
			return errors.New("D-Bus array too long")
		}
		e.order.PutUint32(e.buf.Bytes()[lenAt:], uint32(n))
	case '(', '{':
		fields, err := dbusStructFields(sig)
		if err != nil {
			return err
		}
		items, ok := v.([]any)
		if !ok || len(items) != len(fields) {
			return fmt.Errorf("D-Bus struct %s: got %T", sig, v)
		}
		e.align(8)
		for i, f := range fields {
			if err := e.encode(f, items[i], depth+1); err != nil {
				return err
			}
		}
	default:
		return errDBusUnsupported
	}
	return nil
}

// encodeAll appends the values of a signature that may hold several complete types.
func (e *dbusEncoder) encodeAll(sig string, values []any) error {
	types, err := dbusSplit(sig)
	if err != nil {
		return err
	}
	if len(types) != len(values) {
		return fmt.Errorf("D-Bus signature %q wants %d values, got %d", sig, len(types), len(values))
	}
	for i, t := range types {
		if err := e.encode(t, values[i], 0); err != nil {
			return err
		}
	}
	return nil
}

func dbusAlignment(c byte) int {
	switch c {
	case 'y', 'g', 'v':
		return 1
	case 'n', 'q':
		return 2
	case 'x', 't', 'd', '(', '{':
		return 8
	default:
		return 4
	}
}

// dbusTypeLen is the length of the first complete type of sig.
func dbusTypeLen(sig string) (int, error) {
	if sig == "" {
		return 0, errDBusUnsupported
	}
	switch sig[0] {
	case 'y', 'b', 'n', 'q', 'i', 'u', 'x', 't', 's', 'o', 'g', 'v':
		return 1, nil
	case 'a':
		n, err := dbusTypeLen(sig[1:])
		return n + 1, err
	case '(', '{':
		closer := byte(')')
		if sig[0] == '{' {
			closer = '}'
		}
		i := 1
		for i < len(sig) && sig[i] != closer {
			n, err := dbusTypeLen(sig[i:])
			if err != nil {
				return 0, err
			}
			i += n
		}
		if i >= len(sig) || i == 1 {
			return 0, errDBusUnsupported
		}
		return i + 1, nil
	}
	return 0, errDBusUnsupported
}

func dbusSplit(sig string) ([]string, error) {
	var out []string
	for len(sig) > 0 {
		n, err := dbusTypeLen(sig)
		if err != nil {
			return nil, err
		}
		out = append(out, sig[:n])
		sig = sig[n:]
	}
	return out, nil
}

func dbusElem(sig string) (string, error) {
	n, err := dbusTypeLen(sig)
	if err != nil || n != len(sig) || sig[0] != 'a' {
		return "", errDBusUnsupported
	}
	return sig[1:], nil
}

func dbusStructFields(sig string) ([]string, error) {
	n, err := dbusTypeLen(sig)
	if err != nil || n != len(sig) {
		return nil, errDBusUnsupported
	}
	return dbusSplit(sig[1 : len(sig)-1])
}

// --- decoding ------------------------------------------------------------------------------------------------------

type dbusDecoder struct {
	data  []byte
	pos   int
	base  int
	order binary.ByteOrder
}

var errDBusShort = errors.New("truncated D-Bus message")

func (d *dbusDecoder) align(n int) error {
	for (d.base+d.pos)%n != 0 {
		if d.pos >= len(d.data) {
			return errDBusShort
		}
		d.pos++
	}
	return nil
}

func (d *dbusDecoder) take(n int) ([]byte, error) {
	if n < 0 || d.pos+n > len(d.data) {
		return nil, errDBusShort
	}
	b := d.data[d.pos : d.pos+n]
	d.pos += n
	return b, nil
}

func (d *dbusDecoder) u32() (uint32, error) {
	if err := d.align(4); err != nil {
		return 0, err
	}
	b, err := d.take(4)
	if err != nil {
		return 0, err
	}
	return d.order.Uint32(b), nil
}

func (d *dbusDecoder) decode(sig string, depth int) (any, error) {
	if depth > dbusMaxDepth || sig == "" {
		return nil, errDBusUnsupported
	}
	switch sig[0] {
	case 'y':
		b, err := d.take(1)
		if err != nil {
			return nil, err
		}
		return b[0], nil
	case 'b':
		n, err := d.u32()
		if err != nil {
			return nil, err
		}
		if n > 1 {
			return nil, errors.New("invalid D-Bus boolean")
		}
		return n == 1, nil
	case 'n', 'q':
		if err := d.align(2); err != nil {
			return nil, err
		}
		b, err := d.take(2)
		if err != nil {
			return nil, err
		}
		if sig[0] == 'n' {
			return int16(d.order.Uint16(b)), nil
		}
		return d.order.Uint16(b), nil
	case 'i':
		n, err := d.u32()
		return int32(n), err
	case 'u':
		return d.u32()
	case 'x', 't', 'd':
		if err := d.align(8); err != nil {
			return nil, err
		}
		b, err := d.take(8)
		if err != nil {
			return nil, err
		}
		n := d.order.Uint64(b)
		switch sig[0] {
		case 'x':
			return int64(n), nil
		case 'd':
			return math.Float64frombits(n), nil
		}
		return n, nil
	case 's', 'o':
		n, err := d.u32()
		if err != nil {
			return nil, err
		}
		b, err := d.take(int(n) + 1)
		if err != nil || b[n] != 0 {
			return nil, errDBusShort
		}
		return string(b[:n]), nil
	case 'g':
		l, err := d.take(1)
		if err != nil {
			return nil, err
		}
		b, err := d.take(int(l[0]) + 1)
		if err != nil || b[l[0]] != 0 {
			return nil, errDBusShort
		}
		return string(b[:l[0]]), nil
	case 'v':
		s, err := d.decode("g", depth+1)
		if err != nil {
			return nil, err
		}
		inner := s.(string)
		if n, err := dbusTypeLen(inner); err != nil || n != len(inner) {
			return nil, errDBusUnsupported
		}
		value, err := d.decode(inner, depth+1)
		return dbusVariant{Sig: inner, Value: value}, err
	case 'a':
		elem, err := dbusElem(sig)
		if err != nil {
			return nil, err
		}
		n, err := d.u32()
		if err != nil {
			return nil, err
		}
		if err := d.align(dbusAlignment(elem[0])); err != nil {
			return nil, err
		}
		end := d.pos + int(n)
		if end > len(d.data) {
			return nil, errDBusShort
		}
		items := []any{}
		for d.pos < end {
			item, err := d.decode(elem, depth+1)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		if d.pos != end {
			return nil, errDBusShort
		}
		return items, nil
	case '(', '{':
		fields, err := dbusStructFields(sig)
		if err != nil {
			return nil, err
		}
		if err := d.align(8); err != nil {
			return nil, err
		}
		items := make([]any, 0, len(fields))
		for _, f := range fields {
			item, err := d.decode(f, depth+1)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	}
	return nil, errDBusUnsupported
}

// --- messages ------------------------------------------------------------------------------------------------------

type dbusMessage struct {
	Type        byte
	Serial      uint32
	ReplySerial uint32
	Path        string
	Interface   string
	Member      string
	ErrorName   string
	Destination string
	Signature   string
	Body        []any
}

// marshal encodes the message (little endian).
func (m *dbusMessage) marshal() ([]byte, error) {
	body := newDBusEncoder(0)
	if m.Signature != "" {
		if err := body.encodeAll(m.Signature, m.Body); err != nil {
			return nil, err
		}
	}
	var fields []any
	add := func(code byte, sig string, value any) {
		fields = append(fields, []any{code, dbusVariant{Sig: sig, Value: value}})
	}
	if m.Path != "" {
		add(dbusFieldPath, "o", dbusObjectPath(m.Path))
	}
	if m.Interface != "" {
		add(dbusFieldInterface, "s", m.Interface)
	}
	if m.Member != "" {
		add(dbusFieldMember, "s", m.Member)
	}
	if m.ErrorName != "" {
		add(dbusFieldErrorName, "s", m.ErrorName)
	}
	if m.ReplySerial != 0 {
		add(dbusFieldReplySerial, "u", m.ReplySerial)
	}
	if m.Destination != "" {
		add(dbusFieldDestination, "s", m.Destination)
	}
	if m.Signature != "" {
		add(dbusFieldSignature, "g", m.Signature)
	}
	head := newDBusEncoder(0)
	head.buf.Write([]byte{'l', m.Type, 0, 1})
	head.u32(uint32(body.buf.Len()))
	head.u32(m.Serial)
	if err := head.encode("a(yv)", fields, 0); err != nil {
		return nil, err
	}
	head.align(8)
	return append(head.buf.Bytes(), body.buf.Bytes()...), nil
}

// readDBusMessage reads one message.
func readDBusMessage(r io.Reader) (*dbusMessage, error) {
	var fixed [16]byte
	if _, err := io.ReadFull(r, fixed[:]); err != nil {
		return nil, err
	}
	var order binary.ByteOrder
	switch fixed[0] {
	case 'l':
		order = binary.LittleEndian
	case 'B':
		order = binary.BigEndian
	default:
		return nil, errors.New("invalid D-Bus byte order")
	}
	if fixed[3] != 1 {
		return nil, errors.New("unsupported D-Bus protocol version")
	}
	bodyLen := int(order.Uint32(fixed[4:8]))
	fieldsLen := int(order.Uint32(fixed[12:16]))
	headLen := 16 + fieldsLen
	padded := (headLen + 7) &^ 7
	if fieldsLen > dbusMaxMessage || bodyLen > dbusMaxMessage || padded+bodyLen > dbusMaxMessage {
		return nil, errors.New("D-Bus message too large")
	}
	rest := make([]byte, padded-16+bodyLen)
	if _, err := io.ReadFull(r, rest); err != nil {
		return nil, err
	}
	all := append(fixed[:], rest...)
	m := &dbusMessage{Type: fixed[1], Serial: order.Uint32(fixed[8:12])}
	hd := &dbusDecoder{data: all[:headLen], pos: 12, order: order}
	raw, err := hd.decode("a(yv)", 0)
	if err != nil {
		return nil, err
	}
	for _, f := range raw.([]any) {
		pair := f.([]any)
		v := pair[1].(dbusVariant)
		switch pair[0].(byte) {
		case dbusFieldPath:
			m.Path, _ = v.Value.(string)
		case dbusFieldInterface:
			m.Interface, _ = v.Value.(string)
		case dbusFieldMember:
			m.Member, _ = v.Value.(string)
		case dbusFieldErrorName:
			m.ErrorName, _ = v.Value.(string)
		case dbusFieldReplySerial:
			m.ReplySerial, _ = v.Value.(uint32)
		case dbusFieldDestination:
			m.Destination, _ = v.Value.(string)
		case dbusFieldSignature:
			m.Signature, _ = v.Value.(string)
		}
	}
	if m.Signature != "" {
		types, err := dbusSplit(m.Signature)
		if err != nil {
			return nil, err
		}
		bd := &dbusDecoder{data: all[padded:], order: order}
		for _, t := range types {
			v, err := bd.decode(t, 0)
			if err != nil {
				return nil, err
			}
			m.Body = append(m.Body, v)
		}
	}
	return m, nil
}

// --- connection ----------------------------------------------------------------------------------------------------

// dbusRemoteError is an error reply of the peer.
type dbusRemoteError struct {
	Name    string
	Message string
}

func (e *dbusRemoteError) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}

type dbusConn struct {
	conn   net.Conn
	reader *bufio.Reader
	serial uint32
	// signals holds the signals read while waiting for a reply, in arrival order.
	signals []*dbusMessage
}

// dialDBus opens a direct connection to path and authenticates as uid with EXTERNAL.
func dialDBus(path string, uid int, timeout time.Duration) (*dbusConn, error) {
	conn, err := net.DialTimeout("unix", path, timeout)
	if err != nil {
		return nil, err
	}
	c := &dbusConn{conn: conn, reader: bufio.NewReader(conn)}
	deadline := time.Now().Add(timeout)
	_ = conn.SetDeadline(deadline)
	if err := c.auth(uid); err != nil {
		conn.Close()
		return nil, err
	}
	if err := c.settle(deadline); err != nil {
		conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return c, nil
}

// dbusKickInterval is how long settle waits for a Ping reply before it sends another one.
const dbusKickInterval = 100 * time.Millisecond

// settle makes sure the peer has left the authentication phase before the first real call. systemd's sd-bus server
// keeps bytes that arrive in the same read as BEGIN in its buffer without dispatching them until the socket becomes
// readable again (seen on systemd 255: a call written right after BEGIN gets no reply). So the first message is a Ping,
// and while no answer comes, another Ping is sent: each new write makes the socket readable and the buffered messages
// are dispatched. Once one Ping is answered, the connection is running and calls are answered normally.
func (c *dbusConn) settle(deadline time.Time) error {
	pings := map[uint32]bool{}
	for {
		c.serial++
		ping := &dbusMessage{Type: dbusMethodCall, Serial: c.serial, Destination: systemdDest, Path: systemdPath,
			Interface: "org.freedesktop.DBus.Peer", Member: "Ping"}
		data, err := ping.marshal()
		if err != nil {
			return err
		}
		if _, err := c.conn.Write(data); err != nil {
			return err
		}
		pings[ping.Serial] = true
		wait := time.Now().Add(dbusKickInterval)
		if wait.After(deadline) {
			wait = deadline
		}
		for {
			// Wait for the first byte of a message only (Peek consumes nothing), so a kick never cuts a message.
			_ = c.conn.SetReadDeadline(wait)
			if _, err := c.reader.Peek(1); err != nil {
				var timeout net.Error
				if errors.As(err, &timeout) && timeout.Timeout() && time.Now().Before(deadline) {
					break // no answer yet: kick again
				}
				return err
			}
			_ = c.conn.SetReadDeadline(deadline)
			m, err := readDBusMessage(c.reader)
			if err != nil {
				return err
			}
			if (m.Type == dbusMethodReturn || m.Type == dbusError) && pings[m.ReplySerial] {
				_ = c.conn.SetReadDeadline(time.Time{})
				// Answers to the other pings may still come; call skips replies to other serials.
				return nil
			}
			if m.Type == dbusSignal && len(c.signals) < 1024 {
				c.signals = append(c.signals, m)
			}
		}
	}
}

func (c *dbusConn) auth(uid int) error {
	id := hex.EncodeToString([]byte(strconv.Itoa(uid)))
	if _, err := c.conn.Write([]byte("\x00AUTH EXTERNAL " + id + "\r\n")); err != nil {
		return err
	}
	// The reply is one short line ("OK <32 hex>"); a peer that sends more without a newline is refused.
	var reply []byte
	for len(reply) <= 256 {
		b, err := c.reader.ReadByte()
		if err != nil {
			return err
		}
		reply = append(reply, b)
		if b == '\n' {
			break
		}
	}
	line := string(reply)
	if !strings.HasSuffix(line, "\n") {
		return errors.New("D-Bus authentication reply too long")
	}
	if !strings.HasPrefix(line, "OK ") {
		return fmt.Errorf("D-Bus authentication refused: %q", strings.TrimSpace(line))
	}
	_, err := c.conn.Write([]byte("BEGIN\r\n"))
	return err
}

func (c *dbusConn) Close() error { return c.conn.Close() }

// call sends a method call and waits for its reply until deadline. Signals that arrive meanwhile are kept.
func (c *dbusConn) call(deadline time.Time, dest, path, iface, member, sig string, args ...any) ([]any, error) {
	c.serial++
	m := &dbusMessage{Type: dbusMethodCall, Serial: c.serial, Destination: dest, Path: path, Interface: iface, Member: member, Signature: sig, Body: args}
	data, err := m.marshal()
	if err != nil {
		return nil, err
	}
	_ = c.conn.SetDeadline(deadline)
	if _, err := c.conn.Write(data); err != nil {
		return nil, err
	}
	for {
		reply, err := readDBusMessage(c.reader)
		if err != nil {
			return nil, err
		}
		switch {
		case reply.Type == dbusSignal:
			if len(c.signals) < 1024 {
				c.signals = append(c.signals, reply)
			}
		case reply.ReplySerial != m.Serial:
		case reply.Type == dbusError:
			e := &dbusRemoteError{Name: reply.ErrorName}
			if len(reply.Body) > 0 {
				e.Message, _ = reply.Body[0].(string)
			}
			return nil, e
		case reply.Type == dbusMethodReturn:
			return reply.Body, nil
		}
	}
}

// waitSignal returns the first signal (kept or new) for which match is true, or an error at deadline.
func (c *dbusConn) waitSignal(deadline time.Time, match func(*dbusMessage) bool) (*dbusMessage, error) {
	for i, s := range c.signals {
		if match(s) {
			c.signals = append(c.signals[:i:i], c.signals[i+1:]...)
			return s, nil
		}
	}
	_ = c.conn.SetDeadline(deadline)
	for {
		m, err := readDBusMessage(c.reader)
		if err != nil {
			return nil, err
		}
		if m.Type == dbusSignal && match(m) {
			return m, nil
		}
	}
}
