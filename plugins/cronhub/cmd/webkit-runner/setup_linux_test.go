package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const shippedConfigPath = "/etc/webkit-runner/runner.json"

type setupRun struct {
	t     *testing.T
	dir   string
	calls [][]string
	// fake clock of the launcher process wait: sleep advances it and calls onSleep (nil: nothing)
	clock    time.Time
	slept    int
	executor string // a stand-in for /usr/lib/systemd/systemd-executor
	onSleep  func(n int)
	fail     map[string]error // by first argument
	out      bytes.Buffer
	// the fake systemd view of webkit-runner.service drop-ins (setup_check_linux_test.go)
	dropIns  map[string]string // path -> content; listed in the order of dropOrder
	dropList []string
	showErr  error
	props    map[string]string // systemctl show values, by "property" or "property unit"
	procDir  string            // a fake /proc and the installed binary, real files (SameFile needs them)
	binary   string
	host     hostView
	// the drain probe of the Phase 2 switch (setup_flip_linux_test.go)
	stateDir    string
	runnerGone  bool // no process holds the state directory
	runnerOld   bool // the process predates drain
	stateDirErr error
}

func newSetupRun(t *testing.T) *setupRun {
	return &setupRun{t: t, dir: t.TempDir(), fail: map[string]error{}}
}

func (s *setupRun) systemctl(args ...string) error {
	s.calls = append(s.calls, append([]string(nil), args...))
	return s.fail[args[0]]
}

func (s *setupRun) run(e executionConfig) error {
	return runSetup(config{Execution: e}, shippedConfigPath, s.deps(), &s.out)
}

func (s *setupRun) path(name string) string { return filepath.Join(s.dir, name) }

func (s *setupRun) files() []string {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		s.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (s *setupRun) wantCalls(want ...[]string) {
	s.t.Helper()
	if !reflect.DeepEqual(s.calls, want) {
		s.t.Fatalf("systemctl calls %v, want %v", s.calls, want)
	}
	s.calls = nil
}

var (
	callReload   = []string{"daemon-reload"}
	callEnable   = []string{"enable", "--now", launcherSocketUnit}
	callRestart  = []string{"try-restart", launcherServiceUnit}
	callDisable  = []string{"disable", "--now", launcherSocketUnit, launcherServiceUnit}
	optedInUnits = []string{launcherServiceUnit, launcherSocketUnit}
)

func TestSetupInstallsTheLauncherForAMachineThatOptedIn(t *testing.T) {
	for name, e := range map[string]executionConfig{
		"managed scripts":                   {ManagedScripts: true},
		"allow_root only":                   {AllowRoot: &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}},
		"both":                              fullExecution(),
		"catalog through the launcher only": {CatalogExec: catalogExecLauncher},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetupRun(t)
			if err := s.run(e); err != nil {
				t.Fatal(err)
			}
			for unit, text := range map[string]string{launcherSocketUnit: launcherSocketText, launcherServiceUnit: launcherServiceText} {
				data, err := os.ReadFile(s.path(unit))
				if err != nil || string(data) != text {
					t.Fatalf("%s: %v %q", unit, err, data)
				}
				info, _ := os.Stat(s.path(unit))
				if info.Mode().Perm() != 0o644 || !info.Mode().IsRegular() {
					t.Fatalf("%s mode %v", unit, info.Mode())
				}
			}
			if got := s.files(); !reflect.DeepEqual(got, optedInUnits) {
				t.Fatalf("files %v: no temporary file may be left behind", got)
			}
			s.wantCalls(callReload, callEnable, callRestart)
			if !strings.Contains(s.out.String(), "installed and enabled") {
				t.Fatalf("output %q", s.out.String())
			}
		})
	}
}

func TestSetupTwiceOnlyEnablesAgain(t *testing.T) {
	s := newSetupRun(t)
	if err := s.run(executionConfig{ManagedScripts: true}); err != nil {
		t.Fatal(err)
	}
	s.calls = nil
	if err := s.run(executionConfig{ManagedScripts: true}); err != nil {
		t.Fatal(err)
	}
	s.wantCalls(callEnable) // identical files: no daemon-reload and no restart of a running launcher
	// A changed file is written again, and the manager reads it.
	if err := os.WriteFile(s.path(launcherServiceUnit), []byte("[Service]\nUser=nobody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.run(executionConfig{ManagedScripts: true}); err != nil {
		t.Fatal(err)
	}
	s.wantCalls(callReload, callEnable, callRestart)
	if data, _ := os.ReadFile(s.path(launcherServiceUnit)); string(data) != launcherServiceText {
		t.Fatal("the service file was not restored")
	}
	// One missing file counts as a change.
	if err := os.Remove(s.path(launcherSocketUnit)); err != nil {
		t.Fatal(err)
	}
	if err := s.run(executionConfig{ManagedScripts: true}); err != nil {
		t.Fatal(err)
	}
	s.wantCalls(callReload, callEnable, callRestart)
	if _, err := os.Stat(s.path(launcherSocketUnit)); err != nil {
		t.Fatal(err)
	}
}

func TestSetupRemovesTheLauncherWhenTheMachineNoLongerOptsIn(t *testing.T) {
	s := newSetupRun(t)
	if err := s.run(executionConfig{ManagedScripts: true}); err != nil {
		t.Fatal(err)
	}
	s.calls = nil
	s.out.Reset()
	if err := s.run(executionConfig{}); err != nil {
		t.Fatal(err)
	}
	s.wantCalls(callDisable, callReload)
	if got := s.files(); len(got) != 0 {
		t.Fatalf("files left: %v", got)
	}
	if !strings.Contains(s.out.String(), "disabled and removed") {
		t.Fatalf("output %q", s.out.String())
	}
	// Only one of the two files present is still an installation.
	for _, unit := range optedInUnits {
		s2 := newSetupRun(t)
		if err := os.WriteFile(s2.path(unit), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := s2.run(executionConfig{}); err != nil {
			t.Fatal(err)
		}
		s2.wantCalls(callDisable, callReload)
		if got := s2.files(); len(got) != 0 {
			t.Fatalf("%s: files left %v", unit, got)
		}
	}
}

func TestSetupDoesNothingWhenNothingIsInstalledAndNothingIsOptedIn(t *testing.T) {
	s := newSetupRun(t)
	if err := s.run(executionConfig{CentralSlots: 2}); err != nil {
		t.Fatal(err)
	}
	s.wantCalls()
	if got := s.files(); len(got) != 0 {
		t.Fatalf("files %v", got)
	}
	if !strings.Contains(s.out.String(), "not installed") {
		t.Fatalf("output %q", s.out.String())
	}
}

func TestSetupOnlyServesTheShippedConfigPath(t *testing.T) {
	for _, path := range []string{"/etc/webkit-runner/other.json", "/tmp/runner.json", "runner.json", "/etc/webkit-runner/../webkit-runner/runner.json",
		"/etc/webkit-runner/runner.json/", ""} {
		s := newSetupRun(t)
		err := runSetup(config{Execution: executionConfig{ManagedScripts: true}}, path, s.deps(), &s.out)
		if err == nil || !strings.Contains(err.Error(), "/etc/webkit-runner/runner.json") {
			t.Errorf("%q: %v", path, err)
		}
		if len(s.calls) != 0 || len(s.files()) != 0 {
			t.Errorf("%q: calls %v files %v", path, s.calls, s.files())
		}
	}
	// Also when the machine did not opt in and something is installed.
	s := newSetupRun(t)
	if err := os.WriteFile(s.path(launcherSocketUnit), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runSetup(config{}, "/etc/other.json", s.deps(), &s.out); err == nil || len(s.calls) != 0 {
		t.Fatalf("%v %v", err, s.calls)
	}
	if _, err := os.Stat(s.path(launcherSocketUnit)); err != nil {
		t.Fatal("a refused setup removed a file")
	}
}

func TestSetupReportsSystemctlFailures(t *testing.T) {
	boom := errors.New("Failed to connect to bus")
	for _, tc := range []struct {
		name  string
		fail  string
		opted bool
		want  string
		calls int
	}{
		{"daemon-reload", "daemon-reload", true, "Failed to connect", 1},
		{"enable", "enable", true, "enable the task launcher socket", 2},
		{"try-restart", "try-restart", true, "Failed to connect", 3},
		{"disable", "disable", false, "disable the task launcher", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSetupRun(t)
			if !tc.opted {
				if err := s.run(executionConfig{ManagedScripts: true}); err != nil {
					t.Fatal(err)
				}
				s.calls = nil
			}
			s.fail[tc.fail] = boom
			e := executionConfig{}
			if tc.opted {
				e.ManagedScripts = true
			}
			err := s.run(e)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !errors.Is(err, boom) && tc.name != "daemon-reload" && tc.name != "try-restart" {
				t.Fatalf("got %v", err)
			}
			if len(s.calls) != tc.calls {
				t.Fatalf("calls %v, want %d", s.calls, tc.calls)
			}
			if !tc.opted {
				// A launcher that could not be disabled is not removed from under systemd.
				if got := s.files(); !reflect.DeepEqual(got, optedInUnits) {
					t.Fatalf("files %v", got)
				}
			}
		})
	}
	s := newSetupRun(t)
	s.dir = filepath.Join(s.dir, "missing")
	if err := s.run(executionConfig{ManagedScripts: true}); err == nil || len(s.calls) != 0 {
		t.Fatalf("a missing unit directory: %v %v", err, s.calls)
	}
}
