package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// The Phase 3 switch (docs/architecture/runner-privilege.md 2.3, 3.5, sub-PR 3C), built like the Phase 2 switch
// (setup_flip_linux.go):
//
//	webkit-runner setup --runner-user [--check] [--no-restart]   the switch (or only its report)
//	webkit-runner setup --runner-user --undo [--no-restart]      its rollback
//
// Delivered as a drop-in (owner decision OQ1, 2026-12-25): webkit-runner.service.d/20-runner-user.conf, not a change of
// the base unit. The switch runs every check first and changes nothing when one fails. It then installs, in this order
// and each step after the previous one verified: the tmpfiles file (and checks /run/webkit-runner: 2750, owned by the
// runner, group root), the launcher socket variant (SocketGroup=webkit-runner, so the draining root runner keeps its
// launcher), the drop-in, and restarts the runner only through the drain probe (exit 4/5 when attempts are in flight). It
// reads the new process's credentials afterwards. Nobody runs it automatically before sub-PR 3D (postinst).
//
// Release gate OQ2 was dropped by the owner on 2026-12-25; the one-release separation from Phase 2 (Q4) is enforced by
// 3D's postinst, not here.

// defaultStateDir is StateDirectory=webkit-runner of the shipped unit; a variable so that a test can name another.
var defaultStateDir = "/var/lib/webkit-runner"

const (
	runnerRuntimeDir   = "/run/webkit-runner"
	runnerTmpfilesFile = "webkit-runner.conf"
	defaultTmpfilesDir = "/etc/tmpfiles.d"
)

// runnerTmpfilesText is packaging/webkit-runner.tmpfiles.
//
//go:embed packaging/webkit-runner.tmpfiles
var runnerTmpfilesText string

// runnerUserDropInText is the Phase 3 drop-in. systemd 255 drops CAP_SETUID from the permitted set of a unit that sets
// User= together with NoNewPrivileges=yes and a seccomp setting. That does not matter here: the runner needs no
// capability (the empty bounding set). The drop-in sets neither ProtectProc= (it would hide the task helpers from the
// runner, like hidepid) nor RuntimeDirectory=: the directory comes from tmpfiles.d, setgid, so that the helper (uid 0,
// no CAP_DAC_OVERRIDE) reaches the socket through group root.
const runnerUserDropInText = `# Installed by "webkit-runner setup --runner-user" (docs/architecture/runner-privilege.md 2.3, 3.5, Phase 3).
# Remove it with "webkit-runner setup --runner-user --undo", which drains, migrates the state directory back to root,
# reloads systemd and restarts the runner. Do not edit: setup rewrites a file that differs.
#
# The runner is the unprivileged user webkit-runner with an empty capability set. The empty RuntimeDirectory= resets the
# base unit's: /run/webkit-runner is created by /etc/tmpfiles.d/webkit-runner.conf (setgid, group root). This file must
# sort after 10-catalog-launcher.conf and set no ProtectProc=.
[Service]
User=webkit-runner
Group=webkit-runner
CapabilityBoundingSet=
AmbientCapabilities=
RuntimeDirectory=
ReadWritePaths=-/run/webkit-runner
`

// The launcher's own drop-in of Phase 3 (F1 of the VM lab): with /proc mounted hidepid=2,gid=<webkit-runner gid> (the
// supported exemption) the launcher, uid 0 with a bounding set of CAP_WAKE_ALARM only, is outside that group and cannot read
// /proc/<runner pid>/cgroup, so it refuses every connection (peer_refused). SupplementaryGroups=webkit-runner puts it in
// the group. It is a drop-in, not part of the base unit: on a Phase 2 host the group does not exist and systemd would fail
// the unit. Installed by `setup --runner-user` (after its checks found the user and group), removed by `--undo`.
const (
	launcherRunnerGroupDropIn     = "20-runner-group.conf"
	launcherRunnerGroupDropInText = `# Installed by "webkit-runner setup --runner-user" (Phase 3, runner-privilege.md 3.5), removed by "--undo". Do not edit: setup
# rewrites a file that differs. With /proc mounted hidepid=2,gid=<the webkit-runner group id> the launcher must be in that
# group to read /proc/<runner pid>/cgroup, which authenticates the runner. It cannot be in the base unit: before Phase 3 the
# group does not exist.
[Service]
SupplementaryGroups=` + runnerUserName + `
`
)

func launcherRunnerGroupDropInPath(unitDir string) string {
	return filepath.Join(unitDir, launcherServiceUnit+".d", launcherRunnerGroupDropIn)
}

// removeLauncherRunnerGroupDropIn removes the launcher drop-in and its directory when empty. removed is true when the file
// existed.
func removeLauncherRunnerGroupDropIn(deps setupDeps) (removed bool, err error) {
	path := launcherRunnerGroupDropInPath(deps.unitDir)
	switch err := os.Remove(path); {
	case err == nil:
		removed = true
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	}
	_ = os.Remove(filepath.Dir(path)) // only when empty
	return removed, nil
}

// runnerUserDisabledPath is the marker of N2: after `setup --runner-user --undo` a package upgrade must not flip the host
// back to Phase 3. Root-owned, 0644, like the container marker; packaging/postinst reads it.
const (
	runnerUserDisabledPath = "/etc/webkit-runner/runner-user.disabled"
	runnerUserDisabledText = "# Written by `webkit-runner setup --runner-user --undo`: the operator rolled Phase 3 back, so package upgrades keep this host on Phase 2.\n" +
		"# `webkit-runner setup --runner-user` removes this file and switches the host again.\n"
)

// writeRunnerUserDisabled records the rollback; deps.runnerUserDisabled "" records nothing.
func writeRunnerUserDisabled(deps setupDeps, out io.Writer) error {
	if deps.runnerUserDisabled == "" {
		return nil
	}
	// Current means a regular file (not a link, which ReadFile would follow) with this text and mode 0644; anything else is rewritten.
	if info, err := os.Lstat(deps.runnerUserDisabled); err == nil && info.Mode().IsRegular() && info.Mode().Perm() == 0o644 {
		if cur, err := os.ReadFile(deps.runnerUserDisabled); err == nil && string(cur) == runnerUserDisabledText {
			return nil
		}
	}
	if err := writeUnitFile(deps.runnerUserDisabled, runnerUserDisabledText); err != nil {
		return fmt.Errorf("record the rollback in %s: %w (without it a package upgrade would switch the host back)", deps.runnerUserDisabled, err)
	}
	fmt.Fprintf(out, "recorded the rollback in %s: package upgrades keep this host on Phase 2 until `webkit-runner setup --runner-user` is run again\n", deps.runnerUserDisabled)
	return nil
}

// removeRunnerUserDisabled is the explicit re-enable: whatever is at the path goes.
func removeRunnerUserDisabled(deps setupDeps, out io.Writer) error {
	if deps.runnerUserDisabled == "" {
		return nil
	}
	switch err := os.Remove(deps.runnerUserDisabled); {
	case err == nil:
		fmt.Fprintf(out, "removed %s: package upgrades may keep this host on Phase 3 again\n", deps.runnerUserDisabled)
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("remove %s: %w", deps.runnerUserDisabled, err)
	}
	return nil
}

// runnerUserRWPath is the one ReadWritePaths= value the Phase 3 drop-in may set (with systemd's "-", ignore if missing).
const runnerUserRWPath = "-" + runnerRuntimeDir

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func tmpfilesPath(deps setupDeps) string {
	dir := deps.tmpfilesDir
	if dir == "" {
		dir = defaultTmpfilesDir
	}
	return filepath.Join(dir, runnerTmpfilesFile)
}

func socketUnitPath(deps setupDeps) string { return filepath.Join(deps.unitDir, launcherSocketUnit) }

// runnerUserChecks prints one PASS or FAIL line per check of the Phase 3 switch and returns the number that failed. It
// changes nothing. All checks run, so one report names everything to fix.
func runnerUserChecks(ctx context.Context, cfg config, configPath string, deps setupDeps, out io.Writer) (failed int, id runnerIdentity) {
	report := func(ok bool, format string, args ...any) {
		tag := "PASS"
		if !ok {
			tag = "FAIL"
			failed++
		}
		fmt.Fprintf(out, "  [%s] %s\n", tag, fmt.Sprintf(format, args...))
	}
	// (c) The user exists, is not root, owns a group of its own and belongs to no privileged group.
	id, idErr := lookupRunnerIdentity(deps.readFile)
	switch {
	case idErr != nil:
		report(false, "user: %v", idErr)
	case !id.ok:
		report(false, "user: %s does not exist in /etc/passwd (setup does not create it: `useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin %s`; the package does it from release 3D)", runnerUserName, runnerUserName)
	case id.uid == 0:
		report(false, "user: %s has uid 0: it must be an unprivileged account", runnerUserName)
	default:
		if problem := runnerAccountProblem(deps, id); problem != "" {
			report(false, "user: %s", problem)
		} else if problem := runnerGroupsProblem(deps, id); problem != "" {
			report(false, "user: %s", problem)
		} else {
			report(true, "user: %s uid %d gid %d, its own group and no privileged group", runnerUserName, id.uid, id.gid)
		}
	}
	if deps.runnerUserDisabled != "" && fileExists(deps.runnerUserDisabled) {
		fmt.Fprintf(out, "  [note] %s exists: an earlier `--undo` rolled Phase 3 back, and package upgrades skip it. `webkit-runner setup --runner-user` (without --check) removes the file and switches\n", deps.runnerUserDisabled)
	}
	// (a) The Phase 2 drop-in is installed and in effect: Phase 3 needs the launcher model.
	phase2 := catalogLauncherDropInPath(deps.unitDir)
	switch caps, err := deps.show("CapabilityBoundingSet", runnerUnit); {
	case !fileExists(phase2):
		report(false, "Phase 2: %s is not installed: run `webkit-runner setup --catalog-launcher` first (Phase 3 needs the launcher model)", phase2)
	case err != nil:
		report(false, "Phase 2: cannot read the effective CapabilityBoundingSet= of %s: %v", runnerUnit, err)
	case boundingSetHoldsSetuid(caps):
		report(false, "Phase 2: the effective CapabilityBoundingSet= of %s still holds CAP_SETUID (%q)", runnerUnit, strings.TrimSpace(caps))
	default:
		report(true, "Phase 2: %s is installed and the effective bounding set lacks CAP_SETUID", phase2)
	}
	// The launcher units are installed (plain or the runner-group socket of an earlier run of this switch).
	var problems []string
	for unit, texts := range map[string][]string{launcherSocketUnit: {launcherSocketText, launcherSocketTextRunnerGroup}, launcherServiceUnit: {launcherServiceText}} {
		data, err := deps.readFile(filepath.Join(deps.unitDir, unit))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			problems = append(problems, unit+" is not installed")
		case err != nil:
			problems = append(problems, fmt.Sprintf("read %s: %v", unit, err))
		case !slices.Contains(texts, string(data)):
			problems = append(problems, unit+" differs from this release")
		}
	}
	slices.Sort(problems)
	if len(problems) > 0 {
		report(false, "launcher: %s: run `webkit-runner setup`", strings.Join(problems, "; "))
	} else {
		report(true, "launcher: units match this release")
	}
	// (b) runner.json does not pin the in-process model.
	if cfg.Execution.CatalogExec == catalogExecInProcess {
		report(false, "runner.json: execution.catalog_exec is %q: a runner without CAP_SETUID refuses to start with it; remove the member", catalogExecInProcess)
	} else {
		report(true, "runner.json: execution.catalog_exec does not pin %q", catalogExecInProcess)
	}
	// (e) No ReadWritePaths= override other than the one of the Phase 3 drop-in.
	if o, err := readWritePathOverrides(deps); err != nil {
		report(false, "ReadWritePaths=: cannot tell: %v", err)
	} else if len(o.Paths) > 0 {
		report(false, "ReadWritePaths=: %s has overrides %s; catalog task units do not inherit them: move the paths into the entries' read_write_paths and remove the overrides", runnerUnit, o.describe())
	} else {
		report(true, "ReadWritePaths=: no override in %s (apart from %s of the Phase 3 drop-in)", runnerUnit, runnerUserRWPath)
	}
	// (h) No catalog entry or account is refused by the host checks, none through the reserved identity.
	as := cfg
	as.Execution.CatalogExec = catalogExecLauncher
	refused, _ := as.checkHost(deps.host)
	bad := 0
	for _, t := range as.Tasks {
		if why, ok := refused.entry(t.key()); ok {
			bad++
			report(false, "catalog entry %q (%s %s): %s", t.ID, t.PolicyID, t.PolicyVersion, why)
		}
	}
	for _, a := range as.Execution.Accounts {
		if why, ok := refused.account(a.Name); ok && strings.Contains(why, runnerUserName) {
			bad++
			report(false, "account %q: %s", a.Name, why)
		}
	}
	if bad == 0 {
		report(true, "catalog and accounts: no entry or account uses the reserved identity or is refused for a task unit")
	}
	// (f) The state directory: owned by the runner with nothing foreign in it, or the default directory (systemd gives it to
	// the user at the next start), or migrated first.
	if id.ok && id.uid != 0 {
		if problem := stateOwnershipProblem(cfg.StateDir, id, deps); problem != "" {
			report(false, "state directory: %s", problem)
		} else {
			report(true, "state directory %s: owned by the runner or handed over by systemd at the next start", cfg.StateDir)
		}
	}
	// (g) /proc is not hidden from the runner or the launcher (hidepid without a gid= exemption) in the namespace of their
	// units, not of this shell (setup_procview_linux.go).
	checkProcView(ctx, deps, id, report, out)
	// (d) What the runner user itself can read: a probe as that user, never as root (ACLs and SELinux decide).
	if id.ok && id.uid != 0 && deps.probeRunner != nil {
		var probeOut strings.Builder
		if err := deps.probeRunner(ctx, id, configPath, &probeOut); err != nil {
			report(false, "readable by the %s user: %v%s", runnerUserName, err, indent(probeOut.String()))
		} else {
			report(true, "readable by the %s user: runner.json, the CA file and every catalog executable (probe run as uid %d)", runnerUserName, id.uid)
		}
	}
	return failed, id
}

func indent(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	return "\n      " + strings.ReplaceAll(text, "\n", "\n      ")
}

// runnerAccountProblem refuses to adopt an existing account of the name webkit-runner that is not a plain system account
// (3D: the package creates the user only when it is missing, so a pre-existing one of the same name would otherwise be
// trusted as it is). It must have: a nologin or false shell, a locked password in /etc/shadow (`!` or `*`, possibly
// followed by a hash), a uid below UID_MIN (/etc/login.defs, default 1000), no home or /nonexistent, a group without
// listed members, and a gid that no other passwd entry uses as its primary group. The files are read directly (not through
// NSS), as the rest of the reserved identity is.
func runnerAccountProblem(deps setupDeps, id runnerIdentity) string {
	passwd, err := deps.readFile("/etc/passwd")
	if err != nil {
		return fmt.Sprintf("cannot read /etc/passwd: %v", err)
	}
	for _, line := range strings.Split(string(passwd), "\n") {
		f := strings.Split(line, ":")
		if len(f) < 7 {
			continue
		}
		if f[0] != runnerUserName {
			if g, err := strconv.ParseUint(f[3], 10, 32); err == nil && uint32(g) == id.gid {
				return fmt.Sprintf("the account %s uses the primary group of %s (gid %d): the group must be the runner's alone", f[0], runnerUserName, id.gid)
			}
			continue
		}
		if home := f[5]; home != "" && home != "/nonexistent" {
			return fmt.Sprintf("an existing account %s has the home directory %s: refused (expected /nonexistent or none)", runnerUserName, home)
		}
		if base := filepath.Base(f[6]); base != "nologin" && base != "false" {
			return fmt.Sprintf("an existing account %s has the login shell %q: refused (expected nologin or false)", runnerUserName, f[6])
		}
	}
	shadow, err := deps.readFile("/etc/shadow")
	if err != nil {
		return fmt.Sprintf("cannot read /etc/shadow to check that the password of %s is locked: %v", runnerUserName, err)
	}
	locked := false
	for _, line := range strings.Split(string(shadow), "\n") {
		if f := strings.Split(line, ":"); len(f) > 1 && f[0] == runnerUserName {
			locked = strings.HasPrefix(f[1], "!") || f[1] == "*"
			break
		}
	}
	if !locked {
		return fmt.Sprintf("an existing account %s has no locked password in /etc/shadow (expected ! or *): refused", runnerUserName)
	}
	uidMin := uint32(1000)
	if defs, err := deps.readFile("/etc/login.defs"); err == nil {
		for _, line := range strings.Split(string(defs), "\n") {
			if f := strings.Fields(line); len(f) == 2 && f[0] == "UID_MIN" {
				if v, err := strconv.ParseUint(f[1], 10, 32); err == nil {
					uidMin = uint32(v)
				}
			}
		}
	}
	if id.uid >= uidMin {
		return fmt.Sprintf("an existing account %s has uid %d, not below UID_MIN %d: it is not a system account, refused", runnerUserName, id.uid, uidMin)
	}
	if groups, err := deps.readFile("/etc/group"); err == nil {
		for _, g := range parseGroups(groups) {
			if g.gid == id.gid && len(g.members) > 0 {
				return fmt.Sprintf("the group %s lists members (%s): the runner's group must have none", g.name, strings.Join(g.members, ","))
			}
		}
	}
	return ""
}

// runnerGroupsProblem: a group of its own named webkit-runner with the primary gid, and no membership of a group that
// gives root or the logs. "" when fine.
func runnerGroupsProblem(deps setupDeps, id runnerIdentity) string {
	data, err := deps.readFile("/etc/group")
	if err != nil {
		return fmt.Sprintf("cannot read /etc/group: %v", err)
	}
	groups := parseGroups(data)
	own := false
	bad := append(slices.Clone(rootEquivalentGroups), logReaderGroups...)
	bad = append(bad, "docker", "libvirt", "lxd", "adm", "wheel", "sudo", "systemd-journal")
	for _, g := range groups {
		if g.name == runnerUserName && g.gid == id.gid {
			own = true
		}
		if slices.Contains(bad, g.name) && (g.gid == id.gid || slices.Contains(g.members, runnerUserName)) {
			return fmt.Sprintf("%s is in the group %s: it must belong to no group but its own", runnerUserName, g.name)
		}
		if g.gid != id.gid && slices.Contains(g.members, runnerUserName) {
			return fmt.Sprintf("%s is a member of the group %s: it must belong to no group but its own", runnerUserName, g.name)
		}
	}
	if !own {
		return fmt.Sprintf("there is no group %s with gid %d (the primary group of the user) in /etc/group", runnerUserName, id.gid)
	}
	return ""
}

// stateOwnershipProblem: "" when the directory is the runner's with nothing foreign in it, or a root-owned default
// directory that systemd hands over (StateDirectory=webkit-runner chowns it when its top directory differs), else what to
// do. The tree is walked from a descriptor with O_NOFOLLOW and O_NONBLOCK (checkTreeOwnedBy): this root process never
// opens or lists anything the runner user planted.
func stateOwnershipProblem(dir string, id runnerIdentity, deps setupDeps) string {
	info, err := deps.lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		return err.Error()
	}
	uid, ok := ownerOf(info)
	switch {
	case !ok:
		return "cannot tell who owns " + dir
	case uid == id.uid:
		if err := checkTreeOwnedBy(dir, id.uid); err != nil {
			return err.Error()
		}
		return ""
	case uid == 0 && dir == defaultStateDir:
		if v, err := deps.show("StateDirectory", runnerUnit); err != nil || strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "StateDirectory=")) != "webkit-runner" {
			return fmt.Sprintf("%s is root-owned and the effective StateDirectory= of %s is not webkit-runner (%q, %v), so systemd will not hand it over: %s", dir, runnerUnit, strings.TrimSpace(v), err, migrateStateHint)
		}
		return ""
	}
	return fmt.Sprintf("%s is owned by uid %d, not by the %s user (uid %d): %s", dir, uid, runnerUserName, id.uid, migrateStateHint)
}

func runRunnerUserCheck(ctx context.Context, cfg config, configPath string, deps setupDeps, out io.Writer) error {
	if configPath != defaultConfigPath {
		return errors.New("the check reads /etc/webkit-runner/runner.json only (the path in the shipped units)")
	}
	fmt.Fprintln(out, "runner-user check (read-only: no unit, file or setting is modified; the readability probe runs as the runner user):")
	if failed, _ := runnerUserChecks(ctx, cfg, configPath, deps, out); failed > 0 {
		fmt.Fprintf(out, "result: FAIL (%d failed); the machine stays on Phase 2\n", failed)
		return fmt.Errorf("runner-user check failed (%d)", failed)
	}
	fmt.Fprintln(out, "result: PASS; `webkit-runner setup --runner-user` would switch this machine")
	return nil
}

// fileBackup remembers a file so that a failed step can put it back.
type fileBackup struct {
	path    string
	prev    []byte
	existed bool
	wrote   bool
}

// installFile writes text unless an identical file is there (temp file and rename).
func installFile(path, text string) (fileBackup, error) {
	b := fileBackup{path: path}
	if cur, err := os.ReadFile(path); err == nil {
		b.prev, b.existed = cur, true
		if string(cur) == text {
			return b, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return b, err
	}
	if err := writeUnitFile(path, text); err != nil {
		return b, err
	}
	b.wrote = true
	return b, nil
}

// restore takes back what installFile wrote.
func (b fileBackup) restore() {
	if !b.wrote {
		return
	}
	if b.existed {
		_ = writeUnitFile(b.path, string(b.prev))
	} else {
		_ = os.Remove(b.path)
	}
}

func runRunnerUserFlip(ctx context.Context, cfg config, configPath string, undo, noRestart bool, deps setupDeps, out io.Writer) error {
	if configPath != defaultConfigPath {
		return errors.New("the runner-user switch serves /etc/webkit-runner/runner.json only (the path in the shipped units)")
	}
	if undo {
		return undoRunnerUser(ctx, cfg, deps, noRestart, out)
	}
	dropIn := runnerUserDropInPath(deps.unitDir)
	fmt.Fprintln(out, "runner-user switch: every check runs first; nothing is changed unless all pass:")
	failed, id := runnerUserChecks(ctx, cfg, configPath, deps, out)
	if failed > 0 {
		if fileExists(dropIn) {
			fmt.Fprintf(out, "result: FAIL (%d failed); nothing was changed by this run, but %s from an earlier switch is still installed: fix the failures, or roll back with `webkit-runner setup --runner-user --undo`\n", failed, dropIn)
		} else {
			fmt.Fprintf(out, "result: FAIL (%d failed); nothing was changed: the runner stays on Phase 2 (root, no capability)\n", failed)
		}
		return fmt.Errorf("runner-user switch refused: %d check(s) failed", failed)
	}

	// Steps 2 to 4 write. A failure in any of them takes back everything this run wrote, in reverse: the drop-in, the
	// socket variant (and the socket restarts with the old text), the tmpfiles file, and the owner and mode that
	// systemd-tmpfiles gave /run/webkit-runner.
	var tmpf, sock, drop, ldrop fileBackup
	prevRuntime, prevErr := deps.lstat(runnerRuntimeDir)
	rollback := func(why string) error {
		drop.restore()
		ldrop.restore()
		sock.restore()
		tmpf.restore()
		if err := deps.restoreRuntime(runnerRuntimeDir, prevRuntime, prevErr); err != nil {
			fmt.Fprintf(out, "warning: could not restore %s: %v\n", runnerRuntimeDir, err)
		}
		if drop.wrote || sock.wrote || ldrop.wrote {
			_ = deps.systemctl("daemon-reload")
		}
		if sock.wrote {
			_ = deps.systemctl("restart", launcherSocketUnit)
		}
		if ldrop.wrote {
			_ = deps.systemctl("try-restart", launcherServiceUnit) // the launcher drops the group again
		}
		fmt.Fprintf(out, "result: FAIL: %s; everything this run wrote was taken back\n", why)
		return fmt.Errorf("runner-user switch did not take effect: %s", why)
	}

	// Step 2: the tmpfiles file, then the directory it creates.
	tmpf, err := installFile(tmpfilesPath(deps), runnerTmpfilesText)
	if err != nil {
		return rollback(err.Error())
	}
	if err := deps.tmpfilesCreate(tmpf.path); err != nil {
		return rollback(fmt.Sprintf("systemd-tmpfiles --create %s: %v", tmpf.path, err))
	}
	if problem := runtimeDirProblem(deps, id); problem != "" {
		return rollback(problem)
	}
	fmt.Fprintf(out, "%s is 2750 %s:root\n", runnerRuntimeDir, runnerUserName)

	// Step 3: the launcher socket for the group, before the runner changes, so a draining root runner keeps its launcher.
	sock, err = installFile(socketUnitPath(deps), launcherSocketTextRunnerGroup)
	if err != nil {
		return rollback(err.Error())
	}
	if sock.wrote {
		if err := deps.systemctl("daemon-reload"); err != nil {
			return rollback(fmt.Sprintf("reload systemd after the socket variant: %v", err))
		}
		if err := deps.systemctl("restart", launcherSocketUnit); err != nil {
			return rollback(fmt.Sprintf("restart %s: %v", launcherSocketUnit, err))
		}
		fmt.Fprintf(out, "installed the runner-group variant of %s (SocketGroup=%s, mode 0660) and restarted it\n", launcherSocketUnit, runnerUserName)
	} else {
		fmt.Fprintf(out, "the runner-group variant of %s is already installed\n", launcherSocketUnit)
	}

	// Step 3b: the launcher joins the runner's group, so that it can read /proc/<runner pid>/cgroup when /proc is mounted
	// hidepid=2,gid=<that group> (F1). The launcher holds no run, so restarting it (when it runs) touches no task unit.
	ldrop, err = installFile(launcherRunnerGroupDropInPath(deps.unitDir), launcherRunnerGroupDropInText)
	if err != nil {
		return rollback(err.Error())
	}
	if ldrop.wrote {
		if err := deps.systemctl("daemon-reload"); err != nil {
			return rollback(fmt.Sprintf("reload systemd after the launcher drop-in: %v", err))
		}
		if err := deps.systemctl("try-restart", launcherServiceUnit); err != nil {
			return rollback(fmt.Sprintf("restart %s: %v", launcherServiceUnit, err))
		}
		fmt.Fprintf(out, "installed %s (SupplementaryGroups=%s: the launcher can authenticate the runner when /proc is mounted with hidepid and gid=%s) and restarted the launcher if it runs\n",
			launcherRunnerGroupDropInPath(deps.unitDir), runnerUserName, runnerUserName)
	} else {
		fmt.Fprintf(out, "%s is already installed\n", launcherRunnerGroupDropInPath(deps.unitDir))
	}

	// Step 4: the drop-in, then the effective unit.
	drop, err = installFile(dropIn, runnerUserDropInText)
	if err != nil {
		return rollback(err.Error())
	}
	if err := reloadRunnerUnit(deps, drop.wrote); err != nil {
		return rollback(fmt.Sprintf("reload systemd after installing %s: %v", dropIn, err))
	}
	if problem := effectiveRunnerUserProblem(deps); problem != "" {
		return rollback(problem)
	}
	if drop.wrote {
		fmt.Fprintf(out, "installed %s (User=%s, empty CapabilityBoundingSet=) and reloaded systemd\n", dropIn, runnerUserName)
	} else {
		fmt.Fprintf(out, "%s is already installed\n", dropIn)
	}
	// An explicit switch is the re-enable of Phase 3 after an earlier --undo (N2).
	if err := removeRunnerUserDisabled(deps, out); err != nil {
		return rollback(err.Error())
	}

	// Step 5: restart through the drain probe, then read the new process. A new process that is not the runner user with
	// no capability and no extra group is an error, so that postinst does not report a flip that did not happen.
	err = restartRunnerWith(ctx, cfg, deps, noRestart, out, restartPlan{
		what:   "runner user",
		strict: true,
		upToDate: func() (bool, error) {
			return runnerProcessIs(deps, id)
		},
		// The new process is the one to measure: its own namespace (/proc/<MainPID>/mountinfo) and, if that does not
		// decide, the probe. A hidden /proc is a failed flip, whatever the uid is. No success line is printed before it.
		verify: func(out io.Writer) error {
			procHidden := false
			checkRunnerProcView(ctx, deps, id, func(ok bool, format string, args ...any) {
				tag := "PASS"
				if !ok {
					tag, procHidden = "FAIL", true
				}
				fmt.Fprintf(out, "  [%s] %s\n", tag, fmt.Sprintf(format, args...))
			}, out)
			if procHidden {
				fmt.Fprintf(out, "FAIL: %s was restarted as the runner user, but /proc is hidden from it (see above): it cannot read its helpers. Fix /proc (hidepid with gid=) and restart it, or roll back with `webkit-runner setup --runner-user --undo`\n", runnerUnit)
				return errors.New("the runner was restarted as the runner user, but /proc is hidden from it")
			}
			return nil
		},
		confirm: func(out io.Writer) bool {
			ok, err := runnerProcessIs(deps, id)
			if ok {
				return true
			}
			got := "another uid, a capability or a supplementary group"
			if err != nil {
				got = err.Error()
			}
			fmt.Fprintf(out, "FAIL: %s was restarted, but its main process is not uid %d with no capability and no supplementary group (%s): check `grep -E 'Uid|Groups|CapEff' /proc/$(systemctl show -p MainPID --value %s)/status` and the runner's start log\n",
				runnerUnit, id.uid, got, runnerUnit)
			return false
		},
	})
	return err
}

// runnerProcessIs: the main process has the runner's uid, an empty effective capability set, and no supplementary group
// but (at most) its own primary group, which initgroups adds. Groups from NSS or /etc/group show up here.
func runnerProcessIs(deps setupDeps, id runnerIdentity) (bool, error) {
	c, err := runnerProcessCreds(deps)
	if err != nil {
		return false, err
	}
	groupsOK := len(c.groups) == 0 || (len(c.groups) == 1 && c.groups[0] == id.gid)
	return c.uid == id.uid && c.capEff == 0 && groupsOK, nil
}

// runtimeDirProblem: /run/webkit-runner is a directory, mode exactly 2750, owned by the runner, group root.
func runtimeDirProblem(deps setupDeps, id runnerIdentity) string {
	info, err := deps.lstat(runnerRuntimeDir)
	if err != nil {
		return fmt.Sprintf("%s does not exist after systemd-tmpfiles: %v", runnerRuntimeDir, err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	mode := info.Mode()
	if !ok || !info.IsDir() || mode&os.ModeSetgid == 0 || mode&(os.ModeSticky|os.ModeSetuid) != 0 || mode.Perm() != 0o750 || st.Uid != id.uid || st.Gid != 0 {
		return fmt.Sprintf("%s must be a directory with mode 2750 owned by %s (uid %d), group root (is %v)", runnerRuntimeDir, runnerUserName, id.uid, describeDir(info))
	}
	return ""
}

func describeDir(info fs.FileInfo) string {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%v uid %d gid %d", info.Mode(), st.Uid, st.Gid)
	}
	return info.Mode().String()
}

// effectiveRunnerUserProblem reads the unit as systemd resolved it (a later drop-in could undo any of these).
func effectiveRunnerUserProblem(deps setupDeps) string {
	get := func(property string) (string, error) {
		v, err := deps.show(property, runnerUnit)
		return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), property+"=")), err
	}
	for property, want := range map[string]string{"User": runnerUserName, "Group": runnerUserName, "CapabilityBoundingSet": "", "RuntimeDirectory": "", "SupplementaryGroups": ""} {
		got, err := get(property)
		if err != nil {
			return fmt.Sprintf("cannot read the effective %s= of %s: %v", property, runnerUnit, err)
		}
		if got != want {
			return fmt.Sprintf("the effective %s= of %s is %q, want %q: another drop-in changes it (systemctl cat %s)", property, runnerUnit, got, want, runnerUnit)
		}
	}
	paths, err := effectiveUnitPaths(deps, "ReadWritePaths")
	if err != nil {
		return err.Error()
	}
	if !slices.Contains(paths, runnerRuntimeDir) {
		return fmt.Sprintf("the effective ReadWritePaths= of %s lacks %s (%q)", runnerUnit, runnerRuntimeDir, paths)
	}
	return ""
}

type procCreds struct {
	uid    uint32
	capEff uint64
	groups []uint32
}

// runnerProcessCreds reads the real uid, the supplementary groups and the effective capability mask of the runner's main
// process.
func runnerProcessCreds(deps setupDeps) (c procCreds, err error) {
	pidText, err := deps.show("MainPID", runnerUnit)
	if err != nil {
		return c, err
	}
	pid := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(pidText), "MainPID="))
	if pid == "" || pid == "0" || strings.Trim(pid, "0123456789") != "" {
		return c, fmt.Errorf("no main process (%q)", pid)
	}
	status, err := deps.readFile(filepath.Join(deps.procDir, pid, "status"))
	if err != nil {
		return c, err
	}
	gotUID, gotCap, gotGroups := false, false, false
	for _, line := range strings.Split(string(status), "\n") {
		if rest, ok := strings.CutPrefix(line, "Uid:"); ok {
			f := strings.Fields(rest)
			if len(f) == 0 {
				continue
			}
			n, perr := strconv.ParseUint(f[0], 10, 32)
			if perr != nil {
				return c, perr
			}
			c.uid, gotUID = uint32(n), true
		}
		if rest, ok := strings.CutPrefix(line, "Groups:"); ok {
			for _, f := range strings.Fields(rest) {
				n, perr := strconv.ParseUint(f, 10, 32)
				if perr != nil {
					return c, perr
				}
				c.groups = append(c.groups, uint32(n))
			}
			gotGroups = true
		}
		if rest, ok := strings.CutPrefix(line, "CapEff:"); ok {
			n, perr := strconv.ParseUint(strings.TrimSpace(rest), 16, 64)
			if perr != nil {
				return c, perr
			}
			c.capEff, gotCap = n, true
		}
	}
	if !gotUID || !gotCap || !gotGroups {
		return c, errors.New("no Uid, Groups or CapEff line in the process status")
	}
	return c, nil
}

// undoRunnerUser is the rollback. A running runner is drained first (exit 4/5, nothing changed), stopped, and the state
// directory is handed back to root with migrate-state before the drop-in goes: a runner that fails to migrate stays
// stopped under the Phase 3 unit and the command can simply be repeated. Then the drop-in, the socket variant (back to
// the 0600 text) and the tmpfiles file are removed and the runner starts as root. With --no-restart a running runner is
// left alone: stop it, run `migrate-state --to-root`, start it.
func undoRunnerUser(ctx context.Context, cfg config, deps setupDeps, noRestart bool, out io.Writer) error {
	dropIn := runnerUserDropInPath(deps.unitDir)
	state, err := deps.show("ActiveState", runnerUnit)
	if err != nil {
		return fmt.Errorf("systemctl show ActiveState %s: %w", runnerUnit, err)
	}
	active := strings.TrimSpace(state) == "active"
	stopped := false
	if active && !noRestart {
		if err := deps.stateDirOK(cfg.StateDir); err != nil {
			return fmt.Errorf("check runner state directory: %w", err)
		}
		if err := drainProbe(ctx, cfg, deps, out); err != nil {
			switch {
			case errors.Is(err, errDrainPending), errors.Is(err, errDrainUnsupported):
				fmt.Fprintf(out, "attempts are in flight (or the runner predates drain): nothing was changed. Drain it, then run this again:\n    webkit-runner drain --wait --config %s\n", defaultConfigPath)
				return err
			}
			return fmt.Errorf("drain probe: %w", err)
		}
		if err := deps.systemctl("stop", runnerUnit); err != nil {
			return fmt.Errorf("stop %s: %w", runnerUnit, err)
		}
		stopped = true
	}
	switch {
	case active && noRestart:
		fmt.Fprintf(out, "%s is running and was not stopped (--no-restart): the state directory stays with the %s user. Stop it, run `webkit-runner migrate-state --to-root`, then start it\n", runnerUnit, runnerUserName)
	default:
		if err := deps.migrateState(ctx, cfg, false, out); err != nil {
			if stopped {
				fmt.Fprintf(out, "%s is stopped and the Phase 3 drop-in is still installed: fix the failure and run `webkit-runner setup --runner-user --undo` again\n", runnerUnit)
			}
			return fmt.Errorf("migrate-state --to-root: %w", err)
		}
	}
	// The rollback sticks: a package upgrade must not switch the host back (N2). Written before anything is removed, so a
	// failure here leaves the host as it was.
	if err := writeRunnerUserDisabled(deps, out); err != nil {
		return err
	}
	removed := false
	switch err := os.Remove(dropIn); {
	case err == nil:
		removed = true
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("remove %s: %w", dropIn, err)
	}
	// A runner that still runs as the user needs the group socket: with --no-restart and a running runner the socket is
	// left as it is (a restart with the root-only text would cut the runner off); the caller restores it after the stop.
	var sock fileBackup
	if active && noRestart {
		fmt.Fprintf(out, "the runner-group %s was left in place, because %s is still running as %s. After you stop it and run `migrate-state --to-root`, run `webkit-runner setup` (it writes the root-only socket now that the drop-in is gone) and `systemctl restart %s`, then start the runner\n", launcherSocketUnit, runnerUnit, runnerUserName, launcherSocketUnit)
	} else if sock, err = installFile(socketUnitPath(deps), launcherSocketText); err != nil {
		return err
	}
	ldRemoved := false
	if !(active && noRestart) {
		if ldRemoved, err = removeLauncherRunnerGroupDropIn(deps); err != nil {
			return fmt.Errorf("remove %s: %w", launcherRunnerGroupDropInPath(deps.unitDir), err)
		}
	}
	if fileExists(tmpfilesPath(deps)) {
		if err := os.Remove(tmpfilesPath(deps)); err != nil {
			return fmt.Errorf("remove %s: %w", tmpfilesPath(deps), err)
		}
		fmt.Fprintf(out, "removed %s\n", tmpfilesPath(deps))
	}
	if err := reloadRunnerUnit(deps, removed || sock.wrote || ldRemoved); err != nil {
		return fmt.Errorf("reload systemd after removing %s: %w", dropIn, err)
	}
	if sock.wrote {
		if err := deps.systemctl("restart", launcherSocketUnit); err != nil {
			return fmt.Errorf("restart %s: %w", launcherSocketUnit, err)
		}
		fmt.Fprintf(out, "restored the root-only %s (mode 0600) and restarted it\n", launcherSocketUnit)
	}
	if ldRemoved {
		if err := deps.systemctl("try-restart", launcherServiceUnit); err != nil {
			return fmt.Errorf("restart %s: %w", launcherServiceUnit, err)
		}
		fmt.Fprintf(out, "removed %s and restarted the launcher if it runs\n", launcherRunnerGroupDropInPath(deps.unitDir))
	}
	if removed {
		fmt.Fprintf(out, "removed %s and reloaded systemd\n", dropIn)
	} else {
		fmt.Fprintf(out, "%s is not installed\n", dropIn)
	}
	if user, err := deps.show("User", runnerUnit); err == nil && strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(user), "User=")) != "" {
		fmt.Fprintf(out, "warning: %s still sets User=%s (another drop-in): the runner does not become root\n", runnerUnit, strings.TrimSpace(user))
	}
	if stopped {
		if err := deps.systemctl("start", runnerUnit); err != nil {
			return fmt.Errorf("start %s: %w", runnerUnit, err)
		}
		if c, err := runnerProcessCreds(deps); err != nil || c.uid != 0 {
			fmt.Fprintf(out, "warning: %s was started, but its main process does not show uid 0 (%v): check `grep Uid /proc/$(systemctl show -p MainPID --value %s)/status`\n", runnerUnit, err, runnerUnit)
			return nil
		}
		fmt.Fprintf(out, "%s started as root again\n", runnerUnit)
	}
	return nil
}

// runProbeRead is the child of the readability probe (`webkit-runner probe-read --config PATH --as-owner`), run as the
// runner user by execAsStateOwner. It reads what the runner reads from outside its state directory and prints one line
// per failure.
func runProbeRead(configPath string, euid int, out io.Writer) error {
	if euid == 0 {
		return errors.New("probe-read must run as the runner user, not as root")
	}
	var problems []string
	add := func(what string, err error) { problems = append(problems, fmt.Sprintf("%s: %v", what, err)) }
	cfg, err := loadConfig(configPath)
	if err != nil {
		add(configPath, err)
	}
	if err == nil && cfg.CA != "" {
		if err := probeCAFile(cfg.CA); err != nil {
			add(cfg.CA, err)
		}
	}
	if err == nil {
		for _, t := range cfg.Tasks {
			if _, err := trustedExecutable(t.Executable); err != nil {
				add(fmt.Sprintf("catalog entry %q executable %s", t.ID, t.Executable), err)
			}
		}
	}
	for _, p := range problems {
		fmt.Fprintf(out, "cannot read %s\n", p)
	}
	if len(problems) > 0 {
		return fmt.Errorf("%d path(s) unreadable", len(problems))
	}
	return nil
}

// probeRunnerReads runs the probe as the runner user (re-exec, as for enroll and drain).
func probeRunnerReads(ctx context.Context, id runnerIdentity, configPath string, out io.Writer) error {
	return execAsStateOwner(ctx, id, []string{"probe-read", "--config", configPath}, nil, out, out)
}

// probeCAFile opens the CA file the way the runner reads it and requires a regular file. O_NONBLOCK: a FIFO in its place
// must not hang the probe.
func probeCAFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	return nil
}
