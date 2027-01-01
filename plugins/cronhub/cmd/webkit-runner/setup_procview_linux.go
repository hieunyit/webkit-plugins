package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Check (g) of `setup --runner-user` (F3 of the Phase 3 VM lab): is /proc hidden from the runner and the launcher in the
// namespace of their units? ProtectKernelTunables= and ProtectControlGroups= give a unit a procfs of its own on systemd
// 247 and later with kernel 5.8 and later, without the host's hidepid=; on a kernel older than 5.8 the unit sees the
// host's mount. The mount table of the shell that runs setup (or of the postinst) is therefore not the runner's. The check
// looks, in this order:
//
//  1. at /proc/<MainPID>/mountinfo of webkit-runner.service while it runs its binary (setup is root; a process that
//     systemd forked but has not exec'd yet is not measured, see execedUnitBinary). The Phase 3 drop-in adds no
//     namespace property, so the Phase 2 process shows the namespace the Phase 3 one will get; the groups are the ones the
//     runner will have (its own group only), never those of the running process (root before the switch). A process
//     that is not hidden counts on its own only while the host's /proc (PID 1's mount table) hides nothing and the unit
//     sets no ProtectProc= or ProcSubset=: a drop-in added after the start with only a daemon-reload (ProtectKernelTunables=no,
//     ProtectProc=) shows only at the next start, so otherwise the probe of step 3 must pass too;
//  2. when it does not run: at the host's mount table (PID 1's, else this shell's). Not hidden there, and the unit sets no ProtectProc= or
//     ProcSubset=, means not hidden in the unit either (a unit's procfs never adds hidepid by itself);
//  3. else at a probe: a transient unit (systemd-run) as the runner user with the unit's effective namespace settings
//     reads /proc/1/status and /proc/1/cgroup, as peer_linux.go reads a helper's. Readable means visible; any failure of
//     the probe fails the check (fail closed).
//
// Without systemd (systemctl show fails) the check is what it was before: the shell's mount table. The launcher, with the
// groups it has after the switch (root and the runner group of the drop-in 20-runner-group.conf), is checked in its own
// namespace while it runs (its /proc/<MainPID>/mountinfo, and its unit's PrivatePIDs=, which fails closed when unreadable).
// While it does not run (socket activation, the common case) or has not exec'd its binary yet it passes when the host's /proc hides nothing and its unit
// sets no ProtectProc=, ProcSubset= or PrivatePIDs=; otherwise a probe as root in a transient unit with its sandbox
// properties, capability bounding set and the runner group decides (fail closed). hidepid_linux.go stays the gate that decides at runner start.

// procProbeMarker starts the verdict line of `webkit-runner probe-proc`.
const procProbeMarker = "proc-probe:"

// procProbeTimeout bounds one systemd-run probe (it starts one short transient unit).
const procProbeTimeout = 60 * time.Second

// unitProcProperties are the properties of a unit that decide which /proc its processes see; the probe copies their
// effective values. PrivatePIDs= exists from systemd 257 only: an older systemd shows nothing for it, which
// unitProcSettings leaves out.
var unitProcProperties = []string{"ProtectKernelTunables", "ProtectControlGroups", "ProtectProc", "ProcSubset", "MountAPIVFS", "PrivatePIDs"}

// unitMainPID reads the MainPID of a unit: running is false for 0 or nothing; err for a systemctl failure or a value that
// is not a number.
func unitMainPID(deps setupDeps, unit string) (pid string, running bool, err error) {
	text, err := deps.show("MainPID", unit)
	if err != nil {
		return "", false, err
	}
	pid = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "MainPID="))
	if pid == "" || pid == "0" {
		return "", false, nil
	}
	if strings.Trim(pid, "0123456789") != "" {
		return "", false, fmt.Errorf("unexpected MainPID %q of %s", pid, unit)
	}
	return pid, true, nil
}

// unitProcSettings reads the effective values of unitProcProperties for the probe ("Name=value", empty values left out:
// systemd does not know the property).
func unitProcSettings(deps setupDeps, unit string) ([]string, error) {
	var props []string
	for _, p := range unitProcProperties {
		v, err := deps.show(p, unit)
		if err != nil {
			return nil, fmt.Errorf("systemctl show -p %s %s: %w", p, unit, err)
		}
		if v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), p+"=")); v != "" {
			props = append(props, p+"="+v)
		}
	}
	return props, nil
}

// privatePIDs: the unit has PrivatePIDs=yes (systemd 257 and later), a PID namespace and a procfs of its own. Its
// processes see only themselves: neither the runner nor the launcher could read the other's /proc/<pid>, whatever /proc/1
// of that namespace says, so the probe cannot answer and the check fails.
func privatePIDs(props []string) bool {
	for _, p := range props {
		if k, v, _ := strings.Cut(p, "="); k == "PrivatePIDs" && v != "no" {
			return true
		}
	}
	return false
}

// procSettingsMayHide: ProtectProc= other than default or ProcSubset= other than all, or PrivatePIDs=, can hide PIDs in the unit even when
// the host's /proc does not.
func procSettingsMayHide(props []string) bool {
	for _, p := range props {
		k, v, _ := strings.Cut(p, "=")
		if (k == "ProtectProc" && v != "default") || (k == "ProcSubset" && v != "all") || (k == "PrivatePIDs" && v != "no") {
			return true
		}
	}
	return false
}

// procProbeArgv is the systemd-run command line of the probe: the runner user and group, the unit's settings, the binary
// the unit runs. --collect leaves no failed transient unit behind.
func procProbeArgv(binary string, id runnerIdentity, props []string) []string {
	argv := []string{"systemd-run", "--wait", "--pipe", "--quiet", "--collect",
		"--uid=" + strconv.FormatUint(uint64(id.uid), 10), "--gid=" + strconv.FormatUint(uint64(id.gid), 10)}
	for _, p := range props {
		argv = append(argv, "-p", p)
	}
	return append(argv, binary, "probe-proc")
}

// parseProcProbe reads the result of the probe: visible only when systemd-run succeeded and the probe said so.
func parseProcProbe(output string, runErr error) (visible bool, detail string, err error) {
	if runErr != nil {
		return false, "", fmt.Errorf("systemd-run: %v%s", runErr, indent(output))
	}
	for _, line := range strings.Split(output, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), procProbeMarker)
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		switch {
		case strings.HasPrefix(rest, "visible"):
			return true, strings.TrimSpace(strings.TrimPrefix(rest, "visible")), nil
		case strings.HasPrefix(rest, "hidden"):
			return false, strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(rest, "hidden"), ":")), nil
		}
	}
	return false, "", fmt.Errorf("the probe gave no verdict%s", indent(output))
}

// probeProcAsRunner is deps.probeProc in production.
func probeProcAsRunner(ctx context.Context, binary string, id runnerIdentity, props []string) (bool, string, error) {
	ctx, cancel := context.WithTimeout(ctx, procProbeTimeout)
	defer cancel()
	argv := procProbeArgv(binary, id, props)
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run() // before out.String(): arguments are evaluated left to right
	return parseProcProbe(out.String(), err)
}

// execedUnitBinary reports whether the unit's main process runs its own binary already. Right after a start, MainPID
// names the process that systemd forked (/proc/PID/exe is systemd, or systemd-executor on 255): its mount namespace
// exists but the unit's /proc is mounted only before the exec (seen in the lab: hidepid= of the host at once, the unit's
// own procfs 1 s later). Such a process is not measured.
func execedUnitBinary(deps setupDeps, pid string) bool {
	readlink := deps.readlink
	if readlink == nil {
		readlink = os.Readlink
	}
	target, err := readlink(filepath.Join(deps.procDir, pid, "exe"))
	if err != nil {
		return false
	}
	return !strings.HasPrefix(filepath.Base(strings.TrimSuffix(target, " (deleted)")), "systemd")
}

// runProbeProc is `webkit-runner probe-proc`, run by the probe in the transient unit (as the runner user): can this
// process read the files of PID 1 that the runner reads of a helper? It prints one verdict line and the /proc mount it
// sees.
func runProbeProc(procDir string, out io.Writer) {
	var problems []string
	for _, name := range []string{"status", "cgroup"} {
		if _, err := os.ReadFile(filepath.Join(procDir, "1", name)); err != nil {
			problems = append(problems, err.Error())
		}
	}
	mount := "mount table unreadable"
	if data, err := os.ReadFile(filepath.Join(procDir, "self", "mountinfo")); err == nil {
		mount = procMountLine(data)
	}
	if len(problems) == 0 {
		fmt.Fprintf(out, "%s visible (uid %d; %s)\n", procProbeMarker, os.Getuid(), mount)
		return
	}
	fmt.Fprintf(out, "%s hidden: %s (uid %d; %s)\n", procProbeMarker, strings.Join(problems, "; "), os.Getuid(), mount)
}

// procMountLine is the /proc mount in effect in mountinfo (the last one), for messages.
func procMountLine(mountinfo []byte) string {
	found := "no /proc mount"
	for _, line := range strings.Split(string(mountinfo), "\n") {
		pre, post, ok := strings.Cut(line, " - ")
		if f := strings.Fields(pre); ok && len(f) >= 6 && f[4] == "/proc" {
			found = "/proc " + f[5] + " - " + strings.TrimSpace(post)
		}
	}
	return found
}

// checkProcView is check (g): one PASS or FAIL line for the runner, one for the launcher (read from its namespace while it runs, probed or
// passed on the host view while it does not run or is still starting; a note only when systemd gives no MainPID).
func checkProcView(ctx context.Context, deps setupDeps, id runnerIdentity, report func(ok bool, format string, args ...any), out io.Writer) {
	if !id.ok || id.uid == 0 {
		return // check (c) fails
	}
	checkRunnerProcView(ctx, deps, id, report, out)
	checkLauncherProcView(ctx, deps, id, report, out)
}

// checkRunnerProcView is the runner's half of check (g). The flip runs it alone against the restarted runner.
func checkRunnerProcView(ctx context.Context, deps setupDeps, id runnerIdentity, report func(ok bool, format string, args ...any), out io.Writer) {
	// The host's view: PID 1's mount table (systemd's, the namespace units start from), else this shell's.
	host, hostErr := deps.readFile(filepath.Join(deps.procDir, "1", "mountinfo"))
	if hostErr != nil {
		host, hostErr = deps.readFile(filepath.Join(deps.procDir, "self", "mountinfo"))
	}
	hostHidden, hostWhy := false, ""
	if hostErr == nil {
		hostHidden, hostWhy = procHidepid(host, []uint32{id.gid}, false)
	}
	pid, running, err := unitMainPID(deps, runnerUnit)
	if err != nil {
		// No systemd to ask: the shell's mount table, as before.
		switch {
		case hostErr != nil:
			fmt.Fprintf(out, "  [note] cannot read the mount table, so hidepid is not checked: %v\n", hostErr)
		case hostHidden:
			report(false, "/proc: %s (the host's mount table: systemd does not tell the runner's main process: %v)", hostWhy, err)
		default:
			report(true, "/proc: not hidden from the runner user (the host's mount table: systemd does not tell the runner's main process)")
		}
		return
	}
	measured, state := false, "is not running"
	if running && execedUnitBinary(deps, pid) {
		if data, err := deps.readFile(filepath.Join(deps.procDir, pid, "mountinfo")); err == nil {
			hidden, why := procHidepid(data, []uint32{id.gid}, false)
			state = fmt.Sprintf("runs (pid %s, not hidden in its namespace, which may predate a drop-in)", pid)
			switch props, err := unitProcSettings(deps, runnerUnit); {
			case hidden:
				measured = true
				report(false, "/proc: in the namespace of %s (pid %s): %s", runnerUnit, pid, why)
			case err == nil && !procSettingsMayHide(props) && hostErr == nil && !hostHidden:
				measured = true
				report(true, "/proc: not hidden from the runner user in the namespace of %s (pid %s)", runnerUnit, pid)
			}
			// Else the reading is not enough on its own: the host's /proc hides PIDs (a drop-in added after the start
			// with only a daemon-reload, such as ProtectKernelTunables=no, would show only at the next start; the PID
			// may also have been reused), the unit now sets ProtectProc= or ProcSubset=, or the settings cannot be read.
			// The probe with the current settings decides.
		}
	}
	if !measured {
		checkProcViewByProbe(ctx, deps, id, state, hostErr, hostHidden, hostWhy, report)
	}
}

// checkLauncherProcView is the launcher's half of check (g).
func checkLauncherProcView(ctx context.Context, deps setupDeps, id runnerIdentity, report func(ok bool, format string, args ...any), out io.Writer) {
	// The launcher reads /proc/<runner pid>/cgroup (F1). After the switch it is root with the runner group.
	switch lpid, lrunning, err := unitMainPID(deps, launcherServiceUnit); {
	case err != nil:
		fmt.Fprintf(out, "  [note] the launcher's view of /proc is not measured: %v\n", err)
	case !lrunning:
		// Socket-activated: the common case. Probe its unit view instead (fail closed).
		checkLauncherProcViewByProbe(ctx, deps, id, "is not running", report)
	case !execedUnitBinary(deps, lpid):
		// Not measurable yet (systemd's forked helper). Its socket can wake it between any two commands, so this must not
		// pass unmeasured: the probe decides, as for the runner.
		checkLauncherProcViewByProbe(ctx, deps, id, fmt.Sprintf("is still starting (pid %s)", lpid), report)
	default:
		// A PID namespace of its own (systemd 257+) shows no hidepid in its mount table and none of the runner's processes.
		props, err := unitProcSettings(deps, launcherServiceUnit)
		if err != nil {
			report(false, "/proc: %s runs (pid %s) but its sandbox settings cannot be read, so PrivatePIDs= is unknown (%v): cannot tell whether it can see the runner (fail closed)", launcherServiceUnit, lpid, err)
			break
		}
		if privatePIDs(props) {
			report(false, "/proc: %s (pid %s) has PrivatePIDs=yes (systemd 257 and later): it would see no process of the runner and refuse it (peer_refused). Remove PrivatePIDs= from the launcher unit", launcherServiceUnit, lpid)
			break
		}
		data, err := deps.readFile(filepath.Join(deps.procDir, lpid, "mountinfo"))
		if err != nil {
			// It exited meanwhile, or its mount table cannot be read: the probe decides.
			checkLauncherProcViewByProbe(ctx, deps, id, fmt.Sprintf("ran (pid %s), but its mount table cannot be read (%v)", lpid, err), report)
			break
		}
		if hidden, _ := procHidepid(data, []uint32{0, id.gid}, rootGroupIsKernelDefault(deps)); hidden {
			report(false, "/proc: hidden from %s in its namespace (pid %s) even with the %s group that the switch gives it: it could not read /proc/<runner pid>/cgroup and would refuse the runner (peer_refused). Mount /proc with gid=<the %s group id> (or without hidepid) and restart both services", launcherServiceUnit, lpid, runnerUserName, runnerUserName)
		} else {
			report(true, "/proc: not hidden from %s in its namespace (pid %s), with the %s group that the switch gives it", launcherServiceUnit, lpid, runnerUserName)
		}
	}
}

// checkProcViewByProbe decides check (g) for the runner when the reading of its main process does not decide alone
// (state says why, after the unit's name).
func checkProcViewByProbe(ctx context.Context, deps setupDeps, id runnerIdentity, state string, hostErr error, hostHidden bool, hostWhy string, report func(ok bool, format string, args ...any)) {
	props, err := unitProcSettings(deps, runnerUnit)
	if err != nil {
		report(false, "/proc: %s %s and its sandbox settings cannot be read for a probe (%v): cannot tell whether /proc hides the task helpers from it (fail closed)", runnerUnit, state, err)
		return
	}
	if privatePIDs(props) {
		report(false, "/proc: %s has PrivatePIDs=yes (systemd 257 and later): it would see no helper and no launcher process, so it could not read /proc/<pid> of its helpers. Remove PrivatePIDs= from the unit", runnerUnit)
		return
	}
	if hostErr == nil && !hostHidden && !procSettingsMayHide(props) {
		report(true, "/proc: not hidden from the runner user (%s %s: the host's mount table, and the unit sets no ProtectProc= or ProcSubset=)", runnerUnit, state)
		return
	}
	why := "the unit's ProtectProc=/ProcSubset="
	if hostErr != nil {
		why = "the host's mount table cannot be read: " + hostErr.Error()
	} else if hostHidden {
		why = "the host's /proc has hidepid"
	}
	visible, detail, err := procProbeFunc(deps)(ctx, procProbeBinary(deps), id, props)
	switch {
	case err != nil:
		report(false, "/proc: %s %s and %s, and the probe as the %s user in a transient unit with the unit's current settings (%s) failed: %v. Fail closed: fix the probe and run the check again, or mount /proc with gid=<the %s group id>", runnerUnit, state, why, runnerUserName, strings.Join(props, " "), err, runnerUserName)
	case !visible:
		msg := hostWhy
		if msg == "" {
			msg = "PIDs of other users are hidden from the runner by the unit's settings; remove ProtectProc= and ProcSubset= from it"
		}
		report(false, "/proc: hidden from the %s user in a transient unit with the settings of %s (%s): %s. %s", runnerUserName, runnerUnit, strings.Join(props, " "), detail, msg)
	default:
		report(true, "/proc: not hidden from the %s user in a transient unit with the current settings of %s (%s; %s %s, and %s): %s", runnerUserName, runnerUnit, strings.Join(props, " "), runnerUnit, state, why, detail)
	}
}

// procProbeFunc is deps.probeProc, or a probe that always fails when the build has none.
func procProbeFunc(deps setupDeps) func(context.Context, string, runnerIdentity, []string) (bool, string, error) {
	if deps.probeProc != nil {
		return deps.probeProc
	}
	return func(context.Context, string, runnerIdentity, []string) (bool, string, error) {
		return false, "", fmt.Errorf("no probe in this build")
	}
}

// procProbeBinary is the binary the probe runs: the unit's ExecStart= binary.
func procProbeBinary(deps setupDeps) string {
	if deps.binary == "" {
		return installedBinary
	}
	return deps.binary
}

// checkLauncherProcViewByProbe measures the launcher's view of /proc when no running launcher can be read (state says why,
// after the unit's name): a transient unit as uid 0 with
// the launcher unit's effective sandbox settings and capability bounding set (root without CAP_SYS_PTRACE is subject to
// hidepid like anyone else) and, as after the switch, the runner group as supplementary group. Any failure fails the
// check (fail closed).
func checkLauncherProcViewByProbe(ctx context.Context, deps setupDeps, id runnerIdentity, state string, report func(ok bool, format string, args ...any)) {
	fail := func(format string, args ...any) {
		report(false, "/proc: "+format, args...)
	}
	props, err := unitProcSettings(deps, launcherServiceUnit)
	if err != nil {
		fail("%s %s and its sandbox settings cannot be read for a probe (%v): cannot tell whether /proc hides the runner from it, so it would refuse the runner (peer_refused) (fail closed)", launcherServiceUnit, state, err)
		return
	}
	if privatePIDs(props) {
		fail("%s has PrivatePIDs=yes (systemd 257 and later): it would see no process of the runner and refuse it (peer_refused). Remove PrivatePIDs= from the launcher unit", launcherServiceUnit)
		return
	}
	// The host's view: when it hides nothing and the unit sets nothing that can hide, the launcher sees all (as for the
	// runner), and no transient unit is needed.
	host, hostErr := deps.readFile(filepath.Join(deps.procDir, "1", "mountinfo"))
	if hostErr != nil {
		host, hostErr = deps.readFile(filepath.Join(deps.procDir, "self", "mountinfo"))
	}
	if hostErr == nil && !procSettingsMayHide(props) {
		if hostHidden, _ := procHidepid(host, []uint32{0, id.gid}, rootGroupIsKernelDefault(deps)); !hostHidden {
			report(true, "/proc: not hidden from %s (it %s: the host's mount table, and the unit sets no ProtectProc=, ProcSubset= or PrivatePIDs=)", launcherServiceUnit, state)
			return
		}
	}
	caps, err := deps.show("CapabilityBoundingSet", launcherServiceUnit)
	if err != nil {
		fail("%s %s and its CapabilityBoundingSet= cannot be read for a probe (%v) (fail closed)", launcherServiceUnit, state, err)
		return
	}
	caps = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(caps), "CapabilityBoundingSet="))
	if caps == "" {
		fail("%s %s and systemd shows no CapabilityBoundingSet= value for it: cannot tell which capabilities the probe must have (fail closed)", launcherServiceUnit, state)
		return
	}
	props = append(props, "CapabilityBoundingSet="+caps,
		"SupplementaryGroups="+strconv.FormatUint(uint64(id.gid), 10))
	visible, detail, err := procProbeFunc(deps)(ctx, procProbeBinary(deps), runnerIdentity{uid: 0, gid: 0, ok: true}, props)
	switch {
	case err != nil:
		fail("%s %s, and the probe as root with the %s group in a transient unit with its current settings (%s) failed: %v. Fail closed: fix the probe and run the check again", launcherServiceUnit, state, runnerUserName, strings.Join(props, " "), err)
	case !visible:
		fail("hidden from %s in a transient unit with its settings and the %s group that the switch gives it (%s): %s. It could not read /proc/<runner pid>/cgroup and would refuse the runner (peer_refused). Mount /proc with gid=<the %s group id> (or without hidepid) and restart both services", launcherServiceUnit, runnerUserName, strings.Join(props, " "), detail, runnerUserName)
	default:
		report(true, "/proc: not hidden from %s in a transient unit with its current settings and the %s group that the switch gives it (%s; it %s): %s", launcherServiceUnit, runnerUserName, strings.Join(props, " "), state, detail)
	}
}

// rootGroupIsKernelDefault: the launcher is root with group 0, which the kernel exempts under hidepid without gid= only
// when the user namespace maps gids one to one. An unreadable gid_map is not assumed to (the probe or a failure decides).
func rootGroupIsKernelDefault(deps setupDeps) bool {
	data, err := deps.readFile(filepath.Join(deps.procDir, "self", "gid_map"))
	return err == nil && identityGIDMap(data)
}
