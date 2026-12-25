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
}

func newPostinstRun(t *testing.T, configExists bool) *postinstRun {
	t.Helper()
	dir := t.TempDir()
	r := &postinstRun{t: t, dir: dir, env: []string{"PATH=" + filepath.Join(dir, "bin") + ":/usr/bin:/bin", "LOG=" + filepath.Join(dir, "log")}}
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	stub := func(path, body string) {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub(filepath.Join(dir, "bin", "systemctl"), `echo "systemctl $*" >> "$LOG"
case "$1" in
is-active) exit "${STUB_ACTIVE:-0}" ;;
try-restart) case "$2" in cronhub-task-launcher.service) exit "${STUB_LAUNCHER_RC:-0}" ;; esac ;;
esac
exit 0
`)
	binary := filepath.Join(dir, "webkit-runner")
	stub(binary, `echo "runner $*" >> "$LOG"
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
	data, err := os.ReadFile("packaging/postinst")
	if err != nil {
		t.Fatal(err)
	}
	script := string(data)
	for old, repl := range map[string]string{"binary=/usr/local/bin/webkit-runner": "binary=" + binary, "config=/etc/webkit-runner/runner.json": "config=" + config} {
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
	cmd := exec.Command("sh", r.script)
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
	cLaunch  = "systemctl try-restart cronhub-task-launcher.service"
	cActive  = "systemctl is-active --quiet webkit-runner.service"
	cDrain   = "runner drain --wait --timeout 0 --config runner.json"
	cRestart = "systemctl try-restart webkit-runner.service"
)

func TestPostinstOrder(t *testing.T) {
	// Nothing in flight: setup, the launcher, the probe, then the runner, in the order of runner-privilege.md 3.3.
	r := newPostinstRun(t, true)
	rc, calls, stderr := r.run()
	want := []string{cReload, cSetup, cLaunch, cActive, cDrain, cRestart}
	if rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls\n%s\nwant\n%s\nstderr %s", rc, strings.Join(calls, "\n"), strings.Join(want, "\n"), stderr)
	}
}

func TestPostinstAttemptsInFlightKeepTheOldRunnerButStillSetUp(t *testing.T) {
	for _, drainRC := range []string{"4", "5", "9"} {
		r := newPostinstRun(t, true)
		rc, calls, stderr := r.run("STUB_DRAIN_RC=" + drainRC)
		want := []string{cReload, cSetup, cLaunch, cActive, cDrain}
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
	if want := []string{cReload, cSetup, cLaunch, cActive}; rc != 0 || !reflect.DeepEqual(calls, want) {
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
	if want := []string{cReload, cSetup, cLaunch, cActive, cDrain, cRestart}; rc != 0 || !reflect.DeepEqual(calls, want) {
		t.Fatalf("rc %d calls %v", rc, calls)
	}
	if !strings.Contains(stderr, "could not restart cronhub-task-launcher.service") {
		t.Fatalf("stderr %q", stderr)
	}
}
