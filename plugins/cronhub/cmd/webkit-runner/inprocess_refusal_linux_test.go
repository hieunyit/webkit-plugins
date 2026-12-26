package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"
)

func allowInProcessForTest(t *testing.T) {
	t.Helper()
	old := refuseInProcessUnderSystemd
	refuseInProcessUnderSystemd = false
	t.Cleanup(func() { refuseInProcessUnderSystemd = old })
}

func fakeReads(files map[string]string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		if v, ok := files[path]; ok {
			return []byte(v), nil
		}
		return nil, os.ErrNotExist
	}
}

const unitV2 = "0::/system.slice/webkit-runner.service\n"

// 3D, runner-privilege.md 3.1: under systemd (the unit's own cgroup) in_process is refused for a runner with catalog
// entries; in a container (image or system container) and without entries it stays.
func TestInProcessRefusedUnderSystemdOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		model, cgroup string
		tasks         int
		container     bool
		refused       bool
	}{
		"systemd unit, in_process":              {catalogExecInProcess, unitV2, 1, false, true},
		"trailing slash":                        {catalogExecInProcess, "0::/system.slice/webkit-runner.service/\n", 1, false, true},
		"custom slice":                          {catalogExecInProcess, "0::/foo.slice/webkit-runner.service\n", 1, false, true},
		"cgroup v1 name=systemd":                {catalogExecInProcess, "12:cpu,cpuacct:/\n1:name=systemd:/system.slice/webkit-runner.service\n0::/\n", 1, false, true},
		"cgroup v1 with a controller list":      {catalogExecInProcess, "2:name=systemd,cpu:/system.slice/webkit-runner.service\n", 1, false, true},
		"no catalog entries":                    {catalogExecInProcess, unitV2, 0, false, false},
		"launcher":                              {catalogExecLauncher, unitV2, 1, false, false},
		"docker cgroup":                         {catalogExecInProcess, "0::/\n", 1, false, false},
		"nested path":                           {catalogExecInProcess, "0::/docker/abc123\n", 1, false, false},
		"other unit":                            {catalogExecInProcess, "0::/system.slice/other.service\n", 1, false, false},
		"below the unit":                        {catalogExecInProcess, "0::/system.slice/webkit-runner.service/x\n", 1, false, false},
		"a controller line that is not systemd": {catalogExecInProcess, "4:cpu:/system.slice/webkit-runner.service\n", 1, false, false},
		"cgroup unreadable":                     {catalogExecInProcess, "", 1, false, false},
		"system container (trusted marker)":     {catalogExecInProcess, unitV2, 1, true, false},
		"container image (dockerenv)":           {catalogExecInProcess, unitV2, 1, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"/proc/self/cgroup": tc.cgroup}
			if tc.cgroup == "" {
				delete(files, "/proc/self/cgroup")
			}
			err := checkInProcessUnderSystemd(tc.model, tc.tasks, fakeReads(files), func() bool { return tc.container })
			if tc.refused != (err != nil) {
				t.Fatalf("refused %v, err %v", tc.refused, err)
			}
			if err != nil && (!errors.Is(err, errCatalogInProcessUnderSystemd) || exitStatus(err) != exitCatalogModel) {
				t.Fatalf("%v exit %d", err, exitStatus(err))
			}
		})
	}
}

func TestInProcessRefusalIsOffWhenTheBuildSwitchIsOff(t *testing.T) {
	allowInProcessForTest(t)
	if err := checkInProcessUnderSystemd(catalogExecInProcess, 1, fakeReads(map[string]string{"/proc/self/cgroup": unitV2}), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
}

// The wiring of `run`: the refusal is reached from runCLI with the resolved model and the number of entries. (Two mutants
// survived the unit tests: the call removed, and an empty model passed.)
func TestRunCLIRefusesInProcessUnderSystemd(t *testing.T) {
	for name, tc := range map[string]struct {
		catalogExec string
		tasks       int
		cgroup      string
		marker      bool
		refused     bool
	}{
		"in_process with entries under systemd": {catalogExecInProcess, 1, unitV2, false, true},
		"unset, holds CAP_SETUID, with entries": {"", 1, unitV2, false, true},
		"launcher":                              {catalogExecLauncher, 1, unitV2, false, false},
		"no entries":                            {catalogExecInProcess, 0, unitV2, false, false},
		"container cgroup":                      {catalogExecInProcess, 1, "0::/\n", false, false},
		"system container (setup's marker)":     {catalogExecInProcess, 1, unitV2, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := config{StateDir: stateDirPath}
			cfg.Execution.CatalogExec = tc.catalogExec
			for i := 0; i < tc.tasks; i++ {
				cfg.Tasks = append(cfg.Tasks, catalogTask("e"))
			}
			setCLIHost(t, cliHost{euid: testRunnerUID, cfg: cfg}, passwdWithRunner)
			// The production container signal (the marker of setup) is used, not a stub.
			marker := markerHost(t)
			if tc.marker {
				if err := os.WriteFile(marker, []byte(markerText("lxc", testMachineID)), 0o644); err != nil {
					t.Fatal(err)
				}
				_ = os.Chmod(marker, 0o644)
			}
			dir := t.TempDir()
			cfg.StateDir = dir
			loadConfigFn = func(string) (config, error) { return cfg, nil }
			oldL, oldR := lstatFn, inProcessReadFn
			lstatFn = func(p string) (fs.FileInfo, error) {
				info, err := os.Lstat(p)
				switch {
				case err != nil:
					return nil, err
				case p == dir:
					return fakeInfo{mode: os.ModeDir | 0700, uid: testRunnerUID}, nil
				case strings.HasPrefix(p, dir+"/"):
					return fakeInfo{mode: info.Mode(), uid: testRunnerUID}, nil
				}
				return fakeInfo{mode: os.ModeDir | 0755, uid: 0}, nil
			}
			inProcessReadFn = fakeReads(map[string]string{"/proc/self/cgroup": tc.cgroup})
			t.Cleanup(func() { lstatFn, inProcessReadFn = oldL, oldR })
			ctx, cancel := context.WithCancel(context.Background())
			cancel() // anything that gets past the refusal stops at once
			err := runCLI(ctx, []string{"run", "--config", "/etc/webkit-runner/runner.json"}, strings.NewReader(""))
			got := errors.Is(err, errCatalogInProcessUnderSystemd)
			if got != tc.refused {
				t.Fatalf("refused %v, err %v", got, err)
			}
			if got && exitStatus(err) != exitCatalogModel {
				t.Fatalf("exit %d", exitStatus(err))
			}
		})
	}
}

// Plain setup stops before postinst restarts anything.
func TestSetupRefusesAMachineThatWouldRunInProcess(t *testing.T) {
	entry := []task{catalogTask("a")}
	for name, tc := range map[string]struct {
		cfg       config
		bound     string
		showErr   bool
		container bool
		refuse    bool
	}{
		"pinned in_process":                   {config{Tasks: entry, Execution: executionConfig{CatalogExec: catalogExecInProcess}}, "", false, false, true},
		"unset, unit holds CAP_SETUID":        {config{Tasks: entry}, "cap_setuid cap_setgid cap_kill", false, false, true},
		"unset, all capabilities (no limit)":  {config{Tasks: entry}, "cap_chown cap_setuid", false, false, true},
		"unset, systemctl show fails":         {config{Tasks: entry}, "", true, false, true},
		"unset, Phase 2 drop-in (empty)":      {config{Tasks: entry}, "", false, false, false},
		"launcher pinned":                     {config{Tasks: entry, Execution: executionConfig{CatalogExec: catalogExecLauncher}}, "cap_setuid", false, false, false},
		"pinned in_process, no entries":       {config{Execution: executionConfig{CatalogExec: catalogExecInProcess}}, "", false, false, false},
		"pinned in_process, system container": {config{Tasks: entry, Execution: executionConfig{CatalogExec: catalogExecInProcess}}, "", false, true, false},
		"unset, show fails, container":        {config{Tasks: entry}, "", true, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetupRun(t)
			d := s.deps()
			d.show = func(p, _ string) (string, error) {
				if p == "CapabilityBoundingSet" {
					if tc.showErr {
						return "", errors.New("no bus")
					}
					return tc.bound, nil
				}
				return "", nil
			}
			read := d.readFile
			d.readFile = func(p string) ([]byte, error) {
				if tc.container && p == "/run/systemd/container" {
					return []byte("lxc\n"), nil
				}
				return read(p)
			}
			err := runSetup(tc.cfg, shippedConfigPath, d, &s.out)
			if tc.refuse != (err != nil) {
				t.Fatalf("refuse %v, err %v", tc.refuse, err)
			}
			// B1/F2: the refusal installs the launcher units first (so that the command it names works), restarts nothing and
			// has its own exit status, which postinst reads.
			if err != nil {
				if !strings.Contains(err.Error(), "refuses the in-process") || !errors.Is(err, errSetupInProcessRefusal) || exitStatus(err) != exitSetupNeedsLauncherSwitch ||
					!strings.Contains(err.Error(), "setup --catalog-launcher") || !reflect.DeepEqual(s.files(), optedInUnits) {
					t.Fatalf("%v, exit %d, files %v", err, exitStatus(err), s.files())
				}
				for _, c := range s.calls {
					if strings.Contains(c[0], "restart") {
						t.Fatalf("the refusal restarted something: %v", s.calls)
					}
				}
			}
		})
	}
}

// K14: setup's own container verdict reads /.dockerenv (the image of a container). A machine with it is no refusal, with the
// in_process model pinned, and without it the same configuration is refused.
func TestSetupRefusalIsLiftedByDockerenv(t *testing.T) {
	cfg := config{Tasks: []task{catalogTask("a")}, Execution: executionConfig{CatalogExec: catalogExecInProcess}}
	for name, dockerenv := range map[string]bool{"/.dockerenv present": true, "no /.dockerenv": false} {
		t.Run(name, func(t *testing.T) {
			s := newSetupRun(t)
			d := s.deps()
			base := d.stat
			d.stat = func(p string) (fs.FileInfo, error) {
				if p == "/.dockerenv" && dockerenv {
					return os.Stat(s.dir)
				}
				return base(p)
			}
			err := runSetup(cfg, shippedConfigPath, d, &s.out)
			if dockerenv != (err == nil) {
				t.Fatalf("dockerenv %v: err %v", dockerenv, err)
			}
		})
	}
}

// ---- the container marker (3D, B2): one signal for setup and for the runner

// markerHost points the marker at a temporary directory and makes the test user stand for root.
const testMachineID = "0123456789abcdef"

func markerHost(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	op, oo, od := containerMarkerPath, containerMarkerOwner, containerMarkerDirCheck
	containerMarkerPath = dir + "/container"
	oid := machineIDFn
	machineIDFn = func() string { return testMachineID }
	t.Cleanup(func() { machineIDFn = oid })
	containerMarkerOwner = uint32(os.Getuid())
	containerMarkerDirCheck = func(string) error { return nil }
	t.Cleanup(func() { containerMarkerPath, containerMarkerOwner, containerMarkerDirCheck = op, oo, od })
	return containerMarkerPath
}

// On LXC, LXD, Proxmox and nspawn the runner cannot see the container (the unit hides /run/systemd and the runner may not read
// /proc/1/environ), but setup can. Setup records its verdict; the runner reads it. The two outcomes must agree.
func TestContainerVerdictOfSetupAndRunnerAgree(t *testing.T) {
	entry := []task{catalogTask("a")}
	for name, tc := range map[string]struct {
		setupSees map[string]string
		container bool
	}{
		"lxc by /run/systemd/container": {map[string]string{"/run/systemd/container": "lxc\n"}, true},
		"container by pid 1 environ":    {map[string]string{"/proc/1/environ": "HOME=/\x00container=lxc\x00"}, true},
		"bare metal":                    {nil, false},
		"pid 1 environ without it":      {map[string]string{"/proc/1/environ": "HOME=/\x00"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			marker := markerHost(t)
			s := newSetupRun(t)
			d := s.deps()
			d.containerMarker = marker
			base := d.readFile
			d.readFile = func(p string) ([]byte, error) {
				if p == machineIDPath {
					return []byte(testMachineID + "\n"), nil
				}
				if v, ok := tc.setupSees[p]; ok {
					return []byte(v), nil
				}
				if p == "/run/systemd/container" || p == "/proc/1/environ" {
					return nil, os.ErrNotExist
				}
				return base(p)
			}
			cfg := config{Tasks: entry, Execution: executionConfig{CatalogExec: catalogExecInProcess}}
			setupErr := runSetup(cfg, shippedConfigPath, d, &s.out)
			// The runner sees none of the live signals: only the marker, through the real trusted-file rules.
			runnerErr := checkInProcessUnderSystemd(catalogExecInProcess, 1, fakeReads(map[string]string{"/proc/self/cgroup": unitV2}), containerAtRuntime)
			if (setupErr == nil) != tc.container || (runnerErr == nil) != tc.container || (setupErr == nil) != (runnerErr == nil) {
				t.Fatalf("container %v: setup %v, runner %v", tc.container, setupErr, runnerErr)
			}
		})
	}
}

func TestContainerMarkerIsWrittenOnContainersAndRemovedOtherwise(t *testing.T) {
	marker := markerHost(t)
	s := newSetupRun(t)
	d := s.deps()
	d.containerMarker = marker
	base := d.readFile
	inContainer := true
	d.readFile = func(p string) ([]byte, error) {
		if p == machineIDPath {
			return []byte(testMachineID + "\n"), nil
		}
		if p == "/run/systemd/container" {
			if inContainer {
				return []byte("lxc\n"), nil
			}
			return nil, os.ErrNotExist
		}
		return base(p)
	}
	var out strings.Builder
	if _, err := syncContainerMarker(d, &out); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(marker)
	data, _ := os.ReadFile(marker)
	if err != nil || info.Mode().Perm() != 0o644 || string(data) != markerText("lxc", testMachineID) {
		t.Fatalf("marker %v %v %q", info, err, data)
	}
	if !containerAtRuntime() {
		t.Fatal("the runner does not see the marker")
	}
	// Idempotent, and a marker that was loosened is put back to 0644.
	_ = os.Chmod(marker, 0o600)
	if _, err := syncContainerMarker(d, &out); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(marker); info.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", info.Mode())
	}
	// The host is not a container (any more): the file goes.
	inContainer = false
	if _, err := syncContainerMarker(d, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) || containerAtRuntime() {
		t.Fatalf("marker still there: %v", err)
	}
	// Nothing to remove is fine; a container whose marker cannot be written fails (the runner would not know).
	if _, err := syncContainerMarker(d, &out); err != nil {
		t.Fatal(err)
	}
	inContainer = true
	d.containerMarker = t.TempDir() + "/missing-dir/container"
	if _, err := syncContainerMarker(d, &out); err == nil {
		t.Fatal("an unwritable marker must fail setup")
	}
}

// A marker the runner cannot trust is no marker.
func TestContainerMarkerMustBeRootOwnedAndNotWritable(t *testing.T) {
	marker := markerHost(t)
	write := func(mode os.FileMode) {
		_ = os.Remove(marker)
		if err := os.WriteFile(marker, []byte(markerText("lxc", testMachineID)), mode); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(marker, mode)
	}
	write(0o644)
	if !containerAtRuntime() {
		t.Fatal("a trusted marker is refused")
	}
	for _, mode := range []os.FileMode{0o664, 0o646, 0o666, 0o622} {
		write(mode)
		if containerAtRuntime() {
			t.Fatalf("mode %o accepted", mode)
		}
	}
	// Owned by someone else than the required owner (the runner user, say).
	write(0o644)
	containerMarkerOwner = uint32(os.Getuid()) + 1
	if containerAtRuntime() {
		t.Fatal("a marker of another owner was accepted")
	}
	containerMarkerOwner = uint32(os.Getuid())
	// A symlink, an empty file and an untrusted directory are refused as well.
	_ = os.Remove(marker)
	if err := os.Symlink("/etc/hostname", marker); err != nil {
		t.Fatal(err)
	}
	if containerAtRuntime() {
		t.Fatal("a symlink was accepted")
	}
	write(0o644)
	if err := os.WriteFile(marker, nil, 0o644); err != nil || containerAtRuntime() {
		t.Fatalf("an empty marker was accepted (%v)", err)
	}
	write(0o644)
	containerMarkerDirCheck = func(string) error { return errors.New("directory not root-owned") }
	if containerAtRuntime() {
		t.Fatal("a marker in an untrusted directory was accepted")
	}
}

// The container image has /.dockerenv and no marker: the runner still sees it.
func TestContainerAtRuntimeSeesDockerenv(t *testing.T) {
	markerHost(t)
	old := containerExistsFn
	t.Cleanup(func() { containerExistsFn = old })
	containerExistsFn = func(p string) bool { return p == "/.dockerenv" }
	if !containerAtRuntime() {
		t.Fatal("the image's /.dockerenv is not seen")
	}
	containerExistsFn = func(string) bool { return false }
	if containerAtRuntime() {
		t.Fatal("no marker and no /.dockerenv, yet a container")
	}
}

// A marker that cannot be removed on a host that is not a container fails setup (a stale exemption must not stay).
func TestContainerMarkerRemovalFailureFails(t *testing.T) {
	s := newSetupRun(t)
	d := s.deps()
	dir := t.TempDir() + "/container"
	if err := os.MkdirAll(dir+"/x", 0o755); err != nil {
		t.Fatal(err)
	}
	d.containerMarker = dir // a non-empty directory cannot be removed
	d.readFile = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	if _, err := syncContainerMarker(d, &strings.Builder{}); err == nil {
		t.Fatal("a failed removal must be an error")
	}
}

// Bound to the machine: a marker that came along in a cloned image (another machine-id) is ignored, and setup rewrites it.
func TestContainerMarkerIsBoundToTheMachineID(t *testing.T) {
	marker := markerHost(t)
	write := func(text string) {
		if err := os.WriteFile(marker, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(marker, 0o644)
	}
	write(markerText("lxc", testMachineID))
	if !containerAtRuntime() {
		t.Fatal("the marker of this machine is refused")
	}
	for name, text := range map[string]string{
		"another machine":    markerText("lxc", "ffffffffffffffff"),
		"no id (old format)": "lxc\n",
		"empty id":           "lxc\n\n",
		"no type":            "\n" + testMachineID + "\n",
	} {
		write(text)
		if containerAtRuntime() {
			t.Fatalf("%s: the marker was accepted", name)
		}
	}
	// A machine without an id matches only a marker without one.
	machineIDFn = func() string { return "" }
	write(markerText("lxc", ""))
	if !containerAtRuntime() {
		t.Fatal("an empty machine id does not match its own marker")
	}
	// Setup on the clone rewrites the marker with the new id.
	machineIDFn = func() string { return "ffffffffffffffff" }
	write(markerText("lxc", testMachineID))
	if containerAtRuntime() {
		t.Fatal("the cloned marker was accepted")
	}
	s := newSetupRun(t)
	d := s.deps()
	d.containerMarker = marker
	d.readFile = func(p string) ([]byte, error) {
		switch p {
		case machineIDPath:
			return []byte("ffffffffffffffff\n"), nil
		case "/run/systemd/container":
			return []byte("lxc\n"), nil
		}
		return nil, os.ErrNotExist
	}
	if _, err := syncContainerMarker(d, &strings.Builder{}); err != nil || !containerAtRuntime() {
		t.Fatalf("setup did not re-bind the marker: %v", err)
	}
}

// The refusal tells the operator how a container records itself.
func TestInProcessRefusalMessageNamesSetupForContainers(t *testing.T) {
	err := checkInProcessUnderSystemd(catalogExecInProcess, 1, fakeReads(map[string]string{"/proc/self/cgroup": unitV2}), func() bool { return false })
	if err == nil || !strings.Contains(err.Error(), "run `webkit-runner setup` as root to record it") {
		t.Fatalf("%v", err)
	}
}

// runSetup-level: on a container whose marker cannot be written, setup fails before it writes or runs anything.
func TestSetupFailsWithoutWritingWhenTheContainerMarkerCannotBeWritten(t *testing.T) {
	s := newSetupRun(t)
	d := s.deps()
	d.containerMarker = t.TempDir() + "/no-such-dir/container"
	base := d.readFile
	d.readFile = func(p string) ([]byte, error) {
		if p == "/run/systemd/container" {
			return []byte("lxc\n"), nil
		}
		return base(p)
	}
	cfg := config{Tasks: []task{catalogTask("a")}, Execution: executionConfig{CatalogExec: catalogExecInProcess}}
	err := runSetup(cfg, shippedConfigPath, d, &s.out)
	if err == nil || !strings.Contains(err.Error(), "record that this host is a container") {
		t.Fatalf("err %v", err)
	}
	if files := s.files(); len(files) != 0 || len(s.calls) != 0 {
		t.Fatalf("setup wrote %v and ran %v before failing", files, s.calls)
	}
}
