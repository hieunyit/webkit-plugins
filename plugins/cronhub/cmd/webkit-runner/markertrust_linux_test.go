package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mutation-killing tests for the shell trusted_file of packaging/postinst, which reads both the container marker and the
// Phase 3 rollback marker, and for two error paths of setup.

// pointAt rewrites the script so that the named variable ("container_marker" or "runner_user_disabled") names path.
func (r *postinstRun) pointAt(variable, path string) {
	r.t.Helper()
	data, err := os.ReadFile(r.script)
	if err != nil {
		r.t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	done := false
	for i, l := range lines {
		if strings.HasPrefix(l, variable+"=") {
			lines[i] = variable + "=" + path
			done = true
		}
	}
	if !done {
		r.t.Fatalf("no %s= line", variable)
	}
	if err := os.WriteFile(r.script, []byte(strings.Join(lines, "\n")), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

// markerCases are the files that trusted_file must refuse, each made at path. "foreign owner" is a root-owned system file
// (the tests run unprivileged, so -O must fail).
func untrustedMarkers(t *testing.T) map[string]func(r *postinstRun, path string) string {
	if os.Geteuid() == 0 {
		t.Skip("the foreign-owner case needs an unprivileged test user")
	}
	write := func(mode os.FileMode, content string) func(*postinstRun, string) string {
		return func(_ *postinstRun, p string) string {
			if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(p, mode); err != nil {
				t.Fatal(err)
			}
			return p
		}
	}
	return map[string]func(r *postinstRun, path string) string{
		// A valid marker body is written for each, so only the trust rule can make the verdict differ.
		"owned by another uid": func(r *postinstRun, _ string) string {
			// /etc/passwd is root-owned and 0644; its second line is made this machine's id, so the content passes.
			data, err := os.ReadFile("/etc/passwd")
			if err != nil {
				t.Skip("no readable /etc/passwd")
			}
			lines := strings.Split(string(data), "\n")
			if len(lines) < 2 || strings.TrimSpace(lines[0]) == "" {
				t.Skip("unusable /etc/passwd")
			}
			if err := os.WriteFile(r.machineID, []byte(strings.TrimSpace(lines[1])+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return "/etc/passwd"
		},
		"a link to a file the test owns": func(r *postinstRun, p string) string {
			real := p + ".real"
			if err := os.WriteFile(real, []byte(markerText("lxc", testMachineID)), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, p); err != nil {
				t.Fatal(err)
			}
			return p
		},
		"writable by others": write(0o646, markerText("lxc", testMachineID)),
		"writable by group":  write(0o664, markerText("lxc", testMachineID)),
	}
}

func TestPostinstIgnoresAnUntrustedRollbackMarker(t *testing.T) {
	for name, mk := range untrustedMarkers(t) {
		t.Run(name, func(t *testing.T) {
			r := phase3Run(t)
			r.pointAt("runner_user_disabled", mk(r, r.disabled))
			rc, calls, stderr := r.run()
			if rc != 0 || countCalls(calls, "runner setup --runner-user") != 1 || !strings.Contains(stderr, "IGNORED") {
				t.Fatalf("rc %d calls %v stderr %s", rc, calls, stderr)
			}
		})
	}
}

func TestPostinstTreatsAnUntrustedContainerMarkerAsAbsent(t *testing.T) {
	for name, mk := range untrustedMarkers(t) {
		t.Run(name, func(t *testing.T) {
			r := phase3Run(t)
			r.pointAt("container_marker", mk(r, r.marker))
			rc, calls, stderr := r.run()
			if rc != 0 || countCalls(calls, "runner setup --catalog-launcher") != 1 || countCalls(calls, "runner setup --runner-user") != 1 ||
				strings.Contains(stderr, "is a container") {
				t.Fatalf("rc %d calls %v stderr %s", rc, calls, stderr)
			}
		})
	}
}

// M12: a rollback marker that cannot be removed during an explicit switch is an error, not silently kept.
func TestRunnerUserSwitchFailsWhenTheRollbackMarkerCannotBeRemoved(t *testing.T) {
	r := newRURun(t)
	d := r.deps()
	stuck := r.path("stuck-marker") // a non-empty directory: os.Remove fails
	if err := os.MkdirAll(filepath.Join(stuck, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.runnerUserDisabled = stuck
	r.out.Reset()
	err := runRunnerUserFlip(context.Background(), r.cfg, shippedConfigPath, false, false, d, &r.out)
	if err == nil || !strings.Contains(err.Error(), "stuck-marker") {
		t.Fatalf("err %v\n%s", err, r.out.String())
	}
}

// L12: plain setup that removes the leftover launcher drop-in restarts the launcher, so it drops the group.
func TestSetupRestartsTheLauncherWhenItRemovesTheLeftoverGroupDropIn(t *testing.T) {
	r := newRURun(t)
	r.installAll(t)
	if err := r.switchTo(true, true); err != nil {
		t.Fatal(err)
	}
	r.events, r.calls = nil, nil
	if err := runSetup(r.cfg, shippedConfigPath, r.deps(), &r.out); err != nil {
		t.Fatal(err)
	}
	n := 0
	for i, e := range r.events {
		if e == "try-restart "+launcherServiceUnit && i > 0 {
			n++
		}
	}
	if fileExists(r.launcherDrop()) || n == 0 {
		t.Fatalf("events %q", r.events)
	}
	// The restart comes after the reload that forgets the drop-in.
	reload, restart := -1, -1
	for i, e := range r.events {
		if strings.HasPrefix(e, "daemon-reload") {
			reload = i
		}
		if e == "try-restart "+launcherServiceUnit {
			restart = i
		}
	}
	if restart < reload {
		t.Fatalf("events %q", r.events)
	}
}
