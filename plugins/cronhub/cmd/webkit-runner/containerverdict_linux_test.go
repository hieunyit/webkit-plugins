package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// P8, N5, X12 of the review: the account tools, one container verdict, and the production deps of --record-container.

// ---- P8: a failing account tool is named

func TestPostinstNamesTheFailingAccountTool(t *testing.T) {
	for name, tc := range map[string]struct {
		env    []string
		remove []string
		calls  []string
		tool   string
	}{
		"useradd fails after groupadd worked": {[]string{"STUB_USERADD_RC=9"}, nil, []string{cGroupAdd, cUserAdd}, "useradd failed with exit status 9"},
		"groupadd fails":                      {[]string{"STUB_GROUPADD_RC=3"}, nil, []string{cGroupAdd}, "groupadd failed with exit status 3"},
		"adduser fails":                       {[]string{"STUB_ADDUSER_RC=1"}, []string{"useradd", "groupadd"}, []string{cAddGroup, cAddUser}, "adduser failed with exit status 1"},
		"addgroup fails":                      {[]string{"STUB_ADDGROUP_RC=1"}, []string{"useradd", "groupadd"}, []string{cAddGroup}, "addgroup failed with exit status 1"},
	} {
		t.Run(name, func(t *testing.T) {
			r := phase3Run(t)
			r.removeTool(tc.remove...)
			rc, calls, stderr := r.run(tc.env...)
			want := append(append([]string{cReload, cSetup, cLaunch, cFlip}, tc.calls...), cActive, cDrain, cRestart)
			if rc != 0 || !reflect.DeepEqual(calls, want) {
				t.Fatalf("rc %d calls %v want %v", rc, calls, want)
			}
			// The tool and its status are named, the host stays on Phase 2, and setup --runner-user never runs.
			if !strings.Contains(stderr, tc.tool) || !strings.Contains(stderr, "could not create the user webkit-runner") || !strings.Contains(stderr, "stays on Phase 2") {
				t.Fatalf("stderr %q", stderr)
			}
		})
	}
}

// ---- N5: postinst, setup and the runner decide "container" from the same marker

// The shell and the Go reader of the marker give the same verdict on every kind of marker, and systemd-detect-virt has no say.
func TestPostinstAndRunnerAgreeOnTheContainerMarker(t *testing.T) {
	for name, tc := range map[string]struct {
		write     func(path string)
		container bool
	}{
		"setup's marker":       {func(p string) { _ = os.WriteFile(p, []byte(markerText("lxc", testMachineID)), 0o644) }, true},
		"docker marker":        {func(p string) { _ = os.WriteFile(p, []byte(markerText("docker", testMachineID)), 0o644) }, true},
		"another machine's id": {func(p string) { _ = os.WriteFile(p, []byte(markerText("lxc", "someone-else")), 0o644) }, false},
		"no type":              {func(p string) { _ = os.WriteFile(p, []byte(markerText("", testMachineID)), 0o644) }, false},
		"one line only":        {func(p string) { _ = os.WriteFile(p, []byte("lxc"), 0o644) }, false},
		"writable by the group": {func(p string) {
			_ = os.WriteFile(p, []byte(markerText("lxc", testMachineID)), 0o664)
			_ = os.Chmod(p, 0o664)
		}, false},
		"a link to a good marker": {func(p string) {
			_ = os.WriteFile(p+".real", []byte(markerText("lxc", testMachineID)), 0o644)
			_ = os.Symlink(p+".real", p)
		}, false},
		"no marker": {func(string) {}, false},
	} {
		for _, detectVirt := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "", true: ", systemd-detect-virt says container"}[detectVirt], func(t *testing.T) {
				r := phase3Run(t)
				tc.write(r.marker)
				// The Go side reads the same file through the production reader.
				oldPath, oldOwner, oldDir := containerMarkerPath, containerMarkerOwner, containerMarkerDirCheck
				oldID := machineIDFn
				containerMarkerPath, containerMarkerOwner, containerMarkerDirCheck = r.marker, uint32(os.Getuid()), func(string) error { return nil }
				machineIDFn = func() string { return testMachineID }
				t.Cleanup(func() {
					containerMarkerPath, containerMarkerOwner, containerMarkerDirCheck, machineIDFn = oldPath, oldOwner, oldDir, oldID
				})
				if got := containerAtRuntime(); got != tc.container {
					t.Fatalf("the runner's verdict is %v, want %v", got, tc.container)
				}
				env := []string{}
				if detectVirt {
					env = append(env, "STUB_CONTAINER=1")
				}
				rc, calls, stderr := r.run(env...)
				flipped := countCalls(calls, "runner setup --catalog-launcher") == 1
				if rc != 0 || flipped == tc.container {
					t.Fatalf("container %v: rc %d calls %v stderr %s", tc.container, rc, calls, stderr)
				}
			})
		}
	}
}

// Setup says container (it recorded the marker) and systemd-detect-virt says none: skipped. The reverse: systemd-detect-virt
// says container but setup did not record one (an LXC the runner is not exempt in either): both flips run.
func TestPostinstFollowsSetupNotSystemdDetectVirt(t *testing.T) {
	r := phase3Run(t)
	r.setContainerMarker("lxc", testMachineID)
	rc, calls, stderr := r.run() // STUB_CONTAINER unset: systemd-detect-virt says "not a container"
	if rc != 0 || countCalls(calls, "runner setup --catalog-launcher") != 0 || countCalls(calls, "runner setup --runner-user") != 0 || !strings.Contains(stderr, "setup recorded that this host is a container") {
		t.Fatalf("rc %d calls %v stderr %s", rc, calls, stderr)
	}
	r = phase3Run(t)
	rc, calls, stderr = r.run("STUB_CONTAINER=1") // no marker
	if rc != 0 || countCalls(calls, "runner setup --catalog-launcher") != 1 || countCalls(calls, "runner setup --runner-user") != 1 {
		t.Fatalf("rc %d calls %v stderr %s", rc, calls, stderr)
	}
}

// ---- X12: the production recordContainerDeps (the ExecStartPre= of the drop-in runs it as root at every runner start)

// productionRecordContainerDeps is the function as the package defines it; other tests replace recordContainerDeps.
var productionRecordContainerDeps = recordContainerDeps

func TestRealRecordContainerDepsHaveTheMarkerAndTheRealSignals(t *testing.T) {
	d := productionRecordContainerDeps()
	if d.containerMarker == "" || d.containerMarker != containerMarkerPath {
		t.Fatalf("marker %q, want %q", d.containerMarker, containerMarkerPath)
	}
	// The container signals come from the real machine: a file that exists is read, one that does not is an error.
	if data, err := d.readFile("/proc/self/status"); err != nil || len(data) == 0 {
		t.Fatalf("readFile is not the real one: %v", err)
	}
	if _, err := d.stat("/proc/self"); err != nil {
		t.Fatalf("stat is not the real one: %v", err)
	}
	if _, err := d.stat("/no/such/path/for/the/test"); err == nil {
		t.Fatal("stat finds a path that does not exist")
	}
	// It must not reach systemd.
	if d.systemctl == nil || d.systemctl("daemon-reload") == nil {
		t.Fatal("--record-container must never call systemctl")
	}
}

func TestRealSetupDepsHandleTheRunnerUserMarker(t *testing.T) {
	if rs := realSetupDeps(); rs.runnerUserDisabled != runnerUserDisabledPath || runnerUserDisabledPath != "/etc/webkit-runner/runner-user.disabled" {
		t.Fatalf("runner-user marker %q", rs.runnerUserDisabled)
	}
}
