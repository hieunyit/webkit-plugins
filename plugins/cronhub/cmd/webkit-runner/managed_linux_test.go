package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const (
	managedAttempt = "10000000-0000-4000-8000-0000000000c1"
	execShell      = "/usr/bin/dash"
	// Distinct durations, so the injected clock can tell the waits of managedExec apart.
	testConnectWait = 31 * time.Second
	testKillWait    = 11 * time.Second
	testOutputWait  = 6 * time.Second
)

// fakeLauncher answers the launcher client interface. A handler per op decides the reply; the default is ok.
type fakeLauncher struct {
	mu       sync.Mutex
	calls    []launcherRequest
	handlers map[string]func(req launcherRequest) (launcherReply, error)
}

func (f *fakeLauncher) call(_ context.Context, req launcherRequest) (launcherReply, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	h := f.handlers[req.Op]
	f.mu.Unlock()
	if h == nil {
		return launcherReply{V: launcherSchema, OK: true}, nil
	}
	return h(req)
}

func (f *fakeLauncher) handle(op string, h func(req launcherRequest) (launcherReply, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.handlers == nil {
		f.handlers = map[string]func(req launcherRequest) (launcherReply, error){}
	}
	f.handlers[op] = h
}

func (f *fakeLauncher) ops() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, c.Op)
	}
	return out
}

func (f *fakeLauncher) request(op string) (launcherRequest, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c.Op == op {
			return c, true
		}
	}
	return launcherRequest{}, false
}

func (f *fakeLauncher) last() launcherRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

// managedFixture is a managedExec over a real exec socket, a fake launcher whose start spawns the task helper in a
// goroutine (the real taskHelper, over a real SOCK_SEQPACKET connection), and an injected clock.
type managedFixture struct {
	t        *testing.T
	m        *managedExec
	launcher *fakeLauncher
	server   *execServer
	sock     string
	workdir  string

	mu       sync.Mutex
	timers   map[time.Duration]chan time.Time
	armed    chan time.Duration
	identify peerIdentify
	drops    chan [2]int
	helpers  sync.WaitGroup
	// helperDone receives the result of every helper goroutine that ran.
	helperDone chan error
}

func newManagedFixture(t *testing.T) *managedFixture {
	t.Helper()
	fx := &managedFixture{t: t, launcher: &fakeLauncher{}, workdir: t.TempDir(), timers: map[time.Duration]chan time.Time{},
		armed: make(chan time.Duration, 64), drops: make(chan [2]int, 8), helperDone: make(chan error, 8)}
	dir, err := os.MkdirTemp("", "wk") // mode 0700, which the exec socket's directory must have
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	fx.sock = filepath.Join(dir, "exec.sock")
	fx.server = newExecServer(fx.sock, func(conn *net.UnixConn) (string, func() (string, error), error) {
		fx.mu.Lock()
		f := fx.identify
		fx.mu.Unlock()
		return f(conn)
	})
	fx.setIdentify(func(*net.UnixConn) (string, func() (string, error), error) {
		return "/system.slice/cronhub-task-" + managedAttempt + ".service", nil, nil
	})
	if err := fx.server.listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { defer close(served); fx.server.serve(ctx) }()
	t.Cleanup(func() { cancel(); <-served; fx.helpers.Wait() })
	fx.m = newManagedExec(fx.launcher, fx.server)
	fx.m.connectTimeout, fx.m.killGrace, fx.m.outputGrace = testConnectWait, testKillWait, testOutputWait
	fx.m.after = fx.after
	fx.m.available.Store(true)
	fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) {
		fx.spawnHelper(nil)
		return launcherReply{V: launcherSchema, OK: true}, nil
	})
	return fx
}

func (fx *managedFixture) setIdentify(f peerIdentify) {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	fx.identify = f
}

func (fx *managedFixture) timer(d time.Duration) chan time.Time {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	ch := fx.timers[d]
	if ch == nil {
		ch = make(chan time.Time, 1)
		fx.timers[d] = ch
	}
	return ch
}

// after is the injected clock: it never fires by itself, and says which wait is being armed.
func (fx *managedFixture) after(d time.Duration) <-chan time.Time {
	ch := fx.timer(d)
	select {
	case fx.armed <- d:
	default:
	}
	return ch
}

func (fx *managedFixture) fire(d time.Duration) { fx.timer(d) <- time.Time{} }

// waitArmed blocks until managedExec waits on d.
func (fx *managedFixture) waitArmed(d time.Duration) {
	fx.t.Helper()
	for {
		select {
		case got := <-fx.armed:
			if got == d {
				return
			}
		case <-time.After(testWait):
			fx.t.Fatalf("managedExec never waited %s", d)
		}
	}
}

func (fx *managedFixture) drop(uid, gid int) error {
	fx.drops <- [2]int{uid, gid}
	return nil
}

// spawnHelper plays the task-exec helper in the unit: connect to the exec socket and run the real taskHelper. A
// custom behaviour replaces it.
func (fx *managedFixture) spawnHelper(custom func(conn *net.UnixConn)) {
	fx.helpers.Add(1)
	go func() {
		defer fx.helpers.Done()
		conn, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: fx.sock, Net: "unixpacket"})
		if err != nil {
			fx.helperDone <- err
			return
		}
		defer conn.Close()
		if custom != nil {
			custom(conn)
			fx.helperDone <- nil
			return
		}
		fx.helperDone <- taskHelper{conn: conn, uid: 0, gid: 0, drop: fx.drop}.run()
	}()
}

func (fx *managedFixture) request(script string) managedRequest {
	return managedRequest{id: managedAttempt, jobID: execJob, script: true, account: "backup", content: []byte(script), path: execShell,
		dir: fx.workdir, env: []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "HOME=" + fx.workdir}, limit: time.Hour, capture: true, logLimit: 1024}
}

// run runs q in a goroutine and returns the channel of its outcome.
func (fx *managedFixture) start(ctx context.Context, q managedRequest) <-chan outcome {
	out := make(chan outcome, 1)
	go func() { out <- fx.m.run(ctx, q) }()
	return out
}

func waitOutcome(t *testing.T, ch <-chan outcome) outcome {
	t.Helper()
	select {
	case o := <-ch:
		return o
	case <-time.After(testWait):
		t.Fatal("the run did not finish")
		return outcome{}
	}
}

func (fx *managedFixture) wantStopLast() {
	fx.t.Helper()
	ops := fx.launcher.ops()
	if len(ops) == 0 || ops[len(ops)-1] != "stop" {
		fx.t.Fatalf("the unit must be stopped after the run, calls: %v", ops)
	}
	if got := fx.launcher.last(); got.AttemptID != managedAttempt || got.Kind != "" || got.Account != "" {
		fx.t.Fatalf("stop request: %+v", got)
	}
}

func TestManagedScriptFailureCarriesTheExitCodeAndLog(t *testing.T) {
	fx := newManagedFixture(t)
	got := fx.m.run(t.Context(), fx.request("echo hi; exit 3"))
	if got.status != "failed" || got.exitCode == nil || *got.exitCode != 3 || got.log != "hi\n" || got.reason != "" {
		t.Fatalf("outcome %+v", got)
	}
	if err := <-fx.helperDone; err != nil {
		t.Fatalf("helper: %v", err)
	}
	start, ok := fx.launcher.request("start")
	if !ok || start.AttemptID != managedAttempt || start.Kind != "script" || start.JobID != execJob || start.Account != "backup" || start.DeadlineSeconds != 3600 {
		t.Fatalf("start request %+v", start)
	}
	if ops := fx.launcher.ops(); len(ops) != 2 || ops[0] != "start" || ops[1] != "stop" {
		t.Fatalf("calls %v", ops)
	}
	fx.wantStopLast()
	if len(fx.m.running) != 0 {
		t.Fatal("the finished task is still registered for the kill switch")
	}
	if len(fx.server.waiting) != 0 {
		t.Fatal("the wait for the helper was not removed")
	}
}

func TestManagedScriptSuccessAndEnvironment(t *testing.T) {
	t.Setenv("RUNNER_SECRET", "leak")
	fx := newManagedFixture(t)
	q := fx.request(`[ -z "$RUNNER_SECRET" ] || { echo leaked; exit 9; }
printf '%s|%s|%s|%s\n' "$CRONHUB_PARAM_X" "$HOME" "$PWD" "$0"`)
	q.env = scriptEnvironment(fx.workdir, map[string]string{"CRONHUB_JOB_ID": execJob}, map[string]any{"x": "v1"})
	got := fx.m.run(t.Context(), q)
	if got.status != "succeeded" || got.exitCode == nil || *got.exitCode != 0 {
		t.Fatalf("outcome %+v", got)
	}
	want := "v1|" + fx.workdir + "|" + fx.workdir + "|/dev/fd/3\n"
	if got.log != want {
		t.Fatalf("log %q, want %q (parameter, home, working directory and the descriptor the script came from)", got.log, want)
	}
	fx.wantStopLast()
	// Without capture nothing is kept.
	fx2 := newManagedFixture(t)
	q = fx2.request("echo secret")
	q.capture = false
	if got := fx2.m.run(t.Context(), q); got.status != "succeeded" || got.log != "" || got.logTruncated {
		t.Fatalf("outcome %+v", got)
	}
}

func TestManagedCatalogTaskRunsThroughTheSameHelper(t *testing.T) {
	fx := newManagedFixture(t)
	q := fx.request("")
	q.script, q.content, q.account = false, nil, "root"
	q.path, q.args = execShell, []string{"-c", "echo catalog; exit 2"}
	got := fx.m.run(t.Context(), q)
	if got.status != "failed" || got.exitCode == nil || *got.exitCode != 2 || got.log != "catalog\n" {
		t.Fatalf("outcome %+v", got)
	}
	if start, _ := fx.launcher.request("start"); start.Kind != "catalog" || start.Account != "root" {
		t.Fatalf("start %+v", start)
	}
}

func TestManagedScriptRedactsOutputAndKeepsHeadAndTailOfLongRuns(t *testing.T) {
	fx := newManagedFixture(t)
	q := fx.request("echo password=hunter2; echo ok")
	q.patterns = defaultRedaction
	if got := fx.m.run(t.Context(), q); got.log != "[REDACTED]\nok\n" {
		t.Fatalf("log %q", got.log)
	}
	// A run that may last longer than an hour keeps the head and the tail.
	fx = newManagedFixture(t)
	q = fx.request(`i=1; while [ $i -le 200 ]; do echo "line $i"; i=$((i+1)); done`)
	q.limit, q.logLimit = 2*time.Hour, 200
	got := fx.m.run(t.Context(), q)
	if got.status != "succeeded" || !got.logTruncated || !strings.Contains(got.log, truncationMarker) || len(got.log) > 200 ||
		!strings.HasPrefix(got.log, "line 1\n") || !strings.HasSuffix(got.log, "line 200\n") {
		t.Fatalf("outcome %+v", got)
	}
	// An hour or less keeps the head only.
	fx = newManagedFixture(t)
	q = fx.request(`i=1; while [ $i -le 200 ]; do echo "line $i"; i=$((i+1)); done`)
	q.logLimit = 200
	got = fx.m.run(t.Context(), q)
	if !got.logTruncated || strings.Contains(got.log, truncationMarker) || strings.Contains(got.log, "line 200") {
		t.Fatalf("outcome %+v", got)
	}
}

// pidFifo makes a FIFO the script announces itself on, so the test reacts to an event instead of waiting.
func pidFifo(t *testing.T) (path string, read func(done <-chan outcome) int) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "pid.fifo")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0) // read-write never blocks on open
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return path, func(done <-chan outcome) int {
		t.Helper()
		type res struct {
			pid int
			err error
		}
		got := make(chan res, 1)
		go func() {
			line, err := bufio.NewReader(f).ReadString('\n')
			pid, convErr := strconv.Atoi(strings.TrimSpace(line))
			if err == nil {
				err = convErr
			}
			got <- res{pid, err}
		}()
		select {
		case r := <-got:
			if r.err != nil {
				t.Fatalf("the script did not announce a pid: %v", r.err)
			}
			return r.pid
		case o := <-done:
			t.Fatalf("the run ended before the script announced itself: %+v", o)
		case <-time.After(testWait):
			t.Fatal("the script never announced itself")
		}
		return 0
	}
}

// pidfdOf opens a pidfd for pid (ok false when the process is gone already).
func pidfdOf(t *testing.T, pid int) (int, bool) {
	t.Helper()
	fd, _, errno := syscall.Syscall(sysPidfdOpen, uintptr(pid), 0, 0)
	if errno == syscall.ESRCH {
		return 0, false
	}
	if errno != 0 {
		t.Skipf("pidfd_open: %v", errno)
	}
	t.Cleanup(func() { syscall.Close(int(fd)) })
	return int(fd), true
}

// waitExited blocks until the process behind fd has terminated.
func waitExited(t *testing.T, fd int) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		type pollFd struct {
			fd             int32
			events, revent int16
		}
		p := pollFd{fd: int32(fd), events: 0x1}
		for {
			_, _, errno := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&p)), 1, 0, 0, 0, 0) // no timeout
			if errno != syscall.EINTR {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(testWait):
		t.Fatal("the task's process was not killed")
	}
}

// sleeper is a script that announces the pid of a background child in the task's process group and then waits.
func sleeper(fifo string) string {
	return fmt.Sprintf("sleep 1000 &\necho $! > %s\nwait\n", fifo)
}

func TestManagedKillCausesDecideTheOutcome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cause  error
		status string
		reason string
	}{
		{"cancelled by the controller", errCancelled, "cancelled", ""},
		{"kill switch", errKillSwitch, "failed", reasonKillSwitch},
		{"timeout", errTimedOut, "timed_out", ""},
		{"lease lost", errLease, "unknown", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newManagedFixture(t)
			fifo, readPid := pidFifo(t)
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			done := fx.start(ctx, fx.request(sleeper(fifo)))
			child := readPid(done)
			fd, alive := pidfdOf(t, child)
			if !alive {
				t.Fatal("the background child is not running")
			}
			cancel(tc.cause)
			got := waitOutcome(t, done)
			if got.status != tc.status || got.reason != tc.reason {
				t.Fatalf("outcome %+v", got)
			}
			// The helper got the kill message, killed the group (the background child too) and reported.
			waitExited(t, fd)
			if err := <-fx.helperDone; err != nil {
				t.Fatalf("helper: %v", err)
			}
			fx.wantStopLast()
		})
	}
}

func TestKillSwitchEnforcementStopsARunningManagedScript(t *testing.T) {
	fx := newManagedFixture(t)
	fifo, readPid := pidFifo(t)
	q := fx.request(sleeper(fifo))
	q.account = runAsRoot
	done := fx.start(t.Context(), q)
	child := readPid(done)
	fd, _ := pidfdOf(t, child)
	fx.m.enforce(true, false) // deny-root covers a root script
	got := waitOutcome(t, done)
	if got.status != "failed" || got.reason != reasonKillSwitch {
		t.Fatalf("outcome %+v", got)
	}
	waitExited(t, fd)
	// deny-scripts does not touch a catalog task, and deny-root does not touch an account script.
	fx2 := newManagedFixture(t)
	fifo2, readPid2 := pidFifo(t)
	q2 := fx2.request(sleeper(fifo2))
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	done2 := fx2.start(ctx, q2)
	child2 := readPid2(done2)
	fd2, _ := pidfdOf(t, child2)
	fx2.m.enforce(true, false)
	select {
	case o := <-done2:
		t.Fatalf("deny-root stopped an account script: %+v", o)
	default:
	}
	cancel(errCancelled)
	if got := waitOutcome(t, done2); got.status != "cancelled" {
		t.Fatalf("outcome %+v", got)
	}
	waitExited(t, fd2)
}

func TestManagedHelperThatNeverConnectsFailsAtTheConnectTimeout(t *testing.T) {
	fx := newManagedFixture(t)
	fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) { return launcherReply{V: 1, OK: true}, nil }) // no helper
	done := fx.start(t.Context(), fx.request("exit 0"))
	fx.waitArmed(testConnectWait)
	select {
	case o := <-done:
		t.Fatalf("finished before the timeout: %+v", o)
	default:
	}
	fx.fire(testConnectWait)
	if got := waitOutcome(t, done); got.status != "failed" || got.reason != "" {
		t.Fatalf("outcome %+v", got)
	}
	fx.wantStopLast()
	if len(fx.server.waiting) != 0 {
		t.Fatal("the wait for the helper outlived the run")
	}
}

func TestManagedCancelBeforeTheHelperConnects(t *testing.T) {
	fx := newManagedFixture(t)
	fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) { return launcherReply{V: 1, OK: true}, nil })
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	done := fx.start(ctx, fx.request("exit 0"))
	fx.waitArmed(testConnectWait)
	cancel(errCancelled)
	if got := waitOutcome(t, done); got.status != "cancelled" {
		t.Fatalf("outcome %+v", got)
	}
	fx.wantStopLast()
}

func TestManagedLauncherStartFailures(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reply     launcherReply
		err       error
		reason    string
		available bool
	}{
		{"transport error", launcherReply{}, errors.New("connect: no such file"), "", false},
		{"deny-root", launcherReply{V: 1, Error: launcherErrDenyRoot}, nil, reasonKillSwitch, true},
		{"deny-scripts", launcherReply{V: 1, Error: launcherErrDenyScripts}, nil, reasonKillSwitch, true},
		{"root not allowed", launcherReply{V: 1, Error: launcherErrRootOff}, nil, "", true},
		{"systemd error", launcherReply{V: 1, Error: launcherErrSystemd}, nil, "", true},
		{"refused without a code", launcherReply{V: 1}, nil, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newManagedFixture(t)
			changes := 0
			fx.m.onChange = func() { changes++ }
			fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) { return tc.reply, tc.err })
			got := fx.m.run(t.Context(), fx.request("exit 0"))
			if got.status != "failed" || got.reason != tc.reason {
				t.Fatalf("outcome %+v", got)
			}
			if fx.m.available.Load() != tc.available {
				t.Fatalf("available=%t, want %t", fx.m.available.Load(), tc.available)
			}
			if !tc.available && (changes != 1 || !strings.Contains(fx.m.unavailableCause(), "start failed")) {
				t.Fatalf("changes=%d cause=%q", changes, fx.m.unavailableCause())
			}
			fx.wantStopLast()
		})
	}
	// A start that fails because the run was cancelled does not mark the launcher unavailable.
	fx := newManagedFixture(t)
	ctx, cancel := context.WithCancelCause(t.Context())
	fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) {
		cancel(errCancelled)
		return launcherReply{}, context.Canceled
	})
	if got := fx.m.run(ctx, fx.request("exit 0")); got.status != "failed" {
		t.Fatalf("outcome %+v", got)
	}
	if !fx.m.available.Load() {
		t.Fatal("a cancelled call is no evidence against the launcher")
	}
}

func TestManagedHelperVanishingWithoutAStatusReadsTheUnit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reply  launcherReply
		err    error
		status string
	}{
		{"oom-kill", launcherReply{V: 1, OK: true, Result: "oom-kill"}, nil, "failed"},
		{"signal", launcherReply{V: 1, OK: true, Result: "signal"}, nil, "failed"},
		{"timeout", launcherReply{V: 1, OK: true, Result: "timeout"}, nil, "timed_out"},
		{"exit-code", launcherReply{V: 1, OK: true, Result: "exit-code"}, nil, "unknown"},
		{"success", launcherReply{V: 1, OK: true, Result: "success"}, nil, "unknown"},
		{"no result", launcherReply{V: 1, OK: true}, nil, "unknown"},
		{"status refused", launcherReply{V: 1, Error: launcherErrSystemd}, nil, "unknown"},
		{"status transport error", launcherReply{}, errors.New("gone"), "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newManagedFixture(t)
			fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) {
				fx.spawnHelper(func(conn *net.UnixConn) {
					_, fds, err := recvExec(conn, 2)
					if err != nil {
						t.Errorf("the helper did not get the request: %v", err)
					}
					closeFDs(fds) // and then dies without a word
				})
				return launcherReply{V: 1, OK: true}, nil
			})
			fx.launcher.handle("status", func(launcherRequest) (launcherReply, error) { return tc.reply, tc.err })
			got := fx.m.run(t.Context(), fx.request("exit 0"))
			if got.status != tc.status {
				t.Fatalf("status %q, want %q", got.status, tc.status)
			}
			ops := fx.launcher.ops()
			if len(ops) != 3 || ops[0] != "start" || ops[1] != "status" || ops[2] != "stop" {
				t.Fatalf("calls %v: status must be read before stop resets the unit", ops)
			}
			fx.wantStopLast()
		})
	}
}

func TestManagedHelperReportsItsOwnFailure(t *testing.T) {
	fx := newManagedFixture(t)
	q := fx.request("exit 0")
	q.path = "/nonexistent/interpreter"
	got := fx.m.run(t.Context(), q)
	if got.status != "failed" || got.exitCode != nil {
		t.Fatalf("outcome %+v", got)
	}
	if err := <-fx.helperDone; err == nil || !strings.Contains(err.Error(), "start the interpreter") {
		t.Fatalf("helper: %v", err)
	}
	// Killed by a signal of its own: failed without an exit code.
	fx = newManagedFixture(t)
	got = fx.m.run(t.Context(), fx.request("kill -9 $$"))
	if got.status != "failed" || got.exitCode != nil {
		t.Fatalf("outcome %+v", got)
	}
}

func TestManagedExecRecheckAfterTheStatus(t *testing.T) {
	// Without a pidfd the cgroup is read a second time; a peer that left its unit was not the helper.
	for _, tc := range []struct {
		name    string
		recheck func() (string, error)
		status  string
	}{
		{"same cgroup", func() (string, error) { return "/system.slice/cronhub-task-" + managedAttempt + ".service", nil }, "succeeded"},
		{"another cgroup", func() (string, error) { return "/system.slice/webkit-runner.service", nil }, "unknown"},
		{"read error", func() (string, error) { return "", errors.New("gone") }, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newManagedFixture(t)
			fx.setIdentify(func(*net.UnixConn) (string, func() (string, error), error) {
				return "/system.slice/cronhub-task-" + managedAttempt + ".service", tc.recheck, nil
			})
			if got := fx.m.run(t.Context(), fx.request("exit 0")); got.status != tc.status {
				t.Fatalf("status %q, want %q", got.status, tc.status)
			}
		})
	}
}

// cgroupWhileAlive models /proc/<pid>/cgroup of the helper on a kernel without SO_PEERPIDFD: the unit's cgroup while
// the helper process is alive, the cgroup of the runner's own unit (what a reused or exited PID reads as) afterwards.
func (fx *managedFixture) cgroupWhileAlive(alive *atomic.Bool) {
	unit := "/system.slice/cronhub-task-" + managedAttempt + ".service"
	fx.setIdentify(func(*net.UnixConn) (string, func() (string, error), error) {
		return unit, func() (string, error) {
			if alive.Load() {
				return unit, nil
			}
			return "/", nil // an exited process has no unit
		}, nil
	})
	fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) {
		alive.Store(true)
		fx.spawnHelper(func(conn *net.UnixConn) {
			// The real helper; the "process" ends when run returns.
			fx.helperDone <- taskHelper{conn: conn, uid: 0, gid: 0, drop: fx.drop}.run()
			alive.Store(false)
		})
		return launcherReply{V: launcherSchema, OK: true}, nil
	})
}

func TestManagedExecRecheckSeesTheHelperStillInItsUnit(t *testing.T) {
	// The v1/4.18 ordering (lab finding V-1): the cgroup is read again after the final status. If the helper exited
	// right after sending it, the read would name another cgroup and every task would be unknown; the helper waits for the
	// runner to close the connection, so the outcome is the task's own.
	for _, script := range []string{"exit 0", "exit 3"} {
		fx := newManagedFixture(t)
		var alive atomic.Bool
		fx.cgroupWhileAlive(&alive)
		want := map[string]string{"exit 0": "succeeded", "exit 3": "failed"}[script]
		if got := fx.m.run(t.Context(), fx.request(script)); got.status != want {
			t.Fatalf("%s: status %q, want %q", script, got.status, want)
		}
		// The helper was released by the runner, not by its bound: it is done now.
		select {
		case <-fx.helperDone:
		case <-time.After(testWait):
			t.Fatal("the helper did not exit after the runner closed the connection")
		}
	}
}

// A daemonized descendant (own session, so the helper's group kill misses it) keeps the output pipe open: runUnit then
// waits for outputGrace. The helper must be released long before that, not when runUnit returns.
//
// daemonizedHolder starts it and reports through fifo once it is in its own session (before that, the helper's group kill
// could still reach it).
func daemonizedHolder(fifo string) string {
	return fmt.Sprintf("setsid sh -c 'echo $$ > %s; exec sleep 10' &\n", fifo)
}

func (fx *managedFixture) wantHelperReleasedBeforeOutputGrace() {
	fx.t.Helper()
	fx.waitArmed(testOutputWait) // runUnit is now waiting for the output to end; the grace has not fired
	select {
	case <-fx.helperDone:
	case <-time.After(execStatusWait / 2): // well before the helper's own bound, which would hide a missing close
		fx.t.Fatal("the helper was still held while the run waited for the output")
	}
}

func TestManagedReleasesTheHelperBeforeTheOutputGraceAfterAStatus(t *testing.T) {
	fx := newManagedFixture(t)
	fifo, _ := pidFifo(t)
	// The script ends only after the holder reported from its own session.
	done := fx.start(t.Context(), fx.request(daemonizedHolder(fifo)+"read pid < "+fifo+"\nexit 0"))
	fx.wantHelperReleasedBeforeOutputGrace()
	select {
	case o := <-done:
		t.Fatalf("the run finished before its output grace: %+v", o)
	default:
	}
	fx.fire(testOutputWait)
	if got := waitOutcome(t, done); got.status != "succeeded" {
		t.Fatalf("outcome %+v", got)
	}
}

func TestManagedReleasesTheHelperBeforeTheOutputGraceOnTheKillPath(t *testing.T) {
	fx := newManagedFixture(t)
	fifo, readPid := pidFifo(t)
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	done := fx.start(ctx, fx.request(daemonizedHolder(fifo)+"sleep 1000\n"))
	readPid(done)
	cancel(errCancelled)
	fx.wantHelperReleasedBeforeOutputGrace()
	fx.fire(testOutputWait)
	if got := waitOutcome(t, done); got.status != "cancelled" {
		t.Fatalf("outcome %+v", got)
	}
}

func TestHelperWaitsForTheRunnerToCloseAfterItsStatus(t *testing.T) {
	h := startHelper(t)
	h.send(scriptRequest(t.TempDir(), ""), "exit 0")
	if st := h.status(); st.ExitCode == nil || *st.ExitCode != 0 {
		t.Fatalf("status %+v", st)
	}
	select {
	case err := <-h.done:
		t.Fatalf("the helper exited (%v) before the runner closed the connection", err)
	case <-time.After(200 * time.Millisecond): // the helper must still be there; the runner has not closed
	}
	h.runner.Close()
	if err := h.result(); err != nil {
		t.Fatal(err)
	}
}

func TestHelperExitsAfterItsBoundWhenTheRunnerNeverCloses(t *testing.T) {
	rc, hc := seqPair(t)
	done := make(chan error, 1)
	go func() {
		done <- taskHelper{conn: hc, uid: 1, gid: 1, statusWait: 100 * time.Millisecond,
			drop: func(int, int) error { return errors.New("setuid: operation not permitted") }}.run()
	}()
	pr, pw, _ := os.Pipe()
	defer pr.Close()
	defer pw.Close()
	if _, _, err := rc.WriteMsgUnix(scriptRequest(t.TempDir(), ""), syscall.UnixRights(int(pw.Fd())), nil); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 512)
	_ = rc.SetReadDeadline(time.Now().Add(testWait))
	if _, err := rc.Read(buf); err != nil {
		t.Fatal(err)
	}
	// rc stays open: only the bound can end the helper.
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a failed drop is an error")
		}
	case <-time.After(testWait):
		t.Fatal("the helper outlived its bound")
	}
}

func TestManagedKillMessageWithoutAStatusFallsBackToTheLauncherStop(t *testing.T) {
	fx := newManagedFixture(t)
	release := make(chan struct{})
	gotRequest := make(chan struct{})
	fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) {
		fx.spawnHelper(func(conn *net.UnixConn) { // a helper that ignores the kill message
			_, fds, _ := recvExec(conn, 2)
			defer closeFDs(fds)
			close(gotRequest)
			buf := make([]byte, 64)
			_, _ = conn.Read(buf)
			<-release
		})
		return launcherReply{V: 1, OK: true}, nil
	})
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	done := fx.start(ctx, fx.request("exit 0"))
	<-gotRequest
	cancel(errCancelled)
	fx.waitArmed(testKillWait)
	fx.fire(testKillWait)
	// The output pipe is still held by the stuck helper: the output grace ends the copy.
	fx.waitArmed(testOutputWait)
	fx.fire(testOutputWait)
	if got := waitOutcome(t, done); got.status != "cancelled" {
		t.Fatalf("outcome %+v", got)
	}
	fx.wantStopLast()
}

func TestManagedDeadlineSeconds(t *testing.T) {
	for limit, want := range map[time.Duration]int{time.Second: 60, 59 * time.Second: 60, 60 * time.Second: 60, 61 * time.Second: 61,
		60*time.Second + time.Millisecond: 61, time.Hour: 3600, 6 * time.Hour: 21600} {
		if got := (managedRequest{limit: limit}).deadlineSeconds(); got != want {
			t.Errorf("%s: %d, want %d", limit, got, want)
		}
	}
	if (managedRequest{script: true}).kind() != "script" || (managedRequest{}).kind() != "catalog" {
		t.Fatal("kind")
	}
}

// --- the exec server -----------------------------------------------------------------------------------------------

func dialExec(t *testing.T, sock string) *net.UnixConn {
	t.Helper()
	c, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: sock, Net: "unixpacket"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// wantClosed waits until the server closed the connection.
func wantClosed(t *testing.T, c *net.UnixConn) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(testWait))
	buf := make([]byte, 16)
	if n, err := c.Read(buf); n != 0 || err == nil {
		t.Fatalf("the server kept the connection open (n=%d err=%v)", n, err)
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("the server did not close the connection")
	}
}

func TestExecServerRefusesPeersThatAreNotAWaitedForTaskUnit(t *testing.T) {
	unit := func(id string) string { return "/system.slice/cronhub-task-" + id + ".service" }
	for name, tc := range map[string]struct {
		cgroup string
		err    error
	}{
		"the runner's own cgroup": {cgroup: "/system.slice/webkit-runner.service"},
		"another service":         {cgroup: "/system.slice/cron.service"},
		"identify error (uid)":    {err: errors.New("peer uid 1000 is not 0")},
		"no leading slash":        {cgroup: "system.slice/cronhub-task-" + managedAttempt + ".service"},
		"in a sub cgroup":         {cgroup: unit(managedAttempt) + "/sub"},
		"another slice":           {cgroup: "/user.slice/cronhub-task-" + managedAttempt + ".service"},
		"suffix":                  {cgroup: unit(managedAttempt) + "x"},
		"upper case id":           {cgroup: unit(strings.ToUpper(managedAttempt))},
		"bad id":                  {cgroup: "/system.slice/cronhub-task-nope.service"},
		"a unit nobody waits for": {cgroup: unit("10000000-0000-4000-8000-0000000000ff")},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newManagedFixture(t)
			ch, stop := fx.server.expect(managedAttempt)
			defer stop()
			fx.setIdentify(func(*net.UnixConn) (string, func() (string, error), error) { return tc.cgroup, nil, tc.err })
			wantClosed(t, dialExec(t, fx.sock))
			select {
			case c := <-ch:
				t.Fatalf("a refused peer was delivered: %+v", c)
			default:
			}
		})
	}
}

func TestExecServerAcceptsAHelperOncePerAttempt(t *testing.T) {
	fx := newManagedFixture(t)
	ch, stop := fx.server.expect(managedAttempt)
	first := dialExec(t, fx.sock)
	var accepted execConn
	select {
	case accepted = <-ch:
	case <-time.After(testWait):
		t.Fatal("the helper of a waited-for attempt was not delivered")
	}
	if accepted.cgroup != "/system.slice/cronhub-task-"+managedAttempt+".service" {
		t.Fatalf("cgroup %q", accepted.cgroup)
	}
	// A second connection for the same attempt is closed, and the first one stays usable.
	second := dialExec(t, fx.sock)
	wantClosed(t, second)
	if _, err := accepted.conn.Write([]byte("still open")); err != nil {
		t.Fatalf("the first connection was closed too: %v", err)
	}
	_ = first.SetReadDeadline(time.Now().Add(testWait))
	buf := make([]byte, 32)
	if n, err := first.Read(buf); err != nil || string(buf[:n]) != "still open" {
		t.Fatalf("read %q %v", buf[:n], err)
	}
	stop()
	accepted.conn.Close()
	// After the wait ended, a late connection is closed as well.
	wantClosed(t, dialExec(t, fx.sock))
}

func TestExecServerClosesAConnectionThatArrivesAfterTheWaitEnded(t *testing.T) {
	fx := newManagedFixture(t)
	ch, stop := fx.server.expect(managedAttempt)
	c := dialExec(t, fx.sock)
	// Whether the server routed it before or after stop, the connection must not outlive the wait.
	stop()
	select {
	case late := <-ch:
		late.conn.Close()
	default:
	}
	wantClosed(t, c)
}

func TestExecServerListenChecksTheDirectoryAndReplacesAStaleSocket(t *testing.T) {
	dir := t.TempDir()
	loose := filepath.Join(dir, "loose")
	if err := os.Mkdir(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := newExecServer(filepath.Join(loose, "exec.sock"), nil).listen(); err == nil || !strings.Contains(err.Error(), "0700") {
		t.Fatalf("a directory open to others must be refused: %v", err)
	}
	// A leftover socket file of an earlier process is replaced; the new socket is 0600.
	private := filepath.Join(dir, "private")
	path := filepath.Join(private, "exec.sock")
	if err := os.Mkdir(private, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newExecServer(path, nil)
	if err := s.listen(); err != nil {
		t.Fatal(err)
	}
	defer s.ln.Close()
	info, err := os.Stat(path)
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket %v %v", info.Mode(), err)
	}
}

// --- the task helper over a real SOCK_SEQPACKET connection --------------------------------------------------------

func seqPair(t *testing.T) (runnerSide, helperSide *net.UnixConn) {
	t.Helper()
	path := shortSocketPath(t, "seq.sock")
	ln, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: path, Net: "unixpacket"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	helperSide, err = net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: path, Net: "unixpacket"})
	if err != nil {
		t.Fatal(err)
	}
	runnerSide, err = ln.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runnerSide.Close(); helperSide.Close() })
	return runnerSide, helperSide
}

type helperRun struct {
	t      *testing.T
	runner *net.UnixConn
	done   chan error
	drops  chan [2]int
	pr     *os.File
	pw     *os.File
}

// startHelper runs a taskHelper with uid 4242 and gid 4243 on one side and keeps the other side as the runner.
func startHelper(t *testing.T) *helperRun {
	t.Helper()
	rc, hc := seqPair(t)
	h := &helperRun{t: t, runner: rc, done: make(chan error, 1), drops: make(chan [2]int, 4)}
	var err error
	if h.pr, h.pw, err = os.Pipe(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.pr.Close(); h.pw.Close() })
	go func() {
		h.done <- taskHelper{conn: hc, uid: 4242, gid: 4243, drop: func(uid, gid int) error { h.drops <- [2]int{uid, gid}; return nil }}.run()
		hc.Close()
	}()
	return h
}

// send writes the request with its descriptors, then closes the runner's copy of the pipe's write end.
func (h *helperRun) send(payload []byte, withScript string) {
	h.t.Helper()
	fds := []int{int(h.pw.Fd())}
	if withScript != "" {
		memfd, err := sealedMemfd("test-script", []byte(withScript))
		if err != nil {
			h.t.Fatal(err)
		}
		defer memfd.Close()
		fds = []int{int(memfd.Fd()), int(h.pw.Fd())}
	}
	if _, _, err := h.runner.WriteMsgUnix(payload, syscall.UnixRights(fds...), nil); err != nil {
		h.t.Fatal(err)
	}
	h.pw.Close()
}

func (h *helperRun) status() execStatus {
	h.t.Helper()
	_ = h.runner.SetReadDeadline(time.Now().Add(testWait))
	buf := make([]byte, 4096)
	n, err := h.runner.Read(buf)
	if err != nil {
		h.t.Fatalf("no status from the helper: %v", err)
	}
	var st execStatus
	if err := json.Unmarshal(buf[:n], &st); err != nil {
		h.t.Fatalf("status %q: %v", buf[:n], err)
	}
	return st
}

// result closes the runner's side, as the runner does once it has checked the final status (the helper waits for that),
// then returns what the helper returned.
func (h *helperRun) result() error {
	h.t.Helper()
	h.runner.Close()
	select {
	case err := <-h.done:
		return err
	case <-time.After(testWait):
		h.t.Fatal("the helper did not return")
		return nil
	}
}

func scriptRequest(dir, extra string) []byte {
	return []byte(fmt.Sprintf(`{"v":1,"kind":"script","path":%q,"args":null,"dir":%q,"env":["PATH=/usr/bin:/bin"]%s}`, execShell, dir, extra))
}

func TestHelperIgnoresAnyIdentityInTheRequest(t *testing.T) {
	h := startHelper(t)
	h.send(scriptRequest(t.TempDir(), `,"uid":0,"gid":0,"groups":[0,1],"User":"root"`), "exit 0")
	if st := h.status(); st.ExitCode == nil || *st.ExitCode != 0 || st.Error != "" {
		t.Fatalf("status %+v", st)
	}
	if err := h.result(); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-h.drops:
		if got != [2]int{4242, 4243} {
			t.Fatalf("the helper dropped to %v, want its own arguments 4242:4243", got)
		}
	default:
		t.Fatal("the helper never dropped its identity")
	}
	if len(h.drops) != 0 {
		t.Fatal("dropped more than once")
	}
}

func TestHelperRunsTheScriptAsAGroupLeaderWithItsDescriptors(t *testing.T) {
	h := startHelper(t)
	dir := t.TempDir()
	h.send(scriptRequest(dir, ""), `read x < /dev/null; echo "in:$x"; pwd`)
	st := h.status()
	if st.ExitCode == nil || *st.ExitCode != 0 {
		t.Fatalf("status %+v", st)
	}
	out, _ := io.ReadAll(h.pr)
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 || lines[0] != "in:" || lines[1] != dir {
		t.Fatalf("output %q", out)
	}
	if err := h.result(); err != nil {
		t.Fatal(err)
	}
}

func TestHelperKillsTheGroupWhenTheRunnerConnectionEnds(t *testing.T) {
	h := startHelper(t)
	fifo, readPid := pidFifo(t)
	h.send(scriptRequest(t.TempDir(), ""), sleeper(fifo))
	child := readPid(nil)
	fd, alive := pidfdOf(t, child)
	if !alive {
		t.Fatal("not running")
	}
	h.runner.Close() // EOF: the runner is gone
	if err := h.result(); err == nil || !strings.Contains(err.Error(), "runner went away") {
		t.Fatalf("helper result %v", err)
	}
	waitExited(t, fd)
}

func TestHelperKillsTheGroupOnGarbageOrAnUnexpectedMessage(t *testing.T) {
	for name, msg := range map[string]string{
		"garbage":               "xyz",
		"kill false":            `{"kill":false}`,
		"an empty object":       `{}`,
		"an unknown message":    `{"stop":true}`,
		"kill with extra stuff": `[true]`,
	} {
		t.Run(name, func(t *testing.T) {
			h := startHelper(t)
			fifo, readPid := pidFifo(t)
			h.send(scriptRequest(t.TempDir(), ""), sleeper(fifo))
			fd, _ := pidfdOf(t, readPid(nil))
			if _, err := h.runner.Write([]byte(msg)); err != nil {
				t.Fatal(err)
			}
			if err := h.result(); err == nil {
				t.Fatal("a protocol violation must end the task with an error")
			}
			waitExited(t, fd)
		})
	}
}

func TestHelperAnswersTheKillMessageWithASignalStatus(t *testing.T) {
	h := startHelper(t)
	fifo, readPid := pidFifo(t)
	h.send(scriptRequest(t.TempDir(), ""), sleeper(fifo))
	fd, _ := pidfdOf(t, readPid(nil))
	if _, err := h.runner.Write([]byte(`{"kill":true}`)); err != nil {
		t.Fatal(err)
	}
	st := h.status()
	if st.Signal != int(syscall.SIGKILL) && st.ExitCode == nil {
		t.Fatalf("status %+v", st)
	}
	if err := h.result(); err != nil {
		t.Fatal(err)
	}
	waitExited(t, fd)
	// A second kill message after the first is a violation, never a second kill: the helper is already done here.
	h2 := startHelper(t)
	fifo2, readPid2 := pidFifo(t)
	h2.send(scriptRequest(t.TempDir(), ""), sleeper(fifo2))
	fd2, _ := pidfdOf(t, readPid2(nil))
	for range 2 {
		if _, err := h2.runner.Write([]byte(`{"kill":true}`)); err != nil {
			break // the helper may already have finished and closed
		}
	}
	_ = h2.result()
	waitExited(t, fd2)
}

func TestHelperRefusesWhatItCannotRun(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]struct {
		payload []byte
		script  string
		want    string
	}{
		"not JSON":      {[]byte("nonsense"), "exit 0", "invalid exec request"},
		"wrong version": {[]byte(`{"v":2,"kind":"script","path":"/bin/sh","dir":"/","env":[]}`), "exit 0", "invalid exec request"},
		"relative path": {[]byte(`{"v":1,"kind":"script","path":"sh","dir":"/","env":[]}`), "exit 0", "invalid exec request"},
		"catalog request with a script descriptor": {[]byte(fmt.Sprintf(`{"v":1,"kind":"catalog","path":%q,"dir":"/","env":[]}`, execShell)), "exit 0", "descriptors"},
		"unknown kind":        {[]byte(fmt.Sprintf(`{"v":1,"kind":"shell","path":%q,"dir":"/","env":[]}`, execShell)), "exit 0", "descriptors"},
		"missing interpreter": {[]byte(`{"v":1,"kind":"script","path":"/nonexistent/x","dir":"` + dir + `","env":[]}`), "exit 0", "start the interpreter"},
		"missing directory":   {[]byte(fmt.Sprintf(`{"v":1,"kind":"script","path":%q,"dir":"/nonexistent/dir","env":[]}`, execShell)), "exit 0", "start the interpreter"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := startHelper(t)
			h.send(tc.payload, tc.script)
			st := h.status()
			if !strings.Contains(st.Error, tc.want) || st.ExitCode != nil {
				t.Fatalf("status %+v, want an error containing %q", st, tc.want)
			}
			if err := h.result(); err == nil {
				t.Fatal("a refused request is an error of the helper")
			}
		})
	}
	// A failing drop ends the task before anything runs.
	rc, hc := seqPair(t)
	done := make(chan error, 1)
	go func() {
		done <- taskHelper{conn: hc, uid: 1, gid: 1, drop: func(int, int) error { return errors.New("setuid: operation not permitted") }}.run()
	}()
	pr, pw, _ := os.Pipe()
	defer pr.Close()
	defer pw.Close()
	memfd, err := sealedMemfd("s", []byte("echo ran > "+filepath.Join(dir, "ran")))
	if err != nil {
		t.Fatal(err)
	}
	defer memfd.Close()
	if _, _, err := rc.WriteMsgUnix(scriptRequest(dir, ""), syscall.UnixRights(int(memfd.Fd()), int(pw.Fd())), nil); err != nil {
		t.Fatal(err)
	}
	_ = rc.SetReadDeadline(time.Now().Add(testWait))
	buf := make([]byte, 512)
	n, _ := rc.Read(buf)
	var st execStatus
	_ = json.Unmarshal(buf[:n], &st)
	if !strings.Contains(st.Error, "setuid") {
		t.Fatalf("status %+v", st)
	}
	rc.Close()
	if err := <-done; err == nil {
		t.Fatal("a failed drop is an error")
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
		t.Fatal("the task ran although the identity could not be dropped")
	}
}

func TestHelperWithoutARequestReturnsAnError(t *testing.T) {
	h := startHelper(t)
	h.runner.Close()
	if err := h.result(); err == nil {
		t.Fatal("EOF before the request is an error")
	}
}

func TestExecRequestValidation(t *testing.T) {
	good := execRequest{V: execSchema, Kind: "script", Path: "/usr/bin/bash", Args: []string{"--norc"}, Dir: "/var/lib/backup", Env: []string{"A=b", "EMPTY="}}
	if err := good.validate(2); err != nil {
		t.Fatal(err)
	}
	cat := execRequest{V: execSchema, Kind: "catalog", Path: "/usr/bin/id", Dir: "/", Env: []string{}}
	if err := cat.validate(1); err != nil {
		t.Fatal(err)
	}
	many := make([]string, maxExecEnv+1)
	for i := range many {
		many[i] = "A=b"
	}
	for name, tc := range map[string]struct {
		edit func(r *execRequest)
		fds  int
	}{
		"version":               {func(r *execRequest) { r.V = 2 }, 2},
		"relative path":         {func(r *execRequest) { r.Path = "bash" }, 2},
		"empty path":            {func(r *execRequest) { r.Path = "" }, 2},
		"NUL in path":           {func(r *execRequest) { r.Path = "/bin/a\x00b" }, 2},
		"relative dir":          {func(r *execRequest) { r.Dir = "work" }, 2},
		"empty dir":             {func(r *execRequest) { r.Dir = "" }, 2},
		"too many environment":  {func(r *execRequest) { r.Env = many }, 2},
		"too many args":         {func(r *execRequest) { r.Args = make([]string, 65) }, 2},
		"NUL in env":            {func(r *execRequest) { r.Env = []string{"A=b\x00c"} }, 2},
		"NUL in args":           {func(r *execRequest) { r.Args = []string{"a\x00"} }, 2},
		"env without equals":    {func(r *execRequest) { r.Env = []string{"NOEQUALS"} }, 2},
		"script with one fd":    {func(r *execRequest) {}, 1},
		"script with three fds": {func(r *execRequest) {}, 3},
		"script with no fds":    {func(r *execRequest) {}, 0},
		"catalog with two fds":  {func(r *execRequest) { r.Kind = "catalog" }, 2},
		"unknown kind":          {func(r *execRequest) { r.Kind = "shell" }, 1},
		"empty kind":            {func(r *execRequest) { r.Kind = "" }, 2},
	} {
		r := good
		tc.edit(&r)
		if err := r.validate(tc.fds); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// The request carries no identity at all.
	data, _ := json.Marshal(good)
	var members map[string]any
	_ = json.Unmarshal(data, &members)
	for _, k := range []string{"uid", "gid", "groups", "user"} {
		if _, ok := members[k]; ok {
			t.Errorf("execRequest has a %s member", k)
		}
	}
}

func TestSealedMemfdHoldsTheVerifiedBytesAndRefusesChange(t *testing.T) {
	content := []byte("#!/bin/sh\necho sealed\n")
	f, err := sealedMemfd("cronhub-test", content)
	if err != nil {
		t.Skipf("memfd_create or sealing is unavailable here: %v", err)
	}
	defer f.Close()
	path := fmt.Sprintf("/proc/self/fd/%d", f.Fd())
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(content) {
		t.Fatalf("read back %q %v", got, err)
	}
	// Every kind of change fails.
	if _, err := f.Write([]byte("x")); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("write: %v", err)
	}
	if _, err := f.WriteAt([]byte("x"), 3); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("write at: %v", err)
	}
	if err := f.Truncate(1); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("shrink: %v", err)
	}
	if err := f.Truncate(int64(len(content)) + 10); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("grow: %v", err)
	}
	if w, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		_, werr := w.Write([]byte("x"))
		w.Close()
		if !errors.Is(werr, syscall.EPERM) {
			t.Fatalf("write through /proc/self/fd: %v", werr)
		}
	}
	// Seals: write, grow, shrink and seal itself.
	const fGetSeals, all = 1034, 0x1 | 0x2 | 0x4 | 0x8
	seals, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), fGetSeals, 0)
	if errno != 0 || seals&all != all {
		t.Fatalf("seals %#x (%v)", seals, errno)
	}
	// Close-on-exec: the memfd must not leak into anything but the descriptor the helper passes on explicitly.
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETFD, 0)
	if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
		t.Fatalf("FD_CLOEXEC missing: %#x %v", flags, errno)
	}
	// The file offset is at the start: the interpreter reads from the beginning.
	if pos, _ := f.Seek(0, io.SeekCurrent); pos != 0 {
		t.Fatalf("offset %d", pos)
	}
	empty, err := sealedMemfd("empty", nil)
	if err != nil {
		t.Fatal(err)
	}
	empty.Close()
	if _, err := sealedMemfd("a\x00b", content); err == nil {
		t.Fatal("a name with NUL")
	}
}

// --- availability and the startup sweep ----------------------------------------------------------------------------

func TestProbeSweepsLeftoverUnitsBeforeTheLauncherIsAvailable(t *testing.T) {
	l := &fakeLauncher{}
	unit1, unit2 := "10000000-0000-4000-8000-0000000000d1", "10000000-0000-4000-8000-0000000000d2"
	l.handle("list", func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: 1, OK: true, Units: []string{taskUnitName(unit1), "other.service", taskUnitName(unit2)}}, nil
	})
	m := newManagedExec(l, nil)
	changes := 0
	m.onChange = func() { changes++ }
	m.probe(t.Context())
	if !m.available.Load() || !m.swept.Load() || changes != 1 {
		t.Fatalf("available=%t swept=%t changes=%d", m.available.Load(), m.swept.Load(), changes)
	}
	var stops []string
	for _, c := range l.calls {
		if c.Op == "stop" {
			stops = append(stops, c.AttemptID)
		}
	}
	if len(stops) != 2 || stops[0] != unit1 || stops[1] != unit2 {
		t.Fatalf("stops %v", stops)
	}
	// Later probes list again and stop only the units no running task of this process owns (an orphan the launcher
	// completed after the runner gave up on it): the unit of a running task is left alone.
	m.running[unit1] = &managedTask{}
	before := len(l.calls)
	m.probe(t.Context())
	var later []string
	for _, c := range l.calls[before:] {
		later = append(later, c.Op+" "+c.AttemptID)
	}
	if want := []string{"list ", "stop " + unit2, "features "}; !reflect.DeepEqual(later, want) || changes != 1 {
		t.Fatalf("calls %v changes %d, want %v", later, changes, want)
	}
}

func TestProbeStaysUnavailableUntilTheSweepSucceeds(t *testing.T) {
	l := &fakeLauncher{}
	unit := "10000000-0000-4000-8000-0000000000d1"
	l.handle("list", func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: 1, OK: true, Units: []string{taskUnitName(unit)}}, nil
	})
	stuck := true
	l.handle("stop", func(launcherRequest) (launcherReply, error) {
		if stuck {
			return launcherReply{V: 1, Error: launcherErrSystemd}, nil
		}
		return launcherReply{V: 1, OK: true}, nil
	})
	m := newManagedExec(l, nil)
	m.probe(t.Context())
	if m.available.Load() || m.swept.Load() || !strings.Contains(m.unavailableCause(), "startup sweep") {
		t.Fatalf("available=%t swept=%t cause=%q", m.available.Load(), m.swept.Load(), m.unavailableCause())
	}
	stuck = false
	m.probe(t.Context())
	if !m.available.Load() || !m.swept.Load() {
		t.Fatal("the next probe must retry the sweep")
	}
	// The launcher goes away and comes back.
	l.handle("list", func(launcherRequest) (launcherReply, error) { return launcherReply{}, errors.New("connection refused") })
	m.probe(t.Context())
	if m.available.Load() || !strings.Contains(m.unavailableCause(), "connection refused") {
		t.Fatal("a failing list makes the launcher unavailable")
	}
	l.handle("list", func(launcherRequest) (launcherReply, error) { return launcherReply{V: 1, Error: launcherErrPeer}, nil })
	m.probe(t.Context())
	if m.available.Load() || !strings.Contains(m.unavailableCause(), launcherErrPeer) {
		t.Fatalf("cause %q", m.unavailableCause())
	}
	l.handle("list", func(launcherRequest) (launcherReply, error) { return launcherReply{V: 1, OK: true}, nil })
	m.probe(t.Context())
	if !m.available.Load() {
		t.Fatal("available again")
	}
}

func TestProbeLoopUsesTheInjectedClock(t *testing.T) {
	l := &fakeLauncher{}
	m := newManagedExec(l, nil)
	ticks := make(chan time.Time)
	waits := make(chan time.Duration, 4)
	m.after = func(d time.Duration) <-chan time.Time { waits <- d; return ticks }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { m.probeLoop(ctx, launcherProbeInterval); close(done) }()
	if d := <-waits; d != launcherProbeInterval {
		t.Fatalf("interval %s", d)
	}
	ticks <- time.Time{}
	<-waits
	cancel()
	<-done
	lists := 0
	for _, op := range l.ops() {
		if op == "list" {
			lists++
		}
	}
	if lists != 2 {
		t.Fatalf("expected two probes, got %d", lists)
	}
}

// --- the launcher client over a real socket -------------------------------------------------------------------------

func serveOnce(t *testing.T, reply func(conn net.Conn, request []byte)) string {
	t.Helper()
	path := shortSocketPath(t, "lc.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(testWait))
		request, _ := io.ReadAll(conn)
		reply(conn, request)
	}()
	return path
}

func TestSocketLauncherSpeaksLauncherV1(t *testing.T) {
	var seen []byte
	path := serveOnce(t, func(conn net.Conn, request []byte) {
		seen = request
		_, _ = conn.Write([]byte(`{"v":1,"ok":true,"loaded":true,"active_state":"failed","result":"oom-kill","exec_main_status":9}` + "\n"))
	})
	reply, err := (socketLauncher{path: path}).call(t.Context(), launcherRequest{Op: "status", AttemptID: managedAttempt})
	if err != nil || !reply.OK || reply.Result != "oom-kill" || reply.ExecMainStatus != 9 || !reply.Loaded {
		t.Fatalf("%+v %v", reply, err)
	}
	var req map[string]any
	if err := json.Unmarshal(seen, &req); err != nil || req["v"] != float64(1) || req["op"] != "status" || req["attempt_id"] != managedAttempt || len(req) != 3 {
		t.Fatalf("request %s", seen)
	}
}

func TestSocketLauncherRefusesBadAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		reply string
		want  error
	}{
		"other schema version": {`{"v":2,"ok":true}` + "\n", errLauncherVersion},
		"no version":           {`{"ok":true}` + "\n", errLauncherVersion},
		"unknown member":       {`{"v":1,"ok":true,"root":true}` + "\n", nil},
		"not JSON":             {"hello\n", nil},
		"empty":                {"", nil},
		"two objects":          {`{"v":1,"ok":true}{"v":1,"ok":true}` + "\n", nil},
		"too large":            {`{"v":1,"ok":true,"error":"` + strings.Repeat("x", maxLauncherReply) + `"}` + "\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			path := serveOnce(t, func(conn net.Conn, _ []byte) { _, _ = conn.Write([]byte(tc.reply)) })
			_, err := (socketLauncher{path: path}).call(t.Context(), launcherRequest{Op: "list"})
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("got %v", err)
			}
		})
	}
	if _, err := (socketLauncher{path: filepath.Join(t.TempDir(), "absent.sock")}).call(t.Context(), launcherRequest{Op: "list"}); err == nil {
		t.Fatal("a missing socket is an error")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	path := serveOnce(t, func(net.Conn, []byte) {})
	if _, err := (socketLauncher{path: path}).call(ctx, launcherRequest{Op: "list"}); err == nil {
		t.Fatal("a cancelled context is an error")
	}
}

// A start that fails in transport (the launcher restarted in the middle of the request) makes the probe loop look again
// at once, so the launcher is offered again without waiting for the 30 s interval (security review of R3/R4).
func TestFailedStartRechecksTheLauncherAtOnce(t *testing.T) {
	l := &fakeLauncher{}
	m := newManagedExec(l, newExecServer(shortSocketPath(t, "x.sock"), nil))
	never := make(chan time.Time)
	m.after = func(time.Duration) <-chan time.Time { return never }
	// onChange runs after the availability flag has flipped, so each value received is the state already in place.
	changed := make(chan bool, 4)
	m.onChange = func() { changed <- m.available.Load() }
	l.handle("start", func(launcherRequest) (launcherReply, error) {
		return launcherReply{}, errors.New("read: connection reset by peer")
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go m.probeLoop(ctx, time.Hour)
	if up := <-changed; !up {
		t.Fatal("the first probe did not make the launcher available")
	}
	out := m.runUnit(ctx, managedRequest{id: managedAttempt, jobID: execJob, account: "backup", path: "/bin/true", dir: "/", limit: time.Minute})
	if out.status != "failed" {
		t.Fatalf("outcome %+v", out)
	}
	if up := <-changed; up {
		t.Fatal("a start that failed in transport must mark the launcher unavailable")
	}
	// Available again: the probe that did it came from the failed start, since the 30 s interval never fires.
	if up := <-changed; !up {
		t.Fatal("the launcher was not checked again at once")
	}
}

// The launcher's host checks refused the request: nothing started, and the log says why.
func TestManagedLauncherConfigRefusal(t *testing.T) {
	fx := newManagedFixture(t)
	fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: 1, Error: launcherErrConfigRefused}, nil
	})
	got := fx.m.run(t.Context(), fx.request("exit 0"))
	if got.status != "policy_denied" || got.reason != reasonConfigRefused || !strings.Contains(got.log, "config_refused") {
		t.Fatalf("outcome %+v", got)
	}
	if !fx.m.available.Load() {
		t.Fatal("a refusal is an answer: the launcher stays available")
	}
}

// The launcher cannot decide the memory cap (host RAM unknown, or a default or percentage cap below 64 MiB): the same
// host-configuration refusal, so the operator sees config_refused and not a bare failed with an empty log.
func TestManagedLauncherMemoryCapUnknownIsConfigRefused(t *testing.T) {
	fx := newManagedFixture(t)
	fx.launcher.handle("start", func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: 1, Error: launcherErrMemory}, nil
	})
	got := fx.m.run(t.Context(), fx.request("exit 0"))
	if got.status != "policy_denied" || got.reason != reasonConfigRefused ||
		!strings.Contains(got.log, "not started") || !strings.Contains(got.log, "(config_refused)") || !strings.Contains(got.log, "memory_max") {
		t.Fatalf("outcome %+v", got)
	}
	// A Central attempt the center already counts as started ends failed, with the same log.
	started := startedOutcome(got)
	if started.status != "failed" || started.reason != "" || started.log != got.log || !strings.Contains(started.log, "not started") {
		t.Fatalf("started outcome %+v", started)
	}
	if !fx.m.available.Load() {
		t.Fatal("a refusal is an answer: the launcher stays available")
	}
}

// A Local tick runs through the real managed runner and reports the refusal with its reason.
func TestLocalCatalogTickMemoryCapUnknownIsConfigRefused(t *testing.T) {
	f := newLocalCatalogFixture(t)
	fl := &fakeLauncher{}
	fl.handle("start", func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: launcherSchemaV2, Error: launcherErrMemory}, nil
	})
	f.r.managed = newManagedExec(fl, newExecServer(shortSocketPath(t, "x.sock"), nil))
	f.r.managed.needV2 = true
	f.r.managed.available.Store(true)
	f.own()
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	got := f.reportsOf("policy_denied")
	if len(got) != 1 || got[0].Reason != reasonConfigRefused || !strings.Contains(got[0].Log, "not started") {
		t.Fatalf("reports %v: %+v", f.statuses(), got)
	}
}
