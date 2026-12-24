package main

import (
	"os"
	"strings"
	"testing"
)

// The runner is root, and systemd authorises unit management on the system bus and on its private socket by uid 0
// alone. The shipped unit must keep both endpoints out of the runner's mount namespace.
func TestShippedUnitHidesTheBus(t *testing.T) {
	content, err := os.ReadFile("webkit-runner.service")
	if err != nil {
		t.Fatal(err)
	}
	hidden := map[string]bool{}
	for _, line := range strings.Split(string(content), "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "InaccessiblePaths=")
		if !ok {
			continue
		}
		for _, path := range strings.Fields(value) {
			hidden[path] = true
		}
	}
	for _, path := range []string{"/run/dbus", "/run/systemd/private"} {
		if !hidden[path] {
			t.Errorf("webkit-runner.service does not hide %s with InaccessiblePaths= (an optional '-' prefix is not allowed either)", path)
		}
	}
}
