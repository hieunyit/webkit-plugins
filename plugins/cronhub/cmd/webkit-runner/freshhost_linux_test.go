package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// B1 and F2 of the Phase 3 VM lab and the review: a fresh host, and a Phase 1 host that goes straight to the Phase 3 tree.

// freshHost is a Phase 1 style host: catalog entries, no launcher units, no Phase 2 drop-in, and a runner unit that still holds
// CAP_SETUID until the Phase 2 drop-in exists (what systemd would show).
func freshHost(t *testing.T) (*flipRun, setupDeps) {
	t.Helper()
	f := newFlipRun(t)
	for _, u := range []string{launcherSocketUnit, launcherServiceUnit} {
		if err := os.Remove(f.path(u)); err != nil {
			t.Fatal(err)
		}
	}
	d := f.deps()
	show := d.show
	d.show = func(property, unit string) (string, error) {
		if property == "CapabilityBoundingSet" && unit == runnerUnit {
			f.events = append(f.events, "show "+property)
			if !fileExists(f.dropIn()) {
				return "cap_setuid cap_setgid cap_kill\n", nil
			}
			return "\n", nil
		}
		return show(property, unit)
	}
	return f, d
}

// B1/F2: `setup` installs the launcher units and only then refuses; `setup --catalog-launcher` then works, and the runner
// that starts afterwards selects the launcher model. Before the fix each command sent the operator to the other.
func TestFreshHostSetupThenCatalogLauncherThenTheRunnerStartsInLauncherMode(t *testing.T) {
	f, d := freshHost(t)
	// 1. Plain setup: refused, units installed, nothing restarted.
	err := runSetup(f.cfg, shippedConfigPath, d, &f.out)
	if !errors.Is(err, errSetupInProcessRefusal) || exitStatus(err) != exitSetupNeedsLauncherSwitch {
		t.Fatalf("setup: %v", err)
	}
	if !strings.Contains(err.Error(), "setup --catalog-launcher") {
		t.Fatalf("the refusal must name the command that works: %v", err)
	}
	for unit, text := range map[string]string{launcherSocketUnit: launcherSocketText, launcherServiceUnit: launcherServiceText} {
		if data, rerr := os.ReadFile(f.path(unit)); rerr != nil || string(data) != text {
			t.Fatalf("%s: %v", unit, rerr)
		}
	}
	for _, e := range f.events {
		if strings.Contains(e, "restart") {
			t.Fatalf("setup restarted something: %q", f.events)
		}
	}
	// 2. The switch: its first check (the launcher units) now passes. Not restarting the runner here is postinst's step 3.
	f.out.Reset()
	f.events = nil
	if err := runCatalogLauncherFlip(context.Background(), f.cfg, shippedConfigPath, false, true, d, &f.out); err != nil {
		t.Fatalf("--catalog-launcher: %v\n%s", err, f.out.String())
	}
	if !strings.Contains(f.out.String(), "[PASS] launcher") || !fileExists(f.dropIn()) {
		t.Fatalf("output:\n%s", f.out.String())
	}
	// 3. Plain setup is no longer refused (the unit's bounding set is empty), and a second run changes nothing.
	f.out.Reset()
	f.events = nil
	if err := runSetup(f.cfg, shippedConfigPath, d, &f.out); err != nil {
		t.Fatalf("setup after the switch: %v", err)
	}
	if reload := strings.Join(f.events, "|"); strings.Contains(reload, "daemon-reload") {
		t.Fatalf("the second setup reloaded systemd: %q", f.events)
	}
	// 4. The runner that starts with that unit has no CAP_SETUID and selects the launcher model.
	model, _, _, err := resolveCatalogModel(f.cfg.Execution, func() (procCaps, error) { return procCaps{}, nil })
	if err != nil || model != catalogExecLauncher {
		t.Fatalf("model %q %v", model, err)
	}
}

// The refusal itself stays: with the units installed but the switch not made, plain setup still fails (so postinst does not
// restart into exit status 8), and again it changes nothing more.
func TestFreshHostSetupRefusesAgainUntilTheSwitchIsMade(t *testing.T) {
	f, d := freshHost(t)
	for i := range 2 {
		f.events = nil
		if err := runSetup(f.cfg, shippedConfigPath, d, &f.out); !errors.Is(err, errSetupInProcessRefusal) {
			t.Fatalf("run %d: %v", i, err)
		}
		if i == 1 && strings.Contains(strings.Join(f.events, "|"), "daemon-reload") {
			t.Fatalf("the identical units were reloaded again: %q", f.events)
		}
	}
}

// A refusal whose units cannot be installed says both.
func TestRefusalWithAFailingUnitInstallNamesBoth(t *testing.T) {
	f, d := freshHost(t)
	f.fail["daemon-reload"] = errors.New("no bus")
	err := runSetup(f.cfg, shippedConfigPath, d, &f.out)
	// Not the refusal's status: postinst must not go on to the flip as if the units were there.
	if err == nil || errors.Is(err, errSetupInProcessRefusal) || exitStatus(err) != 1 || !strings.Contains(err.Error(), "install the task launcher units") ||
		!strings.Contains(err.Error(), "in-process") {
		t.Fatalf("%v (exit %d)", err, exitStatus(err))
	}
}

// postinst reads the status through a literal; it must equal the Go constant.
func TestPostinstReadsTheRefusalExitStatusOfSetup(t *testing.T) {
	data, err := os.ReadFile("packaging/postinst")
	if err != nil {
		t.Fatal(err)
	}
	if want := "setup_needs_switch_rc=" + fmt.Sprint(exitSetupNeedsLauncherSwitch) + "\n"; !strings.Contains(string(data), want) {
		t.Fatalf("postinst lacks %q", want)
	}
}

// ---- the postinst of a Phase 1 host that goes straight to the Phase 3 tree (F2)

// setup exits with the refusal status: the install goes on through 2b, which switches the host (Phase 2 only in this run:
// one phase per release), and the runner is restarted once, through the drain probe.
func TestPostinstPhase1HostGoesThroughTheFlipInsteadOfFailing(t *testing.T) {
	r := newPostinstRun(t, true)
	rc, calls, stderr := r.run("STUB_SETUP_RC=9")
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls\n%s\nstderr %s", rc, strings.Join(calls, "\n"), stderr)
	}
	if !strings.Contains(stderr, "step 2b switches this host") || !strings.Contains(stderr, "Phase 3 follows at the next upgrade") {
		t.Fatalf("stderr %q", stderr)
	}
}

// If 2b does not switch the host (a failed check, or a skip), nothing is restarted: the install fails as it did before
// setup learned to install the units first, with the reason.
func TestPostinstPhase1HostWhoseFlipDoesNotHappenFailsBeforeAnyRestart(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(r *postinstRun)
		env     []string
		want    []string
	}{
		"the flip fails":            {nil, []string{"STUB_SETUP_RC=9", "STUB_FLIP_RC=1"}, []string{cReload, cSetup, cLaunch, cFlip, cActive}},
		"unsupported distribution":  {func(r *postinstRun) { r.setDistro("fedora", "40") }, []string{"STUB_SETUP_RC=9"}, []string{cReload, cSetup, cLaunch, cActive}},
		"in_process pinned by hand": {func(r *postinstRun) { r.setConfig(`{"execution": {"catalog_exec": "in_process"}}`) }, []string{"STUB_SETUP_RC=9"}, []string{cReload, cSetup, cLaunch, cActive}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPostinstRun(t, true)
			if tc.prepare != nil {
				tc.prepare(r)
			}
			rc, calls, stderr := r.run(tc.env...)
			if rc != 1 || !reflect.DeepEqual(calls, tc.want) {
				t.Fatalf("rc %d calls\n%s\nstderr %s", rc, strings.Join(calls, "\n"), stderr)
			}
			if !strings.Contains(stderr, "refused the in-process catalog model") || !strings.Contains(stderr, "NOT restarted") {
				t.Fatalf("stderr %q", stderr)
			}
			// B1: the remedy must work. Plain `setup` would exit 9 again, so it is not offered; the switch by hand is.
			if !strings.Contains(stderr, "setup --catalog-launcher --check --config") || !strings.Contains(stderr, "setup --catalog-launcher --config") ||
				strings.Contains(stderr, "&& systemctl try-restart") || strings.Contains(stderr, "run this script again, or") {
				t.Fatalf("remedy of the refused host: %q", stderr)
			}
		})
	}
	// Any other failure of setup is still the old failure, at once.
	r := newPostinstRun(t, true)
	rc, calls, stderr := r.run("STUB_SETUP_RC=1")
	if rc != 1 || !reflect.DeepEqual(calls, []string{cReload, cSetup, cActive}) || !strings.Contains(stderr, "failed (see above)") ||
		!strings.Contains(stderr, "setup --config runner.json && systemctl try-restart cronhub-task-launcher.service") {
		t.Fatalf("rc %d calls %v stderr %s", rc, calls, stderr)
	}
}
