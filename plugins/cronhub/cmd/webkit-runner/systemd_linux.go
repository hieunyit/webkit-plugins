package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
)

// The systemd manager calls the launcher makes (managed-scripts.md 4.4), over the private socket.
const (
	systemdPrivateSocket = "/run/systemd/private"
	systemdDest          = "org.freedesktop.systemd1"
	systemdPath          = "/org/freedesktop/systemd1"
	systemdManager       = "org.freedesktop.systemd1.Manager"
	dbusProperties       = "org.freedesktop.DBus.Properties"
	systemdNoSuchUnit    = "org.freedesktop.systemd1.NoSuchUnit"
)

// unitProperty is one property of a transient unit: a name and a typed D-Bus value.
type unitProperty struct {
	Name  string
	Value dbusVariant
}

// unitStatus is what the launcher answers for status: the active state, and for a service the Result and the main
// process status. Loaded is false when systemd does not know the unit (it ran and was collected, or never existed).
type unitStatus struct {
	Loaded         bool
	ActiveState    string
	Result         string
	ExecMainCode   int32
	ExecMainStatus int32
}

// unitManager is the part of systemd the launcher uses; the tests replace it with a fake.
type unitManager interface {
	// Version is the manager's major version (239, 245, ...).
	Version() (int, error)
	// StartTransient starts a transient service and waits for its start job.
	StartTransient(name string, props []unitProperty) error
	// Stop stops a unit and waits for the stop job; a unit that is not loaded is not an error.
	Stop(name string) error
	// Kill sends signal to every process of the unit.
	Kill(name string, signal syscall.Signal) error
	// ResetFailed resets a failed unit, so a CollectMode=inactive unit is collected.
	ResetFailed(name string) error
	Status(name string) (unitStatus, error)
	// List returns the names of the loaded units matching pattern.
	List(pattern string) ([]string, error)
}

// systemdBus implements unitManager with one D-Bus connection per call, so nothing is kept between requests.
type systemdBus struct {
	socket  string
	timeout time.Duration
}

func newSystemdBus() *systemdBus {
	return &systemdBus{socket: systemdPrivateSocket, timeout: 30 * time.Second}
}

func (s *systemdBus) dial() (*dbusConn, error) {
	return dialDBus(s.socket, os.Geteuid(), 5*time.Second)
}

func (s *systemdBus) deadline() time.Time { return time.Now().Add(s.timeout) }

func (s *systemdBus) Version() (int, error) {
	c, err := s.dial()
	if err != nil {
		return 0, err
	}
	defer c.Close()
	out, err := c.call(s.deadline(), systemdDest, systemdPath, dbusProperties, "Get", "ss", systemdManager, "Version")
	if err != nil {
		return 0, err
	}
	v, ok := firstVariant(out)
	if !ok {
		return 0, errors.New("unexpected Version reply")
	}
	str, _ := v.Value.(string)
	n := parseSystemdVersion(str)
	if n == 0 {
		return 0, fmt.Errorf("unrecognized systemd version %q", str)
	}
	return n, nil
}

// parseSystemdVersion reads the leading number of a manager Version ("245.4-4ubuntu3", "239 (239-82.el8_10)").
func parseSystemdVersion(s string) int {
	n := 0
	for _, ch := range strings.TrimSpace(s) {
		if ch < '0' || ch > '9' || n > 100000 {
			break
		}
		n = n*10 + int(ch-'0')
	}
	return n
}

// firstValue is the first value of a reply, nil when the reply is empty (never trusted to have a body).
func firstValue(out []any) any {
	if len(out) == 0 {
		return nil
	}
	return out[0]
}

func firstVariant(out []any) (dbusVariant, bool) {
	if len(out) != 1 {
		return dbusVariant{}, false
	}
	v, ok := out[0].(dbusVariant)
	return v, ok
}

// waitJob waits for the JobRemoved signal of job and returns its result ("done", "failed", ...). systemd sends the
// manager's signals to every direct (private socket) connection, so no subscription is needed.
func waitJob(c *dbusConn, deadline time.Time, job string) (string, error) {
	m, err := c.waitSignal(deadline, func(m *dbusMessage) bool {
		return m.Member == "JobRemoved" && m.Interface == systemdManager && len(m.Body) == 4 && m.Body[1] == job
	})
	if err != nil {
		return "", err
	}
	result, _ := m.Body[3].(string)
	return result, nil
}

func (s *systemdBus) StartTransient(name string, props []unitProperty) error {
	c, err := s.dial()
	if err != nil {
		return err
	}
	defer c.Close()
	list := make([]any, 0, len(props))
	for _, p := range props {
		list = append(list, []any{p.Name, p.Value})
	}
	deadline := s.deadline()
	out, err := c.call(deadline, systemdDest, systemdPath, systemdManager, "StartTransientUnit", "ssa(sv)a(sa(sv))",
		name, "fail", list, []any{})
	if err != nil {
		return err
	}
	job, _ := firstValue(out).(string)
	result, err := waitJob(c, deadline, job)
	if err != nil {
		return fmt.Errorf("wait for the start job: %w", err)
	}
	if result != "done" {
		return fmt.Errorf("start job %s", result)
	}
	return nil
}

func notLoaded(err error) bool {
	var remote *dbusRemoteError
	return errors.As(err, &remote) && (remote.Name == systemdNoSuchUnit || strings.Contains(remote.Message, "not loaded"))
}

func (s *systemdBus) Stop(name string) error {
	c, err := s.dial()
	if err != nil {
		return err
	}
	defer c.Close()
	deadline := s.deadline()
	out, err := c.call(deadline, systemdDest, systemdPath, systemdManager, "StopUnit", "ss", name, "replace")
	if notLoaded(err) {
		return nil
	}
	if err != nil {
		return err
	}
	job, _ := firstValue(out).(string)
	if _, err := waitJob(c, deadline, job); err != nil {
		return fmt.Errorf("wait for the stop job: %w", err)
	}
	return nil
}

func (s *systemdBus) Kill(name string, signal syscall.Signal) error {
	c, err := s.dial()
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.call(s.deadline(), systemdDest, systemdPath, systemdManager, "KillUnit", "ssi", name, "all", int32(signal))
	if notLoaded(err) {
		return nil
	}
	return err
}

func (s *systemdBus) ResetFailed(name string) error {
	c, err := s.dial()
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.call(s.deadline(), systemdDest, systemdPath, systemdManager, "ResetFailedUnit", "s", name)
	if notLoaded(err) {
		return nil
	}
	return err
}

func (s *systemdBus) Status(name string) (unitStatus, error) {
	c, err := s.dial()
	if err != nil {
		return unitStatus{}, err
	}
	defer c.Close()
	deadline := s.deadline()
	out, err := c.call(deadline, systemdDest, systemdPath, systemdManager, "GetUnit", "s", name)
	if notLoaded(err) {
		return unitStatus{ActiveState: "inactive"}, nil
	}
	if err != nil {
		return unitStatus{}, err
	}
	path, _ := firstValue(out).(string)
	get := func(iface, prop string) (any, error) {
		out, err := c.call(deadline, systemdDest, path, dbusProperties, "Get", "ss", iface, prop)
		if err != nil {
			return nil, err
		}
		v, ok := firstVariant(out)
		if !ok {
			return nil, errors.New("unexpected property reply")
		}
		return v.Value, nil
	}
	st := unitStatus{Loaded: true}
	values := []struct {
		iface, prop string
		apply       func(any)
	}{
		{"org.freedesktop.systemd1.Unit", "ActiveState", func(v any) { st.ActiveState, _ = v.(string) }},
		{"org.freedesktop.systemd1.Service", "Result", func(v any) { st.Result, _ = v.(string) }},
		{"org.freedesktop.systemd1.Service", "ExecMainCode", func(v any) { st.ExecMainCode, _ = v.(int32) }},
		{"org.freedesktop.systemd1.Service", "ExecMainStatus", func(v any) { st.ExecMainStatus, _ = v.(int32) }},
	}
	for _, p := range values {
		v, err := get(p.iface, p.prop)
		if err != nil {
			return unitStatus{}, err
		}
		p.apply(v)
	}
	return st, nil
}

func (s *systemdBus) List(pattern string) ([]string, error) {
	c, err := s.dial()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	out, err := c.call(s.deadline(), systemdDest, systemdPath, systemdManager, "ListUnitsByPatterns", "asas", []any{}, []any{pattern})
	if err != nil {
		return nil, err
	}
	units, _ := firstValue(out).([]any)
	names := make([]string, 0, len(units))
	for _, u := range units {
		fields, _ := u.([]any)
		if len(fields) > 0 {
			if name, ok := fields[0].(string); ok {
				names = append(names, name)
			}
		}
	}
	return names, nil
}
