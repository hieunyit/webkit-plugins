package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// deps is the fake host of one setup run: unit files in a temporary directory, and a systemd whose `show` answers from
// s.props (defaults: the launcher socket enabled and active, its service not running, no reload needed).
func (s *setupRun) deps() setupDeps {
	return setupDeps{
		unitDir:            s.dir,
		runnerUserDisabled: s.path("runner-user.disabled"),
		systemctl:          s.systemctl,
		show: func(property, unit string) (string, error) {
			if s.showErr != nil {
				return "", s.showErr
			}
			if v, ok := s.props[property+" "+unit]; ok {
				return v + "\n", nil
			}
			if v, ok := s.props[property]; ok {
				return v + "\n", nil
			}
			switch property {
			case "DropInPaths":
				return strings.Join(s.dropList, " ") + "\n", nil
			case "UnitFileState":
				return "enabled\n", nil
			case "ActiveState":
				return "active\n", nil
			case "MainPID":
				return "0\n", nil
			case "NeedDaemonReload":
				return "no\n", nil
			}
			return "\n", nil
		},
		readFile: func(path string) ([]byte, error) {
			if text, ok := s.dropIns[path]; ok {
				return []byte(text), nil
			}
			if filepath.Dir(path) == s.dir {
				return os.ReadFile(path)
			}
			return nil, fs.ErrNotExist
		},
		now:      func() time.Time { return s.clock },
		readlink: os.Readlink,
		sleep: func(d time.Duration) {
			s.clock = s.clock.Add(d)
			s.slept++
			if s.onSleep != nil {
				s.onSleep(s.slept)
			}
		},
		// The container signals of the machine that runs the tests (/.dockerenv here, /run/systemd/container and PID 1's
		// environment through readFile above) are never visible: a test that wants a container says so.
		stat: func(path string) (fs.FileInfo, error) {
			if path == "/.dockerenv" || path == "/run/systemd/container" {
				return nil, fs.ErrNotExist
			}
			return os.Stat(path)
		},
		procDir: s.procDir,
		binary:  s.binary,
		selfExe: func() (string, error) { return s.binary, nil },
		host:    s.host,
		// The drain probe reads s.stateDir; the runner process is "running" and drain-capable unless a test says
		// otherwise. A sleep would mean the probe waited: it must not.
		drain: drainDeps{
			sleep:   func(context.Context, time.Duration) error { s.t.Fatal("the drain probe must not wait"); return nil },
			now:     time.Now,
			running: func(string) bool { return !s.runnerGone },
			capable: func(string) bool { return !s.runnerOld },
		},
		stateDirOK: func(string) error { return s.stateDirErr },
	}
}

// override sets what systemd reports as the effective ReadWritePaths= of the runner unit, and the drop-in that holds it.
func (s *setupRun) override(effective string, file string) {
	if s.props == nil {
		s.props = map[string]string{}
	}
	s.props["ReadWritePaths"] = effective
	if file != "" {
		if s.dropIns == nil {
			s.dropIns = map[string]string{}
		}
		s.dropIns[file] = "[Service]\nReadWritePaths=" + effective + "\n"
		s.dropList = append(s.dropList, file)
	}
}

func (s *setupRun) setProp(key, v string) {
	if s.props == nil {
		s.props = map[string]string{}
	}
	s.props[key] = v
}

const dropInDir = "/etc/systemd/system/webkit-runner.service.d/"

func TestReadWritePathOverridesFailClosed(t *testing.T) {
	s := newSetupRun(t)
	if o, err := readWritePathOverrides(s.deps()); err != nil || len(o.Paths) != 0 {
		t.Fatalf("clean unit: %+v %v", o, err)
	}
	// The effective value is the truth, wherever it comes from: a drop-in, the main unit file or the legacy
	// ReadWriteDirectories= give the same property. Prefixes are stripped.
	s.override("-/var/lib/a +/var/lib/b /srv/c", dropInDir+"rw.conf")
	o, err := readWritePathOverrides(s.deps())
	if err != nil || !reflect.DeepEqual(o.Paths, []string{"/var/lib/a", "/var/lib/b", "/srv/c"}) || !reflect.DeepEqual(o.Files, []string{dropInDir + "rw.conf"}) {
		t.Fatalf("%+v %v", o, err)
	}
	// No drop-in names it (an edit of the main unit file): still an override, without file names.
	s2 := newSetupRun(t)
	s2.override("/var/lib/a", "")
	if o, err := readWritePathOverrides(s2.deps()); err != nil || len(o.Paths) != 1 || len(o.Files) != 0 || !strings.Contains(o.describe(), "main unit file") {
		t.Fatalf("%+v %v", o, err)
	}
	// An unreadable drop-in only costs the file name.
	s.dropList = append(s.dropList, dropInDir+"missing.conf")
	if o, err := readWritePathOverrides(s.deps()); err != nil || len(o.Paths) != 3 {
		t.Fatalf("%+v %v", o, err)
	}
	// A failing systemctl show is an error, never "no override".
	s.showErr = errors.New("no bus")
	if _, err := readWritePathOverrides(s.deps()); err == nil {
		t.Fatal("a failing systemctl show must be an error")
	}
	// The key=value form of `systemctl show` (without --value) is accepted too.
	d := s2.deps()
	d.show = func(p, _ string) (string, error) { return p + "=/q\n", nil }
	if o, err := readWritePathOverrides(d); err != nil || !reflect.DeepEqual(o.Paths, []string{"/q"}) {
		t.Fatalf("%+v %v", o, err)
	}
}

func catalogTask(id string) task {
	return task{ID: id, Version: "1.0.0", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/local/bin/x", WorkingDir: "/var/lib/x", UID: 1901, GID: 1901}
}

// The launcher is installed for every machine that has catalog entries, whatever else is set; the matrix of setup's
// decision is: entries, scripts, root, catalog_exec launcher.
func TestSetupLauncherInstallDecisionMatrix(t *testing.T) {
	entry := []task{catalogTask("a")}
	for name, tc := range map[string]struct {
		cfg     config
		install bool
	}{
		"nothing":                        {config{}, false},
		"catalog entries only":           {config{Tasks: entry}, true},
		"catalog entries and in_process": {config{Tasks: entry, Execution: executionConfig{CatalogExec: catalogExecInProcess}}, true},
		"scripts only":                   {config{Execution: executionConfig{ManagedScripts: true}}, true},
		"catalog_exec launcher no tasks": {config{Execution: executionConfig{CatalogExec: catalogExecLauncher}}, true},
		"allow_root only":                {config{Execution: executionConfig{AllowRoot: &allowRoot{ScopeIDs: []string{execScope}, Environments: []string{"prod"}}}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			// This test is about what gets installed; the Phase 3 refusal of in_process has its own tests.
			allowInProcessForTest(t)
			s := newSetupRun(t)
			if err := runSetup(tc.cfg, shippedConfigPath, s.deps(), &s.out); err != nil {
				t.Fatal(err)
			}
			got := s.files()
			if tc.install && !reflect.DeepEqual(got, optedInUnits) || !tc.install && len(got) != 0 {
				t.Fatalf("files %v, install %v", got, tc.install)
			}
		})
	}
}

func TestSetupInstallForCatalogEntriesIsIdempotentAndRemovedWhenTheyGo(t *testing.T) {
	s := newSetupRun(t)
	cfg := config{Tasks: []task{catalogTask("a")}}
	run := func(c config) {
		t.Helper()
		if err := runSetup(c, shippedConfigPath, s.deps(), &s.out); err != nil {
			t.Fatal(err)
		}
	}
	run(cfg)
	s.wantCalls(callReload, callEnable, callRestart)
	run(cfg)
	s.wantCalls(callEnable)
	run(config{})
	s.wantCalls(callDisable, callReload)
}

func TestSetupWarnsAboutReadWritePathsOverrides(t *testing.T) {
	allowInProcessForTest(t)
	tasks := []task{catalogTask("a")}
	for name, tc := range map[string]struct {
		cfg      config
		override bool
		want     string // substring; "" means no warning at all
	}{
		"launcher model with override":    {config{Tasks: tasks, Execution: executionConfig{CatalogExec: catalogExecLauncher}}, true, "are NOT writable to catalog entries"},
		"entries, in_process, override":   {config{Tasks: tasks}, true, "catalog task units will not inherit"},
		"launcher model without override": {config{Tasks: tasks, Execution: executionConfig{CatalogExec: catalogExecLauncher}}, false, ""},
		"scripts only, override":          {config{Execution: executionConfig{ManagedScripts: true}}, true, ""},
		"no entries, launcher, no tasks":  {config{Execution: executionConfig{CatalogExec: catalogExecLauncher}}, true, "are NOT writable"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetupRun(t)
			if tc.override {
				s.override("/srv/data /var/lib/app", dropInDir+"rw.conf")
			}
			if err := runSetup(tc.cfg, shippedConfigPath, s.deps(), &s.out); err != nil {
				t.Fatal(err)
			}
			got := s.out.String()
			if tc.want == "" {
				if strings.Contains(got, "warning") {
					t.Fatalf("unexpected warning: %q", got)
				}
				return
			}
			for _, w := range []string{tc.want, "/srv/data", "/var/lib/app", "rw.conf", "read_write_paths"} {
				if !strings.Contains(got, w) {
					t.Fatalf("output lacks %q: %q", w, got)
				}
			}
		})
	}
	// Detection that fails is a warning, never a setup failure.
	s := newSetupRun(t)
	s.showErr = errors.New("no systemd")
	if err := runSetup(config{Tasks: tasks}, shippedConfigPath, s.deps(), &s.out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.out.String(), "could not check") {
		t.Fatalf("output %q", s.out.String())
	}
}

func (s *setupRun) check(cfg config) error {
	s.out.Reset()
	s.host = fakeHost(nil, nil)
	return runCatalogLauncherCheck(context.Background(), cfg, shippedConfigPath, s.deps(), &s.out)
}

func (s *setupRun) install(cfg config) {
	s.t.Helper()
	if err := runSetup(cfg, shippedConfigPath, s.deps(), &s.out); err != nil {
		s.t.Fatal(err)
	}
	s.calls = nil
}

func TestCatalogLauncherCheckReport(t *testing.T) {
	cfg := config{Tasks: []task{catalogTask("a"), catalogTask("b")}}
	t.Run("everything passes", func(t *testing.T) {
		s := newSetupRun(t)
		s.install(cfg)
		if err := s.check(cfg); err != nil {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
		if got := s.out.String(); strings.Contains(got, "FAIL") || strings.Count(got, "[PASS]") != 4 || !strings.Contains(got, "result: PASS") {
			t.Fatalf("report:\n%s", got)
		}
		if len(s.calls) != 0 {
			t.Fatalf("the check changed something: %v", s.calls)
		}
	})
	t.Run("launcher not installed", func(t *testing.T) {
		s := newSetupRun(t)
		if err := s.check(cfg); err == nil || !strings.Contains(s.out.String(), "is not installed") {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
		if s.files() != nil {
			t.Fatal("the check must not install anything")
		}
	})
	t.Run("unit file differs", func(t *testing.T) {
		s := newSetupRun(t)
		s.install(cfg)
		os.WriteFile(s.path(launcherServiceUnit), []byte("[Service]\n"), 0o644)
		if err := s.check(cfg); err == nil || !strings.Contains(s.out.String(), "differs from this release") {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
	})
	t.Run("socket not enabled or not active", func(t *testing.T) {
		for prop, v := range map[string]string{"UnitFileState": "disabled", "ActiveState": "inactive"} {
			s := newSetupRun(t)
			s.install(cfg)
			s.setProp(prop+" "+launcherSocketUnit, v)
			if err := s.check(cfg); err == nil || !strings.Contains(s.out.String(), "[FAIL] launcher") || !strings.Contains(s.out.String(), v) {
				t.Fatalf("%s: %v\n%s", prop, err, s.out.String())
			}
		}
	})
	t.Run("launcher process binary", func(t *testing.T) {
		s := newSetupRun(t)
		s.install(cfg)
		s.procDir, s.binary = t.TempDir(), filepath.Join(t.TempDir(), "webkit-runner")
		os.WriteFile(s.binary, []byte("new"), 0o755)
		s.setProp("MainPID "+launcherServiceUnit, "4242")
		pidDir := filepath.Join(s.procDir, "4242")
		os.Mkdir(pidDir, 0o755)
		exe := filepath.Join(pidDir, "exe")
		// The process runs the file that is installed now.
		os.Symlink(s.binary, exe)
		if err := s.check(cfg); err != nil || !strings.Contains(s.out.String(), "runs the installed binary") {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
		// The binary was replaced by a rename: the path exists, but it is another file than the process runs.
		old := filepath.Join(t.TempDir(), "old")
		os.WriteFile(old, []byte("old"), 0o755)
		os.Remove(exe)
		os.Symlink(old, exe)
		if err := s.check(cfg); err == nil || !strings.Contains(s.out.String(), "replaced since it started") {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
		// The process image is gone or unreadable.
		os.Remove(exe)
		if err := s.check(cfg); err == nil || !strings.Contains(s.out.String(), "cannot read the executable") {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
	})
	t.Run("launcher process image right after a restart", func(t *testing.T) {
		setup := func() (s *setupRun, link func(pid, target string)) {
			s = newSetupRun(t)
			s.install(cfg)
			s.procDir, s.binary = t.TempDir(), filepath.Join(t.TempDir(), "webkit-runner")
			os.WriteFile(s.binary, []byte("new"), 0o755)
			s.executor = filepath.Join(t.TempDir(), "systemd-executor")
			os.WriteFile(s.executor, []byte("exec"), 0o755)
			link = func(pid, target string) {
				os.MkdirAll(filepath.Join(s.procDir, pid), 0o755)
				exe := filepath.Join(s.procDir, pid, "exe")
				os.Remove(exe)
				if target != "" {
					os.Symlink(target, exe)
				}
			}
			return s, link
		}
		t.Run("systemd-executor, then the binary", func(t *testing.T) {
			s, link := setup()
			s.setProp("MainPID "+launcherServiceUnit, "10")
			link("10", s.executor)
			s.onSleep = func(n int) {
				if n == 3 {
					link("10", s.binary)
				}
			}
			if err := s.check(cfg); err != nil || !strings.Contains(s.out.String(), "runs the installed binary") {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			if s.slept != 3 {
				t.Fatalf("slept %d times, want 3 (one per reading that still showed the executor)", s.slept)
			}
		})
		t.Run("a permission error is final and does not wait", func(t *testing.T) {
			for _, errno := range []error{syscall.EACCES, syscall.EPERM} {
				s, link := setup()
				s.setProp("MainPID "+launcherServiceUnit, "10")
				link("10", s.executor)
				d := s.deps()
				start := s.clock
				d.stat = func(path string) (fs.FileInfo, error) {
					if strings.HasSuffix(path, "/exe") {
						return nil, &fs.PathError{Op: "stat", Path: path, Err: errno}
					}
					return os.Stat(path)
				}
				problem, _ := launcherBinaryProblem(d)
				if !strings.Contains(problem, "cannot read the executable of launcher process 10") || strings.Contains(problem, "after waiting") || !strings.Contains(problem, "run --check as root") {
					t.Fatalf("%v: problem %q", errno, problem)
				}
				if s.slept != 0 || !s.clock.Equal(start) {
					t.Fatalf("%v: slept %d times (clock advanced %s), want none", errno, s.slept, s.clock.Sub(start))
				}
			}
		})
		t.Run("still the executor at the deadline", func(t *testing.T) {
			s, link := setup()
			s.setProp("MainPID "+launcherServiceUnit, "10")
			link("10", s.executor)
			err := s.check(cfg)
			out := s.out.String()
			if err == nil || !strings.Contains(out, "does not run the installed") || !strings.Contains(out, "systemd-executor") || !strings.Contains(out, "after waiting 5s") {
				t.Fatalf("%v\n%s", err, out)
			}
			if s.slept != 50 {
				t.Fatalf("slept %d times, want 50 (5 s in 100 ms steps)", s.slept)
			}
		})
		t.Run("a binary replaced on disk is reported after the wait without the executor hint", func(t *testing.T) {
			s, link := setup()
			s.setProp("MainPID "+launcherServiceUnit, "10")
			old := filepath.Join(t.TempDir(), "old")
			os.WriteFile(old, []byte("old"), 0o755)
			link("10", old)
			err := s.check(cfg)
			if out := s.out.String(); err == nil || !strings.Contains(out, "replaced since it started") || strings.Contains(out, "systemd starts") {
				t.Fatalf("%v\n%s", err, out)
			}
		})
		t.Run("MainPID changes during the wait", func(t *testing.T) {
			s, link := setup()
			s.setProp("MainPID "+launcherServiceUnit, "10")
			old := filepath.Join(t.TempDir(), "old")
			os.WriteFile(old, []byte("old"), 0o755)
			link("10", old) // the old process, being stopped
			s.onSleep = func(n int) {
				if n == 2 {
					s.setProp("MainPID "+launcherServiceUnit, "11")
					link("11", s.executor)
				}
				if n == 4 {
					link("11", s.binary)
				}
			}
			if err := s.check(cfg); err != nil || !strings.Contains(s.out.String(), "runs the installed binary") {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			// The reading follows the new PID: the stale PID 10 would still have failed.
			if s.slept != 4 {
				t.Fatalf("slept %d, want 4", s.slept)
			}
		})
		t.Run("MainPID drops to 0 during the wait: the launcher starts on demand", func(t *testing.T) {
			s, link := setup()
			s.setProp("MainPID "+launcherServiceUnit, "10")
			link("10", s.executor)
			s.onSleep = func(int) { s.setProp("MainPID "+launcherServiceUnit, "0") }
			if err := s.check(cfg); err != nil || !strings.Contains(s.out.String(), "starts on demand") || s.slept != 1 {
				t.Fatalf("%v slept %d\n%s", err, s.slept, s.out.String())
			}
		})
		t.Run("the executable is unreadable for a moment", func(t *testing.T) {
			s, link := setup()
			s.setProp("MainPID "+launcherServiceUnit, "10")
			link("10", "")
			s.onSleep = func(n int) {
				if n == 2 {
					link("10", s.binary)
				}
			}
			if err := s.check(cfg); err != nil || !strings.Contains(s.out.String(), "runs the installed binary") || s.slept != 2 {
				t.Fatalf("%v slept %d\n%s", err, s.slept, s.out.String())
			}
		})
		t.Run("unreadable until the deadline", func(t *testing.T) {
			s, link := setup()
			s.setProp("MainPID "+launcherServiceUnit, "10")
			link("10", "")
			if err := s.check(cfg); err == nil || !strings.Contains(s.out.String(), "cannot read the executable") || s.slept != 50 {
				t.Fatalf("%v slept %d\n%s", err, s.slept, s.out.String())
			}
		})
		t.Run("a settled process does not wait", func(t *testing.T) {
			s, link := setup()
			s.setProp("MainPID "+launcherServiceUnit, "10")
			link("10", s.binary)
			if err := s.check(cfg); err != nil || s.slept != 0 {
				t.Fatalf("%v slept %d\n%s", err, s.slept, s.out.String())
			}
		})
	})
	t.Run("setup runs from another binary than the installed one", func(t *testing.T) {
		s := newSetupRun(t)
		s.install(cfg)
		s.procDir, s.binary = t.TempDir(), filepath.Join(t.TempDir(), "webkit-runner")
		os.WriteFile(s.binary, []byte("x"), 0o755)
		s.setProp("MainPID "+launcherServiceUnit, "7")
		os.Mkdir(filepath.Join(s.procDir, "7"), 0o755)
		os.Symlink(s.binary, filepath.Join(s.procDir, "7", "exe"))
		other := filepath.Join(t.TempDir(), "other")
		os.WriteFile(other, []byte("y"), 0o755)
		d := s.deps()
		d.selfExe = func() (string, error) { return other, nil }
		if problem, note := launcherBinaryProblem(d); problem != "" || !strings.Contains(note, "this setup runs "+other) {
			t.Fatalf("%q %q", problem, note)
		}
	})
	t.Run("the report never claims launcher/2 and says where it is confirmed", func(t *testing.T) {
		s := newSetupRun(t)
		s.install(cfg)
		if err := s.check(cfg); err != nil || !strings.Contains(s.out.String(), "task_launcher/1 advertisement") {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
	})
	t.Run("a BindPaths override is a note", func(t *testing.T) {
		s := newSetupRun(t)
		s.install(cfg)
		s.setProp("BindPaths", "/srv/x")
		if err := s.check(cfg); err != nil || !strings.Contains(s.out.String(), "BindPaths= /srv/x") {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
	})
	t.Run("override remains", func(t *testing.T) {
		s := newSetupRun(t)
		s.install(cfg)
		s.override("/srv/data", dropInDir+"rw.conf")
		err := s.check(cfg)
		got := s.out.String()
		if err == nil || !strings.Contains(got, "[FAIL] ReadWritePaths=") || !strings.Contains(got, "/srv/data") || strings.Count(got, "[PASS]") != 3 {
			t.Fatalf("%v\n%s", err, got)
		}
	})
	t.Run("override cannot be read (fail closed)", func(t *testing.T) {
		s := newSetupRun(t)
		s.install(cfg)
		s.host = fakeHost(nil, nil)
		d := s.deps()
		show := d.show
		d.show = func(property, unit string) (string, error) {
			if property == "ReadWritePaths" {
				return "", errors.New("boom")
			}
			return show(property, unit)
		}
		var out bytes.Buffer
		err := runCatalogLauncherCheck(context.Background(), cfg, shippedConfigPath, d, &out)
		if got := out.String(); err == nil || !strings.Contains(got, "[FAIL] ReadWritePaths=: cannot tell") || strings.Count(got, "[PASS]") != 3 {
			t.Fatalf("%v\n%s", err, got)
		}
	})
	t.Run("an entry invalid for task units", func(t *testing.T) {
		bad := catalogTask("bad")
		bad.WorkingDir = "/home/ops/jobs"
		withBad := config{Tasks: []task{catalogTask("a"), bad}}
		s := newSetupRun(t)
		s.install(withBad)
		err := s.check(withBad)
		got := s.out.String()
		if err == nil || !strings.Contains(got, `catalog entry "bad"`) || strings.Contains(got, `catalog entry "a"`) || !strings.Contains(got, "cannot see") {
			t.Fatalf("%v\n%s", err, got)
		}
	})
	t.Run("all failures are reported together", func(t *testing.T) {
		bad := catalogTask("bad")
		bad.WorkingDir = "/tmp/x"
		s := newSetupRun(t)
		s.override("/srv/data", dropInDir+"rw.conf")
		if err := s.check(config{Tasks: []task{bad}}); err == nil || strings.Count(s.out.String(), "[FAIL]") != 3 || !strings.Contains(s.out.String(), "3 failed") {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
	})
	t.Run("no entries", func(t *testing.T) {
		s := newSetupRun(t)
		s.install(config{Execution: executionConfig{ManagedScripts: true}})
		if err := s.check(config{}); err != nil || !strings.Contains(s.out.String(), "0 entries") {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
	})
	t.Run("another config path", func(t *testing.T) {
		s := newSetupRun(t)
		if err := runCatalogLauncherCheck(context.Background(), config{}, "/etc/other.json", s.deps(), &s.out); err == nil {
			t.Fatal("expected an error")
		}
	})
}

// The check forces the launcher model: an entry that the in-process model accepts but a task unit cannot run fails,
// whatever catalog_exec says today.
func TestCatalogLauncherCheckIgnoresTheCurrentCatalogExec(t *testing.T) {
	bad := catalogTask("bad")
	bad.WorkingDir = "/home/x"
	s := newSetupRun(t)
	cfg := config{Tasks: []task{bad}}
	s.install(cfg)
	if err := s.check(cfg); err == nil || !strings.Contains(s.out.String(), `"bad"`) {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
}

func TestSetupWarnsAboutBindPathsAndReloadsWhenSystemdAsks(t *testing.T) {
	tasks := []task{catalogTask("a")}
	s := newSetupRun(t)
	s.setProp("BindPaths", "/srv/mnt")
	if err := runSetup(config{Tasks: tasks}, shippedConfigPath, s.deps(), &s.out); err != nil {
		t.Fatal(err)
	}
	if got := s.out.String(); !strings.Contains(got, "BindPaths= /srv/mnt") || !strings.Contains(got, "do not inherit") {
		t.Fatalf("output %q", got)
	}
	// Identical files, but systemd still holds an older version (an earlier daemon-reload failed): reload again.
	s.calls = nil
	s.setProp("NeedDaemonReload "+launcherServiceUnit, "yes")
	if err := runSetup(config{Tasks: tasks}, shippedConfigPath, s.deps(), &s.out); err != nil {
		t.Fatal(err)
	}
	s.wantCalls(callReload, callEnable, callRestart)
}

// The flag combinations of `webkit-runner setup`.
func TestDispatchSetup(t *testing.T) {
	allowInProcessForTest(t)
	cfg := config{Tasks: []task{catalogTask("a")}}
	for name, tc := range map[string]struct {
		flags    setupFlags
		err      string // "" = no error
		installs bool   // runSetup ran (it writes the units)
		reports  bool   // the checks ran
	}{
		"plain":                         {setupFlags{}, "", true, false},
		"catalog-launcher --check":      {setupFlags{catalogLauncher: true, check: true}, "catalog-launcher check failed", false, true}, // not installed: the check fails
		"catalog-launcher (the switch)": {setupFlags{catalogLauncher: true}, "switch refused", false, true},                             // the same checks fail: nothing written
		"catalog-launcher --undo":       {setupFlags{catalogLauncher: true, undo: true}, "", false, false},
		"--check alone":                 {setupFlags{check: true}, "belong to --catalog-launcher", false, false},
		"--undo alone":                  {setupFlags{undo: true}, "belong to --catalog-launcher", false, false},
		"--no-restart alone":            {setupFlags{noRestart: true}, "belong to --catalog-launcher", false, false},
		"--check --undo":                {setupFlags{catalogLauncher: true, check: true, undo: true}, "only reports", false, false},
		"--check --no-restart":          {setupFlags{catalogLauncher: true, check: true, noRestart: true}, "only reports", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetupRun(t)
			s.host = fakeHost(nil, nil)
			err := dispatchSetup(context.Background(), cfg, shippedConfigPath, tc.flags, s.deps(), &s.out)
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Fatalf("err %v, want %q", err, tc.err)
			}
			if got := len(s.files()) > 0; got != tc.installs {
				t.Fatalf("units written %v (%v), want %v", got, s.files(), tc.installs)
			}
			if got := strings.Contains(s.out.String(), "[FAIL]") || strings.Contains(s.out.String(), "[PASS]"); got != tc.reports {
				t.Fatalf("checks ran %v, want %v: %q", got, tc.reports, s.out.String())
			}
		})
	}
}

// Why the check does not ask the launcher: it serves the runner's cgroup only, so a request from any other process
// (an admin shell running setup) is refused, and the old probe could never pass on a real host. This wires the real
// launcher.serve to the real client, with the peer in an admin session's cgroup, then in the runner's.
func TestLauncherRefusesTheFeaturesProbeFromAnAdminShell(t *testing.T) {
	newLauncher := func(cgroup string) *launcher {
		return &launcher{peer: func(*net.UnixConn) (peerInfo, error) { return peerInfo{cgroup: cgroup, setuid: true}, nil }, conns: make(chan struct{}, 1)}
	}
	listen := func() (*net.UnixListener, string) {
		sock := filepath.Join(t.TempDir(), "l.sock")
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		return ln, sock
	}
	// An admin shell: the launcher's own decision, read from the server side (the client may see it as a reset or a
	// broken pipe, which depends on timing, so the client is not asserted).
	ln, sock := listen()
	replies := make(chan launcherReply, 1)
	go func() {
		c, err := ln.AcceptUnix()
		if err != nil {
			replies <- launcherReply{Error: err.Error()}
			return
		}
		defer c.Close()
		reply, _ := newLauncher("/user.slice/user-0.slice/session-3.scope").handle(c)
		replies <- reply
	}()
	client, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
	if r := <-replies; r.OK || r.Error != launcherErrPeer {
		t.Fatalf("an admin shell was not refused as a foreign peer: %+v", r)
	}
	// The runner's cgroup is served over the same real path, so the refusal above is about the peer and nothing else.
	ln2, sock2 := listen()
	go func() {
		if c, err := ln2.AcceptUnix(); err == nil {
			newLauncher(runnerCgroup).serve(c)
		}
	}()
	if r, err := (socketLauncher{path: sock2}).call(context.Background(), launcherRequest{V: launcherSchemaV2, Op: "features"}); err != nil || !r.OK {
		t.Fatalf("the runner's cgroup is refused: %+v %v", r, err)
	}
}

func TestSetupWarnsWhenTheRunnerUnitSetsUser(t *testing.T) {
	cfg := config{Tasks: []task{catalogTask("a")}}
	s := newSetupRun(t)
	if err := runSetup(cfg, shippedConfigPath, s.deps(), &s.out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.out.String(), "User=") {
		t.Fatalf("unexpected warning: %q", s.out.String())
	}
	s2 := newSetupRun(t)
	s2.setProp("User", "root")
	if err := runSetup(cfg, shippedConfigPath, s2.deps(), &s2.out); err != nil {
		t.Fatal(err)
	}
	if got := s2.out.String(); !strings.Contains(got, "sets User=root") || !strings.Contains(got, "CAP_SETUID") {
		t.Fatalf("output %q", got)
	}
}
