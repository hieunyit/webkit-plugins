package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// `webkit-runner setup` installs and enables the task launcher's socket only when runner.json opts in to managed
// scripts or root, or sets execution.catalog_exec "launcher", and disables and removes it otherwise (docs/architecture/managed-scripts.md 4.4, "Opt-in
// packaging"). The unit texts are the files in packaging/ (a test keeps them equal). Without the launcher the runner
// advertises neither managed scripts nor root.

const (
	defaultUnitDir      = "/etc/systemd/system"
	launcherSocketUnit  = "cronhub-task-launcher.socket"
	launcherServiceUnit = "cronhub-task-launcher.service"
)

func runSetup(cfg config, configPath, unitDir string, systemctl func(args ...string) error, out io.Writer) error {
	socket := filepath.Join(unitDir, launcherSocketUnit)
	service := filepath.Join(unitDir, launcherServiceUnit)
	if configPath != "/etc/webkit-runner/runner.json" {
		return errors.New("setup installs units for /etc/webkit-runner/runner.json only (the path in the shipped units)")
	}
	if !cfg.Execution.needsLauncher() {
		installed := false
		for _, path := range []string{socket, service} {
			if _, err := os.Lstat(path); err == nil {
				installed = true
			}
		}
		if !installed {
			fmt.Fprintln(out, "runner.json opts in to neither managed scripts nor root, and catalog_exec is not launcher: the task launcher is not installed")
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
		fmt.Fprintln(out, "runner.json opts in to neither managed scripts nor root, and catalog_exec is not launcher: the task launcher was disabled and removed")
		return nil
	}
	changed := false
	for path, text := range map[string]string{socket: launcherSocketText, service: launcherServiceText} {
		current, err := os.ReadFile(path)
		if err == nil && bytes.Equal(current, []byte(text)) {
			continue
		}
		if err := writeUnitFile(path, text); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		if err := systemctl("daemon-reload"); err != nil {
			return err
		}
	}
	if err := systemctl("enable", "--now", launcherSocketUnit); err != nil {
		return fmt.Errorf("enable the task launcher socket: %w", err)
	}
	if changed {
		// A launcher already running keeps its old binary and units until it restarts; running task units are separate
		// units held by the runner, so a restart of the launcher does not touch them (no drain needed).
		if err := systemctl("try-restart", launcherServiceUnit); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "the task launcher socket is installed and enabled (managed scripts or root are opted in, or catalog_exec is launcher)")
	return nil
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

func execSystemctl(args ...string) error {
	cmd := exec.Command("systemctl", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
