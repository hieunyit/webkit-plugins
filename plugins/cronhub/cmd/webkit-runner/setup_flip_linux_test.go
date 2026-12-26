package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// flipRun is a setupRun on which the launcher is installed and every check passes; systemd reports an empty effective
// bounding set (the drop-in took effect) and a running runner whose main process is unknown until a test sets it.
// Every systemctl call, the reads of the effective bounding set and the drain probe are logged in order.
type flipRun struct {
	*setupRun
	cfg    config
	events []string
	// afterRestart is the CapEff the runner's new main process shows after `try-restart webkit-runner.service`;
	// "" leaves the process as it was.
	afterRestart string
}

func newFlipRun(t *testing.T) *flipRun {
	s := newSetupRun(t)
	s.host = fakeHost(nil, nil)
	s.stateDir = t.TempDir()
	// t.TempDir creates the directory with 0777 & ^umask (0775 under umask 0002); the state directory rules need 0700.
	if err := os.Chmod(s.stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	s.procDir = "/fakeproc"
	f := &flipRun{setupRun: s, cfg: config{StateDir: s.stateDir, Tasks: []task{catalogTask("a")}}}
	s.install(f.cfg)
	return f
}

func (f *flipRun) dropIn() string { return catalogLauncherDropInPath(f.dir) }

func (f *flipRun) deps() setupDeps {
	d := f.setupRun.deps()
	systemctl, show, stateDirOK := d.systemctl, d.show, d.stateDirOK
	d.systemctl = func(args ...string) error {
		event := strings.Join(args, " ")
		if args[0] == "daemon-reload" {
			if _, err := os.Stat(f.dropIn()); err == nil {
				event += " (drop-in present)"
			} else {
				event += " (drop-in absent)"
			}
		}
		f.events = append(f.events, event)
		if len(args) == 2 && args[0] == "try-restart" && args[1] == runnerUnit && f.afterRestart != "" {
			f.runningProcess(f.afterRestart)
		}
		return systemctl(args...)
	}
	d.show = func(property, unit string) (string, error) {
		if property == "CapabilityBoundingSet" {
			f.events = append(f.events, "show "+property)
		}
		return show(property, unit)
	}
	// The state directory is checked right before the probe reads it (runDrain itself may not ask whether a runner
	// runs at all when nothing is in flight).
	d.stateDirOK = func(dir string) error {
		if dir != f.stateDir {
			f.t.Fatalf("drain probe on %q, want the state directory %q", dir, f.stateDir)
		}
		f.events = append(f.events, "drain probe")
		return stateDirOK(dir)
	}
	return d
}

func (f *flipRun) flip(undo, noRestart bool) error {
	f.out.Reset()
	f.events, f.calls = nil, nil
	return runCatalogLauncherFlip(context.Background(), f.cfg, shippedConfigPath, undo, noRestart, f.deps(), &f.out)
}

func (f *flipRun) wantEvents(want ...string) {
	f.t.Helper()
	if !reflect.DeepEqual(f.events, want) {
		f.t.Fatalf("events\n  %q\nwant\n  %q\noutput:\n%s", f.events, want, f.out.String())
	}
}

// runningProcess makes systemd report a runner main process with this effective set.
func (f *flipRun) runningProcess(capEff string) {
	f.setProp("MainPID "+runnerUnit, "4242")
	if f.dropIns == nil {
		f.dropIns = map[string]string{}
	}
	f.dropIns["/fakeproc/4242/status"] = "Name:\twebkit-runner\nCapEff:\t" + capEff + "\n"
}

func (f *flipRun) inFlight() {
	if err := os.MkdirAll(filepath.Join(f.stateDir, attemptsDir), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.stateDir, attemptsDir, "x.json"), []byte("{}"), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

const (
	capsShipped = "00000000000000e0" // CAP_SETGID CAP_SETUID CAP_KILL
	capsNone    = "0000000000000000"
)

// The shipped drop-in empties the bounding set under [Service].
func TestCatalogLauncherDropInText(t *testing.T) {
	path := filepath.Join(t.TempDir(), catalogLauncherDropIn)
	if err := os.WriteFile(path, []byte(catalogLauncherDropInText), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := serviceSettings(t, path)
	if !reflect.DeepEqual(settings["CapabilityBoundingSet"], []string{""}) || !reflect.DeepEqual(settings["AmbientCapabilities"], []string{""}) || len(settings) != 2 {
		t.Fatalf("settings %q", settings)
	}
	// The other shipped drop-in sorts after this one ("c" > "1"): it must not add capabilities back.
	if _, ok := serviceSettings(t, "packaging/catalog-concurrency.conf")["CapabilityBoundingSet"]; ok {
		t.Fatal("catalog-concurrency.conf sets CapabilityBoundingSet=")
	}
	if got := catalogLauncherDropInPath("/etc/systemd/system"); got != "/etc/systemd/system/webkit-runner.service.d/10-catalog-launcher.conf" {
		t.Fatalf("path %s", got)
	}
}

// Any failing check: nothing is written, systemd is not touched, the runner is not restarted.
func TestCatalogLauncherFlipChangesNothingWhenACheckFails(t *testing.T) {
	bad := catalogTask("bad")
	bad.WorkingDir = "/home/x"
	for name, prepare := range map[string]func(f *flipRun){
		"launcher not installed": func(f *flipRun) {
			os.Remove(f.path(launcherSocketUnit))
		},
		"ReadWritePaths override":   func(f *flipRun) { f.override("/srv/data", dropInDir+"rw.conf") },
		"catalog_exec in_process":   func(f *flipRun) { f.cfg.Execution.CatalogExec = catalogExecInProcess },
		"entry invalid for a unit":  func(f *flipRun) { f.cfg.Tasks = append(f.cfg.Tasks, bad) },
		"systemctl show is failing": func(f *flipRun) { f.showErr = errors.New("no bus") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlipRun(t)
			prepare(f)
			err := f.flip(false, false)
			if err == nil || !strings.Contains(err.Error(), "switch refused") || !strings.Contains(f.out.String(), "[FAIL]") || !strings.Contains(f.out.String(), "nothing was changed") {
				t.Fatalf("%v\n%s", err, f.out.String())
			}
			if _, err := os.Stat(filepath.Dir(f.dropIn())); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the drop-in directory was created: %v", err)
			}
			f.wantEvents()
		})
	}
}

// All checks pass: the drop-in is written, systemd reloaded, the effective set confirmed, then the drain probe, then
// the restart, in that order.
func TestCatalogLauncherFlipInstallsReloadsVerifiesThenRestartsAfterTheProbe(t *testing.T) {
	f := newFlipRun(t)
	f.afterRestart = capsNone
	if err := f.flip(false, false); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	f.wantEvents("daemon-reload (drop-in present)", "show CapabilityBoundingSet", "drain probe", "try-restart "+runnerUnit)
	data, err := os.ReadFile(f.dropIn())
	if err != nil || string(data) != catalogLauncherDropInText {
		t.Fatalf("drop-in %q %v", data, err)
	}
	if st, _ := os.Stat(f.dropIn()); st.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", st.Mode())
	}
	out := f.out.String()
	for _, want := range []string{"[PASS] launcher", "[PASS] ReadWritePaths", "[PASS] catalog", "[PASS] runner.json", "installed ", "restarted with the new capability set"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "[PASS] runner.json") > strings.Index(out, "installed ") || strings.Contains(out, "warning") {
		t.Fatalf("output:\n%s", out)
	}
}

// After the restart the new main process is read: a runner that still holds CAP_SETUID (or cannot be read) is not
// reported as switched.
func TestCatalogLauncherFlipWarnsWhenTheRestartedRunnerStillHoldsSetuid(t *testing.T) {
	for name, after := range map[string]string{"still holds CAP_SETUID": capsShipped, "unreadable": ""} {
		t.Run(name, func(t *testing.T) {
			f := newFlipRun(t)
			f.afterRestart = after
			if err := f.flip(false, false); err != nil {
				t.Fatal(err)
			}
			if out := f.out.String(); strings.Contains(out, "restarted with the new capability set") || !strings.Contains(out, "warning: "+runnerUnit+" was restarted") {
				t.Fatalf("output:\n%s", out)
			}
		})
	}
}

// A re-run whose checks fail after an earlier switch says that the earlier drop-in is still in place.
func TestCatalogLauncherFlipFailureAfterAnEarlierSwitchNamesTheDropIn(t *testing.T) {
	f := newFlipRun(t)
	if err := f.flip(false, true); err != nil {
		t.Fatal(err)
	}
	f.override("/srv/data", dropInDir+"rw.conf")
	err := f.flip(false, false)
	if out := f.out.String(); err == nil || strings.Contains(out, "keeps its capabilities") || !strings.Contains(out, "still installed") || !strings.Contains(out, "--undo") {
		t.Fatalf("%v\n%s", err, out)
	}
	f.wantEvents()
	if _, err := os.Stat(f.dropIn()); err != nil {
		t.Fatal("the earlier drop-in must stay")
	}
}

// Running it again changes nothing: no rewrite, no reload, and no restart once the running runner has lost
// CAP_SETUID. A switch whose restart is still pending (the runner still holds it) completes the restart.
func TestCatalogLauncherFlipIsIdempotent(t *testing.T) {
	f := newFlipRun(t)
	if err := f.flip(false, false); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(f.dropIn())
	f.runningProcess(capsNone)
	if err := f.flip(false, false); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	f.wantEvents("show CapabilityBoundingSet")
	if after, _ := os.Stat(f.dropIn()); !after.ModTime().Equal(before.ModTime()) || !os.SameFile(before, after) {
		t.Fatal("the identical drop-in was rewritten")
	}
	if !strings.Contains(f.out.String(), "already installed") || !strings.Contains(f.out.String(), "no restart needed") {
		t.Fatalf("output:\n%s", f.out.String())
	}

	// Pending restart (the runner still runs with the shipped set): probe, then restart; no reload.
	f.runningProcess(capsShipped)
	f.afterRestart = capsNone
	if err := f.flip(false, false); err != nil {
		t.Fatal(err)
	}
	f.wantEvents("show CapabilityBoundingSet", "drain probe", "try-restart "+runnerUnit)

	// A drop-in that differs (an edit) is rewritten and reloaded.
	os.WriteFile(f.dropIn(), []byte("[Service]\n"), 0o644)
	f.runningProcess(capsNone)
	if err := f.flip(false, false); err != nil {
		t.Fatal(err)
	}
	f.wantEvents("daemon-reload (drop-in present)", "show CapabilityBoundingSet")
	if data, _ := os.ReadFile(f.dropIn()); string(data) != catalogLauncherDropInText {
		t.Fatalf("not restored: %q", data)
	}

	// systemd still holds an older version (an earlier reload failed): reload again.
	f.setProp("NeedDaemonReload "+runnerUnit, "yes")
	if err := f.flip(false, false); err != nil {
		t.Fatal(err)
	}
	f.wantEvents("daemon-reload (drop-in present)", "show CapabilityBoundingSet")
}

// Attempts in flight: the drop-in stays (it takes effect at the next start), the runner is not restarted, and the
// status says why (4, or 5 for a runner that cannot drain).
func TestCatalogLauncherFlipDoesNotRestartWithAttemptsInFlight(t *testing.T) {
	f := newFlipRun(t)
	f.inFlight()
	err := f.flip(false, false)
	if !errors.Is(err, errDrainPending) || exitStatus(err) != exitDrainPending {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	f.wantEvents("daemon-reload (drop-in present)", "show CapabilityBoundingSet", "drain probe")
	if _, err := os.Stat(f.dropIn()); err != nil {
		t.Fatal("the drop-in must stay")
	}
	if !strings.Contains(f.out.String(), "NOT restarted") || !strings.Contains(f.out.String(), "drain --wait") {
		t.Fatalf("output:\n%s", f.out.String())
	}

	f.runnerOld = true
	err = f.flip(false, false)
	if !errors.Is(err, errDrainUnsupported) || exitStatus(err) != exitDrainUnsupported {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	for _, e := range f.events {
		if strings.HasPrefix(e, "try-restart") {
			t.Fatalf("restarted: %q", f.events)
		}
	}
}

// A stopped runner and --no-restart: the drop-in and the reload only; no probe, no restart.
func TestCatalogLauncherFlipWithoutARunningRunnerOrWithNoRestart(t *testing.T) {
	f := newFlipRun(t)
	f.setProp("ActiveState "+runnerUnit, "inactive")
	if err := f.flip(false, false); err != nil {
		t.Fatal(err)
	}
	f.wantEvents("daemon-reload (drop-in present)", "show CapabilityBoundingSet")
	if !strings.Contains(f.out.String(), "not running") {
		t.Fatalf("output:\n%s", f.out.String())
	}

	g := newFlipRun(t)
	if err := g.flip(false, true); err != nil {
		t.Fatal(err)
	}
	g.wantEvents("daemon-reload (drop-in present)", "show CapabilityBoundingSet")
	if !strings.Contains(g.out.String(), "--no-restart") {
		t.Fatalf("output:\n%s", g.out.String())
	}
}

// A drop-in sorted later that adds CAP_SETUID back defeats the switch: setup takes its own drop-in back and fails.
// So does a reload that fails, and a bounding set that cannot be read.
func TestCatalogLauncherFlipTakesTheDropInBackWhenItDoesNotTakeEffect(t *testing.T) {
	f := newFlipRun(t)
	f.setProp("CapabilityBoundingSet "+runnerUnit, "cap_kill cap_setgid cap_setuid")
	err := f.flip(false, false)
	if err == nil || !strings.Contains(err.Error(), "did not take effect") || !strings.Contains(f.out.String(), "still holds CAP_SETUID") {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	f.wantEvents("daemon-reload (drop-in present)", "show CapabilityBoundingSet", "daemon-reload (drop-in absent)")
	if _, err := os.Stat(f.dropIn()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the drop-in must be removed again")
	}

	g := newFlipRun(t)
	g.fail["daemon-reload"] = errors.New("reload failed")
	if err := g.flip(false, false); err == nil {
		t.Fatal("a failed reload must fail the switch")
	}
	g.wantEvents("daemon-reload (drop-in present)")
	if _, err := os.Stat(g.dropIn()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the drop-in must be removed after a failed reload")
	}
}

func TestCatalogLauncherFlipRefusesAnUntrustedStateDirectory(t *testing.T) {
	f := newFlipRun(t)
	f.stateDirErr = errors.New("group-writable")
	if err := f.flip(false, false); err == nil || !strings.Contains(err.Error(), "state directory") {
		t.Fatalf("%v", err)
	}
	f.wantEvents("daemon-reload (drop-in present)", "show CapabilityBoundingSet", "drain probe")
}

// --undo removes the drop-in, reloads, and restarts through the probe; again it changes nothing. It runs no check.
func TestCatalogLauncherUndo(t *testing.T) {
	allowInProcessForTest(t)
	f := newFlipRun(t)
	if err := f.flip(false, false); err != nil {
		t.Fatal(err)
	}
	f.setProp("CapabilityBoundingSet "+runnerUnit, "cap_kill cap_setgid cap_setuid") // the shipped unit again
	f.runningProcess(capsNone)
	f.afterRestart = capsShipped
	if err := f.flip(true, false); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	f.wantEvents("daemon-reload (drop-in absent)", "show CapabilityBoundingSet", "drain probe", "try-restart "+runnerUnit)
	if _, err := os.Stat(f.dropIn()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the drop-in is still there")
	}
	if strings.Contains(f.out.String(), "[PASS]") || strings.Contains(f.out.String(), "[FAIL]") || !strings.Contains(f.out.String(), "restarted with the new capability set") {
		t.Fatalf("undo output:\n%s", f.out.String())
	}

	// Again, with the runner back on the shipped set: nothing happens.
	f.runningProcess(capsShipped)
	if err := f.flip(true, false); err != nil {
		t.Fatal(err)
	}
	f.wantEvents("show CapabilityBoundingSet")
	if !strings.Contains(f.out.String(), "not installed") {
		t.Fatalf("output:\n%s", f.out.String())
	}

	// Undo works even when the checks would fail now (the point of a rollback), with attempts in flight it does not
	// restart, and runner.json's launcher model is named.
	g := newFlipRun(t)
	if err := g.flip(false, true); err != nil {
		t.Fatal(err)
	}
	g.override("/srv/data", dropInDir+"rw.conf")
	g.cfg.Execution.CatalogExec = catalogExecLauncher
	g.setProp("CapabilityBoundingSet "+runnerUnit, "cap_kill cap_setgid cap_setuid")
	g.inFlight()
	if err := g.flip(true, false); !errors.Is(err, errDrainPending) {
		t.Fatalf("%v\n%s", err, g.out.String())
	}
	g.wantEvents("daemon-reload (drop-in absent)", "show CapabilityBoundingSet", "drain probe")
	if !strings.Contains(g.out.String(), "keeps the launcher model") {
		t.Fatalf("output:\n%s", g.out.String())
	}
}

// After the switch, plain setup refuses a runner.json that pins in_process: the runner would refuse to start (status
// 8), and a failing setup keeps packaging/postinst from restarting it.
func TestSetupRefusesInProcessAfterTheSwitch(t *testing.T) {
	f := newFlipRun(t)
	if err := f.flip(false, true); err != nil {
		t.Fatal(err)
	}
	pinned := f.cfg
	pinned.Execution.CatalogExec = catalogExecInProcess
	f.calls = nil
	if err := runSetup(pinned, shippedConfigPath, f.setupRun.deps(), &f.out); err == nil || !strings.Contains(err.Error(), "--undo") {
		t.Fatalf("%v", err)
	}
	f.wantCalls()
	// Unset catalog_exec is fine.
	if err := runSetup(f.cfg, shippedConfigPath, f.setupRun.deps(), &f.out); err != nil {
		t.Fatal(err)
	}
}

func TestBoundingSetHoldsSetuid(t *testing.T) {
	for value, want := range map[string]bool{
		"":                                      false,
		"\n":                                    false,
		"CapabilityBoundingSet=":                false,
		"cap_kill cap_setgid cap_setuid\n":      true,
		"CapabilityBoundingSet=cap_setuid":      true,
		"cap_setgid cap_kill":                   false,
		"cap_chown cap_dac_override cap_fowner": false,
		// Fail closed: not empty, but no capability name: unknown, so it counts as still holding.
		"0xffffffffff":            true,
		"CapabilityBoundingSet=~": true,
		"unknown":                 true,
	} {
		if got := boundingSetHoldsSetuid(value); got != want {
			t.Errorf("%q: %v, want %v", value, got, want)
		}
	}
}

// Plain setup warns about User=/Group= on the runner unit (systemd 255 drops CAP_SETUID), and fails when runner.json
// pins in_process with it, naming that cause rather than the drop-in.
func TestSetupNamesTheSystemd255CauseForUserOnTheRunnerUnit(t *testing.T) {
	f := newFlipRun(t)
	f.setProp("User "+runnerUnit, "root")
	f.out.Reset()
	if err := runSetup(f.cfg, shippedConfigPath, f.setupRun.deps(), &f.out); err != nil {
		t.Fatal(err)
	}
	if out := f.out.String(); !strings.Contains(out, "warning: "+runnerUnit+" sets User=root") || !strings.Contains(out, "systemd 255") {
		t.Fatalf("output:\n%s", out)
	}
	pinned := f.cfg
	pinned.Execution.CatalogExec = catalogExecInProcess
	f.calls = nil
	err := runSetup(pinned, shippedConfigPath, f.setupRun.deps(), &f.out)
	if err == nil || !strings.Contains(err.Error(), "User=root") || !strings.Contains(err.Error(), "remove User=/Group=") || strings.Contains(err.Error(), "--undo") {
		t.Fatalf("%v", err)
	}
	f.wantCalls()
	// Without User= nothing is said (the Phase 3 refusal of in_process has its own tests).
	allowInProcessForTest(t)
	g := newFlipRun(t)
	g.out.Reset()
	if err := runSetup(pinned, shippedConfigPath, g.setupRun.deps(), &g.out); err != nil || strings.Contains(g.out.String(), "User=") {
		t.Fatalf("%v\n%s", err, g.out.String())
	}
}

// 3D: --undo restarts the runner with CAP_SETUID back, which this release refuses under systemd for a runner with entries.
func TestCatalogLauncherUndoRefusedWhereItWouldRestartIntoTheRefusal(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare   func(f *flipRun)
		noRestart bool
		refuse    bool
	}{
		"entries, restart":      {func(f *flipRun) { f.cfg.Tasks = []task{catalogTask("a")} }, false, true},
		"entries, --no-restart": {func(f *flipRun) { f.cfg.Tasks = []task{catalogTask("a")} }, true, false},
		"entries, launcher pinned": {func(f *flipRun) {
			f.cfg.Tasks = []task{catalogTask("a")}
			f.cfg.Execution.CatalogExec = catalogExecLauncher
		}, false, false},
		"no entries": {func(f *flipRun) { f.cfg.Tasks = nil }, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlipRun(t)
			if err := f.flip(false, true); err != nil {
				t.Fatal(err)
			}
			tc.prepare(f)
			err := f.flip(true, tc.noRestart)
			if tc.refuse != (err != nil) {
				t.Fatalf("refuse %v err %v", tc.refuse, err)
			}
			if tc.refuse && !fileExists(f.dropIn()) {
				t.Fatal("the drop-in was removed although the undo was refused")
			}
		})
	}
}

// A container keeps in_process, so `--undo` (whose restart brings CAP_SETUID back) is allowed there even with entries and
// no pin.
func TestCatalogLauncherUndoAllowedOnAContainer(t *testing.T) {
	f := newFlipRun(t)
	if err := f.flip(false, true); err != nil {
		t.Fatal(err)
	}
	f.cfg.Tasks = []task{catalogTask("a")}
	f.cfg.Execution.CatalogExec = ""
	d := f.deps()
	base := d.readFile
	d.readFile = func(p string) ([]byte, error) {
		if p == "/run/systemd/container" {
			return []byte("lxc\n"), nil
		}
		return base(p)
	}
	f.out.Reset()
	if err := runCatalogLauncherFlip(context.Background(), f.cfg, shippedConfigPath, true, false, d, &f.out); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if fileExists(f.dropIn()) {
		t.Fatal("the drop-in is still there")
	}
}
