package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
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

func noPath(string) bool { return false }

const unitV2 = "0::/system.slice/webkit-runner.service\n"

// 3D, runner-privilege.md 3.1: under systemd (the unit's own cgroup) in_process is refused for a runner with catalog
// entries; in a container (image or system container) and without entries it stays.
func TestInProcessRefusedUnderSystemdOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		model, cgroup string
		tasks         int
		extra         map[string]string
		dockerenv     bool
		refused       bool
	}{
		"systemd unit, in_process":              {catalogExecInProcess, unitV2, 1, nil, false, true},
		"trailing slash":                        {catalogExecInProcess, "0::/system.slice/webkit-runner.service/\n", 1, nil, false, true},
		"custom slice":                          {catalogExecInProcess, "0::/foo.slice/webkit-runner.service\n", 1, nil, false, true},
		"cgroup v1 name=systemd":                {catalogExecInProcess, "12:cpu,cpuacct:/\n1:name=systemd:/system.slice/webkit-runner.service\n0::/\n", 1, nil, false, true},
		"cgroup v1 with a controller list":      {catalogExecInProcess, "2:name=systemd,cpu:/system.slice/webkit-runner.service\n", 1, nil, false, true},
		"no catalog entries":                    {catalogExecInProcess, unitV2, 0, nil, false, false},
		"launcher":                              {catalogExecLauncher, unitV2, 1, nil, false, false},
		"docker cgroup":                         {catalogExecInProcess, "0::/\n", 1, nil, false, false},
		"nested path":                           {catalogExecInProcess, "0::/docker/abc123\n", 1, nil, false, false},
		"other unit":                            {catalogExecInProcess, "0::/system.slice/other.service\n", 1, nil, false, false},
		"below the unit":                        {catalogExecInProcess, "0::/system.slice/webkit-runner.service/x\n", 1, nil, false, false},
		"a controller line that is not systemd": {catalogExecInProcess, "4:cpu:/system.slice/webkit-runner.service\n", 1, nil, false, false},
		"cgroup unreadable":                     {catalogExecInProcess, "", 1, nil, false, false},
		"system container (marker)":             {catalogExecInProcess, unitV2, 1, map[string]string{"/run/systemd/container": "lxc\n"}, false, false},
		"system container (pid 1 env)":          {catalogExecInProcess, unitV2, 1, map[string]string{"/proc/1/environ": "HOME=/\x00container=lxc\x00"}, false, false},
		"dockerenv":                             {catalogExecInProcess, unitV2, 1, nil, true, false},
		"pid 1 without container=":              {catalogExecInProcess, unitV2, 1, map[string]string{"/proc/1/environ": "HOME=/\x00"}, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"/proc/self/cgroup": tc.cgroup}
			if tc.cgroup == "" {
				delete(files, "/proc/self/cgroup")
			}
			for k, v := range tc.extra {
				files[k] = v
			}
			exists := func(p string) bool { return tc.dockerenv && p == "/.dockerenv" }
			err := checkInProcessUnderSystemd(tc.model, tc.tasks, fakeReads(files), exists)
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
	if err := checkInProcessUnderSystemd(catalogExecInProcess, 1, fakeReads(map[string]string{"/proc/self/cgroup": unitV2}), noPath); err != nil {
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
		refused     bool
	}{
		"in_process with entries under systemd": {catalogExecInProcess, 1, unitV2, true},
		"unset, holds CAP_SETUID, with entries": {"", 1, unitV2, true},
		"launcher":                              {catalogExecLauncher, 1, unitV2, false},
		"no entries":                            {catalogExecInProcess, 0, unitV2, false},
		"container cgroup":                      {catalogExecInProcess, 1, "0::/\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := config{StateDir: stateDirPath}
			cfg.Execution.CatalogExec = tc.catalogExec
			for i := 0; i < tc.tasks; i++ {
				cfg.Tasks = append(cfg.Tasks, catalogTask("e"))
			}
			setCLIHost(t, cliHost{euid: testRunnerUID, cfg: cfg}, passwdWithRunner)
			dir := t.TempDir()
			cfg.StateDir = dir
			loadConfigFn = func(string) (config, error) { return cfg, nil }
			oldL, oldR, oldE := lstatFn, inProcessReadFn, inProcessExistsFn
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
			inProcessReadFn, inProcessExistsFn = fakeReads(map[string]string{"/proc/self/cgroup": tc.cgroup}), noPath
			t.Cleanup(func() { lstatFn, inProcessReadFn, inProcessExistsFn = oldL, oldR, oldE })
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
			if err != nil && (!strings.Contains(err.Error(), "refuses the in-process") || len(s.files()) != 0) {
				t.Fatalf("%v, files %v", err, s.files())
			}
		})
	}
}
