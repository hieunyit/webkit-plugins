package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	launcherAttempt = "10000000-0000-4000-8000-0000000000b1"
	launcherHelper  = "/usr/local/bin/webkit-runner"
	otherJob        = "10000000-0000-4000-8000-0000000000a9"
)

// fakeUnits is the systemd manager the launcher drives in tests: it records every call and never starts anything.
type fakeUnits struct {
	mu       sync.Mutex
	calls    []string
	started  map[string][]unitProperty
	version  int
	startErr error
	stopErr  error
	killErr  error
	resetErr error
	listErr  error
	statErr  error
	statuses []unitStatus // answered in order; the last one repeats
	next     int
	names    []string
}

func (f *fakeUnits) record(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
}

func (f *fakeUnits) Version() (int, error) { f.record("Version"); return f.version, nil }
func (f *fakeUnits) StartTransient(name string, props []unitProperty) error {
	f.record("StartTransient %s", name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.started == nil {
		f.started = map[string][]unitProperty{}
	}
	f.started[name] = props
	return f.startErr
}
func (f *fakeUnits) Stop(name string) error { f.record("Stop %s", name); return f.stopErr }
func (f *fakeUnits) Kill(name string, s syscall.Signal) error {
	f.record("Kill %s %d", name, int(s))
	return f.killErr
}
func (f *fakeUnits) ResetFailed(name string) error {
	f.record("ResetFailed %s", name)
	return f.resetErr
}
func (f *fakeUnits) Status(name string) (unitStatus, error) {
	f.record("Status %s", name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statErr != nil {
		return unitStatus{}, f.statErr
	}
	if len(f.statuses) == 0 {
		return unitStatus{ActiveState: "inactive"}, nil
	}
	st := f.statuses[min(f.next, len(f.statuses)-1)]
	f.next++
	return st, nil
}
func (f *fakeUnits) List(pattern string) ([]string, error) {
	f.record("List %s", pattern)
	return f.names, f.listErr
}

func (f *fakeUnits) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeUnits) properties(t *testing.T, id string) map[string]dbusVariant {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	props, ok := f.started[taskUnitName(id)]
	if !ok {
		t.Fatalf("unit %s was not started", taskUnitName(id))
	}
	return propertyMap(props)
}

func propertyMap(props []unitProperty) map[string]dbusVariant {
	m := map[string]dbusVariant{}
	for _, p := range props {
		m[p.Name] = p.Value
	}
	return m
}

type launcherFixture struct {
	t       *testing.T
	l       *launcher
	units   *fakeUnits
	dir     string
	ln      *net.UnixListener
	mu      sync.Mutex
	cfg     config
	loadErr error
	cgroup  string
	peerErr error
	recheck func() (string, error)
	loads   int
	// the sender's capabilities as the peer check read them: an in-process runner (CAP_SETUID) unless a test says so
	peerNoSetuid bool
	peerCapsErr  error
}

// newLauncherFixture builds a launcher over fakes. The configuration returned by load is validated like the real one.
func newLauncherFixture(t *testing.T, e executionConfig) *launcherFixture {
	t.Helper()
	f := &launcherFixture{t: t, units: &fakeUnits{version: 255}, dir: t.TempDir(), cgroup: runnerCgroup}
	f.cfg = *execBase(e)
	f.l = &launcher{
		configPath: filepath.Join(f.dir, "runner.json"),
		load: func(string) (config, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.loads++
			if f.loadErr != nil {
				return config{}, f.loadErr
			}
			cfg := f.cfg
			return cfg, cfg.validate()
		},
		manager: f.units, helper: launcherHelper, version: 255, unified: func() bool { return true },
		memTotal: func() (uint64, error) { return testHostMemory, nil },
		peer: func(*net.UnixConn) (peerInfo, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return peerInfo{cgroup: f.cgroup, recheck: f.recheck, setuid: !f.peerNoSetuid, capsErr: f.peerCapsErr}, f.peerErr
		},
		// The unit directory is not f.dir: tests make f.dir unsearchable to exercise the deny files.
		dropIn: catalogLauncherDropInPath(t.TempDir()),
		conns:  make(chan struct{}, maxLauncherConns),
		host:   fakeHost(nil, nil),
	}
	sock := shortSocketPath(t, "l.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	f.ln = ln
	return f
}

func (f *launcherFixture) setConfig(edit func(c *config)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	edit(&f.cfg)
}

// do sends one raw request and returns the decoded reply. Every reply must carry v=1, except the reply to a launcher/2
// request that decoded, which carries v=2.
func (f *launcherFixture) do(raw string) launcherReply {
	f.t.Helper()
	client, err := net.DialUnix("unix", nil, f.ln.Addr().(*net.UnixAddr))
	if err != nil {
		f.t.Fatal(err)
	}
	defer client.Close()
	server, err := f.ln.AcceptUnix()
	if err != nil {
		f.t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); f.l.serve(server) }()
	_ = client.SetDeadline(time.Now().Add(testWait))
	// The launcher may answer (and close) before it has read everything; a refused write does not matter then.
	_, _ = client.Write([]byte(raw))
	_ = client.CloseWrite()
	line, err := bufio.NewReader(client).ReadBytes('\n')
	if err != nil {
		f.t.Fatalf("no reply line: %v", err)
	}
	<-done
	var reply launcherReply
	if err := decodeJSON(strings.NewReader(string(line)), &reply); err != nil {
		f.t.Fatalf("invalid reply %q: %v", line, err)
	}
	want := launcherSchema
	if strings.HasPrefix(raw, `{"v":2,`) && reply.Error != launcherErrMalformed && reply.Error != launcherErrTooLarge && reply.Error != launcherErrPeer {
		want = launcherSchemaV2
	}
	if reply.V != want {
		f.t.Fatalf("reply without v=%d: %q", want, line)
	}
	return reply
}

func lstart(kind, account string, deadline int) string {
	return fmt.Sprintf(`{"v":1,"op":"start","attempt_id":%q,"kind":%q,"job_id":%q,"account":%q,"deadline_seconds":%d}`,
		launcherAttempt, kind, execJob, account, deadline)
}

func lop(op string) string {
	return fmt.Sprintf(`{"v":1,"op":%q,"attempt_id":%q}`, op, launcherAttempt)
}

func (f *launcherFixture) wantRefused(raw, code string) {
	f.t.Helper()
	before := len(f.units.recorded())
	reply := f.do(raw)
	if reply.OK || reply.Error != code {
		f.t.Fatalf("%s: got ok=%t error=%q, want %q", raw, reply.OK, reply.Error, code)
	}
	if after := f.units.recorded(); len(after) != before {
		f.t.Fatalf("%s: a refusal reached systemd: %v", raw, after[before:])
	}
}

func (f *launcherFixture) wantStarted(raw string) {
	f.t.Helper()
	reply := f.do(raw)
	if !reply.OK || reply.Error != "" {
		f.t.Fatalf("%s: refused with %q", raw, reply.Error)
	}
}

func rootExecution() executionConfig {
	e := fullExecution()
	e.AllowRoot.JobIDs = nil
	return e
}

func requireNonRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("file permissions do not bind root")
	}
}

func TestLauncherStartsAccountAndRootUnitsAndAnswersV1(t *testing.T) {
	f := newLauncherFixture(t, rootExecution())
	f.wantStarted(lstart("script", "backup", 3600))
	f.wantStarted(`{"v":1,"op":"start","attempt_id":"10000000-0000-4000-8000-0000000000b2","kind":"catalog","job_id":"` + execJob + `","account":"root","deadline_seconds":60}`)
	want := []string{"StartTransient " + taskUnitName(launcherAttempt), "StartTransient " + taskUnitName("10000000-0000-4000-8000-0000000000b2")}
	if got := f.units.recorded(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls %v", got)
	}
}

func TestLauncherRefusesWhatTheMachineDoesNotAllow(t *testing.T) {
	denyFile := func(name string, mode os.FileMode) func(f *launcherFixture) {
		return func(f *launcherFixture) {
			p := filepath.Join(f.dir, name)
			if err := os.WriteFile(p, nil, 0o600); err != nil {
				f.t.Fatal(err)
			}
			if err := os.Chmod(p, mode); err != nil {
				f.t.Fatal(err)
			}
		}
	}
	cases := []struct {
		name  string
		setup func(f *launcherFixture)
		req   string
		code  string
	}{
		{"root without allow_root", func(f *launcherFixture) { f.setConfig(func(c *config) { c.Execution.AllowRoot = nil }) },
			lstart("script", "root", 3600), launcherErrRootOff},
		{"deny-root 0644", denyFile(denyRootFile, 0o644), lstart("script", "root", 3600), launcherErrDenyRoot},
		{"deny-root 0777", denyFile(denyRootFile, 0o777), lstart("script", "root", 3600), launcherErrDenyRoot},
		{"deny-root 0000 (unreadable)", denyFile(denyRootFile, 0), lstart("script", "root", 3600), launcherErrDenyRoot},
		{"deny-root as a dangling symlink", func(f *launcherFixture) {
			if err := os.Symlink("/nonexistent/target", filepath.Join(f.dir, denyRootFile)); err != nil {
				f.t.Fatal(err)
			}
		}, lstart("catalog", "root", 3600), launcherErrDenyRoot},
		{"deny-root as a directory", func(f *launcherFixture) {
			if err := os.Mkdir(filepath.Join(f.dir, denyRootFile), 0o700); err != nil {
				f.t.Fatal(err)
			}
		}, lstart("catalog", "root", 3600), launcherErrDenyRoot},
		{"job outside allow_root.job_ids", func(f *launcherFixture) {
			f.setConfig(func(c *config) { c.Execution.AllowRoot.JobIDs = []string{otherJob} })
		}, lstart("script", "root", 3600), launcherErrJob},
		{"deny-scripts refuses a script", denyFile(denyScriptsFile, 0o644), lstart("script", "backup", 3600), launcherErrDenyScripts},
		{"deny-scripts 0000 refuses a script", denyFile(denyScriptsFile, 0), lstart("script", "root", 3600), launcherErrDenyScripts},
		{"managed_scripts false", func(f *launcherFixture) { f.setConfig(func(c *config) { c.Execution.ManagedScripts = false }) },
			lstart("script", "backup", 3600), launcherErrScriptsOff},
		{"unknown account", nil, lstart("script", "nobody", 3600), launcherErrAccount},
		{"account named like a uid", nil, lstart("script", "0", 3600), launcherErrAccount},
		{"account catalog", nil, lstart("script", "catalog", 3600), launcherErrAccount},
		{"deadline 59", nil, lstart("script", "backup", 59), launcherErrDeadline},
		{"deadline 0", nil, lstart("script", "backup", 0), launcherErrDeadline},
		{"deadline negative", nil, lstart("script", "backup", -5), launcherErrDeadline},
		{"deadline above max_run+60", nil, lstart("script", "backup", defaultMaxRunSeconds+61), launcherErrDeadline},
		{"configuration load error", func(f *launcherFixture) { f.loadErr = errors.New("not root-owned") }, lstart("script", "backup", 3600), launcherErrConfig},
		{"configuration that fails validation", func(f *launcherFixture) {
			f.setConfig(func(c *config) { c.Execution.Accounts[0].WorkingDir = "/tmp/work" })
		}, lstart("script", "backup", 3600), launcherErrConfig},
		{"allow_root of another scope", func(f *launcherFixture) {
			f.setConfig(func(c *config) { c.Execution.AllowRoot.ScopeIDs = []string{otherJob} })
		}, lstart("script", "root", 3600), launcherErrConfig},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newLauncherFixture(t, rootExecution())
			if tc.setup != nil {
				tc.setup(f)
			}
			f.wantRefused(tc.req, tc.code)
		})
	}
}

func TestLauncherDenyFilesCountWhenTheyCannotBeStatted(t *testing.T) {
	requireNonRoot(t)
	for _, tc := range []struct{ name, req, code string }{
		{"deny-root", lstart("catalog", "root", 3600), launcherErrDenyRoot},
		{"deny-scripts", lstart("script", "backup", 3600), launcherErrDenyScripts},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLauncherFixture(t, rootExecution())
			// A directory nobody can search: lstat answers EACCES, which is not "not found".
			if err := os.Chmod(f.dir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(f.dir, 0o700) })
			f.wantRefused(tc.req, tc.code)
		})
	}
}

func TestLauncherDenyScriptsLeavesCatalogTasksAlone(t *testing.T) {
	f := newLauncherFixture(t, rootExecution())
	if err := os.WriteFile(filepath.Join(f.dir, denyScriptsFile), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f.wantRefused(lstart("script", "backup", 3600), launcherErrDenyScripts)
	f.wantStarted(lstart("catalog", "backup", 3600))
	f.wantStarted(lstart("catalog", "root", 3600)) // deny-root is absent
	// managed_scripts false does not touch catalog root tasks either.
	g := newLauncherFixture(t, rootExecution())
	g.setConfig(func(c *config) { c.Execution.ManagedScripts = false })
	g.wantStarted(lstart("catalog", "root", 3600))
}

func TestLauncherReadsTheConfigurationAndSwitchesOnEveryRequest(t *testing.T) {
	f := newLauncherFixture(t, rootExecution())
	f.setConfig(func(c *config) { c.Execution.AllowRoot = nil })
	f.wantRefused(lstart("script", "root", 3600), launcherErrRootOff)
	// allow_root appears in the next answer of load: no restart, no cache.
	f.setConfig(func(c *config) {
		c.Execution.AllowRoot = &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}
	})
	f.wantStarted(lstart("script", "root", 3600))
	if props := f.units.properties(t, launcherAttempt); props["ProtectControlGroups"].Value != true {
		t.Fatal("root unit not started as expected")
	}
	// deny-root appears and goes again.
	deny := filepath.Join(f.dir, denyRootFile)
	if err := os.WriteFile(deny, []byte("stop"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.wantRefused(lstart("script", "root", 3600), launcherErrDenyRoot)
	if err := os.Remove(deny); err != nil {
		t.Fatal(err)
	}
	f.wantStarted(lstart("script", "root", 3600))
	// A changed account takes effect at once as well.
	f.setConfig(func(c *config) { c.Execution.Accounts[0].UID, c.Execution.Accounts[0].GID = 1999, 1999 })
	f.wantStarted(lstart("script", "backup", 3600))
	args := execArgs(t, f.units.properties(t, launcherAttempt))
	if args[len(args)-3] != "1999" || args[len(args)-1] != "1999" {
		t.Fatalf("the new uid is not used: %v", args)
	}
	if f.loads < 5 {
		t.Fatalf("the configuration was loaded %d times for 5 starts", f.loads)
	}
	// Only start loads it: stop, kill, status and list do not need it and keep working with a broken file.
	f.loadErr = errors.New("broken")
	f.wantRefused(lstart("script", "backup", 3600), launcherErrConfig)
	for _, op := range []string{"stop", "kill", "status"} {
		if reply := f.do(lop(op)); !reply.OK {
			t.Fatalf("%s refused with a broken configuration: %q", op, reply.Error)
		}
	}
	if reply := f.do(`{"v":1,"op":"list"}`); !reply.OK {
		t.Fatalf("list: %q", reply.Error)
	}
}

func TestLauncherDeadlineBounds(t *testing.T) {
	for _, tc := range []struct {
		deadline int
		ok       bool
	}{{59, false}, {60, true}, {61, true}, {defaultMaxRunSeconds + 60, true}, {defaultMaxRunSeconds + 61, false}} {
		f := newLauncherFixture(t, rootExecution())
		reply := f.do(lstart("script", "backup", tc.deadline))
		if reply.OK != tc.ok || (!tc.ok && reply.Error != launcherErrDeadline) {
			t.Fatalf("deadline %d: %+v", tc.deadline, reply)
		}
		if tc.ok {
			if got := f.units.properties(t, launcherAttempt)["RuntimeMaxUSec"]; got.Value != uint64(tc.deadline+60)*1_000_000 {
				t.Fatalf("deadline %d: RuntimeMaxUSec %v, want deadline+60 seconds", tc.deadline, got.Value)
			}
		}
	}
	// The machine's own maximum moves the upper bound.
	e := rootExecution()
	e.MaxRunSeconds = 600
	f := newLauncherFixture(t, e)
	f.wantRefused(lstart("script", "backup", 661), launcherErrDeadline)
	f.wantStarted(lstart("script", "backup", 660))
}

func TestLauncherRefusesMalformedRequests(t *testing.T) {
	big := `{"v":1,"op":"list","pad":"` + strings.Repeat("x", 5000) + `"}`
	exactly := func(n int) string { s := `{"v":1,"op":"list"}`; return s + strings.Repeat(" ", n-len(s)) }
	cases := []struct{ name, raw, code string }{
		{"empty", "", launcherErrMalformed},
		{"truncated JSON", `{"v":1,"op":`, launcherErrMalformed},
		{"not JSON", `hello`, launcherErrMalformed},
		{"array", `[1]`, launcherErrMalformed},
		{"unknown field", `{"v":1,"op":"list","uid":0}`, launcherErrMalformed},
		{"unknown field on start", `{"v":1,"op":"start","attempt_id":"` + launcherAttempt + `","kind":"script","job_id":"` + execJob + `","account":"backup","deadline_seconds":60,"uid":0}`, launcherErrMalformed},
		{"trailing second object", `{"v":1,"op":"list"}{"v":1,"op":"list"}`, launcherErrMalformed},
		{"trailing garbage", `{"v":1,"op":"list"} x`, launcherErrMalformed},
		{"wrong type", `{"v":"1","op":"list"}`, launcherErrMalformed},
		{"v 3", `{"v":3,"op":"list"}`, launcherErrVersion},
		{"v 0", `{"v":0,"op":"list"}`, launcherErrVersion},
		{"v missing", `{"op":"list"}`, launcherErrVersion},
		{"null", `null`, launcherErrMalformed},
		{"member name in another case", `{"V":1,"op":"list"}`, launcherErrMalformed},
		{"op in another case", `{"v":1,"OP":"list"}`, launcherErrMalformed},
		{"duplicate member", `{"v":1,"op":"stop","op":"list"}`, launcherErrMalformed},
		{"duplicate v", `{"v":2,"v":1,"op":"list"}`, launcherErrMalformed},
		{"unknown op", `{"v":1,"op":"reboot"}`, launcherErrOp},
		{"empty op", `{"v":1}`, launcherErrOp},
		{"upper case op", `{"v":1,"op":"LIST"}`, launcherErrOp},
		{"start with a non-UUID attempt", `{"v":1,"op":"start","attempt_id":"nope","kind":"script","job_id":"` + execJob + `","account":"backup","deadline_seconds":60}`, launcherErrBadRequest},
		{"start with an upper case attempt", `{"v":1,"op":"start","attempt_id":"` + strings.ToUpper(launcherAttempt) + `","kind":"script","job_id":"` + execJob + `","account":"backup","deadline_seconds":60}`, launcherErrBadRequest},
		{"start with a unit name as attempt", `{"v":1,"op":"start","attempt_id":"x.service","kind":"script","job_id":"` + execJob + `","account":"backup","deadline_seconds":60}`, launcherErrBadRequest},
		{"start with a nil UUID", `{"v":1,"op":"start","attempt_id":"00000000-0000-0000-0000-000000000000","kind":"script","job_id":"` + execJob + `","account":"backup","deadline_seconds":60}`, launcherErrBadRequest},
		{"start without a job", `{"v":1,"op":"start","attempt_id":"` + launcherAttempt + `","kind":"script","account":"backup","deadline_seconds":60}`, launcherErrBadRequest},
		{"start with a bad job", `{"v":1,"op":"start","attempt_id":"` + launcherAttempt + `","kind":"script","job_id":"x","account":"backup","deadline_seconds":60}`, launcherErrBadRequest},
		{"start without an account", `{"v":1,"op":"start","attempt_id":"` + launcherAttempt + `","kind":"script","job_id":"` + execJob + `","deadline_seconds":60}`, launcherErrBadRequest},
		{"start with another kind", lstart("shell", "backup", 60), launcherErrBadRequest},
		{"start without a kind", `{"v":1,"op":"start","attempt_id":"` + launcherAttempt + `","job_id":"` + execJob + `","account":"backup","deadline_seconds":60}`, launcherErrBadRequest},
		{"stop with a non-UUID", `{"v":1,"op":"stop","attempt_id":"nope"}`, launcherErrBadRequest},
		{"stop without an attempt", `{"v":1,"op":"stop"}`, launcherErrBadRequest},
		{"kill with a non-UUID", `{"v":1,"op":"kill","attempt_id":"../../x"}`, launcherErrBadRequest},
		{"status with a non-UUID", `{"v":1,"op":"status","attempt_id":""}`, launcherErrBadRequest},
		{"stop with a kind", `{"v":1,"op":"stop","attempt_id":"` + launcherAttempt + `","kind":"script"}`, launcherErrBadRequest},
		{"stop with a job", `{"v":1,"op":"stop","attempt_id":"` + launcherAttempt + `","job_id":"` + execJob + `"}`, launcherErrBadRequest},
		{"kill with an account", `{"v":1,"op":"kill","attempt_id":"` + launcherAttempt + `","account":"root"}`, launcherErrBadRequest},
		{"status with a deadline", `{"v":1,"op":"status","attempt_id":"` + launcherAttempt + `","deadline_seconds":60}`, launcherErrBadRequest},
		{"list with an attempt", `{"v":1,"op":"list","attempt_id":"` + launcherAttempt + `"}`, launcherErrBadRequest},
		{"list with an account", `{"v":1,"op":"list","account":"root"}`, launcherErrBadRequest},
		{"list with a deadline", `{"v":1,"op":"list","deadline_seconds":60}`, launcherErrBadRequest},
		{"request of 5000 bytes", big, launcherErrTooLarge},
		{"4097 bytes", exactly(maxLauncherReq + 1), launcherErrTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newLauncherFixture(t, rootExecution())
			f.wantRefused(tc.raw, tc.code)
		})
	}
	// A request of exactly 4 KiB is still read.
	f := newLauncherFixture(t, rootExecution())
	if reply := f.do(exactly(maxLauncherReq)); !reply.OK {
		t.Fatalf("a request of 4096 bytes: %q", reply.Error)
	}
}

func TestLauncherPeerChecks(t *testing.T) {
	requestsOf := map[string]string{"start": lstart("script", "backup", 3600), "stop": lop("stop"), "kill": lop("kill"),
		"status": lop("status"), "list": `{"v":1,"op":"list"}`}
	for op, raw := range requestsOf {
		t.Run("other cgroup/"+op, func(t *testing.T) {
			f := newLauncherFixture(t, rootExecution())
			f.cgroup = "/system.slice/cron.service"
			f.wantRefused(raw, launcherErrPeer)
		})
	}
	for name, edit := range map[string]func(f *launcherFixture){
		"identify error":        func(f *launcherFixture) { f.peerErr = errors.New("peer uid 1000 is not 0") },
		"empty cgroup":          func(f *launcherFixture) { f.cgroup = "" },
		"prefix of the cgroup":  func(f *launcherFixture) { f.cgroup = runnerCgroup + "/sub" },
		"substring of the unit": func(f *launcherFixture) { f.cgroup = "/system.slice/webkit-runner.service.d" },
		"trailing slash":        func(f *launcherFixture) { f.cgroup = runnerCgroup + "/" },
		"user slice":            func(f *launcherFixture) { f.cgroup = "/user.slice/user-0.slice/session-1.scope" },
		"recheck returns another": func(f *launcherFixture) {
			f.recheck = func() (string, error) { return "/system.slice/reused.service", nil }
		},
		"recheck fails":         func(f *launcherFixture) { f.recheck = func() (string, error) { return "", errors.New("gone") } },
		"recheck returns empty": func(f *launcherFixture) { f.recheck = func() (string, error) { return "", nil } },
	} {
		t.Run(name, func(t *testing.T) {
			f := newLauncherFixture(t, rootExecution())
			edit(f)
			f.wantRefused(lstart("script", "backup", 3600), launcherErrPeer)
			if f.loads != 0 {
				t.Fatal("a refused peer's request must not even load the configuration")
			}
		})
	}
	// The second read that matches is accepted, and is made after the request was read.
	f := newLauncherFixture(t, rootExecution())
	var rechecks int
	f.recheck = func() (string, error) { rechecks++; return runnerCgroup, nil }
	f.wantStarted(lstart("script", "backup", 3600))
	if rechecks != 1 {
		t.Fatalf("the cgroup must be read a second time exactly once, got %d", rechecks)
	}
}

func execArgs(t *testing.T, props map[string]dbusVariant) []string {
	t.Helper()
	execs, ok := props["ExecStart"].Value.([]any)
	if !ok || len(execs) != 1 {
		t.Fatalf("ExecStart: %#v", props["ExecStart"])
	}
	entry := execs[0].([]any)
	var args []string
	for _, a := range entry[1].([]any) {
		args = append(args, a.(string))
	}
	return args
}

func TestTaskUnitPropertiesByVersion(t *testing.T) {
	spec := taskSpec{attempt: launcherAttempt, uid: 1901, gid: 1901, writable: []string{"/var/lib/backup", "/var/backups/db"},
		memoryMax: 1 << 30, tasks: 256, deadline: 3660 * time.Second}
	for _, tc := range []struct {
		version int
		typ     string
		oom     bool
	}{{0, "simple", false}, {239, "simple", false}, {240, "exec", false}, {242, "exec", false}, {243, "exec", true}, {255, "exec", true}} {
		props := propertyMap(taskUnitProperties(spec, launcherHelper, tc.version, true))
		if props["Type"].Value != tc.typ {
			t.Errorf("version %d: Type=%v, want %s", tc.version, props["Type"].Value, tc.typ)
		}
		oom, has := props["OOMPolicy"]
		if has != tc.oom || (has && oom.Value != "continue") {
			t.Errorf("version %d: OOMPolicy=%v present=%t, want present=%t and continue", tc.version, oom.Value, has, tc.oom)
		}
	}
}

func TestTaskUnitPropertiesNonUnifiedHierarchyAddsMemoryLimit(t *testing.T) {
	spec := taskSpec{attempt: launcherAttempt, uid: 1901, gid: 1901, writable: []string{"/srv"}, memoryMax: 512 << 20, tasks: 32, deadline: 120 * time.Second}
	unified := propertyMap(taskUnitProperties(spec, launcherHelper, 245, true))
	hybrid := propertyMap(taskUnitProperties(spec, launcherHelper, 245, false))
	// Swap is allowed (owner decision, Q5): no host gets MemorySwapMax=.
	for name, props := range map[string]map[string]dbusVariant{"unified": unified, "hybrid": hybrid} {
		if _, ok := props["MemorySwapMax"]; ok {
			t.Fatalf("%s: MemorySwapMax= must not be set, swap is allowed", name)
		}
	}
	if _, ok := unified["MemoryLimit"]; ok {
		t.Fatal("a pure cgroup v2 host has no MemoryLimit=")
	}
	if hybrid["MemoryLimit"] != (dbusVariant{"t", uint64(512 << 20)}) || hybrid["MemoryMax"] != (dbusVariant{"t", uint64(512 << 20)}) {
		t.Fatalf("hybrid: MemoryLimit=%v MemoryMax=%v", hybrid["MemoryLimit"], hybrid["MemoryMax"])
	}
	if unified["TasksMax"] != (dbusVariant{"t", uint64(32)}) || hybrid["TasksMax"] != (dbusVariant{"t", uint64(32)}) {
		t.Fatal("TasksMax comes from the limits")
	}
}

func TestTaskUnitPropertiesOfAnAccountAndOfRoot(t *testing.T) {
	account := propertyMap(taskUnitProperties(taskSpec{attempt: launcherAttempt, uid: 1901, gid: 1902, writable: []string{"/var/lib/backup", "/var/backups/db"},
		memoryMax: 1 << 30, tasks: 256, deadline: 3660 * time.Second}, launcherHelper, 255, true))
	root := propertyMap(taskUnitProperties(taskSpec{attempt: launcherAttempt, root: true, memoryMax: 4 << 30, tasks: 1024, deadline: 3660 * time.Second},
		launcherHelper, 255, true))

	if got := account["CapabilityBoundingSet"]; got != (dbusVariant{"t", uint64(1<<6 | 1<<7 | 1<<35)}) {
		t.Fatalf("CapabilityBoundingSet=%v, want CAP_SETGID|CAP_SETUID|CAP_WAKE_ALARM exactly", got)
	}
	for name, want := range map[string]dbusVariant{
		"ProtectSystem": {"s", "strict"}, "ProtectHome": {"s", "yes"}, "PrivateTmp": {"b", true}, "PrivateDevices": {"b", true},
		"NoNewPrivileges": {"b", true}, "ProtectControlGroups": {"b", true}, "KillMode": {"s", "control-group"}, "CollectMode": {"s", "inactive"},
		"ReadWritePaths": {"as", []any{"/var/lib/backup", "/var/backups/db"}},
		"MemoryMax":      {"t", uint64(1 << 30)}, "TasksMax": {"t", uint64(256)}, "RuntimeMaxUSec": {"t", uint64(3660 * 1_000_000)},
		"After": {"as", []any{runnerUnit}}, "BindsTo": {"as", []any{runnerUnit}}, "Type": {"s", "exec"}, "OOMPolicy": {"s", "continue"},
	} {
		if got := account[name]; !reflect.DeepEqual(got, want) {
			t.Errorf("account %s=%#v, want %#v", name, got, want)
		}
	}
	for _, name := range []string{"CapabilityBoundingSet", "ProtectSystem", "ProtectHome", "PrivateTmp", "PrivateDevices", "ReadWritePaths", "ProtectKernelTunables"} {
		if _, ok := root[name]; ok {
			t.Errorf("a root unit must not set %s (full capabilities, writable file system)", name)
		}
	}
	for name, want := range map[string]dbusVariant{
		"NoNewPrivileges": {"b", true}, "ProtectControlGroups": {"b", true}, "CollectMode": {"s", "inactive"}, "KillMode": {"s", "control-group"},
		"MemoryMax": {"t", uint64(4 << 30)}, "TasksMax": {"t", uint64(1024)},
	} {
		if got := root[name]; !reflect.DeepEqual(got, want) {
			t.Errorf("root %s=%#v, want %#v", name, got, want)
		}
	}
	if got := execArgs(t, account); !reflect.DeepEqual(got, []string{launcherHelper, "task-exec", "--attempt", launcherAttempt, "--uid", "1901", "--gid", "1902"}) {
		t.Fatalf("account ExecStart args %v", got)
	}
	if got := execArgs(t, root); !reflect.DeepEqual(got, []string{launcherHelper, "task-exec", "--attempt", launcherAttempt, "--uid", "0", "--gid", "0"}) {
		t.Fatalf("root ExecStart args %v", got)
	}
	exec := account["ExecStart"]
	if exec.Sig != "a(sasb)" {
		t.Fatalf("ExecStart signature %q", exec.Sig)
	}
	if entry := exec.Value.([]any)[0].([]any); entry[0] != launcherHelper || entry[2] != false {
		t.Fatalf("ExecStart path %v ignore-failure %v", entry[0], entry[2])
	}
	if d := account["Description"]; d.Value != "CronHub task "+launcherAttempt {
		t.Fatalf("Description %v", d)
	}
	// Every property that reaches the encoder must be a supported D-Bus value.
	for _, spec := range []taskSpec{{attempt: launcherAttempt, writable: []string{"/a"}}, {attempt: launcherAttempt, root: true}} {
		list := []any{}
		for _, p := range taskUnitProperties(spec, launcherHelper, 255, false) {
			list = append(list, []any{p.Name, p.Value})
		}
		if err := newDBusEncoder(0).encode("a(sv)", list, 0); err != nil {
			t.Fatalf("a property cannot be encoded: %v", err)
		}
	}
}

func TestLauncherPropertiesComeFromTheMachineNotTheRequest(t *testing.T) {
	e := rootExecution()
	e.Accounts = append(e.Accounts, account{Name: "etl", UID: 1950, GID: 1951, WorkingDir: "/srv/etl", ReadWritePaths: []string{"/srv/out"}})
	e.Limits.NonRoot = unitLimit{MemoryMax: "512M", TasksMax: 40}
	f := newLauncherFixture(t, e)
	f.l.version = 239
	f.l.unified = func() bool { return false }
	f.wantStarted(lstart("script", "etl", 7200))
	props := f.units.properties(t, launcherAttempt)
	if got := execArgs(t, props); !reflect.DeepEqual(got[len(got)-4:], []string{"--uid", "1950", "--gid", "1951"}) {
		t.Fatalf("uid and gid come from the account list: %v", got)
	}
	if !reflect.DeepEqual(props["ReadWritePaths"].Value, []any{"/srv/etl", "/srv/out"}) || props["Type"].Value != "simple" {
		t.Fatalf("properties: %#v", props)
	}
	if _, ok := props["OOMPolicy"]; ok {
		t.Fatal("systemd 239 has no OOMPolicy")
	}
	if props["MemoryMax"].Value != uint64(512<<20) || props["MemoryLimit"].Value != uint64(512<<20) || props["TasksMax"].Value != uint64(40) {
		t.Fatalf("limits: %v %v %v", props["MemoryMax"], props["MemoryLimit"], props["TasksMax"])
	}
	if props["RuntimeMaxUSec"].Value != uint64(7260)*1_000_000 {
		t.Fatalf("RuntimeMaxUSec %v", props["RuntimeMaxUSec"])
	}
	// The request carries no identity: a uid or gid member is refused, and an account never resolves through its number.
	f.wantRefused(`{"v":1,"op":"start","attempt_id":"`+launcherAttempt+`","kind":"script","job_id":"`+execJob+`","account":"etl","deadline_seconds":60,"gid":0}`, launcherErrMalformed)
	f.wantRefused(lstart("script", "1950", 60), launcherErrAccount)
	// A root request gets 0:0 whatever else the configuration lists.
	g := newLauncherFixture(t, e)
	g.wantStarted(lstart("script", "root", 3600))
	if got := execArgs(t, g.units.properties(t, launcherAttempt)); !reflect.DeepEqual(got[len(got)-4:], []string{"--uid", "0", "--gid", "0"}) {
		t.Fatalf("root args %v", got)
	}
	if mem := g.units.properties(t, launcherAttempt)["MemoryMax"].Value; mem != uint64(4<<30) {
		t.Fatalf("root MemoryMax %v", mem)
	}
}

func TestLauncherStartFailureIsASystemdError(t *testing.T) {
	f := newLauncherFixture(t, rootExecution())
	f.units.startErr = errors.New("start job failed")
	if reply := f.do(lstart("script", "backup", 3600)); reply.OK || reply.Error != launcherErrSystemd {
		t.Fatalf("got %+v", reply)
	}
}

func TestLauncherStopEscalatesToKill(t *testing.T) {
	unit := taskUnitName(launcherAttempt)
	// Still active after the first stop: SIGKILL and a second stop.
	f := newLauncherFixture(t, rootExecution())
	f.units.statuses = []unitStatus{{Loaded: true, ActiveState: "active"}, {Loaded: true, ActiveState: "inactive", Result: "success"}}
	reply := f.do(lop("stop"))
	if !reply.OK || reply.ActiveState != "inactive" || reply.Result != "success" {
		t.Fatalf("reply %+v", reply)
	}
	want := []string{"Stop " + unit, "Status " + unit, "Kill " + unit + " 9", "Stop " + unit, "Status " + unit}
	if got := f.units.recorded(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls %v, want %v", got, want)
	}
	// deactivating and activating count as still running too.
	for _, state := range []string{"deactivating", "activating"} {
		g := newLauncherFixture(t, rootExecution())
		g.units.statuses = []unitStatus{{Loaded: true, ActiveState: state}, {ActiveState: "inactive"}}
		if reply := g.do(lop("stop")); !reply.OK {
			t.Fatalf("%s: %+v", state, reply)
		}
		if got := g.units.recorded(); len(got) != 5 || got[2] != "Kill "+unit+" 9" {
			t.Fatalf("%s: %v", state, got)
		}
	}
	// A unit that survives both is an error that still says what it is doing.
	h := newLauncherFixture(t, rootExecution())
	h.units.statuses = []unitStatus{{Loaded: true, ActiveState: "active"}}
	reply = h.do(lop("stop"))
	if reply.OK || reply.Error != launcherErrSystemd || reply.ActiveState != "active" {
		t.Fatalf("stuck unit: %+v", reply)
	}
}

func TestLauncherStopResetsAFailedUnitAndReportsItsResult(t *testing.T) {
	unit := taskUnitName(launcherAttempt)
	f := newLauncherFixture(t, rootExecution())
	f.units.statuses = []unitStatus{{Loaded: true, ActiveState: "failed", Result: "oom-kill", ExecMainCode: 2, ExecMainStatus: 9}}
	reply := f.do(lop("stop"))
	if !reply.OK || reply.Result != "oom-kill" || reply.ActiveState != "failed" || !reply.Loaded || reply.ExecMainCode != 2 || reply.ExecMainStatus != 9 {
		t.Fatalf("reply %+v", reply)
	}
	want := []string{"Stop " + unit, "Status " + unit, "ResetFailed " + unit}
	if got := f.units.recorded(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls %v, want %v", got, want)
	}
	// A stop job that errors but leaves the unit inactive is a success; a status error is not.
	g := newLauncherFixture(t, rootExecution())
	g.units.stopErr = errors.New("job canceled")
	if reply := g.do(lop("stop")); !reply.OK {
		t.Fatalf("stop error with an inactive unit: %+v", reply)
	}
	if got := g.units.recorded(); len(got) != 2 {
		t.Fatalf("no ResetFailed for an inactive unit: %v", got)
	}
	h := newLauncherFixture(t, rootExecution())
	h.units.statErr = errors.New("bus gone")
	if reply := h.do(lop("stop")); reply.OK || reply.Error != launcherErrSystemd {
		t.Fatalf("status error: %+v", reply)
	}
	// A failed ResetFailed is logged, not fatal.
	k := newLauncherFixture(t, rootExecution())
	k.units.statuses = []unitStatus{{Loaded: true, ActiveState: "failed", Result: "timeout"}}
	k.units.resetErr = errors.New("nope")
	if reply := k.do(lop("stop")); !reply.OK || reply.Result != "timeout" {
		t.Fatalf("reset error: %+v", reply)
	}
}

func TestLauncherKillAndStatus(t *testing.T) {
	unit := taskUnitName(launcherAttempt)
	f := newLauncherFixture(t, rootExecution())
	if reply := f.do(lop("kill")); !reply.OK {
		t.Fatalf("kill: %+v", reply)
	}
	f.units.killErr = errors.New("bus")
	if reply := f.do(lop("kill")); reply.OK || reply.Error != launcherErrSystemd {
		t.Fatalf("kill error: %+v", reply)
	}
	if got := f.units.recorded(); !reflect.DeepEqual(got, []string{"Kill " + unit + " 9", "Kill " + unit + " 9"}) {
		t.Fatalf("calls %v", got)
	}
	g := newLauncherFixture(t, rootExecution())
	g.units.statuses = []unitStatus{{Loaded: true, ActiveState: "failed", Result: "timeout", ExecMainCode: 1, ExecMainStatus: 143}}
	reply := g.do(lop("status"))
	if !reply.OK || !reply.Loaded || reply.ActiveState != "failed" || reply.Result != "timeout" || reply.ExecMainCode != 1 || reply.ExecMainStatus != 143 {
		t.Fatalf("status: %+v", reply)
	}
	if got := g.units.recorded(); len(got) != 1 {
		t.Fatalf("status must not stop or reset: %v", got)
	}
	g.units.statErr = errors.New("bus")
	if reply := g.do(lop("status")); reply.OK || reply.Error != launcherErrSystemd {
		t.Fatalf("status error: %+v", reply)
	}
}

func TestLauncherListKeepsOnlyTaskUnits(t *testing.T) {
	good := taskUnitName(launcherAttempt)
	good2 := taskUnitName("10000000-0000-4000-8000-0000000000b2")
	f := newLauncherFixture(t, rootExecution())
	f.units.names = []string{good, "cronhub-task-bad.service", "webkit-runner.service", good + ".bak", "x" + good, strings.ToUpper(good),
		"cronhub-task-launcher.service", "cronhub-task-" + launcherAttempt + ".scope", good2}
	reply := f.do(`{"v":1,"op":"list"}`)
	if !reply.OK || !reflect.DeepEqual(reply.Units, []string{good, good2}) {
		t.Fatalf("units %v (%+v)", reply.Units, reply)
	}
	if got := f.units.recorded(); !reflect.DeepEqual(got, []string{"List cronhub-task-*.service"}) {
		t.Fatalf("calls %v", got)
	}
	f.units.names = nil
	if reply := f.do(`{"v":1,"op":"list"}`); !reply.OK || len(reply.Units) != 0 {
		t.Fatalf("empty list: %+v", reply)
	}
	f.units.listErr = errors.New("bus")
	if reply := f.do(`{"v":1,"op":"list"}`); reply.OK || reply.Error != launcherErrSystemd {
		t.Fatalf("list error: %+v", reply)
	}
}

func TestLauncherNeverTouchesAnotherUnit(t *testing.T) {
	f := newLauncherFixture(t, rootExecution())
	for _, raw := range []string{lstart("script", "backup", 3600), lop("stop"), lop("kill"), lop("status")} {
		f.do(raw)
	}
	for _, c := range f.units.recorded() {
		if !strings.Contains(c, "cronhub-task-"+launcherAttempt+".service") {
			t.Fatalf("a call names another unit: %q", c)
		}
	}
}

func TestLauncherNeedsTheSocketActivationEnvironment(t *testing.T) {
	t.Setenv("LISTEN_PID", "")
	t.Setenv("LISTEN_FDS", "")
	if _, err := activatedListener(); err == nil || !strings.Contains(err.Error(), "cronhub-task-launcher.socket") {
		t.Fatalf("got %v", err)
	}
	if got := logToken(""); got != "-" {
		t.Fatalf("empty token: %q", got)
	}
	if got := logToken("a\nb"); got != "(invalid)" {
		t.Fatalf("a request value with a newline must not reach the journal verbatim: %q", got)
	}
	if got := logToken(strings.Repeat("a", 65)); got != "(invalid)" {
		t.Fatalf("long token: %q", got)
	}
}

// --- unit files ----------------------------------------------------------------------------------------------------

func unitSection(t *testing.T, content, section string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	in := false
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "["):
			in = line == "["+section+"]"
		case in:
			k, v, _ := strings.Cut(line, "=")
			out[k] = append(out[k], v)
		}
	}
	return out
}

func TestLauncherUnitTextsMatchPackaging(t *testing.T) {
	for name, text := range map[string]string{"cronhub-task-launcher.socket": launcherSocketText, "cronhub-task-launcher.service": launcherServiceText} {
		data, err := os.ReadFile(filepath.Join("packaging", name))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != text {
			t.Errorf("%s differs from the text installed by setup", name)
		}
	}
}

func TestLauncherUnitsCarryTheirHardening(t *testing.T) {
	service := unitSection(t, launcherServiceText, "Service")
	for key, want := range map[string]string{
		"CapabilityBoundingSet": "CAP_WAKE_ALARM", "NoNewPrivileges": "yes", "PrivateNetwork": "yes", "RestrictAddressFamilies": "AF_UNIX",
		"ProtectSystem": "strict", "ProtectHome": "yes", "ProtectControlGroups": "yes", "ProtectKernelTunables": "yes",
		"MemoryDenyWriteExecute": "yes", "SystemCallFilter": "@system-service", "Type": "simple",
		// L3, defence in depth.
		"PrivateDevices": "yes", "ProtectKernelLogs": "yes", "ProtectHostname": "yes", "SystemCallArchitectures": "native",
	} {
		if got := service[key]; len(got) != 1 || got[0] != want {
			t.Errorf("service %s=%v, want %s", key, got, want)
		}
	}
	// ProtectClock= removes CAP_WAKE_ALARM from the bounding set: the launcher's set would be empty, a subset of the
	// runner's, and its /proc/<pid>/root readable by the runner. ProtectProc= would hide the runner from the launcher
	// (root without CAP_SYS_PTRACE), which identifies it through /proc/<pid>/cgroup. ProcSubset= is not proven.
	for _, key := range []string{"ProtectClock", "ProtectProc", "ProcSubset"} {
		if got, ok := service[key]; ok {
			t.Errorf("service sets %s=%v", key, got)
		}
	}
	if got := service["ExecStart"]; len(got) != 1 || got[0] != "/usr/local/bin/webkit-runner launcher --config /etc/webkit-runner/runner.json" {
		t.Errorf("ExecStart=%v", got)
	}
	socket := unitSection(t, launcherSocketText, "Socket")
	for key, want := range map[string]string{"ListenStream": launcherSocket, "SocketMode": "0600", "SocketUser": "root", "Accept": "no"} {
		if got := socket[key]; len(got) != 1 || got[0] != want {
			t.Errorf("socket %s=%v, want %s", key, got, want)
		}
	}
	if launcherSocket != "/run/cronhub-task-launcher.sock" {
		t.Fatalf("launcherSocket %s", launcherSocket)
	}
	runnerService := unitSection(t, mustRead(t, "webkit-runner.service"), "Service")
	if got := runnerService["RuntimeDirectory"]; len(got) != 1 || got[0] != "webkit-runner" {
		t.Errorf("RuntimeDirectory=%v", got)
	}
	if got := runnerService["RuntimeDirectoryMode"]; len(got) != 1 || got[0] != "0700" {
		t.Errorf("RuntimeDirectoryMode=%v", got)
	}
	if filepath.Dir(execSocketPath) != "/run/webkit-runner" {
		t.Errorf("the exec socket is not in the runtime directory: %s", execSocketPath)
	}
	if runnerCgroup != "/system.slice/webkit-runner.service" {
		t.Errorf("runnerCgroup %s", runnerCgroup)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Non-root task units carry the runner's other restrictions, gated by the systemd version that knows them; root units do
// not; every unit stops within seconds (security review of R3/R4, P2).
func TestTaskUnitPropertiesHardening(t *testing.T) {
	account := taskSpec{attempt: launcherAttempt, uid: 1901, gid: 1901, writable: []string{"/srv"}, memoryMax: 1 << 30, tasks: 64, deadline: 120 * time.Second}
	for _, version := range []int{239, 243, 245, 255} {
		p := propertyMap(taskUnitProperties(account, launcherHelper, version, true))
		if p["RestrictNamespaces"] != (dbusVariant{"t", uint64(0)}) || p["LockPersonality"] != (dbusVariant{"b", true}) || p["RestrictRealtime"] != (dbusVariant{"b", true}) {
			t.Fatalf("%d: %v %v %v", version, p["RestrictNamespaces"], p["LockPersonality"], p["RestrictRealtime"])
		}
		if p["SystemCallErrorNumber"] != (dbusVariant{"i", int32(1)}) || p["TimeoutStopUSec"] != (dbusVariant{"t", uint64(5_000_000)}) {
			t.Fatalf("%d: %v %v", version, p["SystemCallErrorNumber"], p["TimeoutStopUSec"])
		}
		filter, _ := p["SystemCallFilter"].Value.([]any)
		if p["SystemCallFilter"].Sig != "(bas)" || len(filter) != 2 || filter[0] != false || !reflect.DeepEqual(filter[1], []any{"ptrace", "process_vm_readv", "process_vm_writev", "pidfd_getfd"}) {
			t.Fatalf("%d: SystemCallFilter %v", version, p["SystemCallFilter"])
		}
		families, _ := p["RestrictAddressFamilies"].Value.([]any)
		if len(families) != 2 || families[0] != true || !reflect.DeepEqual(families[1], []any{"AF_UNIX", "AF_INET", "AF_INET6"}) {
			t.Fatalf("%d: RestrictAddressFamilies %v", version, p["RestrictAddressFamilies"])
		}
		if _, ok := p["RestrictSUIDSGID"]; ok != (version >= 242) {
			t.Fatalf("%d: RestrictSUIDSGID present=%t", version, ok)
		}
		if _, ok := p["ProtectKernelLogs"]; ok != (version >= 244) {
			t.Fatalf("%d: ProtectKernelLogs present=%t", version, ok)
		}
	}
	root := account
	root.root, root.uid, root.gid = true, 0, 0
	p := propertyMap(taskUnitProperties(root, launcherHelper, 255, true))
	for _, name := range []string{"RestrictNamespaces", "SystemCallFilter", "RestrictAddressFamilies", "RestrictSUIDSGID"} {
		if _, ok := p[name]; ok {
			t.Fatalf("a root unit has %s", name)
		}
	}
	if p["TimeoutStopUSec"] != (dbusVariant{"t", uint64(5_000_000)}) {
		t.Fatalf("root TimeoutStopUSec %v", p["TimeoutStopUSec"])
	}
}

// Non-root task units hide the bus exactly as webkit-runner.service does (T25): through /proc/<pid>/root their mount
// view is reachable by the runner, so it must not hold the bus either. Root units keep the bus (owner decision).
func TestTaskUnitBusHidingForNonRootOnly(t *testing.T) {
	account := taskSpec{attempt: launcherAttempt, uid: 1901, gid: 1901, writable: []string{"/srv"}, memoryMax: 1 << 30, tasks: 64, deadline: 120 * time.Second}
	root := account
	root.root, root.uid, root.gid = true, 0, 0
	want := map[string]dbusVariant{
		"InaccessiblePaths":   {"as", []any{"/run/dbus"}},
		"TemporaryFileSystem": {"a(ss)", []any{[]any{"/run/systemd", "ro"}}},
		"BindReadOnlyPaths": {"a(ssbt)", []any{
			[]any{"/run/systemd/journal", "/run/systemd/journal", false, uint64(0x4000)},
			[]any{"/run/systemd/userdb", "/run/systemd/userdb", true, uint64(0x4000)},
			[]any{"/run/systemd/resolve", "/run/systemd/resolve", true, uint64(0x4000)},
		}},
	}
	for _, version := range []int{0, 239, 243, 245, 247, 249, 252, 255} {
		for _, unified := range []bool{true, false} {
			p := propertyMap(taskUnitProperties(account, launcherHelper, version, unified))
			for name, w := range want {
				if got := p[name]; !reflect.DeepEqual(got, w) {
					t.Errorf("version %d: non-root %s=%#v, want %#v", version, name, got, w)
				}
			}
			r := propertyMap(taskUnitProperties(root, launcherHelper, version, unified))
			for name := range want {
				if got, ok := r[name]; ok {
					t.Errorf("version %d: a root unit sets %s=%#v (root scripts may use the bus)", version, name, got)
				}
			}
		}
	}
	// Every property, the new ones included, must encode.
	list := []any{}
	for _, p := range taskUnitProperties(account, launcherHelper, 239, false) {
		list = append(list, []any{p.Name, p.Value})
	}
	if err := newDBusEncoder(0).encode("a(sv)", list, 0); err != nil {
		t.Fatalf("a property cannot be encoded: %v", err)
	}
}

// The transient lines are the runner unit's lines, word for word: a path the runner unit hides and a task unit does not
// (or one it binds back and a task unit does not) is a way around T25.
func TestTaskUnitBusHidingMirrorsTheRunnerUnit(t *testing.T) {
	settings := serviceSettings(t, "webkit-runner.service")
	fromUnit := map[string][]string{}
	for _, key := range []string{"InaccessiblePaths", "TemporaryFileSystem", "BindReadOnlyPaths"} {
		for _, value := range settings[key] {
			fromUnit[key] = append(fromUnit[key], strings.Fields(value)...)
		}
	}
	fromTask := map[string][]string{}
	for _, p := range busHidingProperties() {
		switch p.Name {
		case "InaccessiblePaths":
			for _, v := range p.Value.Value.([]any) {
				fromTask[p.Name] = append(fromTask[p.Name], v.(string))
			}
		case "TemporaryFileSystem":
			for _, v := range p.Value.Value.([]any) {
				e := v.([]any)
				fromTask[p.Name] = append(fromTask[p.Name], e[0].(string)+":"+e[1].(string))
			}
		case "BindReadOnlyPaths":
			for _, v := range p.Value.Value.([]any) {
				e := v.([]any)
				if e[0] != e[1] || e[3] != uint64(msRec) {
					t.Errorf("bind %v: source and destination differ or not recursive", e)
				}
				word := e[0].(string)
				if e[2].(bool) {
					word = "-" + word
				}
				fromTask[p.Name] = append(fromTask[p.Name], word)
			}
		default:
			t.Errorf("unexpected property %s", p.Name)
		}
	}
	if !reflect.DeepEqual(fromUnit, fromTask) {
		t.Fatalf("task unit bus hiding %v, runner unit %v", fromTask, fromUnit)
	}
}

// L2 in the launcher: only the requested account, or a root script's directory, is checked against the host, and a
// refusal is config_refused for that request alone.
func TestLauncherChecksOnlyTheRequestedIdentity(t *testing.T) {
	e := rootExecution()
	e.AllowRoot.WorkingDir = "/srv/rootwork"
	e.Accounts = append(e.Accounts, account{Name: "devtasks", UID: 1960, GID: 1960, WorkingDir: "/srv/dev"})
	f := newLauncherFixture(t, e)
	f.l.host = fakeHost(map[string]fakeDir{"/srv/rootwork": dir(0, 0o777)}, nil)
	f.wantRefused(lstart("script", "devtasks", 3600), launcherErrConfigRefused) // member of docker
	f.wantStarted(lstart("script", "backup", 3600))                             // another account is not blocked
	f.wantRefused(lstart("script", "root", 3600), launcherErrConfigRefused)     // world-writable root directory
	// A root catalog entry's directory comes from the runner, which checks it; the launcher does not refuse it.
	f.wantStarted(lstart("catalog", "root", 3600))
	// The launcher goes through its host view: with a safe root directory the root request starts.
	f.l.host = fakeHost(nil, nil)
	f.wantStarted(lstart("script", "root", 3600))
	// Unset, it is the real host (systemHost).
	f.l.host = hostView{}
	saved := systemHost
	t.Cleanup(func() { systemHost = saved })
	systemHost = fakeHost(map[string]fakeDir{"/srv/rootwork": dir(1000, 0o755)}, nil)
	f.wantRefused(lstart("script", "root", 3600), launcherErrConfigRefused)
}

// testHostMemory is the RAM of the fake host of the launcher fixture: 16 GiB, so 80 % is 12.8 GiB.
const testHostMemory = 16 << 30

var defaultMemoryOf16GiB = percentOf(16<<30, 80)

// memoryOf starts one script as the account and returns the properties of its unit.
func (f *launcherFixture) memoryOf(t *testing.T, request string) map[string]dbusVariant {
	t.Helper()
	f.wantStarted(request)
	return f.units.properties(t, launcherAttempt)
}

func lstartMemory(kind, account string, deadline int, memory uint64) string {
	return fmt.Sprintf(`{"v":1,"op":"start","attempt_id":%q,"kind":%q,"job_id":%q,"account":%q,"deadline_seconds":%d,"memory_max":%d}`,
		launcherAttempt, kind, execJob, account, deadline, memory)
}

func TestLauncherDefaultMemoryIs80PercentOfTheHostRAM(t *testing.T) {
	e := rootExecution()
	e.Limits = unitLimits{} // no fixed cap: the default applies to both kinds
	f := newLauncherFixture(t, e)
	for _, account := range []string{"backup", "root"} {
		props := f.memoryOf(t, lstart("script", account, 3600))
		if props["MemoryMax"] != (dbusVariant{"t", defaultMemoryOf16GiB}) {
			t.Fatalf("%s: MemoryMax=%v, want 80%% of 16 GiB = %d", account, props["MemoryMax"], defaultMemoryOf16GiB)
		}
		if _, ok := props["MemorySwapMax"]; ok {
			t.Fatalf("%s: swap must be allowed", account)
		}
	}
	// The host is read at every start: a resized machine is followed without a restart.
	total := uint64(8 << 30)
	f.l.memTotal = func() (uint64, error) { return total, nil }
	if got := f.memoryOf(t, lstart("script", "backup", 3600))["MemoryMax"]; got != (dbusVariant{"t", percentOf(total, 80)}) {
		t.Fatalf("after a resize: %v", got)
	}
}

func TestLauncherAdminMemoryOverridesTheDefault(t *testing.T) {
	for name, tc := range map[string]struct {
		limit string
		want  uint64
	}{"bytes with a suffix": {"2G", 2 << 30}, "above 80 percent": {"15G", 15 << 30}, "a percentage": {"50%", percentOf(16<<30, 50)}} {
		e := rootExecution()
		e.Limits.NonRoot = unitLimit{MemoryMax: tc.limit}
		f := newLauncherFixture(t, e)
		if got := f.memoryOf(t, lstart("script", "backup", 3600))["MemoryMax"]; got != (dbusVariant{"t", tc.want}) {
			t.Errorf("%s: MemoryMax=%v, want %d", name, got, tc.want)
		}
	}
}

func TestLauncherJobMemoryCanOnlyLowerTheMachineCap(t *testing.T) {
	e := rootExecution()
	e.Limits.NonRoot = unitLimit{MemoryMax: "2G"}
	e.Limits.Root = unitLimit{} // the default, 12.8 GiB here
	for name, tc := range map[string]struct {
		account string
		job     uint64
		want    uint64
	}{
		"lower than the admin cap":    {"backup", 512 << 20, 512 << 20},
		"equal":                       {"backup", 2 << 30, 2 << 30},
		"higher than the admin cap":   {"backup", 64 << 30, 2 << 30},
		"lower than the default":      {"root", 1 << 30, 1 << 30},
		"higher than the default cap": {"root", 1 << 40, defaultMemoryOf16GiB},
		"the minimum":                 {"backup", minJobMemory, minJobMemory},
	} {
		f := newLauncherFixture(t, e)
		if got := f.memoryOf(t, lstartMemory("script", tc.account, 3600, tc.job))["MemoryMax"]; got != (dbusVariant{"t", tc.want}) {
			t.Errorf("%s: MemoryMax=%v, want %d", name, got, tc.want)
		}
	}
	// On cgroup v1 and hybrid hosts MemoryLimit= is clamped the same way.
	f := newLauncherFixture(t, e)
	f.l.unified = func() bool { return false }
	props := f.memoryOf(t, lstartMemory("script", "backup", 3600, 64<<30))
	if props["MemoryLimit"] != (dbusVariant{"t", uint64(2 << 30)}) || props["MemoryMax"] != (dbusVariant{"t", uint64(2 << 30)}) {
		t.Fatalf("hybrid: MemoryLimit=%v MemoryMax=%v", props["MemoryLimit"], props["MemoryMax"])
	}
}

func TestLauncherRefusesAnInvalidJobMemory(t *testing.T) {
	f := newLauncherFixture(t, rootExecution())
	f.wantRefused(lstartMemory("script", "backup", 3600, minJobMemory-1), launcherErrBadRequest)
	f.wantRefused(lstartMemory("script", "backup", 3600, maxJobMemory+1), launcherErrBadRequest)
	// A catalog task has no per-job limit.
	f.wantRefused(lstartMemory("catalog", "root", 3600, 1<<30), launcherErrBadRequest)
	// Only a start takes it.
	f.wantRefused(fmt.Sprintf(`{"v":1,"op":"status","attempt_id":%q,"memory_max":%d}`, launcherAttempt, 1<<30), launcherErrBadRequest)
	if got := f.units.recorded(); len(got) != 0 {
		t.Fatalf("nothing may start: %v", got)
	}
}

func TestParseMemTotal(t *testing.T) {
	got, err := parseMemTotal([]byte("MemTotal:       16384000 kB\nMemFree:  1 kB\n"))
	if err != nil || got != 16384000*1024 {
		t.Fatalf("got %d, %v", got, err)
	}
	for _, bad := range []string{"", "MemFree: 1 kB\n", "MemTotal: 0 kB\n", "MemTotal: 12 MB\n", "MemTotal: x kB\n", "MemTotal: 99999999999999999999 kB\n", "MemTotal:\n"} {
		if _, err := parseMemTotal([]byte(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if total, err := readMemTotal(); err != nil || total < 1<<20 {
		t.Fatalf("this host: %d, %v", total, err)
	}
}

func TestLauncherUnknownHostMemory(t *testing.T) {
	unknown := func() (uint64, error) { return 0, errors.New("no /proc") }
	// The default and a percentage need the RAM: nothing starts, and the reply says why.
	for name, limit := range map[string]unitLimit{"default": {}, "percentage": {MemoryMax: "50%"}} {
		e := rootExecution()
		e.Limits.NonRoot = limit
		f := newLauncherFixture(t, e)
		f.l.memTotal = unknown
		f.wantRefused(lstart("script", "backup", 3600), launcherErrMemory)
		if got := f.units.recorded(); len(got) != 0 {
			t.Fatalf("%s: started %v", name, got)
		}
	}
	// A fixed byte value does not need it.
	e := rootExecution()
	e.Limits.NonRoot = unitLimit{MemoryMax: "3G"}
	f := newLauncherFixture(t, e)
	f.l.memTotal = unknown
	if got := f.memoryOf(t, lstart("script", "backup", 3600))["MemoryMax"]; got != (dbusVariant{"t", uint64(3 << 30)}) {
		t.Fatalf("fixed value: %v", got)
	}
}

func TestLauncherFeaturesProbe(t *testing.T) {
	f := newLauncherFixture(t, rootExecution())
	reply := f.do(`{"v":1,"op":"features"}`)
	if !reply.OK || !slices.Equal(reply.Features, []string{launcherFeatureMemoryMax}) {
		t.Fatalf("reply %+v", reply)
	}
	f.wantRefused(`{"v":1,"op":"features","account":"root"}`, launcherErrBadRequest)
	// Only this reply carries the member: list and status keep the shape an older runner decodes.
	if r := f.do(`{"v":1,"op":"list"}`); len(r.Features) != 0 {
		t.Fatalf("list reply %+v", r)
	}
}

// The features reply names a cap that cannot be computed, with the same rule as a start (executionConfig.limit).
func TestLauncherFeaturesReportAnUncomputableMemoryCap(t *testing.T) {
	unknown := func() (uint64, error) { return 0, errors.New("no /proc") }
	tiny := func() (uint64, error) { return 32 << 20, nil } // 80 % is under the floor
	auto := rootExecution()
	auto.Limits = unitLimits{} // the default: 80 % of the RAM
	rootFixedOnly := auto
	rootFixedOnly.Limits.NonRoot = unitLimit{MemoryMax: "3G"} // root class still needs the RAM
	fixed := auto
	fixed.Limits.NonRoot, fixed.Limits.Root = unitLimit{MemoryMax: "3G"}, unitLimit{MemoryMax: "3G"}
	for _, tc := range []struct {
		name string
		e    executionConfig
		mem  func() (uint64, error)
		want bool
	}{
		{"RAM readable", auto, nil, false},
		{"RAM unreadable", auto, unknown, true},
		{"cap below the floor", auto, tiny, true},
		{"fixed cap, RAM unreadable", fixed, unknown, false},
		{"only the root class needs the RAM", rootFixedOnly, unknown, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLauncherFixture(t, tc.e)
			if tc.mem != nil {
				f.l.memTotal = tc.mem
			}
			reply := f.do(`{"v":1,"op":"features"}`)
			if !reply.OK || !slices.Contains(reply.Features, launcherFeatureMemoryMax) {
				t.Fatalf("reply %+v", reply)
			}
			if got := slices.Contains(reply.Features, launcherFeatureMemoryCapUnknown); got != tc.want {
				t.Fatalf("cap unknown %t, want %t (%v)", got, tc.want, reply.Features)
			}
		})
	}
	// A configuration that cannot be loaded says nothing: the start reports it.
	f := newLauncherFixture(t, auto)
	f.l.memTotal = unknown
	f.loadErr = errors.New("bad runner.json")
	if reply := f.do(`{"v":1,"op":"features"}`); slices.Contains(reply.Features, launcherFeatureMemoryCapUnknown) {
		t.Fatalf("reply %+v", reply)
	}
}

// An older runner decodes replies strictly: the report is a members string, never a new reply field.
func TestLauncherMemoryCapReportDecodesInAnOlderRunner(t *testing.T) {
	var old struct {
		V        int      `json:"v"`
		OK       bool     `json:"ok"`
		Features []string `json:"features"`
	}
	raw, _ := json.Marshal(launcherReply{V: 1, OK: true, Features: []string{launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown}})
	if err := decodeJSON(bytes.NewReader(raw), &old); err != nil {
		t.Fatal(err)
	}
}

// The launcher logs the uncomputable cap on the change, not at every probe.
func TestLauncherLogsAnUncomputableCapOnce(t *testing.T) {
	e := rootExecution()
	e.Limits = unitLimits{}
	f := newLauncherFixture(t, e)
	f.l.memTotal = func() (uint64, error) { return 0, errors.New("no /proc") }
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for range 3 {
		f.do(`{"v":1,"op":"features"}`)
	}
	if n := strings.Count(buf.String(), "memory cap is not computable"); n != 1 {
		t.Fatalf("%d lines:\n%s", n, buf.String())
	}
	f.l.memTotal = func() (uint64, error) { return testHostMemory, nil }
	f.do(`{"v":1,"op":"features"}`)
	f.l.memTotal = func() (uint64, error) { return 0, errors.New("no /proc") }
	f.do(`{"v":1,"op":"features"}`)
	if n := strings.Count(buf.String(), "memory cap is not computable"); n != 2 {
		t.Fatalf("%d lines after recovery", n)
	}
}

// Which class failed, as the features reply names it. Root-only carries both strings: an older runner reads
// memory_cap_unknown and stays conservative, a newer one reads memory_cap_unknown_root and narrows. A failing non-root
// class (alone or with root) sends memory_cap_unknown only. The strings are literals: they are wire values.
func TestLauncherFeaturesNameTheFailingClass(t *testing.T) {
	unknown := func() (uint64, error) { return 0, errors.New("no /proc") }
	g := unitLimit{MemoryMax: "3G"}
	rootAuto := rootExecution() // both classes need the RAM
	rootAuto.Limits = unitLimits{}
	rootOnly := rootAuto
	rootOnly.Limits.NonRoot = g
	nonRootOnly := rootAuto
	nonRootOnly.Limits.Root = g
	noRoot := rootAuto
	noRoot.AllowRoot = nil
	for _, tc := range []struct {
		name string
		e    executionConfig
		mem  func() (uint64, error)
		want []string
	}{
		{"computable", rootAuto, nil, []string{"memory_max"}},
		{"root only", rootOnly, unknown, []string{"memory_max", "memory_cap_unknown", "memory_cap_unknown_root"}},
		{"non-root only", nonRootOnly, unknown, []string{"memory_max", "memory_cap_unknown"}},
		{"both", rootAuto, unknown, []string{"memory_max", "memory_cap_unknown"}},
		{"no allow_root: non-root decides", noRoot, unknown, []string{"memory_max", "memory_cap_unknown"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLauncherFixture(t, tc.e)
			if tc.mem != nil {
				f.l.memTotal = tc.mem
			}
			reply := f.do(`{"v":1,"op":"features"}`)
			if !reply.OK || !slices.Equal(reply.Features, tc.want) {
				t.Fatalf("features %v, want %v", reply.Features, tc.want)
			}
		})
	}
}
