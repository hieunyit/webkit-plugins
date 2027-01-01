package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The package script runs with stubs of systemctl and webkit-runner first on PATH. They log every call, in order, and
// answer from the environment. The script's two absolute paths are rewritten to the stubs.
type postinstRun struct {
	t      *testing.T
	dir    string
	script string
	env    []string
	// config is runner.json (it exists only when the test asked for it); osrelease stands for /etc/os-release.
	config    string
	osrelease string
	// marker stands for /etc/webkit-runner/container (what setup records), machineID for /etc/machine-id, disabled for
	// /etc/webkit-runner/runner-user.disabled.
	marker, machineID, disabled string
	// fresh stands for /etc/webkit-runner/fresh-install, the marker of the one-line installer.
	fresh string
}

// setContainerMarker is what plain `setup` leaves on a container host (the stub binary writes nothing).
func (r *postinstRun) setContainerMarker(kind, id string) {
	r.t.Helper()
	if err := os.WriteFile(r.marker, []byte(markerText(kind, id)), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *postinstRun) setDistro(id, version string) {
	r.t.Helper()
	text := "ID=" + id + "\nVERSION_ID=\"" + version + "\"\n"
	if err := os.WriteFile(r.osrelease, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// phase2DropIn installs (or removes) the file the Phase 3 gate looks for.
func (r *postinstRun) phase2DropIn(present bool) {
	r.t.Helper()
	d := filepath.Join(r.dir, "units", "webkit-runner.service.d")
	if err := os.MkdirAll(d, 0o755); err != nil {
		r.t.Fatal(err)
	}
	p := filepath.Join(d, "10-catalog-launcher.conf")
	if !present {
		_ = os.Remove(p)
		return
	}
	if err := os.WriteFile(p, []byte("[Service]\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// phase3DropIn installs the drop-in that marks a Phase 3 host (the check of the restarted process looks for it).
func (r *postinstRun) phase3DropIn() {
	r.t.Helper()
	d := filepath.Join(r.dir, "units", "webkit-runner.service.d")
	if err := os.MkdirAll(d, 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "20-runner-user.conf"), []byte("[Service]\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// procStatus writes /proc/<pid>/status (the harness's proc root) with the three lines the script reads.
func (r *postinstRun) procStatus(pid, uid, capEff, groups string) {
	r.t.Helper()
	d := filepath.Join(r.dir, "proc", pid)
	if err := os.MkdirAll(d, 0o755); err != nil {
		r.t.Fatal(err)
	}
	text := "Name:\twebkit-runner\nUid:\t" + uid + "\nGid:\t990\t990\t990\t990\nCapEff:\t" + capEff + "\nGroups:\t" + groups + "\n"
	if err := os.WriteFile(filepath.Join(d, "status"), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// removeTool takes a stub off PATH (the machine has no such command).
func (r *postinstRun) removeTool(names ...string) {
	r.t.Helper()
	for _, n := range names {
		if err := os.Remove(filepath.Join(r.dir, "bin", n)); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *postinstRun) setConfig(text string) {
	r.t.Helper()
	if err := os.WriteFile(r.config, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func newPostinstRun(t *testing.T, configExists bool) *postinstRun {
	t.Helper()
	dir := t.TempDir()
	// PATH holds only the stubs and the real tools the script uses, so that a user-management tool of the machine
	// that runs the tests (useradd in /usr/sbin, say) can never be found, and "no useradd" can be tested.
	r := &postinstRun{t: t, dir: dir, env: []string{"PATH=" + filepath.Join(dir, "bin") + ":" + filepath.Join(dir, "sys"), "LOG=" + filepath.Join(dir, "log")}}
	for _, d := range []string{"bin", "sys"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"grep", "sed", "cat", "find", "mkdir", "rm"} {
		real, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, filepath.Join(dir, "sys", tool)); err != nil {
			t.Fatal(err)
		}
	}
	stub := func(path, body string) {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub(filepath.Join(dir, "bin", "systemctl"), `if [ "$1" = --version ]; then
	echo "systemd ${STUB_SDVER:-249} (${STUB_SDVER:-249}.11-stub)"
	exit 0
fi
echo "systemctl $*" >> "$LOG"
case "$1" in
is-active) exit "${STUB_ACTIVE:-0}" ;;
is-enabled) echo "${STUB_ENABLED_OUT:-disabled}"; exit "${STUB_ENABLED:-1}" ;;
show) echo "${STUB_MAINPID-4242}" ;;
try-restart) case "$2" in cronhub-task-launcher.service) exit "${STUB_LAUNCHER_RC:-0}" ;; esac ;;
esac
exit 0
`)
	// Not a container unless the test says so. Not logged: it is a probe, not a step.
	stub(filepath.Join(dir, "bin", "systemd-detect-virt"), `[ "${STUB_CONTAINER:-0}" = 1 ]
`)
	// The user database: the stub answers from the environment, and the creation tools log (and, when asked, fail).
	// `getent` is a probe and is not logged; the creation of the group and the user is.
	stub(filepath.Join(dir, "bin", "getent"), `case "$1" in
group) [ "${STUB_GROUP_EXISTS:-0}" = 1 ] ;;
passwd) [ "${STUB_USER_EXISTS:-0}" = 1 ] ;;
*) exit 2 ;;
esac
`)
	// The account of the runner, as `id` reports it (the real `id` would not know the user).
	stub(filepath.Join(dir, "bin", "id"), `case "$1" in
-u) echo "${STUB_UID:-990}" ;;
-g) echo "${STUB_GID:-990}" ;;
*) exit 1 ;;
esac
`)
	for _, tool := range []string{"groupadd", "useradd", "addgroup", "adduser"} {
		stub(filepath.Join(dir, "bin", tool), `echo "`+tool+` $*" >> "$LOG"
exit "${STUB_`+strings.ToUpper(tool)+`_RC:-${STUB_ADD_RC:-0}}"
`)
	}
	binary := filepath.Join(dir, "webkit-runner")
	stub(binary, `echo "runner $*" >> "$LOG"
case "$1 $2" in
"setup --catalog-launcher") [ -z "${STUB_FLIP_CREATES:-}" ] || : > "$STUB_FLIP_CREATES"; exit "${STUB_FLIP_RC:-0}" ;;
"setup --runner-user") exit "${STUB_USER_FLIP_RC:-0}" ;;
esac
case "$1" in
setup) exit "${STUB_SETUP_RC:-0}" ;;
drain) exit "${STUB_DRAIN_RC:-0}" ;;
esac
exit 0
`)
	config := filepath.Join(dir, "runner.json")
	if configExists {
		if err := os.WriteFile(config, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.config = config
	r.osrelease = filepath.Join(dir, "os-release")
	r.marker, r.machineID, r.disabled = filepath.Join(dir, "container"), filepath.Join(dir, "machine-id"), filepath.Join(dir, "runner-user.disabled")
	if err := os.WriteFile(r.machineID, []byte(testMachineID+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.fresh = filepath.Join(dir, "fresh-install")
	r.setDistro("ubuntu", "22.04")
	data, err := os.ReadFile("packaging/postinst")
	if err != nil {
		t.Fatal(err)
	}
	script := string(data)
	for old, repl := range map[string]string{"binary=/usr/local/bin/webkit-runner": "binary=" + binary, "config=/etc/webkit-runner/runner.json": "config=" + config,
		"osrelease=/etc/os-release": "osrelease=" + r.osrelease, "unitdir=/etc/systemd/system": "unitdir=" + filepath.Join(dir, "units"),
		"sbinpath=/usr/sbin:/sbin": "sbinpath=", "nologin_default=/usr/sbin/nologin": "nologin_default=NOLOGIN", "container_marker=/etc/webkit-runner/container": "container_marker=" + r.marker,
		"machine_id_file=/etc/machine-id": "machine_id_file=" + r.machineID, "runner_user_disabled=/etc/webkit-runner/runner-user.disabled": "runner_user_disabled=" + r.disabled,
		"fresh_marker=/etc/webkit-runner/fresh-install": "fresh_marker=" + r.fresh,
		"confdir=/etc/webkit-runner":                    "confdir=" + filepath.Join(dir, "etc"), "statedir=/var/lib/webkit-runner": "statedir=" + filepath.Join(dir, "state"),
		"vendor_unit=/usr/lib/systemd/system/webkit-runner.service": "vendor_unit=" + filepath.Join(dir, "vendor.service"),
		"installed_copy=/usr/lib/webkit-runner/postinst":            "installed_copy=" + filepath.Join(dir, "postinst"),
		"failed_marker=/run/webkit-runner-postinst.failed":          "failed_marker=" + filepath.Join(dir, "failed"),
		"proc_root=/proc": "proc_root=" + filepath.Join(dir, "proc")} {
		if !strings.Contains(script, old) {
			t.Fatalf("postinst no longer has %q: update the harness", old)
		}
		script = strings.Replace(script, old, repl, 1)
	}
	// Every command must resolve through the stubs on PATH: an absolute path (other than the two rewritten above) would
	// run the real systemctl or binary of the machine that runs the tests.
	absolute := regexp.MustCompile(`(^|[\s"'=(])/(usr|bin|sbin|lib|etc|opt|run|var)/`)
	for n, line := range strings.Split(script, "\n") {
		if code := strings.TrimSpace(line); strings.HasPrefix(code, "#") {
			continue
		}
		if strings.Contains(line, "/systemctl") || absolute.MatchString(line) {
			t.Fatalf("postinst line %d uses an absolute path the harness does not stub: %q", n+1, line)
		}
	}
	r.script = filepath.Join(dir, "postinst")
	if err := os.WriteFile(r.script, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return r
}

// run returns the exit status, the log of calls (with the temporary directory removed) and stderr.
func (r *postinstRun) run(env ...string) (rc int, calls []string, stderr string) {
	r.t.Helper()
	return r.runArgs(nil, env...)
}

// runArgs is run with the arguments dpkg or rpm give the script.
func (r *postinstRun) runArgs(args []string, env ...string) (rc int, calls []string, stderr string) {
	r.t.Helper()
	cmd := exec.Command("sh", append([]string{r.script}, args...)...)
	cmd.Env = append(append([]string(nil), r.env...), env...)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		r.t.Fatal(err)
	}
	log, _ := os.ReadFile(filepath.Join(r.dir, "log"))
	for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		if line != "" {
			calls = append(calls, strings.ReplaceAll(line, r.dir+"/", ""))
		}
	}
	return rc, calls, strings.ReplaceAll(errBuf.String(), r.dir+"/", "")
}

const (
	cReload  = "systemctl daemon-reload"
	cSetup   = "runner setup --config runner.json"
	cFlip    = "runner setup --catalog-launcher --no-restart --config runner.json"
	cLaunch  = "systemctl try-restart cronhub-task-launcher.service"
	cActive  = "systemctl is-active --quiet webkit-runner.service"
	cDrain   = "runner drain --wait --timeout 0 --config runner.json"
	cRestart = "systemctl try-restart webkit-runner.service"
)

func TestPostinstOrder(t *testing.T) {
	// Nothing in flight: setup, the launcher, the probe, then the runner, in the order of runner-privilege.md 3.3.
	r := newPostinstRun(t, true)
	rc, calls, stderr := r.run()
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls\n%s\nwant\n%s\nstderr %s", rc, strings.Join(calls, "\n"), strings.Join(want, "\n"), stderr)
	}
}

func TestPostinstAttemptsInFlightKeepTheOldRunnerButStillSetUp(t *testing.T) {
	for _, drainRC := range []string{"4", "9"} {
		r := newPostinstRun(t, true)
		rc, calls, stderr := r.run("STUB_DRAIN_RC=" + drainRC)
		want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain}
		if rc != 0 || !reflect.DeepEqual(calls, want) {
			t.Fatalf("drain rc %s: rc %d calls %v", drainRC, rc, calls)
		}
		if stderr == "" {
			t.Fatalf("drain rc %s: expected an explanation", drainRC)
		}
	}
}

func TestPostinstStoppedRunnerIsNotProbedOrStarted(t *testing.T) {
	r := newPostinstRun(t, true)
	rc, calls, _ := r.run("STUB_ACTIVE=3")
	if want := []string{cReload, cSetup, cLaunch, cFlip, cActive}; rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
}

// The binary is already replaced. When setup refuses the configuration, a restart of the launcher or of the runner
// would load the new binary with a file it refuses: nothing is restarted, the failure is loud, and the exit status is
// not zero.
func TestPostinstSetupFailureRestartsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		env    []string
		wanted string
	}{
		"runner running": {[]string{"STUB_SETUP_RC=1"}, "running webkit-runner and the task launcher were NOT restarted"},
		"runner stopped": {[]string{"STUB_SETUP_RC=1", "STUB_ACTIVE=3"}, "is not running and was NOT started"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPostinstRun(t, true)
			rc, calls, stderr := r.run(tc.env...)
			if rc != 1 {
				t.Fatalf("rc %d, want 1", rc)
			}
			for _, c := range calls {
				if strings.Contains(c, "try-restart") || strings.Contains(c, "restart") || strings.HasPrefix(c, "runner drain") || strings.HasPrefix(c, "systemctl start") {
					t.Fatalf("restart or drain after a failed setup: %v", calls)
				}
			}
			for _, c := range calls {
				if strings.Contains(c, "--catalog-launcher") {
					t.Fatalf("the flip ran after a failed setup: %v", calls)
				}
			}
			if calls[0] != cReload || calls[1] != cSetup {
				t.Fatalf("calls %v", calls)
			}
			if !strings.Contains(stderr, tc.wanted) || !strings.Contains(stderr, "fix ") || !strings.Contains(stderr, "roll back") {
				t.Fatalf("stderr %q", stderr)
			}
		})
	}
}

func TestPostinstWithoutAConfigurationSkipsSetup(t *testing.T) {
	r := newPostinstRun(t, false)
	rc, calls, stderr := r.run("STUB_ACTIVE=3")
	if want := []string{cReload, cLaunch, cActive}; rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
	if !strings.Contains(stderr, "does not exist yet") {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestPostinstLauncherRestartFailureOnlyWarns(t *testing.T) {
	r := newPostinstRun(t, true)
	rc, calls, stderr := r.run("STUB_LAUNCHER_RC=1")
	if want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}; rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
	if !strings.Contains(stderr, "could not restart cronhub-task-launcher.service") {
		t.Fatalf("stderr %q", stderr)
	}
}

// Q9: the flip runs after setup and the launcher restart, and before the single drain and restart. The test also pins
// that the flip is the only place that adds the drop-in: the runner restart that follows is what applies it.
func TestPostinstFlipRunsBetweenLauncherRestartAndDrain(t *testing.T) {
	r := newPostinstRun(t, true)
	rc, calls, stderr := r.run()
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls\n%s\nstderr %s", rc, strings.Join(calls, "\n"), stderr)
	}
	if strings.Contains(stderr, "drop-in is installed") {
		t.Fatalf("the next-start note was printed although the runner was restarted: %q", stderr)
	}
	n := 0
	for _, c := range calls {
		if strings.Contains(c, "try-restart webkit-runner.service") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the runner must be restarted exactly once, got %d: %v", n, calls)
	}
}

// A flip whose check fails does not fail the install: the reason is printed, the rest of the script runs.
func TestPostinstFailedFlipDoesNotFailTheInstall(t *testing.T) {
	r := newPostinstRun(t, true)
	rc, calls, stderr := r.run("STUB_FLIP_RC=1")
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
	if !strings.Contains(stderr, "flip did not happen") || !strings.Contains(stderr, "stays on in_process") {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestPostinstFlipSkipConditions(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(r *postinstRun)
		env     []string
		wanted  string
	}{
		"catalog_exec pinned to in_process": {func(r *postinstRun) { r.setConfig(`{"execution": {"catalog_exec" :  "in_process"}}`) }, nil, "operator opt-out"},
		"container by setup marker":         {func(r *postinstRun) { r.setContainerMarker("lxc", testMachineID) }, nil, "container"},
		"docker image by setup marker":      {func(r *postinstRun) { r.setContainerMarker("docker", testMachineID) }, nil, "container"},
		"unsupported distro":                {func(r *postinstRun) { r.setDistro("ubuntu", "18.04") }, nil, "ubuntu:18.04 is not in the list"},
		"unsupported distro id":             {func(r *postinstRun) { r.setDistro("fedora", "40") }, nil, "fedora:40 is not in the list"},
		"debian 10":                         {func(r *postinstRun) { r.setDistro("debian", "10") }, nil, "debian:10"},
		"rocky 80":                          {func(r *postinstRun) { r.setDistro("rocky", "80") }, nil, "rocky:80"},
		"rocky 90":                          {func(r *postinstRun) { r.setDistro("rocky", "90") }, nil, "rocky:90"},
		"rocky 10":                          {func(r *postinstRun) { r.setDistro("rocky", "10.0") }, nil, "rocky:10.0"},
		"systemd older than 239":            {nil, []string{"STUB_SDVER=237"}, "older than 239"},
		"systemd 238":                       {nil, []string{"STUB_SDVER=238"}, "systemd 238 is older than 239"},
		"systemd unreadable":                {nil, []string{"STUB_SDVER=abc"}, "cannot read the systemd version"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPostinstRun(t, true)
			if tc.prepare != nil {
				tc.prepare(r)
			}
			rc, calls, stderr := r.run(tc.env...)
			// Everything except the flip still runs, and the runner is restarted once.
			want := []string{cReload, cSetup, cLaunch, cActive, cDrain, cRestart}
			if rc != 0 || !reflect.DeepEqual(calls, want) {
				t.Fatalf("rc %d calls %v", rc, calls)
			}
			if !strings.Contains(stderr, "flip skipped") || !strings.Contains(stderr, tc.wanted) {
				t.Fatalf("stderr %q", stderr)
			}
		})
	}
}

// Every distribution and systemd version of the Q11 list flips, including the point releases of Rocky Linux.
func TestPostinstFlipSupportedDistros(t *testing.T) {
	for _, d := range [][3]string{{"ubuntu", "20.04", "245"}, {"ubuntu", "22.04", "249"}, {"ubuntu", "24.04", "255"}, {"debian", "11", "247"},
		{"debian", "12", "252"}, {"rocky", "8", "239"}, {"rocky", "8.10", "239"}, {"rocky", "9", "252"}, {"rocky", "9.5", "252"}} {
		r := newPostinstRun(t, true)
		r.setDistro(d[0], d[1])
		rc, calls, stderr := r.run("STUB_SDVER=" + d[2])
		if want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}; rc != 0 || !reflect.DeepEqual(calls, want) {
			t.Fatalf("%v: rc %d calls %v stderr %s", d, rc, calls, stderr)
		}
	}
}

// First install, before runner.json exists: there is nothing to switch.
func TestPostinstNoConfigurationNoFlip(t *testing.T) {
	r := newPostinstRun(t, false)
	rc, calls, stderr := r.run()
	for _, c := range calls {
		if strings.Contains(c, "--catalog-launcher") {
			t.Fatalf("flip without runner.json: %v", calls)
		}
	}
	if rc != 0 || !strings.Contains(stderr, "flip skipped: no ") {
		t.Fatalf("rc %d stderr %q", rc, stderr)
	}
}

// A pinned "launcher" is not an opt-out: the flip still runs.
func TestPostinstLauncherPinStillFlips(t *testing.T) {
	r := newPostinstRun(t, true)
	r.setConfig(`{"execution": {"catalog_exec": "launcher"}}`)
	_, calls, _ := r.run()
	if want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls %v", calls)
	}
}

// Idempotent: running the script again after a flip does the same calls (the stubs stand for the idempotent setup),
// and a second run after a failed first one picks the flip up.
func TestPostinstFlipIsRepeatable(t *testing.T) {
	r := newPostinstRun(t, true)
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	for i := 0; i < 2; i++ {
		rc, calls, _ := r.run()
		if rc != 0 || !reflect.DeepEqual(calls, want) {
			t.Fatalf("run %d: rc %d calls %v", i, rc, calls)
		}
		_ = os.Remove(filepath.Join(r.dir, "log"))
	}
	_, calls, _ := r.run("STUB_FLIP_RC=1")
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("failed run %v", calls)
	}
	_ = os.Remove(filepath.Join(r.dir, "log"))
	if rc, calls, _ := r.run(); rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("retry: rc %d calls %v", rc, calls)
	}
}

// With attempts in flight the flip's drop-in is in place but the runner is not restarted, and the output says so.
func TestPostinstFlipWithAttemptsInFlightKeepsTheRunner(t *testing.T) {
	r := newPostinstRun(t, true)
	rc, calls, stderr := r.run("STUB_DRAIN_RC=4")
	if want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain}; rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
	if !strings.Contains(stderr, "drop-in is installed") {
		t.Fatalf("stderr %q", stderr)
	}
}

const (
	cShow = "systemctl show -p MainPID --value webkit-runner.service"
	cStop = "systemctl stop webkit-runner.service"
)

// The restart of a Phase 3 host is followed by a check of the process that runs now (uid, CapEff, groups).
func TestPostinstVerifiesTheRestartedRunnerProcess(t *testing.T) {
	const ok = "990\t990\t990\t990"
	zero := "0000000000000000"
	for _, tc := range []struct {
		name, uid, cap, groups string
		env                    []string
		wantRC                 int
		wantErr                string
	}{
		{"matching process", ok, zero, "", nil, 0, ""},
		{"primary group only", ok, zero, "990", nil, 0, ""},
		{"wrong uid", "0\t0\t0\t0", zero, "", nil, 1, "uid"},
		{"one of four uids differs", "990\t990\t0\t990", zero, "", nil, 1, "uid"},
		{"capability", ok, "0000000000000400", "", nil, 1, "capabilities"},
		{"extra group", ok, zero, "990 999", nil, 1, "supplementary group 999"},
		{"no main process", ok, zero, "", []string{"STUB_MAINPID=0"}, 1, "not running"},
		{"empty main pid", ok, zero, "", []string{"STUB_MAINPID="}, 1, "not running"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPostinstRun(t, true)
			r.phase3DropIn()
			r.procStatus("4242", tc.uid, tc.cap, tc.groups)
			rc, calls, stderr := r.run(tc.env...)
			if rc != tc.wantRC {
				t.Fatalf("rc %d want %d\ncalls %v\nstderr %s", rc, tc.wantRC, calls, stderr)
			}
			if !containsCall(calls, cShow) {
				t.Fatalf("MainPID was not read: %v", calls)
			}
			_, markerErr := os.Stat(filepath.Join(r.dir, "failed"))
			if tc.wantRC == 0 {
				if containsCall(calls, cStop) || markerErr == nil {
					t.Fatalf("a good process was stopped or marked failed: %v", calls)
				}
				return
			}
			if calls[len(calls)-1] != cStop {
				t.Fatalf("the unit was not stopped last: %v", calls)
			}
			if markerErr != nil {
				t.Fatal("the failure marker was not written")
			}
			if !strings.Contains(stderr, tc.wantErr) {
				t.Fatalf("stderr does not name %q: %s", tc.wantErr, stderr)
			}
		})
	}
}

// No Phase 3 drop-in: nothing is read or stopped, whatever the process looks like.
func TestPostinstSkipsTheProcessCheckWithoutThePhase3DropIn(t *testing.T) {
	r := newPostinstRun(t, true)
	r.procStatus("4242", "0\t0\t0\t0", "000001ffffffffff", "0 999")
	rc, calls, stderr := r.run()
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls\n%s\nstderr %s", rc, strings.Join(calls, "\n"), stderr)
	}
}

// With attempts in flight the runner is not restarted, so there is no new process to verify.
func TestPostinstNoProcessCheckWithoutARestart(t *testing.T) {
	r := newPostinstRun(t, true)
	r.phase3DropIn()
	rc, calls, _ := r.run("STUB_DRAIN_RC=4")
	if rc != 0 || containsCall(calls, cShow) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
}

func containsCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}
