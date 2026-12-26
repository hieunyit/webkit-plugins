package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain cuts every container signal the production code reads from the machine that runs the tests: /.dockerenv, the
// marker /etc/webkit-runner/container and /etc/machine-id. A test that needs a container installs its own seam (markerHost,
// containerExistsFn, the deps of setup). The suite then gives the same result on a host and inside Docker.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "webkit-runner-hermetic-")
	if err != nil {
		panic(err)
	}
	containerExistsFn = func(string) bool { return false }
	containerMarkerPath = filepath.Join(dir, "no-such-dir", "container")
	machineIDFn = func() string { return "hermetic-machine-id" }
	inProcessReadFn = func(p string) ([]byte, error) { return nil, os.ErrNotExist }
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
