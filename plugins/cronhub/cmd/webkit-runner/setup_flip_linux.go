package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The Phase 2 switch (docs/architecture/runner-privilege.md 3.1, 3.3):
//
//	webkit-runner setup --catalog-launcher [--no-restart]          the switch
//	webkit-runner setup --catalog-launcher --undo [--no-restart]   its rollback
//
// The switch runs every check of `--check` first and changes nothing when one fails. Then it installs the drop-in
// webkit-runner.service.d/10-catalog-launcher.conf, whose empty CapabilityBoundingSet= takes CAP_SETUID, CAP_SETGID
// and CAP_KILL from the runner; reloads systemd; confirms that the effective bounding set of the unit lost CAP_SETUID
// (a later drop-in could add it back); and restarts the runner only through the drain probe that packaging/postinst
// uses (`drain --wait --timeout 0`, then `systemctl try-restart`). The runner then resolves the launcher model at
// start (catalogmodel_linux.go). --undo removes the drop-in, reloads and restarts the same way.
//
// Both are idempotent: an identical drop-in is not rewritten, systemd is reloaded only when something changed or it
// asks for it (NeedDaemonReload), and a running runner whose capability set already matches the unit is not
// restarted. With --no-restart the restart is left to the caller.
//
// packaging/postinst runs `webkit-runner setup --catalog-launcher --no-restart` after the launcher restart and before its
// own drain probe and runner restart (runner-privilege.md 3.3, Q9: the Phase 2 default flip). It continues without
// flipping when this exits non-zero, and skips it in containers, on distros outside the Q11 lab list, below systemd 239
// and when runner.json pins catalog_exec "in_process".

const catalogLauncherDropIn = "10-catalog-launcher.conf"

// catalogLauncherDropInText is the drop-in of the switch. An empty assignment resets the bounding set to the empty set
// and drops every earlier setting of the unit.
const catalogLauncherDropInText = `# Installed by "webkit-runner setup --catalog-launcher" (docs/architecture/runner-privilege.md 3.1, Phase 2).
# Remove it with "webkit-runner setup --catalog-launcher --undo", which also reloads systemd and restarts the runner
# after a drain probe. Do not edit: setup rewrites a file that differs.
#
# The empty CapabilityBoundingSet= takes CAP_SETUID, CAP_SETGID and CAP_KILL from the runner. Without CAP_SETUID the
# runner selects the launcher model at start (unless runner.json sets execution.catalog_exec): every catalog entry runs
# in its own cronhub-task unit through the task launcher. A drop-in sorted after this one that adds capabilities back
# undoes it.
[Service]
CapabilityBoundingSet=
AmbientCapabilities=
`

// runnerUserDropIn is the Phase 3 drop-in (written by setup --runner-user): User=webkit-runner with an empty bounding set.
const runnerUserDropIn = "20-runner-user.conf"

// runnerUserDropInPath is where it lives, under the unit directory of setup.
func runnerUserDropInPath(unitDir string) string {
	return filepath.Join(unitDir, runnerUnit+".d", runnerUserDropIn)
}

// catalogLauncherDropInPath is where the switch installs its drop-in, under the unit directory of setup.
func catalogLauncherDropInPath(unitDir string) string {
	return filepath.Join(unitDir, runnerUnit+".d", catalogLauncherDropIn)
}

func runCatalogLauncherFlip(ctx context.Context, cfg config, configPath string, undo, noRestart bool, deps setupDeps, out io.Writer) error {
	if configPath != "/etc/webkit-runner/runner.json" {
		return errors.New("the catalog-launcher switch serves /etc/webkit-runner/runner.json only (the path in the shipped units)")
	}
	if undo {
		return undoCatalogLauncher(ctx, cfg, deps, noRestart, out)
	}
	path := catalogLauncherDropInPath(deps.unitDir)
	fmt.Fprintln(out, "catalog-launcher switch: every check runs first; nothing is changed unless all pass:")
	if failed := catalogLauncherChecks(cfg, deps, out); failed > 0 {
		if _, err := os.Lstat(path); err == nil {
			// A re-run after an earlier successful switch: the drop-in from then stays in place.
			fmt.Fprintf(out, "result: FAIL (%d failed); nothing was changed by this run, but %s from an earlier switch is still installed and the runner has no capabilities: fix the failures, or roll back with `webkit-runner setup --catalog-launcher --undo`\n", failed, path)
		} else {
			fmt.Fprintf(out, "result: FAIL (%d failed); nothing was changed: the runner keeps its capabilities and its catalog model\n", failed)
		}
		return fmt.Errorf("catalog-launcher switch refused: %d check(s) failed", failed)
	}
	wrote, err := installCatalogLauncherDropIn(path)
	if err != nil {
		return err
	}
	if err := reloadRunnerUnit(deps, wrote); err != nil {
		if wrote {
			// The file systemd did not load is taken back, so a failed switch leaves the machine as it was.
			_ = os.Remove(path)
		}
		return fmt.Errorf("reload systemd after installing %s: %w", path, err)
	}
	caps, err := deps.show("CapabilityBoundingSet", runnerUnit)
	if err != nil || boundingSetHoldsSetuid(caps) {
		why := fmt.Sprintf("the effective CapabilityBoundingSet= of %s still holds CAP_SETUID (%s): a drop-in sorted after %s adds it back (systemctl cat %s)",
			runnerUnit, strings.TrimSpace(caps), catalogLauncherDropIn, runnerUnit)
		if err != nil {
			why = fmt.Sprintf("cannot read the effective CapabilityBoundingSet= of %s: %v", runnerUnit, err)
		}
		if wrote {
			_ = os.Remove(path)
			_ = deps.systemctl("daemon-reload")
			why += "; the drop-in was removed again"
		}
		fmt.Fprintf(out, "result: FAIL: %s\n", why)
		return fmt.Errorf("catalog-launcher switch did not take effect: %s", why)
	}
	if wrote {
		fmt.Fprintf(out, "installed %s (empty CapabilityBoundingSet=) and reloaded systemd\n", path)
	} else {
		fmt.Fprintf(out, "%s is already installed\n", path)
	}
	if cfg.Execution.CatalogExec == "" {
		fmt.Fprintln(out, "the runner selects the launcher model at its next start (no CAP_SETUID, catalog_exec unset)")
	}
	return restartRunnerForCapabilities(ctx, cfg, deps, false, noRestart, out)
}

// undoCatalogLauncher is the rollback of the switch (3.3, "Rollback", step 3). For a downgrade the full order is: drain,
// revert runner.json to members the older release knows, `setup --catalog-launcher --undo --no-restart`, install the
// older binary, restart the launcher, then start the runner.
func undoCatalogLauncher(ctx context.Context, cfg config, deps setupDeps, noRestart bool, out io.Writer) error {
	// A runner that is the user webkit-runner has no CAP_SETUID and cannot be in process (Phase 3 requires the launcher
	// model): roll Phase 3 back first. Nothing is changed here.
	if userDropIn := runnerUserDropInPath(deps.unitDir); fileExists(userDropIn) {
		return fmt.Errorf("%s is installed: the runner is the user %s and needs the launcher model; roll Phase 3 back first with `webkit-runner setup --runner-user --undo`, then this", userDropIn, runnerUserName)
	}
	// In this release a runner with catalog entries that has CAP_SETUID again would be in_process under systemd, which it
	// refuses at start (exit status 8): the restart below would stop it for good. Refuse before anything is removed, unless
	// the restart is left to the caller (the downgrade path installs the older binary first) or runner.json pins "launcher".
	if !noRestart {
		if undoWouldRunInProcess(cfg, deps) {
			return fmt.Errorf("--undo would restart the runner with CAP_SETUID and the in_process catalog model, which this release refuses under systemd (exit status 8). " +
				"Pin execution.catalog_exec \"launcher\" in runner.json first, or, for a downgrade, run it with --no-restart, install the older binary, then start the runner (README, Phase 2 rollback)")
		}
	}
	path := catalogLauncherDropInPath(deps.unitDir)
	removed := false
	switch err := os.Remove(path); {
	case err == nil:
		removed = true
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("remove %s: %w", path, err)
	}
	if err := reloadRunnerUnit(deps, removed); err != nil {
		return fmt.Errorf("reload systemd after removing %s: %w", path, err)
	}
	if removed {
		fmt.Fprintf(out, "removed %s and reloaded systemd\n", path)
	} else {
		fmt.Fprintf(out, "%s is not installed\n", path)
	}
	want := true
	if caps, err := deps.show("CapabilityBoundingSet", runnerUnit); err == nil && !boundingSetHoldsSetuid(caps) {
		want = false
		fmt.Fprintf(out, "warning: the effective CapabilityBoundingSet= of %s still lacks CAP_SETUID (%q): another drop-in empties it (systemctl cat %s); the runner keeps the launcher model\n",
			runnerUnit, strings.TrimSpace(caps), runnerUnit)
	}
	if cfg.Execution.catalogLauncher() {
		fmt.Fprintln(out, "note: runner.json sets execution.catalog_exec \"launcher\": the runner keeps the launcher model; for the in-process model, and before any downgrade, remove that member (and every catalog entry's read_write_paths) first")
	}
	return restartRunnerForCapabilities(ctx, cfg, deps, want, noRestart, out)
}

// installCatalogLauncherDropIn writes the drop-in unless an identical one is there.
func installCatalogLauncherDropIn(path string) (wrote bool, err error) {
	if current, err := os.ReadFile(path); err == nil && string(current) == catalogLauncherDropInText {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := writeUnitFile(path, catalogLauncherDropInText); err != nil {
		return false, err
	}
	return true, nil
}

// reloadRunnerUnit runs daemon-reload when the drop-in changed, or when systemd holds an older version of the unit
// (an earlier run changed the file but its reload failed).
func reloadRunnerUnit(deps setupDeps, changed bool) error {
	if !changed {
		if v, err := deps.show("NeedDaemonReload", runnerUnit); err == nil && strings.TrimSpace(v) == "yes" {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return deps.systemctl("daemon-reload")
}

// boundingSetHoldsSetuid reads `systemctl show -p CapabilityBoundingSet --value` (names such as "cap_setuid"). It fails
// closed: a value that is not empty but names no capability (another format, a number) cannot be read, and counts as
// still holding CAP_SETUID.
func boundingSetHoldsSetuid(value string) bool {
	value = strings.TrimPrefix(strings.TrimSpace(value), "CapabilityBoundingSet=")
	named := false
	for _, name := range strings.Fields(value) {
		name = strings.ToLower(name)
		if name == "cap_setuid" {
			return true
		}
		if strings.HasPrefix(name, "cap_") {
			named = true
		}
	}
	return value != "" && !named
}

// runningRunnerHoldsSetuid reads the effective set of the runner's main process.
func runningRunnerHoldsSetuid(deps setupDeps) (bool, error) {
	pidText, err := deps.show("MainPID", runnerUnit)
	if err != nil {
		return false, err
	}
	pid := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(pidText), "MainPID="))
	if pid == "" || pid == "0" || strings.Trim(pid, "0123456789") != "" {
		return false, fmt.Errorf("no main process (%q)", pid)
	}
	status, err := deps.readFile(filepath.Join(deps.procDir, pid, "status"))
	if err != nil {
		return false, err
	}
	return statusHasCap(status, capSetuid)
}

// restartRunnerForCapabilities restarts a running runner whose capability set differs from the unit's (wantSetuid),
// only when the drain probe reports nothing in flight: the rule of packaging/postinst. With attempts in flight it
// restarts nothing, prints the drain commands and returns errDrainPending (exit status 4), or errDrainUnsupported (5)
// for a runner before 0.6. The unit change is already in place then; it takes effect at the next start.
func restartRunnerForCapabilities(ctx context.Context, cfg config, deps setupDeps, wantSetuid, noRestart bool, out io.Writer) error {
	return restartRunnerWith(ctx, cfg, deps, noRestart, out, restartPlan{
		what: "capability set",
		upToDate: func() (bool, error) {
			has, err := runningRunnerHoldsSetuid(deps)
			return err == nil && has == wantSetuid, nil
		},
		confirm: func(out io.Writer) bool {
			// Confirm from the new main process, not from the unit file.
			has, err := runningRunnerHoldsSetuid(deps)
			if err == nil && has == wantSetuid {
				return true
			}
			got := fmt.Sprintf("CAP_SETUID %v", has)
			if err != nil {
				got = err.Error()
			}
			fmt.Fprintf(out, "warning: %s was restarted, but its main process does not show the expected capability set (want CAP_SETUID %v, got %s): check `grep Cap /proc/$(systemctl show -p MainPID --value %s)/status` and the runner's start log\n",
				runnerUnit, wantSetuid, got, runnerUnit)
			return false
		},
	})
}

// restartPlan says what a restart of the runner is for: what changed (named in the messages), whether the running
// process already has it, and how to confirm it on the new process.
type restartPlan struct {
	what     string
	upToDate func() (bool, error)
	confirm  func(out io.Writer) (ok bool)
	// strict: a restarted process that does not confirm is an error (exit status 1), not a warning.
	strict bool
	// verify (optional) runs after a confirmed restart and before the success line; its error fails the run.
	verify func(out io.Writer) error
}

// drainProbe is the probe of packaging/postinst: `drain --wait --timeout 0`. nil means nothing is in flight; the errors
// are errDrainPending and errDrainUnsupported, or a failure of the probe itself. It is run as the runner user when that
// user owns the state directory (never in this root process). The caller has checked the directory (stateDirOK).
func drainProbe(ctx context.Context, cfg config, deps setupDeps, out io.Writer) error {
	fmt.Fprintln(out, "drain probe before the restart (webkit-runner drain --wait --timeout 0):")
	if handled, err := probeOwnedDrain(ctx, cfg.StateDir, deps, out); handled {
		return err
	}
	return runDrain(ctx, cfg.StateDir, true, 0, out, deps.drain)
}

func restartRunnerWith(ctx context.Context, cfg config, deps setupDeps, noRestart bool, out io.Writer, plan restartPlan) error {
	if noRestart {
		// A running process that already has what the unit says (a re-run on a host that is already switched, say Phase 2's
		// flip on a Phase 3 host) has nothing to take effect: do not say it will.
		if state, err := deps.show("ActiveState", runnerUnit); err == nil && strings.TrimSpace(state) == "active" {
			if ok, err := plan.upToDate(); err == nil && ok {
				fmt.Fprintf(out, "the running %s already has the unit's %s: nothing to restart (--no-restart)\n", runnerUnit, plan.what)
				return nil
			}
		}
		fmt.Fprintf(out, "%s was not restarted (--no-restart): the change takes effect at its next start; restart it after a drain\n", runnerUnit)
		return nil
	}
	state, err := deps.show("ActiveState", runnerUnit)
	if err != nil {
		return fmt.Errorf("systemctl show ActiveState %s: %w", runnerUnit, err)
	}
	if state = strings.TrimSpace(state); state != "active" {
		fmt.Fprintf(out, "%s is not running (%s): it gets the new %s at its next start\n", runnerUnit, state, plan.what)
		return nil
	}
	if ok, err := plan.upToDate(); err == nil && ok {
		fmt.Fprintf(out, "the running %s already has the unit's %s: no restart needed\n", runnerUnit, plan.what)
		return nil
	}
	if err := deps.stateDirOK(cfg.StateDir); err != nil {
		return fmt.Errorf("check runner state directory: %w", err)
	}
	switch err := drainProbe(ctx, cfg, deps, out); {
	case err == nil:
		if err := deps.systemctl("try-restart", runnerUnit); err != nil {
			return fmt.Errorf("restart %s: %w", runnerUnit, err)
		}
		if !plan.confirm(out) {
			if plan.strict {
				return fmt.Errorf("%s was restarted but its main process does not have the new %s", runnerUnit, plan.what)
			}
			return nil
		}
		if plan.verify != nil {
			if err := plan.verify(out); err != nil {
				return err
			}
		}
		fmt.Fprintf(out, "%s restarted with the new %s\n", runnerUnit, plan.what)
		return nil
	case errors.Is(err, errDrainUnsupported):
		fmt.Fprintf(out, "the running runner predates drain and has attempts in flight: it was NOT restarted. Repeat until nothing is in flight, then restart:\n"+
			"    webkit-runner drain --wait --timeout 0 --config /etc/webkit-runner/runner.json && systemctl restart %s\n", runnerUnit)
		return err
	case errors.Is(err, errDrainPending):
		fmt.Fprintf(out, "attempts are in flight: the runner was NOT restarted and keeps its old %s. Drain it, then start it:\n"+
			"    webkit-runner drain --wait --config /etc/webkit-runner/runner.json\n    systemctl start %s\n"+
			"or run this command again later.\n", plan.what, runnerUnit)
		return err
	default:
		return fmt.Errorf("drain probe: %w", err)
	}
}

// probeOwnedDrain is the drain probe for a runner-owned state directory, run as the runner user (see ownerDrainProbe).
func probeOwnedDrain(ctx context.Context, stateDir string, deps setupDeps, out io.Writer) (bool, error) {
	if deps.ownerDrain == nil {
		return false, nil
	}
	return deps.ownerDrain(ctx, stateDir, out)
}
