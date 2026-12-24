package main

import (
	"os"
	"strings"
	"testing"
)

// serviceSettings returns the [Service] assignments of a unit file in order, keyed by name. An empty assignment is
// kept as "" (for list settings systemd reads it as "reset the list").
func serviceSettings(t *testing.T, path string) map[string][]string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string][]string{}
	section := ""
	for _, raw := range strings.Split(string(content), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = line
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || section != "[Service]" {
			continue
		}
		settings[strings.TrimSpace(key)] = append(settings[strings.TrimSpace(key)], strings.TrimSpace(value))
	}
	return settings
}

// The runner is root, and systemd authorises unit management by uid 0 alone. The shipped unit must hide the bus
// directory and all of /run/systemd (a mask on the socket file itself is lost on systemctl daemon-reexec), bind back
// only the journal and optional lookups, and forbid ptrace-class syscalls.
var busHidingSettings = map[string][]string{
	"InaccessiblePaths":   {"/run/dbus"},
	"TemporaryFileSystem": {"/run/systemd:ro"},
	"BindReadOnlyPaths":   {"/run/systemd/journal"},
	"SystemCallFilter":    {"~ptrace", "process_vm_readv", "process_vm_writev", "pidfd_getfd"},
	// Without it a filtered call kills the caller with SIGSYS (a catalog task running strace, say).
	"SystemCallErrorNumber": {"EPERM"},
}

func TestShippedUnitHidesTheBus(t *testing.T) {
	settings := serviceSettings(t, "webkit-runner.service")
	for key, required := range busHidingSettings {
		values := settings[key]
		if len(values) == 0 {
			t.Errorf("webkit-runner.service has no %s=", key)
			continue
		}
		words := map[string]bool{}
		for _, value := range values {
			if value == "" {
				t.Errorf("webkit-runner.service has an empty %s=, which resets the list", key)
			}
			for _, word := range strings.Fields(value) {
				words[word] = true
			}
		}
		for _, word := range required {
			if !words[word] {
				t.Errorf("webkit-runner.service: %s= lacks %q (a '-' prefix, which ignores a missing path, is not accepted)", key, word)
			}
		}
		if key == "SystemCallFilter" && !strings.HasPrefix(values[0], "~") {
			t.Errorf("webkit-runner.service: SystemCallFilter= must be a deny list starting with '~', got %q", values[0])
		}
	}
	for _, word := range strings.Fields(strings.Join(settings["BindReadOnlyPaths"], " ")) {
		path := strings.TrimPrefix(word, "-")
		if path == "/run/systemd" || path == "/run/dbus" || strings.HasPrefix(path, "/run/dbus/") || path == "/run/systemd/private" ||
			!(path == "/run/systemd/journal" || path == "/run/systemd/userdb" || path == "/run/systemd/resolve") {
			t.Errorf("webkit-runner.service binds %s back into the runner's view", word)
		}
	}
}

// The packaged drop-in must not touch the bus settings (an empty assignment there would reset them).
func TestPackagedDropInKeepsTheBusHidden(t *testing.T) {
	settings := serviceSettings(t, "packaging/catalog-concurrency.conf")
	for key := range busHidingSettings {
		if _, ok := settings[key]; ok {
			t.Errorf("catalog-concurrency.conf sets %s=", key)
		}
	}
	for _, key := range []string{"BindPaths", "BindReadOnlyPaths", "ReadWritePaths", "ReadOnlyPaths"} {
		if _, ok := settings[key]; ok {
			t.Errorf("catalog-concurrency.conf sets %s=", key)
		}
	}
}
