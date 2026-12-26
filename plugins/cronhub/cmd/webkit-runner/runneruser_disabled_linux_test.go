package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// N2 of the review: a rollback of Phase 3 sticks across package upgrades.

// ---- N2: the rollback sticks

func (r *ruRun) disabledMarker() string { return r.path("runner-user.disabled") }

func TestRunnerUserUndoLeavesTheDisabledMarkerAndTheSwitchRemovesIt(t *testing.T) {
	r := newRURun(t)
	r.installAll(t)
	if fileExists(r.disabledMarker()) {
		t.Fatal("marker present after the switch")
	}
	r.startUID = "0"
	if err := r.switchTo(true, false); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	data, err := os.ReadFile(r.disabledMarker())
	if err != nil || string(data) != runnerUserDisabledText {
		t.Fatalf("marker %v %q", err, data)
	}
	if st, _ := os.Lstat(r.disabledMarker()); st.Mode().Perm() != 0o644 || !st.Mode().IsRegular() {
		t.Fatalf("mode %v", st.Mode())
	}
	if !strings.Contains(r.out.String(), "recorded the rollback") {
		t.Fatalf("output:\n%s", r.out.String())
	}
	// --check says so and changes nothing.
	if err := r.check(); err != nil || !strings.Contains(r.out.String(), "runner-user.disabled") || !fileExists(r.disabledMarker()) {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	// A second undo keeps it. The explicit switch removes it, only after it has installed the drop-in.
	r.setProp("ActiveState "+runnerUnit, "inactive")
	if err := r.switchTo(true, false); err != nil || !fileExists(r.disabledMarker()) {
		t.Fatalf("second undo: %v", err)
	}
	r.mainUID = fmt.Sprint(r.uid)
	if err := r.switchTo(false, false); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	if fileExists(r.disabledMarker()) || !fileExists(r.userDrop()) || !strings.Contains(r.out.String(), "removed "+r.disabledMarker()) {
		t.Fatalf("marker %v drop-in %v\n%s", fileExists(r.disabledMarker()), fileExists(r.userDrop()), r.out.String())
	}
}

// A switch whose checks fail keeps the marker (the operator's rollback is not undone by a failed attempt).
func TestRunnerUserFailedSwitchKeepsTheDisabledMarker(t *testing.T) {
	r := newRURun(t)
	if err := os.WriteFile(r.disabledMarker(), []byte(runnerUserDisabledText), 0o644); err != nil {
		t.Fatal(err)
	}
	r.probeErr = errors.New("unreadable")
	if err := r.switchTo(false, false); err == nil || !fileExists(r.disabledMarker()) {
		t.Fatalf("%v", err)
	}
}

// Nothing is written when the undo stops early (attempts in flight), and an undo whose marker cannot be written fails
// before it removes anything.
func TestRunnerUserUndoMarkerEdgeCases(t *testing.T) {
	r := newRURun(t)
	r.installAll(t)
	d := r.deps()
	d.stateDirOK = func(string) error { return nil }
	r.inFlight()
	r.out.Reset()
	if err := runRunnerUserFlip(context.Background(), r.cfg, shippedConfigPath, true, false, d, &r.out); !errors.Is(err, errDrainPending) || fileExists(r.disabledMarker()) {
		t.Fatalf("%v", err)
	}
	r = newRURun(t)
	r.installAll(t)
	d = r.deps()
	d.runnerUserDisabled = filepath.Join(r.dir, "no-such-dir", "runner-user.disabled")
	r.startUID = "0"
	r.out.Reset()
	if err := runRunnerUserFlip(context.Background(), r.cfg, shippedConfigPath, true, false, d, &r.out); err == nil || !fileExists(r.userDrop()) {
		t.Fatalf("%v: the drop-in must stay when the marker cannot be written", err)
	}
}

// undo -> package upgrade: the marker that undo wrote keeps postinst on Phase 2, and the explicit switch lets it go again.
func TestUndoThenUpgradeStaysOnPhase2UntilTheSwitchIsRunAgain(t *testing.T) {
	ru := newRURun(t)
	ru.installAll(t)
	ru.startUID = "0"
	if err := ru.switchTo(true, false); err != nil {
		t.Fatal(err)
	}
	marker, err := os.ReadFile(ru.disabledMarker())
	if err != nil {
		t.Fatal(err)
	}

	r := phase3Run(t)
	if err := os.WriteFile(r.disabled, marker, 0o644); err != nil {
		t.Fatal(err)
	}
	rc, calls, stderr := r.run()
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v stderr %s", rc, calls, stderr)
	}
	for _, c := range calls {
		if strings.Contains(c, "--runner-user") || strings.Contains(c, "useradd") {
			t.Fatalf("Phase 3 ran after an undo: %v", calls)
		}
	}
	if !strings.Contains(stderr, "rolled Phase 3 back") || !strings.Contains(stderr, "setup --runner-user --config") {
		t.Fatalf("stderr %q", stderr)
	}

	// The explicit switch removed the marker: the next upgrade flips again.
	ru.mainUID = fmt.Sprint(ru.uid)
	if err := ru.switchTo(false, false); err != nil {
		t.Fatal(err)
	}
	if fileExists(ru.disabledMarker()) {
		t.Fatal("marker still there")
	}
	if err := os.Remove(r.disabled); err != nil {
		t.Fatal(err)
	}
	first := len(calls)
	rc, calls, stderr = r.run()
	calls = calls[first:] // the log of the first run is still in the file
	want = []string{cReload, cSetup, cLaunch, cFlip, cGroupAdd, cUserAdd, cUserFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v stderr %s", rc, calls, stderr)
	}
}

// Whatever sits at the marker path counts (a link, a directory): it only ever holds Phase 3 back.
func TestPostinstDisabledMarkerOfAnyKindHoldsPhase3Back(t *testing.T) {
	for name, make := range map[string]func(path string){
		"empty file":    func(p string) { _ = os.WriteFile(p, nil, 0o644) },
		"directory":     func(p string) { _ = os.Mkdir(p, 0o755) },
		"dangling link": func(p string) { _ = os.Symlink(filepath.Join(filepath.Dir(p), "nowhere"), p) },
	} {
		t.Run(name, func(t *testing.T) {
			r := phase3Run(t)
			make(r.disabled)
			rc, calls, _ := r.run()
			if rc != 0 || countCalls(calls, "runner setup --runner-user") != 0 {
				t.Fatalf("rc %d calls %v", rc, calls)
			}
		})
	}
}
