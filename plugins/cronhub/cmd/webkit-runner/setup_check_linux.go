package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Detection of ReadWritePaths= overrides, and the read-only check of the Phase 2 switch (runner-privilege.md 3.3):
// `webkit-runner setup --catalog-launcher --check`.
//
// Catalog task units do not inherit the runner unit's ReadWritePaths=: a path an operator added in a drop-in of
// webkit-runner.service is writable to catalog entries today (in process) and stops being so when the entry runs in
// its own task unit. The paths belong in the entry's read_write_paths.

// setupDeps are the host interfaces of setup; tests replace them.
type setupDeps struct {
	// containerMarker is where plain setup records that the host is a container (catalogmodel_linux.go); "" records nothing.
	containerMarker string
	// containerDropIn: plain setup installs the drop-in that refreshes the marker at every runner start (the real host).
	containerDropIn bool
	unitDir         string
	systemctl       func(args ...string) error
	show            func(property, unit string) (string, error) // `systemctl show -p property --value unit`
	readFile        func(path string) ([]byte, error)
	stat            func(path string) (fs.FileInfo, error) // follows links, as /proc/PID/exe needs
	procDir         string                                 // "/proc"
	binary          string                                 // the unit's ExecStart= binary
	selfExe         func() (string, error)                 // the binary that runs this setup (may differ from binary)
	// The launcher's process image is transient right after a restart (see launcherBinaryProblem): the wait uses these.
	// nil means the real clock, os.Readlink and time.Sleep.
	now      func() time.Time
	sleep    func(time.Duration)
	readlink func(path string) (string, error)
	host     hostView
	// The Phase 2 switch restarts the runner only after the drain probe of `drain --wait --timeout 0` (setup_flip_linux.go).
	drain      drainDeps
	stateDirOK func(dir string) error // trustedDirectories in production
	// ownerDrain runs the drain probe as the runner user when it owns the state directory (handled true); root never
	// probes such a directory in process (runner-privilege.md 3.5).
	ownerDrain func(ctx context.Context, stateDir string, out io.Writer) (handled bool, err error)
	// The Phase 3 switch (setup_runneruser_linux.go).
	tmpfilesDir    string                                                                               // /etc/tmpfiles.d
	tmpfilesCreate func(path string) error                                                              // systemd-tmpfiles --create PATH
	lstat          func(path string) (fs.FileInfo, error)                                               // does not follow links
	probeRunner    func(ctx context.Context, id runnerIdentity, configPath string, out io.Writer) error // reads as the runner user
	// probeProc runs `<binary> probe-proc` (the unit's ExecStart= binary) as the runner user in a transient unit with the given properties (check (g),
	// setup_procview_linux.go): visible is true when /proc shows PID 1's status and cgroup there.
	probeProc    func(ctx context.Context, binary string, id runnerIdentity, props []string) (visible bool, detail string, err error)
	migrateState func(ctx context.Context, cfg config, toUser bool, out io.Writer) error // migrate-state
	// restoreRuntime puts /run/webkit-runner back as it was before systemd-tmpfiles (prev nil with prevErr: it did not exist).
	restoreRuntime func(path string, prev fs.FileInfo, prevErr error) error
	// runnerUserDisabled is the marker that `setup --runner-user --undo` leaves and `setup --runner-user` removes
	// (setup_runneruser_linux.go); "" handles none (unit tests of other things).
	runnerUserDisabled string
}

// expectedSocketText is the launcher socket unit that setup keeps: the runner-group variant while the Phase 3 drop-in is
// installed (a plain 0600 root socket would cut the non-root runner off at the next socket restart), else the root one.
func expectedSocketText(unitDir string) string {
	if fileExists(runnerUserDropInPath(unitDir)) {
		return launcherSocketTextRunnerGroup
	}
	return launcherSocketText
}

// rwOverride is what the runner unit sets that its catalog task units do not inherit.
type rwOverride struct {
	Paths []string // the effective ReadWritePaths= (ReadWriteDirectories= included), without "-" and "+"
	Files []string // drop-ins that mention it, to name them; empty when it comes from the main unit file
}

// effectiveUnitPaths reads one path-list property of the runner unit as systemd resolved it.
func effectiveUnitPaths(deps setupDeps, property string) ([]string, error) {
	raw, err := effectiveUnitFields(deps, property)
	var paths []string
	for _, f := range raw {
		paths = append(paths, strings.TrimLeft(f, "-+"))
	}
	return paths, err
}

// effectiveUnitFields is effectiveUnitPaths with the "-" and "+" prefixes kept.
func effectiveUnitFields(deps setupDeps, property string) ([]string, error) {
	value, err := deps.show(property, runnerUnit)
	if err != nil {
		return nil, fmt.Errorf("systemctl show %s %s: %w", property, runnerUnit, err)
	}
	return strings.Fields(strings.TrimPrefix(strings.TrimSpace(value), property+"=")), nil
}

// readWritePathOverrides fails closed: the effective ReadWritePaths= of webkit-runner.service
// (`systemctl show -p ReadWritePaths --value`) is the source of truth. It covers drop-ins, edits of the main unit file,
// the legacy ReadWriteDirectories= and quoting. The shipped unit sets none, so any value is an override. Drop-ins are
// read only to name the files, best effort.
func readWritePathOverrides(deps setupDeps) (rwOverride, error) {
	var res rwOverride
	raw, err := effectiveUnitFields(deps, "ReadWritePaths")
	if err != nil {
		return res, err
	}
	for _, f := range raw {
		res.Paths = append(res.Paths, strings.TrimLeft(f, "-+"))
	}
	if len(raw) == 0 {
		return res, nil
	}
	if value, err := deps.show("DropInPaths", runnerUnit); err == nil {
		value = strings.TrimPrefix(strings.TrimSpace(value), "DropInPaths=")
		for _, path := range strings.Fields(value) {
			if data, err := deps.readFile(path); err == nil && mentionsReadWritePaths(data) {
				res.Files = append(res.Files, path)
			}
		}
	}
	// The Phase 3 drop-in sets exactly one value, the runtime directory of the exec socket, and nothing else sets any: that
	// is not an override of the catalog's writable paths (catalog task units never inherit it, and need not). Exactly
	// that value from exactly that file; the same value from another drop-in, or anything more, is still reported.
	if len(raw) == 1 && raw[0] == runnerUserRWPath && len(res.Files) == 1 && res.Files[0] == runnerUserDropInPath(deps.unitDir) {
		return rwOverride{}, nil
	}
	return res, nil
}

func mentionsReadWritePaths(data []byte) bool {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ReadWritePaths") || strings.HasPrefix(line, "ReadWriteDirectories") {
			return true
		}
	}
	return false
}

func (o rwOverride) describe() string {
	where := "the main unit file or a drop-in (systemctl cat " + runnerUnit + ")"
	if len(o.Files) > 0 {
		where = "set in " + strings.Join(o.Files, ", ")
	}
	return fmt.Sprintf("%s (%s)", strings.Join(o.Paths, ", "), where)
}

// warnRunnerUser warns when the runner unit sets User=. On systemd 255 (Ubuntu 24.04) User=, even User=root, with
// NoNewPrivileges=yes and seccomp drops CAP_SETUID from the permitted set and the catalog uid drop fails (managed-scripts.md
// 4.4, "systemd 255"). It never fails setup.
func warnRunnerUser(deps setupDeps, out io.Writer) {
	value, err := deps.show("User", runnerUnit)
	if err != nil {
		fmt.Fprintf(out, "warning: could not check %s for User=: %v\n", runnerUnit, err)
		return
	}
	if user := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "User=")); user != "" {
		// The Phase 3 runner is the user webkit-runner with an empty bounding set: systemd 255 has no CAP_SETUID to drop.
		if caps, err := deps.show("CapabilityBoundingSet", runnerUnit); user == runnerUserName && err == nil && strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(caps), "CapabilityBoundingSet=")) == "" {
			return
		}
		fmt.Fprintf(out, "warning: %s sets User=%s. On systemd 255 (Ubuntu 24.04) User=, even User=root, with NoNewPrivileges=yes and seccomp drops CAP_SETUID, and the catalog uid drop fails (setresuid: operation not permitted). Remove User= and Group= from the unit and its drop-ins (the runner is root by default), run `systemctl daemon-reload`, restart through a drain, then check `grep CapPrm /proc/$(systemctl show -p MainPID --value webkit-runner)/status` (bit 7 set).\n", runnerUnit, user)
	}
}

// warnReadWriteOverrides is the Phase 1 warning of setup. It never fails setup: the override still works for the
// in-process model, and detection that fails is itself only reported.
func warnReadWriteOverrides(cfg config, deps setupDeps, out io.Writer) {
	launcherModel := cfg.Execution.catalogLauncher()
	if !launcherModel && len(cfg.Tasks) == 0 {
		return
	}
	o, err := readWritePathOverrides(deps)
	if err != nil {
		fmt.Fprintf(out, "warning: could not check %s for ReadWritePaths= overrides: %v\n", runnerUnit, err)
		return
	}
	if binds, err := effectiveUnitPaths(deps, "BindPaths"); err == nil && len(binds) > 0 {
		fmt.Fprintf(out, "warning: %s has BindPaths= %s. Catalog task units do not inherit it: a catalog entry that needs those mounts in the launcher model will not see them.\n", runnerUnit, strings.Join(binds, ", "))
	}
	if len(o.Paths) == 0 {
		return
	}
	if launcherModel {
		fmt.Fprintf(out, "warning: %s has ReadWritePaths= overrides %s. Catalog task units do not inherit them: with catalog_exec \"launcher\" these paths are NOT writable to catalog entries. Move them into the entries' read_write_paths in runner.json, then remove the overrides.\n", runnerUnit, o.describe())
		return
	}
	fmt.Fprintf(out, "warning: %s has ReadWritePaths= overrides %s. They apply to catalog entries today, but catalog task units will not inherit them (catalog_exec \"launcher\", and the later default). Move them into the entries' read_write_paths in runner.json before switching: `webkit-runner setup --catalog-launcher --check` refuses while an override remains.\n", runnerUnit, o.describe())
}

// runCatalogLauncherCheck reports whether this machine could switch catalog entries to task units (Phase 2). It
// changes nothing. All checks run, so one report names everything to fix. `setup --catalog-launcher` without --check
// runs the same checks before it switches (runCatalogLauncherFlip).
func runCatalogLauncherCheck(_ context.Context, cfg config, configPath string, deps setupDeps, out io.Writer) error {
	if configPath != "/etc/webkit-runner/runner.json" {
		return errors.New("the check reads /etc/webkit-runner/runner.json only (the path in the shipped units)")
	}
	fmt.Fprintln(out, "catalog-launcher check (read-only: no unit, file or setting is modified):")
	if failed := catalogLauncherChecks(cfg, deps, out); failed > 0 {
		fmt.Fprintf(out, "result: FAIL (%d failed); the machine keeps catalog_exec as it is\n", failed)
		return fmt.Errorf("catalog-launcher check failed (%d)", failed)
	}
	fmt.Fprintln(out, "result: PASS; `webkit-runner setup --catalog-launcher` would switch this machine")
	return nil
}

// catalogLauncherChecks prints one PASS or FAIL line per check of runner-privilege.md 3.3 (steps 1 to 3) and returns
// the number that failed. It changes nothing.
func catalogLauncherChecks(cfg config, deps setupDeps, out io.Writer) int {
	failed := 0
	report := func(ok bool, format string, args ...any) {
		tag := "PASS"
		if !ok {
			tag = "FAIL"
			failed++
		}
		fmt.Fprintf(out, "  [%s] %s\n", tag, fmt.Sprintf(format, args...))
	}
	// 1. The launcher is installed, enabled, active, and runs this binary.
	var problems []string
	for _, unit := range []string{launcherSocketUnit, launcherServiceUnit} {
		text := expectedSocketText(deps.unitDir)
		if unit == launcherServiceUnit {
			text = launcherServiceText
		}
		data, err := deps.readFile(filepath.Join(deps.unitDir, unit))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			problems = append(problems, unit+" is not installed")
		case err != nil:
			problems = append(problems, fmt.Sprintf("read %s: %v", unit, err))
		case !bytes.Equal(data, []byte(text)):
			problems = append(problems, unit+" differs from this release")
		}
	}
	// Read-only unit checks only. Asking the launcher from here cannot work: it refuses any peer outside the runner's
	// cgroup (an admin shell is refused), so a probe from setup would fail on every real host.
	if len(problems) == 0 {
		if state, err := deps.show("UnitFileState", launcherSocketUnit); err != nil || strings.TrimSpace(state) != "enabled" {
			problems = append(problems, fmt.Sprintf("%s is not enabled (%q)", launcherSocketUnit, strings.TrimSpace(state)))
		}
		if state, err := deps.show("ActiveState", launcherSocketUnit); err != nil || strings.TrimSpace(state) != "active" {
			problems = append(problems, fmt.Sprintf("%s is not active (%q)", launcherSocketUnit, strings.TrimSpace(state)))
		}
	}
	running := ""
	if len(problems) == 0 {
		if problem, note := launcherBinaryProblem(deps); problem != "" {
			problems = append(problems, problem)
		} else {
			running = note
		}
	}
	if len(problems) > 0 {
		report(false, "launcher: %s: run `webkit-runner setup`, then `systemctl restart %s` if the process runs an old binary", strings.Join(problems, "; "), launcherServiceUnit)
	} else {
		report(true, "launcher: units match this release, the socket is enabled and active%s", running)
	}
	fmt.Fprintln(out, "  [note] launcher/2 support is confirmed only by the runner's task_launcher/1 advertisement (the launcher answers the runner's cgroup only)")

	// 2. No ReadWritePaths= override remains.
	if o, err := readWritePathOverrides(deps); err != nil {
		report(false, "ReadWritePaths=: cannot tell: %v", err)
	} else if len(o.Paths) > 0 {
		report(false, "ReadWritePaths=: %s has overrides %s; catalog task units do not inherit them: move the paths into the entries' read_write_paths and remove the overrides", runnerUnit, o.describe())
	} else {
		report(true, "ReadWritePaths=: no override in %s", runnerUnit)
	}

	// 3. Every catalog entry is valid for task units: the checks the runner and the launcher apply in that model.
	as := cfg
	as.Execution.CatalogExec = catalogExecLauncher
	refused, warnings := as.checkHost(deps.host)
	bad := 0
	for _, t := range as.Tasks {
		if why, ok := refused.entry(t.key()); ok {
			bad++
			report(false, "catalog entry %q (%s %s): %s", t.ID, t.PolicyID, t.PolicyVersion, why)
		}
	}
	if binds, err := effectiveUnitPaths(deps, "BindPaths"); err == nil && len(binds) > 0 {
		fmt.Fprintf(out, "  [note] %s has BindPaths= %s; catalog task units do not inherit it\n", runnerUnit, strings.Join(binds, ", "))
	}
	if bad == 0 {
		report(true, "catalog: %d entries valid for task units", len(as.Tasks))
	}
	for _, w := range warnings {
		fmt.Fprintf(out, "  [note] %s\n", w)
	}
	// 4. runner.json does not pin the in-process model: without CAP_SETUID the runner refuses to start with it (3.1).
	if cfg.Execution.CatalogExec == catalogExecInProcess {
		report(false, "runner.json: execution.catalog_exec is %q, which needs CAP_SETUID: the runner would refuse to start after the switch; remove the member (the runner then follows the unit) or set %q", catalogExecInProcess, catalogExecLauncher)
	} else {
		report(true, "runner.json: execution.catalog_exec does not pin %q", catalogExecInProcess)
	}
	return failed
}

// Right after `systemctl try-restart`, MainPID already names the new process but /proc/PID/exe still shows what systemd
// forked: the old image, `systemd`, or (systemd 255) /usr/lib/systemd/systemd-executor, which execs the unit's binary
// about 0.3 s later. launcherBinaryProblem waits for that, bounded, because it runs from the package's postinst right
// after the restart. The wait is for a real state change, not a retry of a failing check.
const (
	launcherExeWait = 5 * time.Second
	launcherExeStep = 100 * time.Millisecond
)

// launcherBinaryProblem compares the binary the launcher's main process runs with the one that runs setup. A launcher
// that is not running is fine (the socket starts it on demand with the installed binary). A process that does not (yet)
// run the installed binary is polled for up to launcherExeWait, re-reading MainPID each time (a restart may replace
// the process); only a process that still runs something else at the deadline is a problem.
func launcherBinaryProblem(deps setupDeps) (problem, note string) {
	now, sleep := deps.now, deps.sleep
	if now == nil {
		now = time.Now
	}
	if sleep == nil {
		sleep = time.Sleep
	}
	deadline := now().Add(launcherExeWait)
	for {
		problem, note, transient := launcherBinaryOnce(deps)
		if !transient {
			return problem, note
		}
		if !now().Before(deadline) {
			return problem + fmt.Sprintf(" (still so after waiting %s)", launcherExeWait), ""
		}
		sleep(launcherExeStep)
	}
}

// launcherBinaryOnce is one reading. transient is true when a later reading may differ: the process image is
// missing or is not the installed binary. A permission error on the image is final (transient false).
func launcherBinaryOnce(deps setupDeps) (problem, note string, transient bool) {
	pidText, err := deps.show("MainPID", launcherServiceUnit)
	if err != nil {
		return fmt.Sprintf("cannot read the launcher's MainPID: %v", err), "", false
	}
	pid := strings.TrimSpace(pidText)
	if pid == "" || pid == "0" {
		return "", " (the launcher process starts on demand)", false
	}
	if strings.Trim(pid, "0123456789") != "" {
		return fmt.Sprintf("unexpected MainPID %q", pid), "", false
	}
	exe := filepath.Join(deps.procDir, pid, "exe")
	running, err := deps.stat(exe)
	if err != nil {
		// A permission error is final: a non-root `--check` can never read root's /proc/PID/exe, and waiting would not
		// change that. Only a missing or not-yet-matching image (the systemd 255 executor window) is worth the wait.
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Sprintf("cannot read the executable of launcher process %s (permission denied: run --check as root): %v", pid, err), "", false
		}
		return fmt.Sprintf("cannot read the executable of launcher process %s (a deleted binary?): %v", pid, err), "", true
	}
	installed, err := deps.stat(deps.binary)
	if err != nil {
		return fmt.Sprintf("cannot stat the installed binary %s: %v", deps.binary, err), "", false
	}
	if !os.SameFile(running, installed) {
		why := "replaced since it started"
		readlink := deps.readlink
		if readlink == nil {
			readlink = os.Readlink
		}
		if target, err := readlink(exe); err == nil {
			if base := filepath.Base(strings.TrimSuffix(target, " (deleted)")); strings.HasPrefix(base, "systemd") {
				why = fmt.Sprintf("it still runs %s, the helper systemd starts before it execs the unit's binary", target)
			}
		}
		return fmt.Sprintf("the launcher process %s does not run the installed %s (%s)", pid, deps.binary, why), "", true
	}
	if self, err := deps.selfExe(); err == nil {
		if st, err := deps.stat(self); err == nil && !os.SameFile(st, installed) {
			note = fmt.Sprintf(" (note: this setup runs %s, not the installed %s)", self, deps.binary)
		}
	}
	return "", ", the process runs the installed binary" + note, false
}

// setupFlags are the flags of `webkit-runner setup`.
type setupFlags struct {
	catalogLauncher, runnerUser, check, undo, noRestart bool
}

// dispatchSetup is the flag handling of `webkit-runner setup`.
func dispatchSetup(ctx context.Context, cfg config, path string, f setupFlags, deps setupDeps, out io.Writer) error {
	switch {
	case f.catalogLauncher && f.runnerUser:
		return errors.New("--catalog-launcher and --runner-user are two switches: run one at a time")
	case !f.catalogLauncher && !f.runnerUser && (f.check || f.undo || f.noRestart):
		return errors.New("--check, --undo and --no-restart belong to --catalog-launcher or --runner-user")
	case f.check && (f.undo || f.noRestart):
		return errors.New("--check only reports: it takes neither --undo nor --no-restart")
	case f.runnerUser && f.check:
		return runRunnerUserCheck(ctx, cfg, path, deps, out)
	case f.runnerUser:
		return runRunnerUserFlip(ctx, cfg, path, f.undo, f.noRestart, deps, out)
	case f.catalogLauncher && f.check:
		return runCatalogLauncherCheck(ctx, cfg, path, deps, out)
	case f.catalogLauncher:
		return runCatalogLauncherFlip(ctx, cfg, path, f.undo, f.noRestart, deps, out)
	}
	return runSetup(cfg, path, deps, out)
}
