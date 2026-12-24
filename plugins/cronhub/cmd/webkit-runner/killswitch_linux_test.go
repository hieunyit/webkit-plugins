package main

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSwitchOnIsFailClosed(t *testing.T) {
	dir := t.TempDir()
	if switchOn(filepath.Join(dir, "deny-root")) {
		t.Fatal("a missing file is off")
	}
	for name, setup := range map[string]func(p string) error{
		"empty file 0644":   func(p string) error { return os.WriteFile(p, nil, 0o644) },
		"content 0600":      func(p string) error { return os.WriteFile(p, []byte("because"), 0o600) },
		"mode 0000":         func(p string) error { return os.WriteFile(p, nil, 0) },
		"mode 0777":         func(p string) error { return os.WriteFile(p, nil, 0o777) },
		"setuid bit":        func(p string) error { return os.WriteFile(p, nil, 0o644|os.ModeSetuid) },
		"directory":         func(p string) error { return os.Mkdir(p, 0o700) },
		"dangling symlink":  func(p string) error { return os.Symlink(filepath.Join(dir, "gone"), p) },
		"symlink to a file": func(p string) error { return os.Symlink("/etc/hostname", p) },
		"fifo":              func(p string) error { return mkfifo(p) },
	} {
		p := filepath.Join(dir, "sw-"+filepathSafe(name))
		if err := setup(p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !switchOn(p) {
			t.Errorf("%s: the switch is off", name)
		}
	}
}

func filepathSafe(s string) string {
	out := []byte(s)
	for i, c := range out {
		if c == ' ' || c == '(' || c == ')' {
			out[i] = '_'
		}
	}
	return string(out)
}

func TestSwitchOnWhenStatFailsForAnotherReason(t *testing.T) {
	requireNonRoot(t)
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "deny-root"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	if !switchOn(filepath.Join(locked, "deny-root")) {
		t.Fatal("EACCES is not 'not found': the switch must be on")
	}
	if !switchOn(filepath.Join(locked, "deny-scripts")) {
		t.Fatal("a file that cannot be looked up counts as present even if it does not exist")
	}
	// ENOTDIR: a path below a regular file.
	file := filepath.Join(dir, "plain")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !switchOn(filepath.Join(file, "deny-root")) {
		t.Fatal("ENOTDIR is not 'not found'")
	}
	// A missing directory is a missing file.
	if switchOn(filepath.Join(dir, "no-such-dir", "deny-root")) {
		t.Fatal("ENOENT on the parent is not found")
	}
}

func TestKillSwitchesReadReportsChanges(t *testing.T) {
	dir := t.TempDir()
	k := newKillSwitches(filepath.Join(dir, "runner.json"))
	if k.dir != dir {
		t.Fatalf("the files sit next to runner.json: %s", k.dir)
	}
	root, scripts, changed := k.read()
	if root || scripts || changed {
		t.Fatalf("nothing set at first: %t %t %t", root, scripts, changed)
	}
	if r, s := k.last(); r || s {
		t.Fatal("last before any switch")
	}
	steps := []struct {
		name                         string
		edit                         func()
		wantRoot, wantScripts, wantC bool
	}{
		{"deny-root appears", func() { write(t, dir, denyRootFile) }, true, false, true},
		{"unchanged", func() {}, true, false, false},
		{"deny-scripts appears too", func() { write(t, dir, denyScriptsFile) }, true, true, true},
		{"unchanged again", func() {}, true, true, false},
		{"deny-root goes", func() { remove(t, dir, denyRootFile) }, false, true, true},
		{"deny-scripts goes", func() { remove(t, dir, denyScriptsFile) }, false, false, true},
		{"unchanged when off", func() {}, false, false, false},
	}
	for _, s := range steps {
		s.edit()
		root, scripts, changed := k.read()
		if root != s.wantRoot || scripts != s.wantScripts || changed != s.wantC {
			t.Fatalf("%s: got root=%t scripts=%t changed=%t", s.name, root, scripts, changed)
		}
		if r, sc := k.last(); r != s.wantRoot || sc != s.wantScripts {
			t.Fatalf("%s: last()=%t %t", s.name, r, sc)
		}
	}
}

func write(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

func TestNilKillSwitchesAreOff(t *testing.T) {
	var k *killSwitches
	if r, s, c := k.read(); r || s || c {
		t.Fatal("read")
	}
	if k.blocks(true, true) {
		t.Fatal("blocks")
	}
	if r, s := k.last(); r || s {
		t.Fatal("last")
	}
}

func TestKillSwitchBlocksTheMatchingKinds(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		denyRoot, denyScripts     bool
		script, root, wantBlocked bool
	}{
		{"nothing set: a root script", false, false, true, true, false},
		{"deny-root: a root script", true, false, true, true, true},
		{"deny-root: a non-root script", true, false, true, false, false},
		{"deny-root: a root catalog task", true, false, false, true, true},
		{"deny-root: a plain catalog task", true, false, false, false, false},
		{"deny-scripts: a non-root script", false, true, true, false, true},
		{"deny-scripts: a root script", false, true, true, true, true},
		{"deny-scripts: a root catalog task", false, true, false, true, false},
		{"deny-scripts: a plain catalog task", false, true, false, false, false},
		{"both: a plain catalog task", true, true, false, false, false},
		{"both: a non-root script", true, true, true, false, true},
		{"both: a root catalog task", true, true, false, true, true},
	} {
		dir := t.TempDir()
		if tc.denyRoot {
			write(t, dir, denyRootFile)
		}
		if tc.denyScripts {
			write(t, dir, denyScriptsFile)
		}
		k := &killSwitches{dir: dir}
		if got := k.blocks(tc.script, tc.root); got != tc.wantBlocked {
			t.Errorf("%s: blocks=%t, want %t", tc.name, got, tc.wantBlocked)
		}
	}
}

func TestBlocksReadsFreshNotTheRememberedState(t *testing.T) {
	dir := t.TempDir()
	k := &killSwitches{dir: dir}
	k.read()
	write(t, dir, denyRootFile) // appears after the last read
	if !k.blocks(false, true) {
		t.Fatal("a start must see a switch that appeared after the last tick")
	}
	if r, _ := k.last(); r {
		t.Fatal("last() is the state of the latest read, not of blocks")
	}
	remove(t, dir, denyRootFile)
	if k.blocks(false, true) {
		t.Fatal("a removed switch no longer blocks")
	}
}

func TestEnforceCancelsOnlyMatchingRunningTasks(t *testing.T) {
	type entry struct {
		id           string
		script, root bool
		ctx          context.Context
	}
	build := func() (*managedExec, []entry) {
		m := newManagedExec(nil, nil)
		var all []entry
		for _, e := range []entry{
			{id: "script-user", script: true}, {id: "script-root", script: true, root: true},
			{id: "catalog-root", root: true}, {id: "catalog-plain"},
		} {
			ctx, cancel := context.WithCancelCause(context.Background())
			t.Cleanup(func() { cancel(nil) })
			e.ctx = ctx
			m.running[e.id] = &managedTask{script: e.script, root: e.root, cancel: cancel}
			all = append(all, e)
		}
		return m, all
	}
	for _, tc := range []struct {
		name                  string
		denyRoot, denyScripts bool
		killed                []string
	}{
		{"nothing", false, false, nil},
		{"deny-root", true, false, []string{"script-root", "catalog-root"}},
		{"deny-scripts", false, true, []string{"script-user", "script-root"}},
		{"both", true, true, []string{"script-user", "script-root", "catalog-root"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, all := build()
			m.enforce(tc.denyRoot, tc.denyScripts)
			want := map[string]bool{}
			for _, id := range tc.killed {
				want[id] = true
			}
			for _, e := range all {
				if want[e.id] {
					if context.Cause(e.ctx) != errKillSwitch {
						t.Errorf("%s: cause %v, want the kill switch", e.id, context.Cause(e.ctx))
					}
					if got := canceledOutcome(e.ctx); got.status != "failed" || got.reason != reasonKillSwitch {
						t.Errorf("%s: outcome %+v", e.id, got)
					}
				} else if e.ctx.Err() != nil {
					t.Errorf("%s was cancelled by a switch that does not cover it", e.id)
				}
			}
		})
	}
}

func TestRunnerCheckAppliesTheSwitchesAndRequestsAHeartbeat(t *testing.T) {
	dir := t.TempDir()
	m := newManagedExec(nil, nil)
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	m.running["x"] = &managedTask{script: true, root: true, cancel: cancel}
	r := &runner{switches: &killSwitches{dir: dir}, managed: m}
	r.checkKillSwitches()
	if r.heartbeatNow.Load() || ctx.Err() != nil {
		t.Fatal("nothing changed")
	}
	write(t, dir, denyScriptsFile)
	r.checkKillSwitches()
	if !r.heartbeatNow.Load() {
		t.Fatal("a changed switch makes the next heartbeat go out at once")
	}
	if context.Cause(ctx) != errKillSwitch {
		t.Fatalf("the running script was not stopped: %v", context.Cause(ctx))
	}
	select {
	case <-r.wakeChannel():
	default:
		t.Fatal("the main loop was not woken")
	}
	// The ticker checks first and then waits: with a cancelled context it checks exactly once and returns.
	r.heartbeatNow.Store(false)
	write(t, dir, denyRootFile)
	stop, cancelLoop := context.WithCancel(context.Background())
	cancelLoop()
	r.killSwitchLoop(stop, killSwitchInterval)
	if !r.heartbeatNow.Load() {
		t.Fatal("the loop did not read the files before it returned")
	}
	if root, scripts := r.switches.last(); !root || !scripts {
		t.Fatalf("last() %t %t", root, scripts)
	}
}

func mkfifo(path string) error { return syscall.Mkfifo(path, 0o600) }
