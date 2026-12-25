package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const testRunnerUID, testRunnerGID = 998, 997

var testRunner = runnerIdentity{uid: testRunnerUID, gid: testRunnerGID, ok: true}

// fakeInfo is a file status with a chosen owner and mode.
type fakeInfo struct {
	name string
	mode os.FileMode
	uid  uint32
}

func (f fakeInfo) Name() string       { return f.name }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() os.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return &syscall.Stat_t{Uid: f.uid} }

// fakeLstat serves a table of paths; anything else is not found.
func fakeLstat(t *testing.T, table map[string]fakeInfo) {
	t.Helper()
	old := lstatFn
	lstatFn = func(p string) (fs.FileInfo, error) {
		if fi, ok := table[p]; ok {
			return fi, nil
		}
		return nil, &fs.PathError{Op: "lstat", Path: p, Err: fs.ErrNotExist}
	}
	t.Cleanup(func() { lstatFn = old })
}

func rootDir(perm os.FileMode) fakeInfo { return fakeInfo{mode: os.ModeDir | perm, uid: 0} }

func stateTable(leaf fakeInfo) map[string]fakeInfo {
	return map[string]fakeInfo{"/": rootDir(0755), "/var": rootDir(0755), "/var/lib": rootDir(0755), "/var/lib/webkit-runner": leaf}
}

const stateDirPath = "/var/lib/webkit-runner"

func TestLookupRunnerIdentity(t *testing.T) {
	read := func(s string) func(string) ([]byte, error) {
		return func(p string) ([]byte, error) {
			if p != "/etc/passwd" {
				t.Fatalf("read %s", p)
			}
			return []byte(s), nil
		}
	}
	if id, err := lookupRunnerIdentity(read("root:x:0:0::/root:/bin/sh\n")); err != nil || id.ok {
		t.Fatalf("no user: %+v %v", id, err)
	}
	id, err := lookupRunnerIdentity(read("webkit-runner:x:998:997::/nonexistent:/usr/sbin/nologin\n"))
	if err != nil || id != testRunner {
		t.Fatalf("one user: %+v %v", id, err)
	}
	if _, err := lookupRunnerIdentity(read("webkit-runner:x:998:997::/:/x\nwebkit-runner:x:5:5::/:/x\n")); err == nil {
		t.Fatal("two entries must be refused")
	}
	if _, err := lookupRunnerIdentity(func(string) ([]byte, error) { return nil, errors.New("boom") }); err == nil {
		t.Fatal("unreadable passwd must be an error")
	}
}

func TestCheckCaller(t *testing.T) {
	none := runnerIdentity{}
	cases := []struct {
		name    string
		euid    uint32
		cmd     string
		asOwner bool
		id      runnerIdentity
		idErr   error
		wantErr string // "" = allowed
	}{
		{"root run", 0, "run", false, none, nil, ""},
		{"root enroll with user", 0, "enroll", false, testRunner, nil, ""},
		{"root setup", 0, "setup", false, testRunner, nil, ""},
		{"root with as-owner", 0, "enroll", true, testRunner, nil, "valid only when running as"},
		{"runner run", testRunnerUID, "run", false, testRunner, nil, ""},
		{"runner enroll as owner", testRunnerUID, "enroll", true, testRunner, nil, ""},
		{"runner drain as owner", testRunnerUID, "drain", true, testRunner, nil, ""},
		{"runner enroll without flag", testRunnerUID, "enroll", false, testRunner, nil, "must be started as root"},
		{"runner setup", testRunnerUID, "setup", true, testRunner, nil, "requires root"},
		{"other uid run", 1234, "run", false, testRunner, nil, "requires root to isolate"},
		{"other uid as-owner", 1234, "drain", true, testRunner, nil, "requires root to isolate"},
		{"no user, non-root", 1000, "run", false, none, nil, "requires root to isolate"},
		{"passwd error, non-root", 1000, "run", false, none, errors.New("passwd"), "passwd"},
	}
	for _, tc := range cases {
		err := checkCaller(tc.euid, tc.cmd, tc.asOwner, tc.id, tc.idErr)
		if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.wantErr)
		}
	}
}

func TestStateOwnerTruthTable(t *testing.T) {
	none := runnerIdentity{}
	const other = 1234
	cases := []struct {
		name    string
		euid    uint32
		cmd     string
		dirUID  uint32
		id      runnerIdentity
		want    uint32
		wantErr string
	}{
		{"root run, root dir", 0, "run", 0, testRunner, 0, ""},
		{"root run, runner dir", 0, "run", testRunnerUID, testRunner, 0, "migrate-state"},
		{"root run, foreign dir", 0, "run", other, testRunner, 0, ""}, // the Phase 1/2 check reports it
		{"root enroll, root dir", 0, "enroll", 0, testRunner, 0, ""},
		{"root enroll, runner dir", 0, "enroll", testRunnerUID, testRunner, testRunnerUID, ""},
		{"root drain, runner dir", 0, "drain", testRunnerUID, testRunner, testRunnerUID, ""},
		{"root drain, foreign dir", 0, "drain", other, testRunner, 0, "neither root nor"},
		{"root enroll, no user, uid-998 dir", 0, "enroll", testRunnerUID, none, 0, "neither root nor"},
		{"root run, no user, root dir", 0, "run", 0, none, 0, ""},
		{"runner run", testRunnerUID, "run", testRunnerUID, testRunner, testRunnerUID, ""},
		{"runner enroll", testRunnerUID, "enroll", testRunnerUID, testRunner, testRunnerUID, ""},
		{"uid 1234 run", other, "run", other, testRunner, 0, "requires root"},
		{"uid 1234 drain", other, "drain", 0, testRunner, 0, "requires root"},
		{"non-root, no user", other, "run", 0, none, 0, "requires root"},
	}
	for _, tc := range cases {
		got, err := stateOwner(tc.euid, tc.cmd, tc.dirUID, tc.id)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: err %v, want %q", tc.name, err, tc.wantErr)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s: owner %d err %v, want %d", tc.name, got, err, tc.want)
		}
	}
}

func TestTrustedStateDir(t *testing.T) {
	dir := func(uid uint32, perm os.FileMode) fakeInfo { return fakeInfo{mode: os.ModeDir | perm, uid: uid} }
	cases := []struct {
		name  string
		table map[string]fakeInfo
		owner uint32
		ok    bool
	}{
		{"root dir for root", stateTable(dir(0, 0700)), 0, true},
		{"runner dir for runner", stateTable(dir(testRunnerUID, 0700)), testRunnerUID, true},
		{"root dir, runner expected", stateTable(dir(0, 0700)), testRunnerUID, false},
		{"runner dir, root expected", stateTable(dir(testRunnerUID, 0700)), 0, false},
		{"another uid", stateTable(dir(1234, 0700)), testRunnerUID, false},
		{"mode 0750", stateTable(dir(testRunnerUID, 0750)), testRunnerUID, false},
		{"mode 0701", stateTable(dir(testRunnerUID, 0701)), testRunnerUID, false},
		{"symlinked leaf", stateTable(fakeInfo{mode: os.ModeSymlink | 0777, uid: testRunnerUID}), testRunnerUID, false},
		{"missing leaf", func() map[string]fakeInfo { m := stateTable(fakeInfo{}); delete(m, stateDirPath); return m }(), testRunnerUID, false},
	}
	for _, tc := range cases {
		fakeLstat(t, tc.table)
		if err := trustedStateDir(stateDirPath, tc.owner); (err == nil) != tc.ok {
			t.Errorf("%s: %v, want ok=%v", tc.name, err, tc.ok)
		}
	}
	parentCases := map[string]fakeInfo{
		"runner-owned parent":   dir(testRunnerUID, 0755),
		"group-writable parent": dir(0, 0775),
		"world-writable parent": dir(0, 0757),
		"symlinked parent":      {mode: os.ModeSymlink | 0777, uid: 0},
		"foreign-owned parent":  dir(1234, 0755),
	}
	for name, parent := range parentCases {
		table := stateTable(dir(testRunnerUID, 0700))
		table["/var/lib"] = parent
		fakeLstat(t, table)
		if err := trustedStateDir(stateDirPath, testRunnerUID); err == nil {
			t.Errorf("%s accepted", name)
		}
		if err := trustedParents(stateDirPath); err == nil {
			t.Errorf("trustedParents: %s accepted", name)
		}
	}
}

// For a root-owned directory the new rule is the one of Phase 1/2: whatever trustedDirectories + mode 0700 accepted.
func TestTrustedStateDirRootEquivalence(t *testing.T) {
	tmp := t.TempDir() // owned by the test user: both rules refuse it (unless the tests run as root)
	if os.Geteuid() == 0 {
		t.Skip("needs an unprivileged user")
	}
	if (trustedStateDir(tmp, 0) == nil) != (trustedDirectories(tmp) == nil) {
		t.Fatal("rules differ")
	}
	if err := openStateStoreErr(tmp); err == nil || !strings.Contains(err.Error(), "check runner state directory: expected root-owned directories") {
		t.Fatalf("the root rule changed: %v", err)
	}
}

func openStateStoreErr(dir string) error {
	s, err := openStateStore(dir)
	if err == nil {
		s.lock.Close()
	}
	return err
}

func TestReadTrustedFileOwned(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs an unprivileged user")
	}
	self := uint32(os.Geteuid())
	noDirCheck := func(string) error { return nil }
	write := func(name string, perm os.FileMode) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte("x"), perm); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, perm); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := readTrustedFileOwned(write("c", 0600), 10, true, self, noDirCheck); err != nil {
		t.Fatalf("owned 0600: %v", err)
	}
	if _, err := readTrustedFileOwned(write("c", 0640), 10, true, self, noDirCheck); err == nil {
		t.Fatal("0640 credentials accepted")
	}
	if _, err := readTrustedFileOwned(write("c", 0600), 10, true, self+1, noDirCheck); err == nil {
		t.Fatal("file of another owner accepted")
	}
	if _, err := readTrustedFileOwned(write("c", 0600), 10, true, 0, noDirCheck); err == nil {
		t.Fatal("non-root file accepted for owner root")
	}
	if _, err := readTrustedFileOwned(write("c", 0600), 10, true, self, func(string) error { return errors.New("dir") }); err == nil {
		t.Fatal("directory check ignored")
	}
	// The root wrapper (runner.json, CA, token file) never accepts a file of the runner user.
	if _, err := readTrustedFile(write("runner.json", 0644), 10, false); err == nil {
		t.Fatal("readTrustedFile accepted a file that is not root-owned")
	}
	cfgPath := write("runner.json", 0644)
	if _, err := loadConfig(cfgPath); err == nil || !strings.Contains(err.Error(), "root-owned regular file") {
		t.Fatalf("runner.json owned by a non-root user must be refused as root-only: %v", err)
	}
}

func TestStateDirCheckSelectsRule(t *testing.T) {
	fakeLstat(t, stateTable(fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID}))
	if err := stateDirCheck(testRunnerUID)(stateDirPath); err != nil {
		t.Fatalf("runner rule: %v", err)
	}
	if err := stateDirCheck(0)(stateDirPath); err == nil {
		t.Fatal("root rule accepted a runner-owned directory")
	}
}

func TestRefuseForeignStateFiles(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"runner.lock", "credentials.json", "attempts/a.json", "local/rejected/b.json", "scripts/h"} {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	setOwners := func(foreign string) {
		old := lstatFn
		lstatFn = func(p string) (fs.FileInfo, error) {
			info, err := os.Lstat(p)
			if err != nil {
				return nil, err
			}
			uid := uint32(testRunnerUID)
			if foreign != "" && p == filepath.Join(dir, foreign) {
				uid = 0
			}
			return fakeInfo{name: info.Name(), mode: info.Mode(), uid: uid}, nil
		}
		t.Cleanup(func() { lstatFn = old })
	}
	setOwners("")
	if err := refuseForeignStateFiles(dir, testRunnerUID); err != nil {
		t.Fatalf("all owned: %v", err)
	}
	for _, foreign := range []string{"runner.lock", "credentials.json", "attempts/a.json", "local/rejected/b.json", "scripts/h"} {
		setOwners(foreign)
		err := refuseForeignStateFiles(dir, testRunnerUID)
		if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, foreign)) || !strings.Contains(err.Error(), "migrate-state") {
			t.Errorf("foreign %s: %v", foreign, err)
		}
	}
}

// The start-time refusal happens before the runner creates or locks anything.
func TestOpenStateStoreAsRefusesForeignFileFirst(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "credentials.json"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	old := lstatFn
	lstatFn = func(p string) (fs.FileInfo, error) {
		info, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		switch {
		case p == dir:
			return fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID}, nil
		case strings.HasPrefix(p, dir+"/"):
			return fakeInfo{mode: info.Mode(), uid: 0}, nil
		}
		return fakeInfo{mode: os.ModeDir | 0755, uid: 0}, nil
	}
	t.Cleanup(func() { lstatFn = old })
	_, err := openStateStoreAs(dir, testRunnerUID)
	if err == nil || !strings.Contains(err.Error(), "credentials.json") {
		t.Fatalf("got %v", err)
	}
	if _, serr := os.Lstat(filepath.Join(dir, "runner.lock")); serr == nil {
		t.Fatal("runner.lock was created before the ownership walk refused")
	}
	// All owned by the runner: opens.
	lstatFn = func(p string) (fs.FileInfo, error) {
		info, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if p == dir {
			return fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID}, nil
		}
		if strings.HasPrefix(p, dir+"/") {
			return fakeInfo{mode: info.Mode(), uid: testRunnerUID}, nil
		}
		return fakeInfo{mode: os.ModeDir | 0755, uid: 0}, nil
	}
	if s, err := openStateStoreAs(dir, testRunnerUID); err != nil {
		t.Fatalf("owned state: %v", err)
	} else {
		s.lock.Close()
	}
}

func TestResolveStateAccess(t *testing.T) {
	runnerOwned := stateTable(fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID})
	rootOwned := stateTable(fakeInfo{mode: os.ModeDir | 0700, uid: 0})
	run := func(table map[string]fakeInfo, euid uint32, cmd string, id runnerIdentity) (uint32, bool, error) {
		fakeLstat(t, table)
		return resolveStateAccess(euid, cmd, stateDirPath, id)
	}
	for _, cmd := range []string{"enroll", "drain"} {
		owner, reexec, err := run(runnerOwned, 0, cmd, testRunner)
		if err != nil || owner != testRunnerUID || !reexec {
			t.Errorf("root %s on a runner-owned directory: %d %v %v", cmd, owner, reexec, err)
		}
		if owner, reexec, err := run(rootOwned, 0, cmd, testRunner); err != nil || owner != 0 || reexec {
			t.Errorf("root %s on a root-owned directory: %d %v %v", cmd, owner, reexec, err)
		}
		// The runner user itself never re-executes.
		if owner, reexec, err := run(runnerOwned, testRunnerUID, cmd, testRunner); err != nil || owner != testRunnerUID || reexec {
			t.Errorf("runner %s: %d %v %v", cmd, owner, reexec, err)
		}
	}
	// Root `run` on a runner-owned directory is refused with the hint, not re-executed.
	if _, reexec, err := run(runnerOwned, 0, "run", testRunner); err == nil || reexec || !strings.Contains(err.Error(), "migrate-state") {
		t.Errorf("root run on a runner-owned directory: %v %v", reexec, err)
	}
	// A runner-owned directory below an untrusted parent is not handed to the child.
	bad := stateTable(fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID})
	bad["/var/lib"] = fakeInfo{mode: os.ModeDir | 0775, uid: 0}
	if _, reexec, err := run(bad, 0, "drain", testRunner); err == nil || reexec {
		t.Errorf("untrusted parent: %v %v", reexec, err)
	}
	// Inert: no runner user, root directory, root caller: owner 0, no re-exec, and the directory is not even looked at.
	lstatFn = func(string) (fs.FileInfo, error) { t.Fatal("lstat on a host without the runner user"); return nil, nil }
	if owner, reexec, err := resolveStateAccess(0, "enroll", stateDirPath, runnerIdentity{}); err != nil || owner != 0 || reexec {
		t.Errorf("no runner user: %d %v %v", owner, reexec, err)
	}
}

func TestBuildOwnerCmd(t *testing.T) {
	cmd := buildOwnerCmd(context.Background(), testRunner, "/usr/bin/webkit-runner", []string{"drain", "--config", "/etc/webkit-runner/runner.json"}, nil, io.Discard, io.Discard)
	cred := cmd.SysProcAttr.Credential
	if cred == nil || cred.Uid != testRunnerUID || cred.Gid != testRunnerGID {
		t.Fatalf("credential %+v", cred)
	}
	if cred.Groups == nil || len(cred.Groups) != 0 || cred.NoSetGroups {
		t.Fatalf("supplementary groups must be cleared explicitly: %+v", cred)
	}
	if got := cmd.Args[len(cmd.Args)-1]; got != "--as-owner" {
		t.Fatalf("args %v", cmd.Args)
	}
	if len(cmd.Env) != 1 || !strings.HasPrefix(cmd.Env[0], "PATH=") || cmd.Dir != "/" {
		t.Fatalf("environment %v dir %q", cmd.Env, cmd.Dir)
	}
}

func TestReexecAsOwnerEnrollPassesTokenOnStdin(t *testing.T) {
	var got *exec.Cmd
	var stdin []byte
	old := startAsOwner
	startAsOwner = func(c *exec.Cmd) error {
		got = c
		stdin, _ = io.ReadAll(c.Stdin)
		return nil
	}
	t.Cleanup(func() { startAsOwner = old })
	token, tokenFile, timeout, wait := "wken_secret", "", time.Duration(-1), false
	if err := reexecAsOwner(context.Background(), testRunner, "enroll", "/etc/webkit-runner/runner.json", &token, &tokenFile, &wait, &timeout, strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("not re-executed")
	}
	if string(stdin) != "wken_secret" {
		t.Fatalf("stdin %q", stdin)
	}
	joined := strings.Join(got.Args, " ")
	if strings.Contains(joined, "wken_secret") || !strings.Contains(joined, "enroll --config /etc/webkit-runner/runner.json --token - --as-owner") {
		t.Fatalf("args %q", joined)
	}
}

func TestReexecAsOwnerDrainArgsAndExitCodes(t *testing.T) {
	old := startAsOwner
	t.Cleanup(func() { startAsOwner = old })
	var args []string
	status := 0
	startAsOwner = func(c *exec.Cmd) error {
		args = c.Args[1:]
		if status == 0 {
			return nil
		}
		return exec.Command("sh", "-c", "exit "+string(rune('0'+status))).Run()
	}
	wait, timeout, token, tokenFile := true, time.Duration(0), "", ""
	cases := []struct {
		status int
		want   error
	}{{0, nil}, {exitDrainPending, errDrainPending}, {exitDrainUnsupported, errDrainUnsupported}}
	for _, tc := range cases {
		status = tc.status
		err := reexecAsOwner(context.Background(), testRunner, "drain", "/c.json", &token, &tokenFile, &wait, &timeout, nil)
		if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
			t.Errorf("status %d: %v", tc.status, err)
		}
		if err != nil && exitStatus(err) != tc.status {
			t.Errorf("status %d maps to %d", tc.status, exitStatus(err))
		}
	}
	want := []string{"drain", "--config", "/c.json", "--wait", "--timeout", "0s", "--as-owner"}
	if !slices.Equal(args, want) {
		t.Fatalf("args %v, want %v", args, want)
	}
	status = 2
	if err := reexecAsOwner(context.Background(), testRunner, "drain", "/c.json", &token, &tokenFile, &wait, &timeout, nil); err == nil || exitStatus(err) != 1 {
		t.Fatalf("other status: %v", err)
	}
}

func TestStateDirOKForSetupOnHostWithoutUser(t *testing.T) {
	tmp := t.TempDir()
	if os.Geteuid() == 0 {
		t.Skip("needs an unprivileged user")
	}
	a, b := stateDirOKForSetup(tmp), trustedDirectories(tmp)
	if a == nil || b == nil || a.Error() != b.Error() {
		t.Fatalf("setup view %v differs from %v", a, b)
	}
}
