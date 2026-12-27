package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// `webkit-runner setup` installs and enables the task launcher's socket when runner.json has catalog entries, opts in
// to managed scripts or root, or sets execution.catalog_exec "launcher", and disables and removes it otherwise
// (docs/architecture/managed-scripts.md 4.4, runner-privilege.md 3.3). The unit texts are the files in packaging/ (a
// test keeps them equal). Without the launcher the runner advertises neither managed scripts nor root. It is idempotent:
// identical unit files cause no reload and no restart.

const (
	defaultUnitDir      = "/etc/systemd/system"
	launcherSocketUnit  = "cronhub-task-launcher.socket"
	launcherServiceUnit = "cronhub-task-launcher.service"
)

// setupNeedsLauncher: any catalog entry counts, whatever catalog_exec says, so that the Phase 2 switch (and a pilot
// machine's catalog_exec) never finds the launcher missing (runner-privilege.md 3.3, step 2).
func setupNeedsLauncher(cfg config) bool {
	return cfg.Execution.needsLauncher() || len(cfg.Tasks) > 0
}

func runSetup(cfg config, configPath string, deps setupDeps, out io.Writer) error {
	unitDir, systemctl := deps.unitDir, deps.systemctl
	socket := filepath.Join(unitDir, launcherSocketUnit)
	service := filepath.Join(unitDir, launcherServiceUnit)
	if configPath != "/etc/webkit-runner/runner.json" {
		return errors.New("setup installs units for /etc/webkit-runner/runner.json only (the path in the shipped units)")
	}
	// The container verdict is recorded first, for the runner (which cannot see it) and used by the gate below.
	if _, err := syncContainerMarker(deps, out); err != nil {
		return err
	}
	if err := installRecordContainerDropIn(deps, out); err != nil {
		return err
	}
	// A runner without CAP_SETUID refuses to start with catalog_exec "in_process" (exit status 8): after the Phase 2
	// switch, and on systemd 255 when the unit sets User=. Failing here keeps packaging/postinst from restarting it into
	// that refusal.
	userSet := runnerUnitUser(deps)
	if cfg.Execution.CatalogExec == catalogExecInProcess {
		if _, err := os.Lstat(catalogLauncherDropInPath(unitDir)); err == nil {
			return fmt.Errorf("runner.json sets execution.catalog_exec %q, but %s is installed: the runner has no CAP_SETUID and would refuse to start. "+
				"Remove catalog_exec from runner.json, or roll the switch back with `webkit-runner setup --catalog-launcher --undo`", catalogExecInProcess, catalogLauncherDropInPath(unitDir))
		}
		if userSet != "" {
			return fmt.Errorf("runner.json sets execution.catalog_exec %q, but %s sets %s: %s, and the runner would refuse to start (exit status 8). "+
				"Remove User=/Group= from the unit, or remove catalog_exec from runner.json", catalogExecInProcess, runnerUnit, userSet, causeSystemd255)
		}
	}
	// A machine that would end in the in-process refusal still gets the launcher units first (nothing restarted), so that
	// `setup --catalog-launcher`, which the refusal names, finds them: without this the two commands send each other the
	// operator (B1, F2 of the Phase 3 VM lab).
	if refusal := setupInProcessRefusal(cfg, deps); refusal != nil {
		if setupNeedsLauncher(cfg) {
			if _, err := installLauncherUnits(deps, false); err != nil {
				// Not the refusal's status: the units are missing, so postinst must not go on to the flip as if they were there.
				return fmt.Errorf("install the task launcher units: %w (this machine would also run the in-process catalog model: %v)", err, refusal)
			}
			return fmt.Errorf("%w. The task launcher units were installed and enabled, which `webkit-runner setup --catalog-launcher` checks first; "+
				"nothing was restarted. If the launcher was already running, `systemctl restart %s` first, so that the check sees this release's binary", refusal, launcherServiceUnit)
		}
		return refusal
	}
	if !setupNeedsLauncher(cfg) {
		installed := false
		for _, path := range []string{socket, service} {
			if _, err := os.Lstat(path); err == nil {
				installed = true
			}
		}
		if !installed {
			fmt.Fprintln(out, "runner.json has no catalog entries and opts in to neither managed scripts nor root, and catalog_exec is not launcher: the task launcher is not installed")
			return nil
		}
		if err := systemctl("disable", "--now", launcherSocketUnit, launcherServiceUnit); err != nil {
			return fmt.Errorf("disable the task launcher: %w", err)
		}
		for _, path := range []string{socket, service} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if err := systemctl("daemon-reload"); err != nil {
			return err
		}
		fmt.Fprintln(out, "runner.json has no catalog entries and opts in to neither managed scripts nor root, and catalog_exec is not launcher: the task launcher was disabled and removed")
		return nil
	}
	if _, err := installLauncherUnits(deps, true); err != nil {
		return err
	}
	// The launcher's Phase 3 group drop-in without the runner-user drop-in is a leftover (an --undo with --no-restart, which
	// left it for the still running runner): the group may be gone, and systemd would fail the unit.
	if !fileExists(runnerUserDropInPath(unitDir)) {
		removed, err := removeLauncherRunnerGroupDropIn(deps)
		if err != nil {
			return fmt.Errorf("remove %s: %w", launcherRunnerGroupDropInPath(unitDir), err)
		}
		if removed {
			if err := systemctl("daemon-reload"); err != nil {
				return err
			}
			if err := systemctl("try-restart", launcherServiceUnit); err != nil {
				return err
			}
			fmt.Fprintf(out, "removed %s (the Phase 3 switch is not installed)\n", launcherRunnerGroupDropInPath(unitDir))
		}
	}
	fmt.Fprintln(out, "the task launcher socket is installed and enabled (catalog entries exist, managed scripts or root are opted in, or catalog_exec is launcher)")
	warnRunnerUser(deps, out)
	warnReadWriteOverrides(cfg, deps, out)
	return nil
}

// installLauncherUnits writes the launcher units when they differ, reloads systemd when a file changed (or an earlier run
// left a reload pending), and enables the socket. restart also try-restarts the launcher when a file changed (a launcher
// already running keeps its old binary and units until it restarts; running task units are separate units held by the
// runner, so a restart of the launcher does not touch them, no drain needed). The refusal path of plain setup passes
// false: it restarts nothing.
func installLauncherUnits(deps setupDeps, restart bool) (changed bool, err error) {
	unitDir, systemctl := deps.unitDir, deps.systemctl
	socket := filepath.Join(unitDir, launcherSocketUnit)
	service := filepath.Join(unitDir, launcherServiceUnit)
	for path, text := range map[string]string{socket: expectedSocketText(unitDir), service: launcherServiceText} {
		current, err := os.ReadFile(path)
		if err == nil && bytes.Equal(current, []byte(text)) {
			continue
		}
		if err := writeUnitFile(path, text); err != nil {
			return changed, err
		}
		changed = true
	}
	// Also reload when an earlier run wrote the files but its reload failed.
	if !changed {
		for _, unit := range []string{launcherSocketUnit, launcherServiceUnit} {
			if v, err := deps.show("NeedDaemonReload", unit); err == nil && strings.TrimSpace(v) == "yes" {
				changed = true
			}
		}
	}
	if changed {
		if err := systemctl("daemon-reload"); err != nil {
			return changed, err
		}
	}
	if err := systemctl("enable", "--now", launcherSocketUnit); err != nil {
		return changed, fmt.Errorf("enable the task launcher socket: %w", err)
	}
	if changed && restart {
		if err := systemctl("try-restart", launcherServiceUnit); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// runnerUnitUser returns "User=<name>" when the runner unit sets User= (as systemd resolved it), "" when it does not or
// systemd cannot be asked. warnRunnerUser (setup_check_linux.go) prints the full explanation; this is the guard's test.
func runnerUnitUser(deps setupDeps) string {
	v, err := deps.show("User", runnerUnit)
	if err != nil {
		return ""
	}
	if v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "User=")); v != "" {
		return "User=" + v
	}
	return ""
}

func writeUnitFile(path, text string) error {
	tmp := path + ".webkit-runner-new"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func realSetupDeps() setupDeps {
	return setupDeps{
		unitDir:            defaultUnitDir,
		containerMarker:    containerMarkerPath,
		containerDropIn:    true,
		runnerUserDisabled: runnerUserDisabledPath,
		systemctl:          execSystemctl,
		show:               execSystemctlShow,
		readFile:           os.ReadFile,
		stat:               os.Stat,
		procDir:            "/proc",
		binary:             installedBinary,
		selfExe:            selfExecutable,
		now:                time.Now,
		sleep:              time.Sleep,
		readlink:           os.Readlink,
		host:               systemHost,
		drain:              realDrainDeps(),
		stateDirOK:         stateDirOKForSetup,
		ownerDrain:         ownerDrainProbe,

		tmpfilesDir:    defaultTmpfilesDir,
		tmpfilesCreate: execSystemctlTmpfiles,
		lstat:          os.Lstat,
		probeRunner:    probeRunnerReads,
		probeProc:      probeProcAsRunner,
		restoreRuntime: restoreRuntimeDir,
		migrateState: func(_ context.Context, cfg config, toUser bool, out io.Writer) error {
			return runMigrateState(cfg, toUser, realMigrateDeps(), out)
		},
	}
}

// installedBinary is the ExecStart= binary of the shipped units.
const installedBinary = "/usr/local/bin/webkit-runner"

func selfExecutable() (string, error) { return os.Readlink("/proc/self/exe") }

func execSystemctlShow(property, unit string) (string, error) {
	out, err := exec.Command("systemctl", "show", "-p", property, "--value", unit).Output()
	return string(out), err
}

func execSystemctl(args ...string) error {
	cmd := exec.Command("systemctl", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func execSystemctlTmpfiles(path string) error {
	cmd := exec.Command("systemd-tmpfiles", "--create", path)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// restoreRuntimeDir puts the runtime directory back to what it was before systemd-tmpfiles changed it, through a
// descriptor opened without following links (the runner user may own the directory by now). A directory that did not
// exist is removed (rmdir: only when it is empty).
func restoreRuntimeDir(path string, prev fs.FileInfo, prevErr error) error {
	if prev == nil {
		if errors.Is(prevErr, fs.ErrNotExist) {
			if err := syscall.Rmdir(path); err != nil && !errors.Is(err, syscall.ENOENT) {
				return err
			}
		}
		return nil
	}
	st, ok := prev.Sys().(*syscall.Stat_t)
	if !ok || !prev.IsDir() {
		return nil
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	if err := syscall.Fchown(fd, int(st.Uid), int(st.Gid)); err != nil {
		return err
	}
	return syscall.Fchmod(fd, uint32(prev.Mode().Perm())|uint32(specialModeBits(prev.Mode())))
}

func specialModeBits(m fs.FileMode) uint32 {
	var b uint32
	if m&fs.ModeSetgid != 0 {
		b |= syscall.S_ISGID
	}
	if m&fs.ModeSetuid != 0 {
		b |= syscall.S_ISUID
	}
	if m&fs.ModeSticky != 0 {
		b |= syscall.S_ISVTX
	}
	return b
}
