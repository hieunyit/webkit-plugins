package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fakePasswdFn(t *testing.T, text string) {
	t.Helper()
	old := readPasswdFn
	readPasswdFn = func(p string) ([]byte, error) {
		if p != "/etc/passwd" {
			t.Fatalf("read %s", p)
		}
		return []byte(text), nil
	}
	t.Cleanup(func() { readPasswdFn = old })
}

const passwdWithRunner = "root:x:0:0::/root:/bin/sh\nwebkit-runner:x:998:997::/nonexistent:/usr/sbin/nologin\n"

func fakeStartAsOwner(t *testing.T, fn func(*exec.Cmd) error) {
	t.Helper()
	old := startAsOwner
	startAsOwner = fn
	t.Cleanup(func() { startAsOwner = old })
}

// F1: root never probes a runner-owned state directory in process.
func TestFlipDrainProbeOfRunnerOwnedDirectoryRunsAsTheRunnerUser(t *testing.T) {
	f := newFlipRun(t)
	f.runningProcess(capsShipped)
	f.afterRestart = capsNone
	d := f.deps()
	fatal := func(what string) { t.Fatalf("root ran %s in process on a runner-owned state directory", what) }
	d.drain = drainDeps{
		sleep:   func(context.Context, time.Duration) error { fatal("sleep"); return nil },
		now:     func() time.Time { fatal("now"); return time.Time{} },
		running: func(string) bool { fatal("running"); return false },
		capable: func(string) bool { fatal("capable"); return false },
	}
	probed := ""
	d.ownerDrain = func(_ context.Context, dir string, _ io.Writer) (bool, error) { probed = dir; return true, nil }
	var out bytes.Buffer
	if err := restartRunnerForCapabilities(context.Background(), f.cfg, d, false, false, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if probed != f.stateDir {
		t.Fatalf("owner probe on %q", probed)
	}
	// The result of the child's probe decides the restart.
	d.ownerDrain = func(context.Context, string, io.Writer) (bool, error) { return true, errDrainPending }
	f.events = nil
	f.runningProcess(capsShipped)
	if err := restartRunnerForCapabilities(context.Background(), f.cfg, d, false, false, &out); !errors.Is(err, errDrainPending) {
		t.Fatalf("got %v", err)
	}
	for _, e := range f.events {
		if strings.HasPrefix(e, "try-restart") {
			t.Fatal("restarted while attempts are in flight")
		}
	}
}

func TestOwnerDrainProbe(t *testing.T) {
	fakePasswdFn(t, passwdWithRunner)
	var got *exec.Cmd
	fakeStartAsOwner(t, func(c *exec.Cmd) error { got = c; return nil })
	fakeLstat(t, stateTable(fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID}))
	handled, err := ownerDrainProbe(context.Background(), stateDirPath, io.Discard)
	if !handled || err != nil || got == nil {
		t.Fatalf("handled=%v err=%v cmd=%v", handled, err, got)
	}
	if line := strings.Join(got.Args[1:], " "); line != "drain --config /etc/webkit-runner/runner.json --wait --timeout 0s --as-owner" {
		t.Fatalf("args %q", line)
	}
	// Root-owned directory, or no user: not handled, nothing started.
	got = nil
	fakeLstat(t, stateTable(fakeInfo{mode: os.ModeDir | 0700, uid: 0}))
	if handled, err := ownerDrainProbe(context.Background(), stateDirPath, io.Discard); handled || err != nil || got != nil {
		t.Fatalf("root-owned: %v %v", handled, err)
	}
	fakePasswdFn(t, "root:x:0:0::/root:/bin/sh\n")
	fakeLstat(t, stateTable(fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID}))
	if handled, _ := ownerDrainProbe(context.Background(), stateDirPath, io.Discard); handled {
		t.Fatal("handled without the runner user")
	}
	// An untrusted ancestor is an error, not a probe.
	fakePasswdFn(t, passwdWithRunner)
	bad := stateTable(fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID})
	bad["/var/lib"] = fakeInfo{mode: os.ModeDir | 0777, uid: 0}
	fakeLstat(t, bad)
	if handled, err := ownerDrainProbe(context.Background(), stateDirPath, io.Discard); !handled || err == nil || got != nil {
		t.Fatalf("untrusted parent: %v %v", handled, err)
	}
}

// F2: the child shares nothing with root's terminal.
func TestBuildOwnerCmdIsolatesTheTerminalAndCancels(t *testing.T) {
	var out, errOut bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := buildOwnerCmd(ctx, testRunner, "/usr/bin/webkit-runner", []string{"drain"}, nil, &out, &errOut)
	if _, ok := cmd.Stdout.(*os.File); ok {
		t.Fatal("stdout is a file (root's terminal)")
	}
	if _, ok := cmd.Stderr.(*os.File); ok {
		t.Fatal("stderr is a file (root's terminal)")
	}
	if !cmd.SysProcAttr.Setsid {
		t.Fatal("no new session: the child keeps root's controlling terminal")
	}
	if cmd.Cancel == nil || cmd.WaitDelay <= 0 {
		t.Fatal("cancellation is not forwarded")
	}
}

// Cancellation reaches the child as SIGTERM (not SIGKILL), through the Cancel the command is built with.
func TestOwnerCancelSendsSIGTERM(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c := exec.CommandContext(ctx, "sleep", "30")
	c.Cancel = termCancel(c)
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	cancel()
	_ = c.Wait()
	ws, ok := c.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGTERM {
		t.Fatalf("status %v", c.ProcessState)
	}
}

func TestSanitizeWriterStripsControlCharacters(t *testing.T) {
	var out bytes.Buffer
	w := &sanitizeWriter{w: &out}
	in := "ok\x1b]0;title\x07\x1b[2J\x00\r line\ttab\n\x7f\u0085end"
	if n, err := w.Write([]byte(in)); err != nil || n != len(in) {
		t.Fatalf("%d %v", n, err)
	}
	for _, r := range out.String() {
		if r != '\n' && r != '\t' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)) {
			t.Fatalf("control character %q left in %q", r, out.String())
		}
	}
	if !strings.Contains(out.String(), "ok") || !strings.Contains(out.String(), "line\ttab\n") || !strings.HasSuffix(out.String(), "end") {
		t.Fatalf("text damaged: %q", out.String())
	}
	// A multi-byte character split across writes survives; invalid bytes become '?'.
	out.Reset()
	w = &sanitizeWriter{w: &out}
	e := []byte("é")
	w.Write(e[:1])
	w.Write(e[1:])
	w.Write([]byte{0xff})
	if out.String() != "é?" {
		t.Fatalf("got %q", out.String())
	}
}

func TestMarkFDsCloexec(t *testing.T) {
	fd, err := syscall.Open("/dev/null", syscall.O_RDONLY, 0) // inherited-style: no O_CLOEXEC
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	cloexec := func() bool {
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
		return errno == 0 && flags&syscall.FD_CLOEXEC != 0
	}
	if cloexec() {
		t.Fatal("fixture descriptor already close-on-exec")
	}
	if err := markFDsCloexecFromProc("/proc/self/fd"); err != nil || !cloexec() {
		t.Fatalf("fallback: %v cloexec=%v", err, cloexec())
	}
	syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, 0)
	if err := markFDsCloexec(); err != nil || !cloexec() {
		t.Fatalf("close_range path: %v cloexec=%v", err, cloexec())
	}
}

func TestExecAsStateOwnerMarksDescriptorsBeforeStart(t *testing.T) {
	fd, _ := syscall.Open("/dev/null", syscall.O_RDONLY, 0)
	defer syscall.Close(fd)
	var seen bool
	fakeStartAsOwner(t, func(*exec.Cmd) error {
		flags, _, _ := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
		seen = flags&syscall.FD_CLOEXEC != 0
		return nil
	})
	if err := execAsStateOwner(context.Background(), testRunner, []string{"drain"}, nil, io.Discard, io.Discard); err != nil || !seen {
		t.Fatalf("err %v, descriptors marked before the start: %v", err, seen)
	}
}

// ---- runCLI seams

type cliHost struct {
	euid   int
	cfg    config
	cfgErr error
}

func setCLIHost(t *testing.T, h cliHost, passwd string) {
	t.Helper()
	oe, ol, on, op := geteuidFn, loadConfigFn, requireNoNewPrivilegesFn, processCapsFn
	geteuidFn = func() int { return h.euid }
	loadConfigFn = func(string) (config, error) { return h.cfg, h.cfgErr }
	requireNoNewPrivilegesFn = func() error { return nil }
	processCapsFn = func() (procCaps, error) { return procCaps{effSetuid: true, bndSetuid: true}, nil }
	t.Cleanup(func() { geteuidFn, loadConfigFn, requireNoNewPrivilegesFn, processCapsFn = oe, ol, on, op })
	fakePasswdFn(t, passwd)
}

// Plan M5: root's enroll and drain on a runner-owned directory continue as the runner user, and the parent touches
// nothing.
func TestRunCLIRootReexecsOnARunnerOwnedStateDirectory(t *testing.T) {
	for _, cmdline := range [][]string{
		{"drain", "--config", "/etc/webkit-runner/runner.json", "--wait", "--timeout", "0"},
		{"enroll", "--config", "/etc/webkit-runner/runner.json", "--token", "wken_x"},
	} {
		setCLIHost(t, cliHost{euid: 0, cfg: config{StateDir: stateDirPath}}, passwdWithRunner)
		fakeLstat(t, stateTable(fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID}))
		var cmds []*exec.Cmd
		fakeStartAsOwner(t, func(c *exec.Cmd) error { cmds = append(cmds, c); return nil })
		if err := runCLI(context.Background(), cmdline, strings.NewReader("")); err != nil {
			t.Fatalf("%v: %v", cmdline, err)
		}
		// The parent got no further than the re-exec: the state directory (which does not exist here) was never opened.
		if len(cmds) != 1 || cmds[0].Args[len(cmds[0].Args)-1] != "--as-owner" || cmds[0].SysProcAttr.Credential.Uid != testRunnerUID {
			t.Fatalf("%v: commands %v", cmdline, cmds)
		}
	}
}

func TestRunCLIChildAsOwnerChecksTheStateDirectoryRule(t *testing.T) {
	cmdline := []string{"drain", "--config", "/etc/webkit-runner/runner.json", "--as-owner"}
	setCLIHost(t, cliHost{euid: testRunnerUID, cfg: config{StateDir: stateDirPath}}, passwdWithRunner)
	for name, leaf := range map[string]fakeInfo{
		"wrong mode":    {mode: os.ModeDir | 0750, uid: testRunnerUID},
		"foreign owner": {mode: os.ModeDir | 0700, uid: 0},
	} {
		fakeLstat(t, stateTable(leaf))
		err := runCLI(context.Background(), cmdline, strings.NewReader(""))
		if err == nil || !strings.Contains(err.Error(), "check runner state directory") || !strings.Contains(err.Error(), "migrate-state") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The flag is internal: it is not an advertised option, and root cannot use it.
	setCLIHost(t, cliHost{euid: 0, cfg: config{StateDir: stateDirPath}}, passwdWithRunner)
	if err := runCLI(context.Background(), cmdline, strings.NewReader("")); err == nil || !strings.Contains(err.Error(), "valid only when running as") {
		t.Errorf("root with --as-owner: %v", err)
	}
	var help bytes.Buffer
	fs2 := flagHelp(t, &help)
	if !strings.Contains(fs2, "-config") || strings.Contains(fs2, "as-owner") {
		t.Errorf("-h shows the internal flag:\n%s", fs2)
	}
}

// flagHelp runs `drain -h` and returns what it prints.
func flagHelp(t *testing.T, _ *bytes.Buffer) string {
	t.Helper()
	r, w, _ := os.Pipe()
	old := os.Stderr
	os.Stderr = w
	_ = runCLI(context.Background(), []string{"drain", "-h"}, strings.NewReader(""))
	w.Close()
	os.Stderr = old
	data, _ := io.ReadAll(r)
	return string(data)
}

// A non-root runner that would run the catalog in process (it somehow holds CAP_SETUID) is refused with exit 8.
func TestRunCLINonRootRefusesInProcess(t *testing.T) {
	cfg := config{StateDir: stateDirPath}
	cfg.Execution.CatalogExec = catalogExecInProcess
	setCLIHost(t, cliHost{euid: testRunnerUID, cfg: cfg}, passwdWithRunner)
	dir := t.TempDir()
	cfg.StateDir = dir
	loadConfigFn = func(string) (config, error) { return cfg, nil }
	oldL := lstatFn
	lstatFn = func(p string) (fs.FileInfo, error) {
		info, err := os.Lstat(p)
		switch {
		case err != nil:
			return nil, err
		case p == dir:
			return fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID}, nil
		case strings.HasPrefix(p, dir+"/"):
			return fakeInfo{mode: info.Mode(), uid: testRunnerUID}, nil
		}
		return fakeInfo{mode: os.ModeDir | 0755, uid: 0}, nil
	}
	t.Cleanup(func() { lstatFn = oldL })
	err := runCLI(context.Background(), []string{"run", "--config", "/etc/webkit-runner/runner.json"}, strings.NewReader(""))
	if !errors.Is(err, errCatalogInProcessWithoutSetuid) || exitStatus(err) != exitCatalogModel || !strings.Contains(err.Error(), "non-root runner") {
		t.Fatalf("got %v", err)
	}
}

func TestStateDirOKForSetupWithTheRunnerUser(t *testing.T) {
	fakePasswdFn(t, passwdWithRunner)
	cases := map[string]struct {
		leaf fakeInfo
		ok   bool
	}{
		"runner-owned 0700": {fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID}, true},
		"wrong mode":        {fakeInfo{mode: os.ModeDir | 0750, uid: testRunnerUID}, false},
		"foreign owner":     {fakeInfo{mode: os.ModeDir | 0700, uid: 1234}, false},
		"symlink":           {fakeInfo{mode: os.ModeSymlink | 0777, uid: testRunnerUID}, false},
	}
	for name, tc := range cases {
		fakeLstat(t, stateTable(tc.leaf))
		if err := stateDirOKForSetup(stateDirPath); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLoadCredentialsAsRunnerOwner(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs an unprivileged user")
	}
	self := uint32(os.Geteuid())
	dir := t.TempDir()
	path := filepath.Join(dir, credentialFile)
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	dirInfo := func(mode os.FileMode, uid uint32) {
		old := lstatFn
		lstatFn = func(p string) (fs.FileInfo, error) {
			if p == dir {
				return fakeInfo{mode: os.ModeDir | mode, uid: uid}, nil
			}
			return fakeInfo{mode: os.ModeDir | 0755, uid: 0}, nil
		}
		t.Cleanup(func() { lstatFn = old })
	}
	c := config{StateDir: dir}
	dirInfo(0700, self)
	if _, err := c.loadCredentialsAs(self); err != nil {
		t.Fatalf("owned credentials: %v", err)
	}
	if _, err := c.loadCredentialsAs(self + 1); err == nil || !strings.Contains(err.Error(), "read enrolled credentials") {
		t.Fatalf("file of another owner: %v", err)
	}
	dirInfo(0755, self)
	if _, err := c.loadCredentialsAs(self); err == nil {
		t.Fatal("a state directory with mode 0755 accepted")
	}
	if _, err := c.loadCredentials(); err == nil {
		t.Fatal("the root rule accepted a non-root file")
	}
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	dirInfo(0700, self)
	if _, err := c.loadCredentialsAs(self); err == nil {
		t.Fatal("0640 credentials accepted")
	}
}

func TestSpoolIsPartOfTheOwnershipWalk(t *testing.T) {
	found := false
	for _, d := range stateSubdirs {
		found = found || d == filepath.Join(localDir, localSpoolDir)
	}
	if !found {
		t.Fatal("local/spool is not walked")
	}
}

// The relayed text of the child is sanitized by the command itself, not only by the writer type.
func TestBuildOwnerCmdSanitizesWhatItRelays(t *testing.T) {
	var out, errOut bytes.Buffer
	cmd := buildOwnerCmd(context.Background(), testRunner, "/x", []string{"drain"}, nil, &out, &errOut)
	cmd.Stdout.Write([]byte("a\x1b[31mb\n"))
	cmd.Stderr.Write([]byte("c\x07d\n"))
	if out.String() != "a[31mb\n" || errOut.String() != "cd\n" {
		t.Fatalf("stdout %q stderr %q", out.String(), errOut.String())
	}
}

// The command's own Cancel sends SIGTERM.
func TestBuildOwnerCmdCancelIsSIGTERM(t *testing.T) {
	cmd := buildOwnerCmd(context.Background(), testRunner, "/x", []string{"drain"}, nil, io.Discard, io.Discard)
	child := exec.Command("sleep", "30")
	if err := child.Start(); err != nil {
		t.Skip(err)
	}
	cmd.Process = child.Process
	if err := cmd.Cancel(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	if ws, ok := child.ProcessState.Sys().(syscall.WaitStatus); !ok || ws.Signal() != syscall.SIGTERM {
		t.Fatalf("status %v", child.ProcessState)
	}
}

// runCLI reads the credentials of a non-root runner with the resolved owner (the walk to that line needs a live host;
// this pins the call).
func TestRunCLIReadsCredentialsWithTheResolvedOwner(t *testing.T) {
	src, err := os.ReadFile("main_linux.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "cfg.loadCredentialsAs(owner)") || strings.Contains(string(src), "cfg.loadCredentials()") {
		t.Fatal("runCLI must read credentials with loadCredentialsAs(owner)")
	}
}

// The production setup wiring runs the drain probe of a runner-owned state directory as the runner user; losing it would
// fall back to root probing that directory in process.
func TestRealSetupDepsProbesARunnerOwnedDirectoryAsTheOwner(t *testing.T) {
	if realSetupDeps().ownerDrain == nil {
		t.Fatal("realSetupDeps must wire ownerDrain (ownerDrainProbe)")
	}
}
