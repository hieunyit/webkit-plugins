package main

import (
	"errors"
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

func fakeCgroupRead(content string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		if path != "/proc/self/cgroup" {
			return nil, os.ErrNotExist
		}
		return []byte(content), nil
	}
}

// 3D, runner-privilege.md 3.1: under systemd (the unit's own cgroup) in_process is refused; in a container it stays.
func TestInProcessRefusedUnderSystemdOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		model, cgroup string
		refused       bool
	}{
		"systemd unit, in_process":       {catalogExecInProcess, "0::/system.slice/webkit-runner.service\n", true},
		"systemd unit, trailing slash":   {catalogExecInProcess, "0::/system.slice/webkit-runner.service/\n", true},
		"systemd unit, launcher":         {catalogExecLauncher, "0::/system.slice/webkit-runner.service\n", false},
		"container (docker cgroup)":      {catalogExecInProcess, "0::/\n", false},
		"container (nested path)":        {catalogExecInProcess, "0::/docker/abc123\n", false},
		"other unit":                     {catalogExecInProcess, "0::/system.slice/other.service\n", false},
		"a lookalike below the unit":     {catalogExecInProcess, "0::/system.slice/webkit-runner.service/x\n", false},
		"cgroup unreadable (no systemd)": {catalogExecInProcess, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			err := checkInProcessUnderSystemd(tc.model, fakeCgroupRead(tc.cgroup))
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
	if err := checkInProcessUnderSystemd(catalogExecInProcess, fakeCgroupRead("0::/system.slice/webkit-runner.service\n")); err != nil {
		t.Fatal(err)
	}
}

// Plain setup stops before postinst restarts anything: a pin, or no pin while the unit still holds CAP_SETUID.
func TestSetupRefusesAMachineThatWouldRunInProcess(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg    config
		bound  string
		refuse bool
	}{
		"pinned in_process":                  {config{Execution: executionConfig{CatalogExec: catalogExecInProcess}}, "", true},
		"unset, unit holds CAP_SETUID":       {config{}, "cap_setuid cap_setgid cap_kill", true},
		"unset, all capabilities (no limit)": {config{}, "cap_chown cap_setuid", true},
		"unset, Phase 2 drop-in (empty)":     {config{}, "", false},
		"launcher pinned":                    {config{Execution: executionConfig{CatalogExec: catalogExecLauncher}}, "cap_setuid", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetupRun(t)
			d := s.deps()
			d.show = func(p, _ string) (string, error) {
				if p == "CapabilityBoundingSet" {
					return tc.bound, nil
				}
				return "", nil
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
