package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// shortSocketPath returns a socket path inside a temporary directory, short enough for sun_path.
func shortSocketPath(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if len(dir)+len(name)+1 > 100 {
		var err error
		if dir, err = os.MkdirTemp("", "wk"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
	}
	return filepath.Join(dir, name)
}

func encodeBody(t *testing.T, sig string, values ...any) []byte {
	t.Helper()
	e := newDBusEncoder(0)
	if err := e.encodeAll(sig, values); err != nil {
		t.Fatalf("encode %s: %v", sig, err)
	}
	return e.buf.Bytes()
}

func decodeBody(sig string, data []byte) ([]any, error) {
	types, err := dbusSplit(sig)
	if err != nil {
		return nil, err
	}
	d := &dbusDecoder{data: data, order: binary.LittleEndian}
	var out []any
	for _, ty := range types {
		v, err := d.decode(ty, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func TestDBusRoundTripOfEverySupportedType(t *testing.T) {
	cases := []struct {
		name, sig string
		in, want  any
	}{
		{"byte", "y", byte(200), nil},
		{"true", "b", true, nil},
		{"false", "b", false, nil},
		{"int16", "n", int16(-5), nil},
		{"uint16", "q", uint16(65535), nil},
		{"int32", "i", int32(-123456), nil},
		{"uint32", "u", uint32(4000000000), nil},
		{"int64", "x", int64(-1 << 62), nil},
		{"uint64", "t", uint64(1<<64 - 1), nil},
		{"string", "s", "héllo wörld", nil},
		{"empty string", "s", "", nil},
		{"object path", "o", "/org/freedesktop/systemd1", nil},
		{"object path type", "o", dbusObjectPath("/a/b"), "/a/b"},
		{"signature", "g", "a(sv)", nil},
		{"variant of string", "v", dbusVariant{"s", "x"}, nil},
		{"variant of variant", "v", dbusVariant{"v", dbusVariant{"t", uint64(7)}}, nil},
		{"empty array", "as", []any{}, nil},
		{"array of strings", "as", []any{"a", "bb", ""}, nil},
		{"array of int64 (8 aligned elements)", "ax", []any{int64(1), int64(2)}, nil},
		{"empty array of int64 still aligns", "ax", []any{}, nil},
		{"struct", "(ysx)", []any{byte(1), "two", int64(3)}, nil},
		{"dict entry array", "a{sv}", []any{[]any{"k", dbusVariant{"u", uint32(3)}}, []any{"j", dbusVariant{"as", []any{"x"}}}}, nil},
		{"a(sv)", "a(sv)", []any{[]any{"Description", dbusVariant{"s", "d"}}, []any{"TasksMax", dbusVariant{"t", uint64(256)}}}, nil},
		{"a(sasb)", "a(sasb)", []any{[]any{"/bin/x", []any{"/bin/x", "a", "b"}, false}}, nil},
		{"nested a(sa(sv))", "a(sa(sv))", []any{[]any{"u.service", []any{[]any{"k", dbusVariant{"b", true}}}}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeBody(tc.sig, encodeBody(t, tc.sig, tc.in))
			if err != nil {
				t.Fatal(err)
			}
			want := tc.want
			if want == nil {
				want = tc.in
			}
			if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestDBusValuesAreAlignedToTheirType(t *testing.T) {
	// y then x: the int64 starts at offset 8.
	data := encodeBody(t, "yx", byte(1), int64(2))
	if len(data) != 16 || data[0] != 1 || binary.LittleEndian.Uint64(data[8:]) != 2 {
		t.Fatalf("bad alignment: %x", data)
	}
	// y then s: the length is aligned to 4.
	data = encodeBody(t, "ys", byte(1), "a")
	if len(data) != 10 || binary.LittleEndian.Uint32(data[4:8]) != 1 || data[8] != 'a' || data[9] != 0 {
		t.Fatalf("bad string alignment: %x", data)
	}
	// An empty array of 8-aligned elements pads up to 8 before the (zero) elements.
	data = encodeBody(t, "yax", byte(1), []any{})
	if len(data) != 8 {
		t.Fatalf("empty ax: %x", data)
	}
}

func TestDBusEncoderRefusesWhatItCannotRepresent(t *testing.T) {
	deep := strings.Repeat("a", dbusMaxDepth+2) + "y"
	var nested any = byte(1)
	for range dbusMaxDepth + 2 {
		nested = []any{nested}
	}
	for name, tc := range map[string]struct {
		sig string
		v   []any
	}{
		"wrong Go type":     {"u", []any{"x"}},
		"NUL in string":     {"s", []any{"a\x00b"}},
		"double":            {"d", []any{1.5}},
		"unix fd":           {"h", []any{int32(1)}},
		"struct arity":      {"(ss)", []any{[]any{"a"}}},
		"array of non-list": {"as", []any{"a"}},
		"unbalanced":        {"(s", []any{[]any{"a"}}},
		"empty struct":      {"()", []any{[]any{}}},
		"value count":       {"ss", []any{"a"}},
		"too deep":          {deep, []any{nested}},
		"bad variant sig":   {"v", []any{dbusVariant{"ss", "x"}}},
		"long signature":    {"g", []any{strings.Repeat("a", 256)}},
	} {
		if err := newDBusEncoder(0).encodeAll(tc.sig, tc.v); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestDBusDecoderRefusesInvalidBodies(t *testing.T) {
	cases := map[string]struct {
		sig  string
		data []byte
	}{
		"boolean 2":                {"b", []byte{2, 0, 0, 0}},
		"string without NUL":       {"s", []byte{1, 0, 0, 0, 'a', 'b'}},
		"string longer than data":  {"s", []byte{255, 255, 255, 127, 'a', 0}},
		"signature too long":       {"g", []byte{9, 'a', 0}},
		"array longer than data":   {"ay", []byte{9, 0, 0, 0, 1}},
		"array elements overshoot": {"ax", []byte{4, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4}},
		"variant with bad type":    {"v", []byte{2, 's', 's', 0, 0}},
		"unsupported type":         {"h", []byte{0, 0, 0, 0}},
		"truncated struct":         {"(ux)", []byte{1, 0, 0, 0}},
	}
	for name, tc := range cases {
		if _, err := decodeBody(tc.sig, tc.data); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// Doubles are outside the supported set, as arguments and in replies.
	var b [8]byte
	if _, err := decodeBody("d", b[:]); err == nil {
		t.Fatal("a double was accepted")
	}
}

func TestStartTransientUnitMessageRoundTrips(t *testing.T) {
	props := taskUnitProperties(taskSpec{attempt: "10000000-0000-4000-8000-000000000001", uid: 1901, gid: 1901,
		writable: []string{"/var/lib/backup"}, memoryMax: 1 << 30, tasks: 256, deadline: 3660 * time.Second},
		"/usr/local/bin/webkit-runner", 255, true)
	list := make([]any, 0, len(props))
	for _, p := range props {
		list = append(list, []any{p.Name, p.Value})
	}
	m := &dbusMessage{Type: dbusMethodCall, Serial: 7, Destination: systemdDest, Path: systemdPath, Interface: systemdManager,
		Member: "StartTransientUnit", Signature: "ssa(sv)a(sa(sv))", Body: []any{"cronhub-task-x.service", "fail", list, []any{}}}
	data, err := m.marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := readDBusMessage(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, m) {
		t.Fatalf("round trip changed the message:\n got %#v\nwant %#v", got, m)
	}
	// Every strict prefix of the message is an error, never a panic.
	for i := range len(data) {
		if _, err := readDBusMessage(bytes.NewReader(data[:i])); err == nil {
			t.Fatalf("a message truncated to %d of %d bytes was accepted", i, len(data))
		}
	}
}

func TestDBusMessageTypesRoundTrip(t *testing.T) {
	for _, m := range []*dbusMessage{
		{Type: dbusMethodReturn, Serial: 2, ReplySerial: 1, Signature: "o", Body: []any{"/org/freedesktop/systemd1/job/1"}},
		{Type: dbusError, Serial: 3, ReplySerial: 1, ErrorName: systemdNoSuchUnit, Signature: "s", Body: []any{"Unit x not loaded."}},
		{Type: dbusSignal, Serial: 4, Path: systemdPath, Interface: systemdManager, Member: "JobRemoved", Signature: "uoss",
			Body: []any{uint32(1), "/org/freedesktop/systemd1/job/1", "x.service", "done"}},
		{Type: dbusMethodReturn, Serial: 5, ReplySerial: 2},
	} {
		data, err := m.marshal()
		if err != nil {
			t.Fatal(err)
		}
		got, err := readDBusMessage(bytes.NewReader(data))
		if err != nil || !reflect.DeepEqual(got, m) {
			t.Fatalf("round trip of type %d: %v\n got %#v\nwant %#v", m.Type, err, got, m)
		}
	}
}

// beBuilder writes a message by hand in big-endian order, to check the decoder against bytes the encoder never makes.
type beBuilder struct{ buf []byte }

func (b *beBuilder) align(n int) {
	for len(b.buf)%n != 0 {
		b.buf = append(b.buf, 0)
	}
}
func (b *beBuilder) u32(v uint32) {
	b.align(4)
	b.buf = binary.BigEndian.AppendUint32(b.buf, v)
}
func (b *beBuilder) sig(s string) {
	b.buf = append(append(b.buf, byte(len(s))), append([]byte(s), 0)...)
}

func TestBigEndianMessageIsDecoded(t *testing.T) {
	b := &beBuilder{buf: []byte{'B', dbusMethodReturn, 0, 1}}
	b.u32(4) // body length
	b.u32(7) // serial
	b.u32(0) // fields length, patched below
	b.align(8)
	b.buf = append(b.buf, dbusFieldReplySerial)
	b.sig("u")
	b.u32(9)
	b.align(8)
	b.buf = append(b.buf, dbusFieldSignature)
	b.sig("g")
	b.sig("u")
	binary.BigEndian.PutUint32(b.buf[12:], uint32(len(b.buf)-16))
	b.align(8)
	b.u32(42)
	m, err := readDBusMessage(bytes.NewReader(b.buf))
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != dbusMethodReturn || m.Serial != 7 || m.ReplySerial != 9 || m.Signature != "u" || len(m.Body) != 1 || m.Body[0] != uint32(42) {
		t.Fatalf("decoded %#v", m)
	}
}

func TestMalformedAndOversizedMessagesAreRefused(t *testing.T) {
	good, err := (&dbusMessage{Type: dbusMethodReturn, Serial: 1, ReplySerial: 1, Signature: "s", Body: []any{"x"}}).marshal()
	if err != nil {
		t.Fatal(err)
	}
	mutate := func(f func(b []byte)) []byte {
		b := append([]byte(nil), good...)
		f(b)
		return b
	}
	cases := map[string][]byte{
		"empty":                  {},
		"short fixed header":     good[:10],
		"byte order":             mutate(func(b []byte) { b[0] = 'x' }),
		"protocol version":       mutate(func(b []byte) { b[3] = 2 }),
		"body larger than limit": mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[4:], dbusMaxMessage+1) }),
		"fields larger than max": mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[12:], dbusMaxMessage+1) }),
		"fields near uint32 max": mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[12:], 0xffffffff) }),
		"body larger than data":  mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[4:], 1<<20) }),
		"bad body signature":     mutate(func(b []byte) { b[len(b)-12] = '(' }),
	}
	for name, data := range cases {
		if _, err := readDBusMessage(bytes.NewReader(data)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A message above the limit is refused from its header, without reading (or allocating) its body.
	var oversized bytes.Buffer
	oversized.Write([]byte{'l', 2, 0, 1})
	_ = binary.Write(&oversized, binary.LittleEndian, uint32(dbusMaxMessage))
	_ = binary.Write(&oversized, binary.LittleEndian, uint32(1))
	_ = binary.Write(&oversized, binary.LittleEndian, uint32(8))
	if _, err := readDBusMessage(&oversized); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversized: %v", err)
	}
}

// --- a fake system manager on a unix socket ------------------------------------------------------------------------

type fakeBus struct {
	t      *testing.T
	path   string
	mu     sync.Mutex
	auth   []string
	calls  []*dbusMessage
	handle func(m *dbusMessage) []*dbusMessage
	reject bool
	// drop closes the connection after the first call without answering.
	drop bool
	// pings counts the Peer.Ping calls of the connection set-up (dialDBus sends them before any real call).
	pings int
	// ignorePings is how many pings are swallowed before they are all answered at once, like an sd-bus server that
	// keeps the bytes it received together with BEGIN until the socket becomes readable again.
	ignorePings int
	pending     []*dbusMessage
}

func newFakeBus(t *testing.T) *fakeBus {
	t.Helper()
	f := &fakeBus{t: t, path: shortSocketPath(t, "bus.sock")}
	ln, err := net.Listen("unix", f.path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() { defer wg.Done(); defer conn.Close(); f.serve(conn) }()
		}
	}()
	return f
}

func (f *fakeBus) serve(conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(testWait))
	r := bufio.NewReader(conn)
	line, err := r.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "\x00AUTH EXTERNAL ") || !strings.HasSuffix(line, "\r\n") {
		return
	}
	f.mu.Lock()
	f.auth = append(f.auth, strings.TrimSuffix(strings.TrimPrefix(line, "\x00AUTH EXTERNAL "), "\r\n"))
	f.mu.Unlock()
	if f.reject {
		_, _ = conn.Write([]byte("REJECTED EXTERNAL\r\n"))
		return
	}
	_, _ = conn.Write([]byte("OK 0123456789abcdef0123456789abcdef\r\n"))
	if line, err = r.ReadString('\n'); err != nil || line != "BEGIN\r\n" {
		return
	}
	for {
		m, err := readDBusMessage(r)
		if err != nil {
			return
		}
		if m.Interface == "org.freedesktop.DBus.Peer" && m.Member == "Ping" {
			f.mu.Lock()
			f.pings++
			f.pending = append(f.pending, m)
			answer := f.pings > f.ignorePings
			pending := f.pending
			if answer {
				f.pending = nil
			}
			f.mu.Unlock()
			for _, p := range pending {
				if !answer {
					break
				}
				data, _ := busReturn(p, "").marshal()
				_, _ = conn.Write(data)
			}
			continue
		}
		f.mu.Lock()
		f.calls = append(f.calls, m)
		f.mu.Unlock()
		if f.drop {
			return
		}
		for _, reply := range f.handle(m) {
			data, err := reply.marshal()
			if err != nil {
				f.t.Errorf("fake bus cannot marshal its reply: %v", err)
				return
			}
			_, _ = conn.Write(data)
		}
	}
}

func (f *fakeBus) manager() *systemdBus {
	return &systemdBus{socket: f.path, timeout: testWait}
}

func (f *fakeBus) recorded() []*dbusMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*dbusMessage(nil), f.calls...)
}

func busReturn(m *dbusMessage, sig string, body ...any) *dbusMessage {
	return &dbusMessage{Type: dbusMethodReturn, Serial: 1000 + m.Serial, ReplySerial: m.Serial, Signature: sig, Body: body}
}

func busError(m *dbusMessage, name, msg string) *dbusMessage {
	return &dbusMessage{Type: dbusError, Serial: 1000 + m.Serial, ReplySerial: m.Serial, ErrorName: name, Signature: "s", Body: []any{msg}}
}

func jobRemoved(id uint32, job, unit, result string) *dbusMessage {
	return &dbusMessage{Type: dbusSignal, Serial: 2000 + id, Path: systemdPath, Interface: systemdManager, Member: "JobRemoved",
		Signature: "uoss", Body: []any{id, job, unit, result}}
}

func TestSystemdVersionIsReadAndParsed(t *testing.T) {
	for version, want := range map[string]int{"245.4-4ubuntu3": 245, "239 (239-82.el8_10)": 239, "255.4-1ubuntu8": 255} {
		bus := newFakeBus(t)
		bus.handle = func(m *dbusMessage) []*dbusMessage {
			return []*dbusMessage{busReturn(m, "v", dbusVariant{"s", version})}
		}
		got, err := bus.manager().Version()
		if err != nil || got != want {
			t.Fatalf("%q: got %d, %v", version, got, err)
		}
		calls := bus.recorded()
		if len(calls) != 1 || calls[0].Member != "Get" || calls[0].Interface != dbusProperties || calls[0].Path != systemdPath ||
			calls[0].Destination != systemdDest || !reflect.DeepEqual(calls[0].Body, []any{systemdManager, "Version"}) {
			t.Fatalf("unexpected call %#v", calls)
		}
		if bus.auth[0] != hex.EncodeToString([]byte(strconv.Itoa(os.Geteuid()))) {
			t.Fatalf("EXTERNAL authentication names %q, want the hex of the effective uid", bus.auth[0])
		}
	}
	for _, bad := range []string{"", "abc", "v245"} {
		bus := newFakeBus(t)
		bus.handle = func(m *dbusMessage) []*dbusMessage { return []*dbusMessage{busReturn(m, "v", dbusVariant{"s", bad})} }
		if _, err := bus.manager().Version(); err == nil {
			t.Fatalf("version %q accepted", bad)
		}
	}
}

func TestAuthenticationRefusalIsAnError(t *testing.T) {
	bus := newFakeBus(t)
	bus.reject = true
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		t.Error("a call reached a bus that refused the authentication")
		return nil
	}
	if _, err := bus.manager().Version(); err == nil || !strings.Contains(err.Error(), "authentication refused") {
		t.Fatalf("got %v", err)
	}
	if err := bus.manager().Stop("x.service"); err == nil {
		t.Fatal("stop succeeded without authentication")
	}
	if _, err := (&systemdBus{socket: filepath.Join(t.TempDir(), "none"), timeout: time.Second}).Version(); err == nil {
		t.Fatal("a missing socket is an error")
	}
}

func TestPeerClosingWithoutAnAnswerIsAnError(t *testing.T) {
	bus := newFakeBus(t)
	bus.drop = true
	bus.handle = func(m *dbusMessage) []*dbusMessage { return nil }
	if _, err := bus.manager().Version(); err == nil {
		t.Fatal("no reply must be an error")
	}
}

func startHandler(t *testing.T, jobPath string, signals ...*dbusMessage) func(m *dbusMessage) []*dbusMessage {
	return func(m *dbusMessage) []*dbusMessage {
		if m.Member != "StartTransientUnit" {
			t.Errorf("unexpected call %s", m.Member)
			return nil
		}
		return append([]*dbusMessage{busReturn(m, "o", jobPath)}, signals...)
	}
}

func TestStartTransientWaitsForItsOwnJob(t *testing.T) {
	const job = "/org/freedesktop/systemd1/job/42"
	props := []unitProperty{{"Description", dbusVariant{"s", "d"}}, {"TasksMax", dbusVariant{"t", uint64(9)}}}
	cases := []struct {
		name    string
		signals []*dbusMessage
		wantErr string
	}{
		{"done", []*dbusMessage{jobRemoved(42, job, "u.service", "done")}, ""},
		{"failed", []*dbusMessage{jobRemoved(42, job, "u.service", "failed")}, "start job failed"},
		{"dependency", []*dbusMessage{jobRemoved(42, job, "u.service", "dependency")}, "start job dependency"},
		{"another job that failed first is ignored", []*dbusMessage{
			jobRemoved(41, "/org/freedesktop/systemd1/job/41", "other.service", "failed"), jobRemoved(42, job, "u.service", "done")}, ""},
		{"another job that finished first is ignored", []*dbusMessage{
			jobRemoved(41, "/org/freedesktop/systemd1/job/41", "other.service", "done"), jobRemoved(42, job, "u.service", "failed")}, "start job failed"},
		{"an unrelated signal is ignored", []*dbusMessage{
			{Type: dbusSignal, Serial: 3, Path: systemdPath, Interface: systemdManager, Member: "UnitNew", Signature: "so", Body: []any{"a", "/b"}},
			jobRemoved(42, job, "u.service", "done")}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bus := newFakeBus(t)
			bus.handle = startHandler(t, job, tc.signals...)
			err := bus.manager().StartTransient("u.service", props)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
			call := bus.recorded()[0]
			want := []any{"u.service", "fail", []any{[]any{"Description", dbusVariant{"s", "d"}}, []any{"TasksMax", dbusVariant{"t", uint64(9)}}}, []any{}}
			if call.Member != "StartTransientUnit" || call.Interface != systemdManager || call.Signature != "ssa(sv)a(sa(sv))" || !reflect.DeepEqual(call.Body, want) {
				t.Fatalf("unexpected call %#v", call)
			}
		})
	}
}

func TestStartTransientSignalBeforeTheReplyIsKept(t *testing.T) {
	// systemd may send the JobRemoved signal before the method reply on a fast start; call keeps it.
	const job = "/org/freedesktop/systemd1/job/5"
	bus := newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		return []*dbusMessage{jobRemoved(5, job, "u.service", "done"), busReturn(m, "o", job)}
	}
	if err := bus.manager().StartTransient("u.service", nil); err != nil {
		t.Fatal(err)
	}
}

func TestStartTransientErrors(t *testing.T) {
	bus := newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		return []*dbusMessage{busError(m, "org.freedesktop.systemd1.UnitExists", "Unit u.service already exists.")}
	}
	err := bus.manager().StartTransient("u.service", nil)
	var remote *dbusRemoteError
	if !errors.As(err, &remote) || remote.Name != "org.freedesktop.systemd1.UnitExists" || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("got %v", err)
	}
	// No JobRemoved ever arrives: the call ends at the deadline.
	bus = newFakeBus(t)
	bus.handle = startHandler(t, "/job/1")
	m := bus.manager()
	m.timeout = 200 * time.Millisecond
	if err := m.StartTransient("u.service", nil); err == nil || !strings.Contains(err.Error(), "start job") {
		t.Fatalf("got %v", err)
	}
}

func TestStopTreatsAnUnloadedUnitAsStopped(t *testing.T) {
	for name, remote := range map[string]*dbusMessage{
		"NoSuchUnit":   {Type: dbusError, ErrorName: systemdNoSuchUnit, Signature: "s", Body: []any{"Unit u.service not loaded."}},
		"message only": {Type: dbusError, ErrorName: "org.freedesktop.DBus.Error.Failed", Signature: "s", Body: []any{"Unit u.service is not loaded"}},
	} {
		bus := newFakeBus(t)
		bus.handle = func(m *dbusMessage) []*dbusMessage {
			e := *remote
			e.Serial, e.ReplySerial = 1000+m.Serial, m.Serial
			return []*dbusMessage{&e}
		}
		if err := bus.manager().Stop("u.service"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c := bus.recorded()[0]; c.Member != "StopUnit" || !reflect.DeepEqual(c.Body, []any{"u.service", "replace"}) {
			t.Fatalf("unexpected call %#v", c)
		}
	}
	bus := newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		return []*dbusMessage{busError(m, "org.freedesktop.DBus.Error.AccessDenied", "no")}
	}
	if err := bus.manager().Stop("u.service"); err == nil {
		t.Fatal("another error must not be swallowed")
	}
}

func TestStopWaitsForTheStopJob(t *testing.T) {
	const job = "/org/freedesktop/systemd1/job/8"
	bus := newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		return []*dbusMessage{busReturn(m, "o", job), jobRemoved(7, "/other", "x", "done"), jobRemoved(8, job, "u.service", "done")}
	}
	if err := bus.manager().Stop("u.service"); err != nil {
		t.Fatal(err)
	}
	bus = newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage { return []*dbusMessage{busReturn(m, "o", job)} }
	mgr := bus.manager()
	mgr.timeout = 200 * time.Millisecond
	if err := mgr.Stop("u.service"); err == nil || !strings.Contains(err.Error(), "stop job") {
		t.Fatalf("a stop job that never ends must time out: %v", err)
	}
}

func TestKillAndResetFailed(t *testing.T) {
	bus := newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		if strings.Contains(m.Member, "Reset") {
			return []*dbusMessage{busError(m, systemdNoSuchUnit, "not loaded")}
		}
		return []*dbusMessage{busReturn(m, "")}
	}
	mgr := bus.manager()
	if err := mgr.Kill("u.service", syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := mgr.ResetFailed("u.service"); err != nil {
		t.Fatalf("an unloaded unit needs no reset: %v", err)
	}
	calls := bus.recorded()
	if calls[0].Member != "KillUnit" || calls[0].Signature != "ssi" || !reflect.DeepEqual(calls[0].Body, []any{"u.service", "all", int32(9)}) {
		t.Fatalf("kill: %#v", calls[0])
	}
	if calls[1].Member != "ResetFailedUnit" || !reflect.DeepEqual(calls[1].Body, []any{"u.service"}) {
		t.Fatalf("reset: %#v", calls[1])
	}
}

func TestStatusReadsTheUnitProperties(t *testing.T) {
	const unitPath = "/org/freedesktop/systemd1/unit/cronhub_2dtask_2dx_2eservice"
	bus := newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		switch {
		case m.Member == "GetUnit":
			return []*dbusMessage{busReturn(m, "o", unitPath)}
		case m.Member == "Get" && m.Path == unitPath:
			iface, prop := m.Body[0].(string), m.Body[1].(string)
			switch iface + "." + prop {
			case "org.freedesktop.systemd1.Unit.ActiveState":
				return []*dbusMessage{busReturn(m, "v", dbusVariant{"s", "failed"})}
			case "org.freedesktop.systemd1.Service.Result":
				return []*dbusMessage{busReturn(m, "v", dbusVariant{"s", "oom-kill"})}
			case "org.freedesktop.systemd1.Service.ExecMainCode":
				return []*dbusMessage{busReturn(m, "v", dbusVariant{"i", int32(2)})}
			case "org.freedesktop.systemd1.Service.ExecMainStatus":
				return []*dbusMessage{busReturn(m, "v", dbusVariant{"i", int32(9)})}
			}
		}
		t.Errorf("unexpected call %s %s %v", m.Member, m.Path, m.Body)
		return []*dbusMessage{busError(m, "org.freedesktop.DBus.Error.Failed", "unexpected")}
	}
	st, err := bus.manager().Status("cronhub-task-x.service")
	if err != nil {
		t.Fatal(err)
	}
	if want := (unitStatus{Loaded: true, ActiveState: "failed", Result: "oom-kill", ExecMainCode: 2, ExecMainStatus: 9}); st != want {
		t.Fatalf("got %+v, want %+v", st, want)
	}
	calls := bus.recorded()
	if len(calls) != 5 || calls[0].Member != "GetUnit" || !reflect.DeepEqual(calls[0].Body, []any{"cronhub-task-x.service"}) {
		t.Fatalf("expected GetUnit and four property reads, got %d calls", len(calls))
	}
}

func TestStatusOfAnUnloadedUnitIsInactive(t *testing.T) {
	bus := newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		return []*dbusMessage{busError(m, systemdNoSuchUnit, "Unit x.service not loaded.")}
	}
	st, err := bus.manager().Status("x.service")
	if err != nil || st.Loaded || st.ActiveState != "inactive" {
		t.Fatalf("got %+v, %v", st, err)
	}
	if n := len(bus.recorded()); n != 1 {
		t.Fatalf("an unloaded unit needs one call, got %d", n)
	}
	// Another failure of GetUnit is an error.
	bus = newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		return []*dbusMessage{busError(m, "org.freedesktop.DBus.Error.NoMemory", "x")}
	}
	if _, err := bus.manager().Status("x.service"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestListFiltersByPatternAndReturnsNames(t *testing.T) {
	entry := func(name string) any {
		return []any{name, "desc", "loaded", "active", "running", "", "/org/freedesktop/systemd1/unit/x", uint32(0), "", "/"}
	}
	bus := newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		return []*dbusMessage{busReturn(m, "a(ssssssouso)", []any{entry("cronhub-task-a.service"), entry("cronhub-task-b.service")})}
	}
	names, err := bus.manager().List("cronhub-task-*.service")
	if err != nil || !reflect.DeepEqual(names, []string{"cronhub-task-a.service", "cronhub-task-b.service"}) {
		t.Fatalf("got %v, %v", names, err)
	}
	c := bus.recorded()[0]
	if c.Member != "ListUnitsByPatterns" || c.Signature != "asas" || !reflect.DeepEqual(c.Body, []any{[]any{}, []any{"cronhub-task-*.service"}}) {
		t.Fatalf("unexpected call %#v", c)
	}
	bus = newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage { return []*dbusMessage{busReturn(m, "a(ssssssouso)", []any{})} }
	if names, err := bus.manager().List("x"); err != nil || len(names) != 0 {
		t.Fatalf("empty list: %v %v", names, err)
	}
}

func TestConnectionSetupSendsAPingBeforeAnyCall(t *testing.T) {
	bus := newFakeBus(t)
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		return []*dbusMessage{busReturn(m, "v", dbusVariant{"s", "255.4"})}
	}
	if _, err := bus.manager().Version(); err != nil {
		t.Fatal(err)
	}
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if bus.pings != 1 {
		t.Fatalf("pings %d: a peer that answers at once needs exactly one", bus.pings)
	}
}

// systemd 255 does not dispatch what arrives together with BEGIN until the socket is readable again: the client keeps
// sending pings, answers to earlier ones may arrive together, and the call after the set-up still gets its own reply.
func TestConnectionSetupKicksAPeerThatBuffersTheFirstBytes(t *testing.T) {
	bus := newFakeBus(t)
	bus.ignorePings = 1 // the first ping is answered together with the second one
	bus.handle = func(m *dbusMessage) []*dbusMessage {
		return []*dbusMessage{busReturn(m, "v", dbusVariant{"s", "255.4"})}
	}
	got, err := bus.manager().Version()
	if err != nil || got != 255 {
		t.Fatalf("got %d, %v", got, err)
	}
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if bus.pings != 2 {
		t.Fatalf("pings %d, want 2", bus.pings)
	}
}

func TestConnectionSetupGivesUpWhenThePeerNeverAnswers(t *testing.T) {
	bus := newFakeBus(t)
	bus.ignorePings = 1 << 20
	bus.handle = func(m *dbusMessage) []*dbusMessage { t.Error("a call was sent before the set-up ended"); return nil }
	c, err := dialDBus(bus.path, os.Geteuid(), 250*time.Millisecond)
	if err == nil {
		c.Close()
		t.Fatal("dial succeeded without an answer to any ping")
	}
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if bus.pings < 2 {
		t.Fatalf("the client must kick again while it waits: %d pings", bus.pings)
	}
}
