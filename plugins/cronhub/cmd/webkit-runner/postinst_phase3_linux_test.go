package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Sub-PR 3D: the Phase 3 step of packaging/postinst (runner-privilege.md 3.5, OQ2). It runs after the Phase 2 flip and
// before the single drain probe and restart, creates the user, and is best effort like the Phase 2 flip.
const (
	cGroupAdd = "groupadd --system webkit-runner"
	cUserAdd  = "useradd --system --gid webkit-runner --no-create-home --home-dir /nonexistent --shell NOLOGIN webkit-runner"
	cAddGroup = "addgroup --system webkit-runner"
	cAddUser  = "adduser --system --ingroup webkit-runner --no-create-home --home /nonexistent --shell NOLOGIN webkit-runner"
	cUserFlip = "runner setup --runner-user --no-restart --config runner.json"
)

func phase3Run(t *testing.T) *postinstRun {
	t.Helper()
	r := newPostinstRun(t, true)
	r.phase2DropIn(true)
	return r
}

func countCalls(calls []string, prefix string) int {
	n := 0
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) || strings.HasPrefix(strings.TrimPrefix(c, "systemctl "), prefix) {
			n++
		}
	}
	return n
}

func TestPostinstPhase3OrderAndSingleRestart(t *testing.T) {
	r := phase3Run(t)
	rc, calls, stderr := r.run()
	want := []string{cReload, cSetup, cLaunch, cFlip, cGroupAdd, cUserAdd, cUserFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls\n%s\nwant\n%s\nstderr %s", rc, strings.Join(calls, "\n"), strings.Join(want, "\n"), stderr)
	}
	if n := countCalls(calls, "try-restart webkit-runner.service"); n != 1 {
		t.Fatalf("the runner must be restarted once, got %d", n)
	}
	if strings.Contains(stderr, "drop-in is installed") {
		t.Fatalf("next-start note printed although the runner was restarted: %q", stderr)
	}
}

// The user exists already (an earlier run, or the operator created it): nothing is created, and a second run is the same.
func TestPostinstPhase3UserCreationIsIdempotent(t *testing.T) {
	for name, tc := range map[string]struct {
		env  []string
		want []string
	}{
		"nothing exists":       {nil, []string{cGroupAdd, cUserAdd}},
		"group only":           {[]string{"STUB_GROUP_EXISTS=1"}, []string{cUserAdd}},
		"group and user":       {[]string{"STUB_GROUP_EXISTS=1", "STUB_USER_EXISTS=1"}, nil},
		"user without a group": {[]string{"STUB_USER_EXISTS=1"}, []string{cGroupAdd}},
	} {
		t.Run(name, func(t *testing.T) {
			r := phase3Run(t)
			rc, calls, stderr := r.run(tc.env...)
			want := append(append([]string{cReload, cSetup, cLaunch, cFlip}, tc.want...), cUserFlip, cActive, cDrain, cRestart)
			if rc != 0 || !reflect.DeepEqual(calls, want) {
				t.Fatalf("rc %d calls %v want %v stderr %s", rc, calls, want, stderr)
			}
		})
	}
}

// Debian's adduser and addgroup are used when the shadow tools are missing; useradd wins when both exist.
func TestPostinstPhase3ChoosesTheUserTool(t *testing.T) {
	r := phase3Run(t)
	r.removeTool("useradd", "groupadd")
	rc, calls, stderr := r.run()
	want := []string{cReload, cSetup, cLaunch, cFlip, cAddGroup, cAddUser, cUserFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("adduser: rc %d calls %v stderr %s", rc, calls, stderr)
	}
	// Mixed: useradd but no groupadd.
	r = phase3Run(t)
	r.removeTool("groupadd")
	_, calls, _ = r.run()
	if !reflect.DeepEqual(calls[4:6], []string{cAddGroup, cUserAdd}) {
		t.Fatalf("mixed: %v", calls)
	}
	// None: the flip is skipped with the reason, the install goes on, and setup --runner-user never runs.
	r = phase3Run(t)
	r.removeTool("useradd", "groupadd", "adduser", "addgroup")
	rc, calls, stderr = r.run()
	want = []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) || !strings.Contains(stderr, "could not create the user webkit-runner") || !strings.Contains(stderr, "stays on Phase 2") {
		t.Fatalf("none: rc %d calls %v stderr %q", rc, calls, stderr)
	}
}

func TestPostinstPhase3CreationFailureIsNotFatal(t *testing.T) {
	r := phase3Run(t)
	rc, calls, stderr := r.run("STUB_ADD_RC=1")
	want := []string{cReload, cSetup, cLaunch, cFlip, cGroupAdd, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
	if !strings.Contains(stderr, "could not create the user webkit-runner") {
		t.Fatalf("stderr %q", stderr)
	}
}

// A failed Phase 3 flip prints why, leaves the host on Phase 2 and does not fail the install. The restart is still one.
func TestPostinstPhase3FailedFlipDoesNotFailTheInstall(t *testing.T) {
	r := phase3Run(t)
	rc, calls, stderr := r.run("STUB_USER_FLIP_RC=1")
	want := []string{cReload, cSetup, cLaunch, cFlip, cGroupAdd, cUserAdd, cUserFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
	if !strings.Contains(stderr, "runner-user flip did not happen") || !strings.Contains(stderr, "stays on Phase 2") || !strings.Contains(stderr, "--check") {
		t.Fatalf("stderr %q", stderr)
	}
	// A failed Phase 2 flip does not stop the Phase 3 attempt by itself: its own gate (the drop-in) decides.
	r = phase3Run(t)
	rc, calls, _ = r.run("STUB_FLIP_RC=1")
	if rc != 0 || countCalls(calls, "runner setup --runner-user") != 1 {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
}

// Every gate stops the Phase 3 step before the user is created. flip says whether the Phase 2 flip still runs.
func TestPostinstPhase3Gates(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(r *postinstRun)
		env     []string
		flip    bool
		wanted  string
	}{
		"Phase 2 drop-in absent":       {func(r *postinstRun) { r.phase2DropIn(false) }, []string{"STUB_FLIP_RC=1"}, true, "Phase 2 drop-in 10-catalog-launcher.conf is not installed"},
		"catalog_exec in_process":      {func(r *postinstRun) { r.setConfig(`{"execution": {"catalog_exec" :  "in_process"}}`) }, nil, false, "operator opt-out"},
		"container by setup marker":    {func(r *postinstRun) { r.setContainerMarker("lxc", testMachineID) }, nil, false, "container"},
		"docker image by setup marker": {func(r *postinstRun) { r.setContainerMarker("docker", testMachineID) }, nil, false, "container"},
		"unsupported distro":           {func(r *postinstRun) { r.setDistro("ubuntu", "18.04") }, nil, false, "ubuntu:18.04 is not in the list"},
		"unsupported distro id":        {func(r *postinstRun) { r.setDistro("fedora", "40") }, nil, false, "fedora:40"},
		"rocky 10":                     {func(r *postinstRun) { r.setDistro("rocky", "10.0") }, nil, false, "rocky:10.0"},
		"systemd older than 239":       {nil, []string{"STUB_SDVER=237"}, false, "older than 239"},
		"systemd version unreadable":   {nil, []string{"STUB_SDVER=abc"}, false, "cannot read the systemd version"},
	} {
		t.Run(name, func(t *testing.T) {
			r := phase3Run(t)
			if tc.prepare != nil {
				tc.prepare(r)
			}
			rc, calls, stderr := r.run(tc.env...)
			want := []string{cReload, cSetup, cLaunch}
			if tc.flip {
				want = append(want, cFlip)
			}
			want = append(want, cActive, cDrain, cRestart)
			if rc != 0 || !reflect.DeepEqual(calls, want) {
				t.Fatalf("rc %d calls %v want %v", rc, calls, want)
			}
			if !strings.Contains(stderr, "runner-user flip skipped") || !strings.Contains(stderr, tc.wanted) {
				t.Fatalf("stderr %q", stderr)
			}
		})
	}
}

// No runner.json (first install): no user, no flip.
func TestPostinstPhase3NoConfigurationNoUser(t *testing.T) {
	r := newPostinstRun(t, false)
	r.phase2DropIn(true)
	rc, calls, stderr := r.run()
	for _, c := range calls {
		if strings.Contains(c, "add") || strings.Contains(c, "--runner-user") {
			t.Fatalf("user or flip without runner.json: %v", calls)
		}
	}
	if rc != 0 || !strings.Contains(stderr, "runner-user flip skipped: no ") {
		t.Fatalf("rc %d stderr %q", rc, stderr)
	}
}

func TestPostinstPhase3SupportedDistros(t *testing.T) {
	for _, d := range [][3]string{{"ubuntu", "20.04", "245"}, {"ubuntu", "22.04", "249"}, {"ubuntu", "24.04", "255"}, {"debian", "11", "247"},
		{"debian", "12", "252"}, {"rocky", "8", "239"}, {"rocky", "8.10", "239"}, {"rocky", "9", "252"}, {"rocky", "9.5", "252"}} {
		r := phase3Run(t)
		r.setDistro(d[0], d[1])
		rc, calls, stderr := r.run("STUB_SDVER=" + d[2])
		if rc != 0 || countCalls(calls, "runner setup --runner-user") != 1 {
			t.Fatalf("%v: rc %d calls %v stderr %s", d, rc, calls, stderr)
		}
	}
}

// With attempts in flight the drop-in is in place and the runner is not restarted; the output says what happens next.
func TestPostinstPhase3WithAttemptsInFlightKeepsTheRunner(t *testing.T) {
	r := phase3Run(t)
	rc, calls, stderr := r.run("STUB_DRAIN_RC=4")
	want := []string{cReload, cSetup, cLaunch, cFlip, cGroupAdd, cUserAdd, cUserFlip, cActive, cDrain}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
	if !strings.Contains(stderr, "runner-user drop-in is installed") || !strings.Contains(stderr, "setup --runner-user --undo") {
		t.Fatalf("stderr %q", stderr)
	}
}

// A stopped runner is neither probed nor started, and the user is still created and the flip prepared.
func TestPostinstPhase3StoppedRunnerStaysStopped(t *testing.T) {
	r := phase3Run(t)
	rc, calls, _ := r.run("STUB_ACTIVE=3")
	want := []string{cReload, cSetup, cLaunch, cFlip, cGroupAdd, cUserAdd, cUserFlip, cActive}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
}

// A failed `setup` still stops everything before the Phase 3 step: no user is created.
func TestPostinstPhase3NotReachedAfterSetupFailure(t *testing.T) {
	r := phase3Run(t)
	rc, calls, _ := r.run("STUB_SETUP_RC=1")
	if rc != 1 {
		t.Fatalf("rc %d", rc)
	}
	for _, c := range calls {
		if strings.Contains(c, "add") || strings.Contains(c, "--runner-user") {
			t.Fatalf("Phase 3 step after a failed setup: %v", calls)
		}
	}
}

// The user is a plain system account: the script never touches group membership or gives it a login.
func TestPostinstNeverAddsTheRunnerUserToAGroup(t *testing.T) {
	data, err := os.ReadFile("packaging/postinst")
	if err != nil {
		t.Fatal(err)
	}
	for n, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		for _, bad := range []string{"usermod", "gpasswd", "--groups", "--create-home", "/bin/bash", "/bin/sh\""} {
			if strings.Contains(line, bad) {
				t.Errorf("postinst line %d: %q", n+1, line)
			}
		}
	}
}

// Q4: a host that this run has just moved to Phase 2 gets Phase 3 at the next upgrade; a host that already had the
// drop-in gets it in this run.
func TestPostinstPhase3WaitsForTheNextUpgradeAfterAFreshPhase2Flip(t *testing.T) {
	r := phase3Run(t)
	r.phase2DropIn(false)
	dropIn := filepath.Join(r.dir, "units", "webkit-runner.service.d", "10-catalog-launcher.conf")
	rc, calls, stderr := r.run("STUB_FLIP_CREATES=" + dropIn)
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) || !strings.Contains(stderr, "Phase 3 follows at the next upgrade") {
		t.Fatalf("rc %d calls %v stderr %q", rc, calls, stderr)
	}
	// The next upgrade: the drop-in exists before step 2b, so Phase 3 runs (the Phase 2 flip is idempotent).
	_ = os.Remove(filepath.Join(r.dir, "log"))
	rc, calls, stderr = r.run("STUB_FLIP_CREATES=" + dropIn)
	want = []string{cReload, cSetup, cLaunch, cFlip, cGroupAdd, cUserAdd, cUserFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("second run: rc %d calls %v stderr %q", rc, calls, stderr)
	}
}
