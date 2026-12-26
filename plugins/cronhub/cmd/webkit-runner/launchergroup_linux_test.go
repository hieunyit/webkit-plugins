package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// F1 of the Phase 3 VM lab: hidepid with a gid exemption (the launcher's group drop-in and the runner's hint).

// ---- F1: the launcher joins the runner's group

func TestLauncherRunnerGroupDropInText(t *testing.T) {
	path := filepath.Join(t.TempDir(), launcherRunnerGroupDropIn)
	if err := os.WriteFile(path, []byte(launcherRunnerGroupDropInText), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := serviceSettings(t, path)
	if !reflect.DeepEqual(settings["SupplementaryGroups"], []string{runnerUserName}) || len(settings) != 1 {
		t.Fatalf("settings %q", settings)
	}
	// Never in the base unit: before Phase 3 the group does not exist and systemd would fail the unit.
	for _, text := range []string{launcherServiceText, launcherSocketText, launcherSocketTextRunnerGroup} {
		if strings.Contains(text, "SupplementaryGroups") {
			t.Fatal("the base launcher units must not name the runner group")
		}
	}
	data, _ := os.ReadFile("packaging/cronhub-task-launcher.service")
	if strings.Contains(string(data), "SupplementaryGroups") {
		t.Fatal("packaging/cronhub-task-launcher.service must not name the runner group")
	}
	if got := launcherRunnerGroupDropInPath("/etc/systemd/system"); got != "/etc/systemd/system/cronhub-task-launcher.service.d/20-runner-group.conf" {
		t.Fatalf("path %s", got)
	}
}

func (r *ruRun) launcherDrop() string { return launcherRunnerGroupDropInPath(r.dir) }

func TestRunnerUserSwitchInstallsTheLauncherGroupDropIn(t *testing.T) {
	r := newRURun(t)
	if fileExists(r.launcherDrop()) {
		t.Fatal("present before the switch")
	}
	r.installAll(t)
	data, err := os.ReadFile(r.launcherDrop())
	if err != nil || string(data) != launcherRunnerGroupDropInText {
		t.Fatalf("%v %q", err, data)
	}
	if st, _ := os.Stat(r.launcherDrop()); st.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", st.Mode())
	}
	// It is installed before the runner changes, and the launcher (which only reads the group at its start) is restarted.
	joined := strings.Join(r.events, "|")
	if !strings.Contains(joined, "try-restart "+launcherServiceUnit) || strings.Index(joined, "try-restart "+launcherServiceUnit) > strings.Index(joined, "daemon-reload (drop-in present)") {
		t.Fatalf("events %q", r.events)
	}
	// A second run rewrites and restarts nothing.
	before, _ := os.Stat(r.launcherDrop())
	r.events = nil
	if err := r.switchTo(false, false); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(r.launcherDrop())
	if !os.SameFile(before, after) || strings.Contains(strings.Join(r.events, "|"), "try-restart "+launcherServiceUnit) {
		t.Fatalf("second run: events %q", r.events)
	}
}

// A failed check changes nothing, the launcher drop-in included; a failed step takes it back.
func TestRunnerUserSwitchLauncherDropInIsNotLeftByAFailure(t *testing.T) {
	r := newRURun(t)
	r.probeErr = errors.New("unreadable")
	_ = r.switchTo(false, false)
	if fileExists(r.launcherDrop()) {
		t.Fatal("written although a check failed")
	}
	r = newRURun(t)
	r.effective["User"] = "root"
	if err := r.switchTo(false, false); err == nil {
		t.Fatal("expected failure")
	}
	if fileExists(r.launcherDrop()) || fileExists(filepath.Dir(r.launcherDrop())) && dirNotEmpty(filepath.Dir(r.launcherDrop())) {
		t.Fatal("the launcher drop-in was not taken back")
	}
	if last := r.events[len(r.events)-1]; last != "try-restart "+launcherServiceUnit {
		t.Fatalf("the launcher was not restarted without the group: %q", r.events)
	}
}

func dirNotEmpty(dir string) bool {
	e, _ := os.ReadDir(dir)
	return len(e) > 0
}

func TestRunnerUserUndoRemovesTheLauncherGroupDropIn(t *testing.T) {
	r := newRURun(t)
	r.installAll(t)
	r.startUID = "0"
	if err := r.switchTo(true, false); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	if fileExists(r.launcherDrop()) || fileExists(filepath.Dir(r.launcherDrop())) {
		t.Fatal("the launcher drop-in (or its directory) is still there")
	}
	if !strings.Contains(strings.Join(r.events, "|"), "try-restart "+launcherServiceUnit) {
		t.Fatalf("events %q", r.events)
	}
}

// With --no-restart and a running runner the runner is still the user: its launcher keeps the group (like the socket), and
// plain setup removes the leftover once the Phase 3 drop-in is gone.
func TestRunnerUserUndoNoRestartLeavesTheLauncherGroupUntilSetup(t *testing.T) {
	r := newRURun(t)
	r.installAll(t)
	if err := r.switchTo(true, true); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	if !fileExists(r.launcherDrop()) || fileExists(r.userDrop()) {
		t.Fatal("the launcher drop-in must stay while the runner still runs as the user")
	}
	r.events, r.calls = nil, nil
	r.out.Reset()
	if err := runSetup(r.cfg, shippedConfigPath, r.deps(), &r.out); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	if fileExists(r.launcherDrop()) || !strings.Contains(r.out.String(), "removed "+r.launcherDrop()) {
		t.Fatalf("setup left the leftover:\n%s", r.out.String())
	}
	// A host that never had Phase 3 gets no such file from setup.
	f := newFlipRun(t)
	if err := runSetup(f.cfg, shippedConfigPath, f.deps(), &f.out); err != nil || fileExists(launcherRunnerGroupDropInPath(f.dir)) {
		t.Fatalf("%v", err)
	}
}

// The runner's side of F1: a peer_refused reply to the probe is logged once per streak, with the hint.
func TestRunnerLogsTheLauncherPeerRefusalOncePerStreak(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	l := &fakeLauncher{}
	refuse := true
	l.handle("list", func(launcherRequest) (launcherReply, error) {
		if refuse {
			return launcherReply{V: launcherSchema, Error: launcherErrPeer}, nil
		}
		return launcherReply{V: launcherSchema, OK: true}, nil
	})
	m := newManagedExec(l, nil)
	for range 3 {
		m.probe(context.Background())
	}
	got := buf.String()
	if n := strings.Count(got, "launcher_peer_refused:"); n != 1 {
		t.Fatalf("logged %d times:\n%s", n, got)
	}
	for _, want := range []string{"peer_refused", "hidepid", "gid=", "setup --runner-user", launcherRunnerGroupDropIn, "SupplementaryGroups=" + runnerUserName} {
		if !strings.Contains(got, want) {
			t.Fatalf("hint lacks %q:\n%s", want, got)
		}
	}
	if m.available.Load() || !strings.Contains(m.unavailableCause(), launcherErrPeer) {
		t.Fatalf("available %v cause %q", m.available.Load(), m.unavailableCause())
	}
	// Another reply (or success) ends the streak: a later refusal is logged again.
	refuse = false
	m.probe(context.Background())
	refuse = true
	m.probe(context.Background())
	if n := strings.Count(buf.String(), "launcher_peer_refused:"); n != 2 {
		t.Fatalf("after a success logged %d times", n)
	}
	// Other refusals do not name hidepid.
	buf.Reset()
	l2 := &fakeLauncher{}
	l2.handle("list", func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: launcherSchema, Error: launcherErrSystemd}, nil
	})
	newManagedExec(l2, nil).probe(context.Background())
	if strings.Contains(buf.String(), "launcher_peer_refused") {
		t.Fatalf("hint for another refusal:\n%s", buf.String())
	}
}
