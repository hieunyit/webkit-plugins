package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

// Sub-PR 3D: the Phase 3 step of packaging/postinst (runner-privilege.md 3.5, Q4). It runs after the Phase 2 flip and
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

// ---- the fresh-host marker (runner-oneline-install.md 6.1, 11.1 row 2): a fresh host goes straight to Phase 3

const (
	cEnabled = "systemctl is-enabled webkit-runner.service"
)

// freshRun is a host that the one-line installer has just prepared: runner.json, no Phase 2 drop-in, a stopped and not enabled
// unit, an empty state directory, and a valid marker. The Phase 2 flip (stubbed) creates the drop-in, as the real one does.
func freshRun(t *testing.T) (*postinstRun, []string) {
	t.Helper()
	r := newPostinstRun(t, true)
	r.writeFresh(testMachineID, 0o644)
	dropIn := filepath.Join(r.dir, "units", "webkit-runner.service.d", "10-catalog-launcher.conf")
	if err := os.MkdirAll(filepath.Dir(dropIn), 0o755); err != nil {
		t.Fatal(err)
	}
	return r, []string{"STUB_ACTIVE=3", "STUB_FLIP_CREATES=" + dropIn}
}

func (r *postinstRun) writeFresh(id string, mode os.FileMode) {
	r.t.Helper()
	if err := os.WriteFile(r.fresh, []byte(id+"\n"), 0o600); err != nil {
		r.t.Fatal(err)
	}
	if err := os.Chmod(r.fresh, mode); err != nil {
		r.t.Fatal(err)
	}
}

func (r *postinstRun) markerGone() bool {
	_, err := os.Lstat(r.fresh)
	return os.IsNotExist(err)
}

// Phase 3 is reached in the same run that flips Phase 2, and the marker is consumed.
func TestFreshMarkerHonouredGoesStraightToPhase3(t *testing.T) {
	r, env := freshRun(t)
	rc, calls, stderr := r.run(env...)
	want := []string{cReload, cSetup, cLaunch, cFlip, cEnabled, cActive, cGroupAdd, cUserAdd, cUserFlip, cActive}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls\n%s\nwant\n%s\nstderr %s", rc, strings.Join(calls, "\n"), strings.Join(want, "\n"), stderr)
	}
	if !r.markerGone() {
		t.Fatal("the marker was not deleted")
	}
	if strings.Contains(stderr, "one phase per release") || strings.Contains(stderr, "ignored") {
		t.Fatalf("stderr %q", stderr)
	}
	// Nothing runs, so nothing is restarted or verified: the message says so.
	if !strings.Contains(stderr, "fresh host is on Phase 3") || !strings.Contains(stderr, "not checked") {
		t.Fatalf("stderr %q", stderr)
	}
}

// Without the marker the same host takes one phase per release, as before.
func TestFreshHostWithoutMarkerTakesOnePhasePerRelease(t *testing.T) {
	r, env := freshRun(t)
	_ = os.Remove(r.fresh)
	rc, calls, stderr := r.run(env...)
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive}
	if rc != 0 || !reflect.DeepEqual(calls, want) || !strings.Contains(stderr, "Phase 3 follows at the next upgrade") {
		t.Fatalf("rc %d calls %v stderr %q", rc, calls, stderr)
	}
}

// Every refusal: a clear message, the normal phase logic (Phase 2 only), and the marker deleted.
func TestFreshMarkerRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(r *postinstRun)
		env     []string
		want    string
	}{
		"cloned machine id": {func(r *postinstRun) { r.writeFresh("ffffffffffffffff", 0o644) }, nil, "machine id does not match"},
		"empty marker":      {func(r *postinstRun) { r.writeFresh("", 0o644) }, nil, "machine id does not match"},
		"no machine id": {func(r *postinstRun) {
			if err := os.WriteFile(r.machineID, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}, nil, "machine id does not match"},
		"credential present": {func(r *postinstRun) {
			r.stateFile("credentials.json", "{}")
		}, nil, "a runner credential exists"},
		"attempts dir": {func(r *postinstRun) {
			if err := os.MkdirAll(filepath.Join(r.dir, "state", "attempts"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, nil, "attempts exists"},
		"credential in the state_dir of runner.json": {func(r *postinstRun) {
			other := filepath.Join(r.dir, "elsewhere")
			if err := os.MkdirAll(other, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(other, "credentials.json"), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			r.setConfig(`{"state_dir": "` + other + `"}`)
		}, nil, "a runner credential exists"},
		"unit enabled":   {nil, []string{"STUB_ENABLED=0"}, "is enabled"},
		"unit masked":    {nil, []string{"STUB_ENABLED_OUT=masked"}, "is masked"},
		"unit running":   {nil, []string{"STUB_ACTIVE=0"}, "is running"},
		"group writable": {func(r *postinstRun) { r.writeFresh(testMachineID, 0o664) }, nil, "only root can write"},
		"world writable": {func(r *postinstRun) { r.writeFresh(testMachineID, 0o646) }, nil, "only root can write"},
		"symbolic link":  {func(r *postinstRun) { r.linkFresh() }, nil, "symbolic link"},
		"dangling link":  {func(r *postinstRun) { r.linkFresh(); _ = os.Remove(filepath.Join(r.dir, "target")) }, nil, "symbolic link"},
		"directory":      {func(r *postinstRun) { _ = os.Remove(r.fresh); _ = os.Mkdir(r.fresh, 0o755) }, nil, "regular file"},
		"fifo": {func(r *postinstRun) {
			_ = os.Remove(r.fresh)
			if err := syscall.Mkfifo(r.fresh, 0o644); err != nil {
				t.Fatal(err)
			}
		}, nil, "only root can write"},
		"credential in a state_dir with a space": {func(r *postinstRun) {
			other := filepath.Join(r.dir, "my state")
			if err := os.MkdirAll(other, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(other, "credentials.json"), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			r.setConfig(`{"state_dir": "` + other + `"}`)
		}, nil, "a runner credential exists"},
	} {
		t.Run(name, func(t *testing.T) {
			r, env := freshRun(t)
			if tc.prepare != nil {
				tc.prepare(r)
			}
			env = append(env, tc.env...)
			rc, calls, stderr := r.run(env...)
			if rc != 0 {
				t.Fatalf("rc %d stderr %q", rc, stderr)
			}
			for _, c := range calls {
				if strings.Contains(c, "add") || strings.Contains(c, "--runner-user") {
					t.Fatalf("Phase 3 step after a refused marker: %v", calls)
				}
			}
			if !strings.Contains(stderr, "fresh-host marker") || !strings.Contains(stderr, "is ignored") || !strings.Contains(stderr, tc.want) ||
				!strings.Contains(stderr, "one phase per release") {
				t.Fatalf("stderr %q", stderr)
			}
			if !strings.Contains(stderr, "Phase 3 follows at the next upgrade") && tc.env == nil && !strings.Contains(name, "running") {
				t.Fatalf("the normal phase logic did not run: %q", stderr)
			}
			// A directory cannot be removed by `rm -f`: it is refused and left (nothing reads it).
			if !r.markerGone() && name != "directory" {
				t.Fatal("the marker was not deleted")
			}
		})
	}
}

func (r *postinstRun) stateFile(name, text string) {
	r.t.Helper()
	d := filepath.Join(r.dir, "state")
	if err := os.MkdirAll(d, 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, name), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// linkFresh replaces the marker with a link to a file that would pass every other check.
func (r *postinstRun) linkFresh() {
	r.t.Helper()
	target := filepath.Join(r.dir, "target")
	if err := os.WriteFile(target, []byte(testMachineID+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
	_ = os.Remove(r.fresh)
	if err := os.Symlink(target, r.fresh); err != nil {
		r.t.Fatal(err)
	}
}

// A marker owned by another user is refused (the script runs as root, and trusted_file wants the owner to be the caller).
// Only root can give a file away, so the case is skipped for any other user.
func TestFreshMarkerOwnedByAnotherUserIsRefused(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to chown the marker")
	}
	r, env := freshRun(t)
	if err := os.Chown(r.fresh, 65534, 65534); err != nil {
		t.Fatal(err)
	}
	rc, calls, stderr := r.run(env...)
	if rc != 0 || countCalls(calls, "runner setup --runner-user") != 0 || !strings.Contains(stderr, "only root can write") || !r.markerGone() {
		t.Fatalf("rc %d calls %v stderr %q", rc, calls, stderr)
	}
}

// The marker is deleted on every path, also the ones that stop before step 2c, and a failed run does not keep it.
func TestFreshMarkerDeletedOnEveryPath(t *testing.T) {
	for name, tc := range map[string]struct {
		args    []string
		prepare func(r *postinstRun)
		env     []string
		rc      int
	}{
		"setup fails":                 {nil, nil, []string{"STUB_SETUP_RC=1"}, 1},
		"setup refuses in_process":    {nil, nil, []string{"STUB_SETUP_RC=9", "STUB_FLIP_RC=1"}, 1},
		"flip fails":                  {nil, nil, []string{"STUB_FLIP_RC=1"}, 0},
		"no runner.json":              {nil, func(r *postinstRun) { _ = os.Remove(r.config) }, nil, 0},
		"user flip fails":             {nil, nil, []string{"STUB_USER_FLIP_RC=1"}, 0},
		"dpkg abort":                  {[]string{"abort-upgrade"}, nil, nil, 0},
		"rpm first install":           {[]string{"1"}, nil, nil, 0},
		"container":                   {nil, func(r *postinstRun) { r.setContainerMarker("docker", testMachineID) }, nil, 0},
		"runner-user.disabled":        {nil, func(r *postinstRun) { r.writeDisabled() }, nil, 0},
		"unsupported distro":          {nil, func(r *postinstRun) { r.setDistro("fedora", "40") }, nil, 0},
		"a refused marker, cloned id": {nil, func(r *postinstRun) { r.writeFresh("other", 0o644) }, nil, 0},
		"honoured, no user tools":     {nil, func(r *postinstRun) { r.removeTool("useradd", "groupadd", "adduser", "addgroup") }, nil, 0},
		"honoured and runner active":  {nil, nil, []string{"STUB_ACTIVE=0"}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r, env := freshRun(t)
			if tc.prepare != nil {
				tc.prepare(r)
			}
			rc, calls, stderr := r.runArgs(tc.args, append(env, tc.env...)...)
			if rc != tc.rc {
				t.Fatalf("rc %d want %d calls %v stderr %q", rc, tc.rc, calls, stderr)
			}
			if !r.markerGone() {
				t.Fatalf("the marker was not deleted (calls %v)", calls)
			}
		})
	}
}

func (r *postinstRun) writeDisabled() {
	r.t.Helper()
	if err := os.WriteFile(r.disabled, []byte("rolled back\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// The skips of the Phase 3 step still apply to a fresh host: the marker only lifts the one-phase-per-release rule.
func TestFreshMarkerDoesNotOverrideTheSkips(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(r *postinstRun)
		env     []string
		wanted  string
	}{
		"container":            {func(r *postinstRun) { r.setContainerMarker("docker", testMachineID) }, nil, "container"},
		"runner-user.disabled": {func(r *postinstRun) { r.writeDisabled() }, nil, "operator rolled Phase 3 back"},
		"in_process pin":       {func(r *postinstRun) { r.setConfig(`{"execution": {"catalog_exec": "in_process"}}`) }, nil, "operator opt-out"},
		"unlisted distro":      {func(r *postinstRun) { r.setDistro("fedora", "40") }, nil, "fedora:40"},
		"old systemd":          {nil, []string{"STUB_SDVER=237"}, "older than 239"},
		"no runner.json":       {func(r *postinstRun) { _ = os.Remove(r.config) }, nil, "no "},
	} {
		t.Run(name, func(t *testing.T) {
			r, env := freshRun(t)
			if tc.prepare != nil {
				tc.prepare(r)
			}
			rc, calls, stderr := r.run(append(env, tc.env...)...)
			if rc != 0 {
				t.Fatalf("rc %d stderr %q", rc, stderr)
			}
			for _, c := range calls {
				if strings.Contains(c, "add") || strings.Contains(c, "--runner-user") {
					t.Fatalf("Phase 3 step on a skipped host: %v", calls)
				}
			}
			if !strings.Contains(stderr, "runner-user flip skipped") || !strings.Contains(stderr, tc.wanted) || !r.markerGone() {
				t.Fatalf("stderr %q", stderr)
			}
		})
	}
}

// postinst never reads the marker through a path other than the variable, and never trusts its content beyond the id line.
func TestFreshMarkerIsReadWithTheSharedTrustRule(t *testing.T) {
	data, err := os.ReadFile("packaging/postinst")
	if err != nil {
		t.Fatal(err)
	}
	script := string(data)
	if !strings.Contains(script, "fresh_marker=/etc/webkit-runner/fresh-install\n") || !strings.Contains(script, `trusted_file "$fresh_marker"`) {
		t.Fatal("postinst lost the marker path or the trusted_file check")
	}
}
