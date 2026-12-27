package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// F3 of the Phase 3 VM lab: check (g) of `setup --runner-user` decides on /proc as the runner unit sees it, not as the
// shell that runs setup sees it.

const (
	hostHidepidMount = "23 74 0:22 / /proc rw,nosuid,nodev,noexec,relatime shared:14 - proc proc rw,hidepid=invisible\n"
	unitFreshMount   = "23 74 0:22 / /proc rw,nosuid,nodev,noexec,relatime master:14 - proc proc rw,hidepid=invisible\n" +
		"707 684 0:51 / /proc rw,nosuid,nodev,noexec,relatime shared:386 - proc proc rw\n" // ProtectKernelTunables: a procfs of its own
	plainMount = "23 74 0:22 / /proc rw,nosuid,nodev,noexec,relatime shared:14 - proc proc rw\n"
)

func hidepidGIDMount(gid uint32) string {
	return fmt.Sprintf("23 74 0:22 / /proc rw,nosuid - proc proc rw,hidepid=invisible,gid=%d\n", gid)
}

// procLines are the lines of check (g) and its notes.
func (r *ruRun) procLines() string {
	var lines []string
	for _, l := range strings.Split(r.out.String(), "\n") {
		if strings.Contains(l, "/proc") {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

func (r *ruRun) wantProc(t *testing.T, pass bool, contains ...string) {
	t.Helper()
	lines := r.procLines()
	tag := "[PASS] /proc"
	if !pass {
		tag = "[FAIL] /proc"
	}
	if !strings.Contains(lines, tag) {
		t.Fatalf("want %s, got:\n%s", tag, r.out.String())
	}
	if pass && strings.Contains(lines, "[FAIL] /proc") {
		t.Fatalf("a /proc line failed:\n%s", r.out.String())
	}
	for _, c := range contains {
		if !strings.Contains(lines, c) {
			t.Fatalf("want %q in the /proc lines:\n%s", c, lines)
		}
	}
}

// The shell sees hidepid, the running runner has a procfs of its own (systemd 249/252, kernel 5.14/5.15): PASS. Before
// the fix the shell's mount table decided and this failed.
func TestProcViewRunnerNamespaceNotShell(t *testing.T) {
	r := newRURun(t)
	r.hidepidMount, r.unitMount = hostHidepidMount, unitFreshMount
	if err := r.check(); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	r.wantProc(t, true, "namespace of "+runnerUnit+" (pid 4242)")
	if len(r.procProbeProps) != 0 {
		t.Fatal("probe run although the runner's namespace was read")
	}
	// The switch itself (postinst runs it) passes the check too.
	r.mainUID = fmt.Sprint(r.uid)
	if err := r.switchTo(false, false); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
}

// Kernel 4.18 or 5.4 (Rocky 8, Ubuntu 20.04): the unit sees the host's hidepid. It must fail, whatever the shell sees.
func TestProcViewRunnerNamespaceHiddenFails(t *testing.T) {
	for name, tc := range map[string]struct {
		shell, unit string
		pass        bool
	}{
		"hidden in the unit, shell clean":       {plainMount, "1 0 0:5 / /proc rw - proc proc rw,hidepid=2\n", false},
		"hidden in both":                        {hostHidepidMount, hostHidepidMount, false},
		"exemption for root only":               {plainMount, hidepidGIDMount(0), false},
		"exemption for another group":           {plainMount, hidepidGIDMount(100), false},
		"exemption for the runner group":        {hostHidepidMount, "", true}, // unit filled below
		"unit with a procfs of its own, shell?": {"", unitFreshMount, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRURun(t)
			r.hidepidMount, r.unitMount = tc.shell, tc.unit
			if tc.unit == "" {
				r.unitMount = hidepidGIDMount(r.gid)
			}
			err := r.check()
			if (err == nil) != tc.pass {
				t.Fatalf("err %v, want pass %v\n%s", err, tc.pass, r.out.String())
			}
			r.wantProc(t, tc.pass, "namespace of "+runnerUnit)
			if !tc.pass && !strings.Contains(r.procLines(), "gid=") {
				t.Fatalf("no hint:\n%s", r.procLines())
			}
		})
	}
}

// The launcher reads /proc/<runner pid>/cgroup (F1): while it runs its namespace is checked with root and the runner group.
func TestProcViewLauncherNamespace(t *testing.T) {
	for name, tc := range map[string]struct {
		mount func(gid uint32) string
		pass  bool
	}{
		"own procfs":           {func(uint32) string { return unitFreshMount }, true},
		"exemption for runner": {hidepidGIDMount, true},
		"exemption for root":   {func(uint32) string { return hidepidGIDMount(0) }, true},
		"plain hidepid":        {func(uint32) string { return hostHidepidMount }, false},
		"another group":        {func(uint32) string { return hidepidGIDMount(100) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRURun(t)
			r.unitMount = unitFreshMount
			r.setProp("MainPID "+launcherServiceUnit, "5151")
			r.dropIns["/fakeproc/5151/mountinfo"] = tc.mount(r.gid)
			err := r.check()
			if (err == nil) != tc.pass {
				t.Fatalf("err %v, want pass %v\n%s", err, tc.pass, r.out.String())
			}
			r.wantProc(t, tc.pass, launcherServiceUnit+" in its namespace (pid 5151)")
			if !tc.pass && !strings.Contains(r.procLines(), "peer_refused") {
				t.Fatalf("no consequence named:\n%s", r.procLines())
			}
		})
	}
	// Not running (socket activation): a note, not a failure.
	r := newRURun(t)
	if err := r.check(); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	if !strings.Contains(r.out.String(), "[note] "+launcherServiceUnit+" is not running") {
		t.Fatalf("no note:\n%s", r.out.String())
	}
}

// The runner does not run: the probe in a transient unit with the unit's own settings decides, fail closed.
func TestProcViewProbeWhenRunnerStopped(t *testing.T) {
	sandbox := func(r *ruRun) {
		r.effective["ProtectKernelTunables"] = "yes"
		r.effective["ProtectControlGroups"] = "yes"
		r.effective["ProtectProc"] = "default"
	}
	t.Run("visible", func(t *testing.T) {
		r := newRURun(t)
		sandbox(r)
		r.runnerStopped, r.hidepidMount = true, hostHidepidMount
		r.procProbe = func([]string) (bool, string, error) { return true, "(uid 994; /proc rw - proc proc rw)", nil }
		if err := r.check(); err != nil {
			t.Fatalf("%v\n%s", err, r.out.String())
		}
		r.wantProc(t, true, "transient unit", "this shell sees hidepid")
		want := [][]string{{"ProtectKernelTunables=yes", "ProtectControlGroups=yes", "ProtectProc=default"}}
		if !reflect.DeepEqual(r.procProbeProps, want) {
			t.Fatalf("probe properties %q, want %q", r.procProbeProps, want)
		}
	})
	t.Run("hidden", func(t *testing.T) {
		r := newRURun(t)
		sandbox(r)
		r.runnerStopped, r.hidepidMount = true, hostHidepidMount
		r.procProbe = func([]string) (bool, string, error) {
			return false, "open /proc/1/status: no such file or directory", nil
		}
		if err := r.check(); err == nil {
			t.Fatalf("passed:\n%s", r.out.String())
		}
		r.wantProc(t, false, "transient unit", "/proc/1/status", "gid=")
	})
	t.Run("probe fails", func(t *testing.T) {
		r := newRURun(t)
		sandbox(r)
		r.runnerStopped, r.hidepidMount = true, hostHidepidMount
		r.procProbe = func([]string) (bool, string, error) {
			return false, "", errors.New(`systemd-run: exit status 1` + indent("Failed to start transient service unit"))
		}
		if err := r.check(); err == nil {
			t.Fatalf("passed:\n%s", r.out.String())
		}
		r.wantProc(t, false, "systemd-run", "Fail closed", "Failed to start transient service unit")
	})
	t.Run("no probe", func(t *testing.T) {
		r := newRURun(t)
		r.runnerStopped, r.hidepidMount = true, hostHidepidMount
		if err := r.check(); err == nil {
			t.Fatalf("passed:\n%s", r.out.String())
		}
		r.wantProc(t, false, "Fail closed")
	})
	t.Run("settings unreadable", func(t *testing.T) {
		r := newRURun(t)
		r.runnerStopped, r.hidepidMount = true, hostHidepidMount
		r.procProbe = func([]string) (bool, string, error) {
			t.Fatal("probe without the unit's settings")
			return true, "", nil
		}
		r.out.Reset()
		r.apply()
		d := r.deps()
		show := d.show
		d.show = func(p, u string) (string, error) {
			if p == "ProtectKernelTunables" {
				return "", errors.New("bus timeout")
			}
			return show(p, u)
		}
		if err := runRunnerUserCheck(context.Background(), r.cfg, shippedConfigPath, d, &r.out); err == nil {
			t.Fatalf("passed:\n%s", r.out.String())
		}
		r.wantProc(t, false, "bus timeout", "fail closed")
	})
	t.Run("shell clean, no ProtectProc: no probe", func(t *testing.T) {
		r := newRURun(t)
		sandbox(r)
		r.runnerStopped, r.hidepidMount = true, plainMount
		r.procProbe = func([]string) (bool, string, error) {
			t.Fatal("probe on a host without hidepid")
			return false, "", nil
		}
		if err := r.check(); err != nil {
			t.Fatalf("%v\n%s", err, r.out.String())
		}
		r.wantProc(t, true, "is not running: the mount table of this shell")
	})
	t.Run("shell clean, ProtectProc=invisible: probe", func(t *testing.T) {
		r := newRURun(t)
		sandbox(r)
		r.effective["ProtectProc"] = "invisible"
		r.runnerStopped, r.hidepidMount = true, plainMount
		r.procProbe = func([]string) (bool, string, error) {
			return false, "open /proc/1/status: no such file or directory", nil
		}
		if err := r.check(); err == nil {
			t.Fatalf("passed:\n%s", r.out.String())
		}
		r.wantProc(t, false, "ProtectProc=invisible", "remove ProtectProc=")
	})
	t.Run("main process gone between show and read", func(t *testing.T) {
		r := newRURun(t)
		sandbox(r)
		r.hidepidMount = hostHidepidMount
		r.procProbe = func([]string) (bool, string, error) { return false, "hidden", nil }
		r.apply()
		delete(r.dropIns, "/fakeproc/4242/mountinfo")
		r.out.Reset()
		if err := runRunnerUserCheck(context.Background(), r.cfg, shippedConfigPath, r.deps(), &r.out); err == nil {
			t.Fatalf("passed:\n%s", r.out.String())
		}
		if len(r.procProbeProps) != 1 {
			t.Fatalf("probe runs %d, want 1", len(r.procProbeProps))
		}
	})
}

// Without systemd (systemctl show fails) the shell's mount table decides, as before the fix.
func TestProcViewWithoutSystemdKeepsShellView(t *testing.T) {
	for _, tc := range []struct {
		mount string
		pass  bool
	}{{hostHidepidMount, false}, {plainMount, true}} {
		r := newRURun(t)
		r.hidepidMount, r.unitMount = tc.mount, unitFreshMount
		r.showErr = errors.New("no bus")
		_ = r.check() // other checks fail too without systemd
		r.wantProc(t, tc.pass, "the mount table of this shell")
	}
}

func TestProcProbeArgv(t *testing.T) {
	s := newSetupRun(t)
	s.setProp("ProtectKernelTunables "+runnerUnit, "no") // a drop-in turned it off: the probe must not turn it back on
	s.setProp("ProtectControlGroups "+runnerUnit, "yes")
	s.setProp("ProtectProc "+runnerUnit, "default")
	s.setProp("ProcSubset "+runnerUnit, "") // systemd before 247: unknown, left out
	s.setProp("MountAPIVFS "+runnerUnit, "no")
	props, err := unitProcSettings(s.deps(), runnerUnit)
	if err != nil {
		t.Fatal(err)
	}
	got := procProbeArgv(installedBinary, runnerIdentity{ok: true, uid: 994, gid: 993}, props)
	want := []string{"systemd-run", "--wait", "--pipe", "--quiet", "--collect", "--uid=994", "--gid=993",
		"-p", "ProtectKernelTunables=no", "-p", "ProtectControlGroups=yes", "-p", "ProtectProc=default", "-p", "MountAPIVFS=no",
		installedBinary, "probe-proc"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv\n  %q\nwant\n  %q", got, want)
	}
	if procSettingsMayHide(props) {
		t.Fatal("ProtectProc=default may hide?")
	}
	for _, p := range []string{"ProtectProc=invisible", "ProtectProc=ptraceable", "ProcSubset=pid"} {
		if !procSettingsMayHide([]string{p}) {
			t.Fatalf("%s does not hide?", p)
		}
	}
}

func TestParseProcProbe(t *testing.T) {
	for name, tc := range map[string]struct {
		out     string
		runErr  error
		visible bool
		wantErr string
	}{
		"visible":            {"proc-probe: visible (uid 994; /proc rw - proc proc rw)\n", nil, true, ""},
		"hidden":             {"proc-probe: hidden: open /proc/1/status: no such file or directory (uid 994)\n", nil, false, ""},
		"systemd-run failed": {"Failed to start transient service unit: Access denied\n", errors.New("exit status 1"), false, "systemd-run: exit status 1"},
		"visible but failed": {"proc-probe: visible\n", errors.New("exit status 1"), false, "systemd-run"},
		"no verdict":         {"usage: webkit-runner ...\n", nil, false, "no verdict"},
	} {
		t.Run(name, func(t *testing.T) {
			visible, detail, err := parseProcProbe(tc.out, tc.runErr)
			if strings.HasPrefix(detail, ":") {
				t.Fatalf("detail %q", detail)
			}
			if visible != tc.visible {
				t.Fatalf("visible %v", visible)
			}
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err %v, want %q", err, tc.wantErr)
			}
		})
	}
}

// The probe subcommand reads PID 1's status and cgroup and names the /proc mount it sees.
func TestRunProbeProc(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "self"), 0o755)
	os.WriteFile(filepath.Join(dir, "self", "mountinfo"), []byte(unitFreshMount), 0o644)
	var out bytes.Buffer
	runProbeProc(dir, &out)
	if visible, detail, err := parseProcProbe(out.String(), nil); visible || err != nil || !strings.Contains(detail, "status") {
		t.Fatalf("no PID 1: %v %q %v", visible, detail, err)
	}
	os.MkdirAll(filepath.Join(dir, "1"), 0o755)
	os.WriteFile(filepath.Join(dir, "1", "status"), []byte("Name:\tsystemd\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "1", "cgroup"), []byte("0::/init.scope\n"), 0o644)
	out.Reset()
	runProbeProc(dir, &out)
	visible, detail, err := parseProcProbe(out.String(), nil)
	if !visible || err != nil || !strings.Contains(detail, "0:51") && !strings.Contains(detail, "- proc proc rw") {
		t.Fatalf("visible: %v %q %v", visible, detail, err)
	}
}

// Right after a start MainPID is still systemd's forked helper, whose /proc is not yet the unit's (lab: the host's
// hidepid= at once, the unit's own procfs after the exec). Such a process is not measured: the probe decides.
func TestProcViewNotYetExecedProcessIsNotMeasured(t *testing.T) {
	for _, helper := range []string{"/usr/lib/systemd/systemd", "/usr/lib/systemd/systemd-executor", "/usr/lib/systemd/systemd (deleted)"} {
		r := newRURun(t)
		r.exes = map[string]string{"/fakeproc/4242/exe": helper, "/fakeproc/5151/exe": helper}
		r.hidepidMount, r.unitMount = hostHidepidMount, unitFreshMount // what the unit would show once set up
		r.setProp("MainPID "+launcherServiceUnit, "5151")
		r.dropIns["/fakeproc/5151/mountinfo"] = hostHidepidMount
		r.procProbe = func([]string) (bool, string, error) {
			return false, "open /proc/1/status: no such file or directory", nil
		}
		if err := r.check(); err == nil {
			t.Fatalf("%s: passed on the helper's view:\n%s", helper, r.out.String())
		}
		if len(r.procProbeProps) != 1 || strings.Contains(r.procLines(), "namespace of") {
			t.Fatalf("%s: the helper process was measured:\n%s", helper, r.procLines())
		}
		if !strings.Contains(r.out.String(), "is still starting") {
			t.Fatalf("%s: no note for the launcher:\n%s", helper, r.out.String())
		}
	}
	// A runner that runs a binary replaced by an upgrade (postinst) is measured.
	r := newRURun(t)
	r.exes = map[string]string{"/fakeproc/4242/exe": installedBinary + " (deleted)"}
	r.hidepidMount, r.unitMount = hostHidepidMount, unitFreshMount
	if err := r.check(); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	r.wantProc(t, true, "namespace of "+runnerUnit)
}

// probeProcAsRunner reads what systemd-run printed (a stand-in on PATH here) and its exit status.
func TestProbeProcAsRunnerReadsOutput(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	stub := func(script string) {
		if err := os.WriteFile(filepath.Join(dir, "systemd-run"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	id := runnerIdentity{ok: true, uid: 994, gid: 993}
	stub(`echo "proc-probe: visible (uid 994; $*)"`)
	visible, detail, err := probeProcAsRunner(context.Background(), id, []string{"ProtectKernelTunables=yes"})
	if !visible || err != nil || !strings.Contains(detail, "--uid=994 --gid=993 -p ProtectKernelTunables=yes "+installedBinary+" probe-proc") {
		t.Fatalf("visible %v detail %q err %v", visible, detail, err)
	}
	stub(`echo "Unknown assignment: ProtectProc=default" >&2; exit 1`)
	if visible, _, err := probeProcAsRunner(context.Background(), id, nil); visible || err == nil || !strings.Contains(err.Error(), "Unknown assignment") {
		t.Fatalf("visible %v err %v", visible, err)
	}
}

// A drop-in that adds ProtectProc= after the runner started (daemon-reload only) does not show in the running process's
// mount table: the probe with the current settings decides.
func TestProcViewRunningButSettingsMayHideProbes(t *testing.T) {
	r := newRURun(t)
	r.effective["ProtectProc"] = "invisible"
	r.hidepidMount, r.unitMount = plainMount, unitFreshMount
	r.procProbe = func([]string) (bool, string, error) {
		return false, "open /proc/1/status: no such file or directory", nil
	}
	if err := r.check(); err == nil {
		t.Fatalf("passed on the old namespace:\n%s", r.out.String())
	}
	if len(r.procProbeProps) != 1 || !strings.Contains(strings.Join(r.procProbeProps[0], " "), "ProtectProc=invisible") {
		t.Fatalf("probe %q", r.procProbeProps)
	}
	r.wantProc(t, false, "remove ProtectProc=")
}
