package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 3D: the marker is refreshed at every runner start by a drop-in of plain setup (ExecStartPre=-+ ... --record-container).

func TestRecordContainerDropInText(t *testing.T) {
	for _, want := range []string{"[Service]\n", "ExecStartPre=-+" + installedBinary + " setup --record-container\n"} {
		if !strings.Contains(recordContainerText, want) {
			t.Errorf("drop-in lacks %q:\n%s", want, recordContainerText)
		}
	}
	for _, bad := range []string{"\nUser=", "\nGroup=", "ReadWritePaths", "CapabilityBoundingSet", "AmbientCapabilities", "ExecStart=", "RuntimeDirectory"} {
		if strings.Contains(recordContainerText, bad) {
			t.Errorf("drop-in must not set %q", bad)
		}
	}
	// "-" (a failure never blocks the start) and "+" (root, outside the sandbox) in the order systemd accepts.
	if !strings.Contains(recordContainerText, "=-+/") {
		t.Error("the prefix must be -+")
	}
}

func TestPlainSetupWritesTheRecordContainerDropIn(t *testing.T) {
	s := newSetupRun(t)
	d := s.deps()
	d.containerDropIn = true
	path := recordContainerDropInPath(d.unitDir)
	if err := runSetup(config{}, shippedConfigPath, d, &s.out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != recordContainerText {
		t.Fatalf("drop-in %v %q", err, data)
	}
	if info, _ := os.Lstat(path); info.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", info.Mode())
	}
	if n := countReloads(s.calls); n != 1 {
		t.Fatalf("%d reloads: %v", n, s.calls)
	}
	// Idempotent: no write, no reload. A changed file is put back, with one reload.
	s.calls = nil
	if err := runSetup(config{}, shippedConfigPath, d, &s.out); err != nil || countReloads(s.calls) != 0 {
		t.Fatalf("second run: %v %v", err, s.calls)
	}
	if err := os.WriteFile(path, []byte("[Service]\nExecStartPre=/bin/true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runSetup(config{}, shippedConfigPath, d, &s.out); err != nil || countReloads(s.calls) != 1 {
		t.Fatalf("third run: %v %v", err, s.calls)
	}
	if data, _ := os.ReadFile(path); string(data) != recordContainerText {
		t.Fatalf("not put back: %q", data)
	}
	// A reload that fails is a setup failure (the runner start would not pick the file up).
	_ = os.Remove(path)
	s.fail["daemon-reload"] = os.ErrPermission
	if err := runSetup(config{}, shippedConfigPath, d, &s.out); err == nil {
		t.Fatal("a failed reload was ignored")
	}
}

func countReloads(calls [][]string) int {
	n := 0
	for _, c := range calls {
		if len(c) == 1 && c[0] == "daemon-reload" {
			n++
		}
	}
	return n
}

// `setup --record-container` computes the verdict and syncs the marker, and touches nothing else: no systemctl (the fake
// fails on any), no configuration (the loader would fail the test), idempotent and quiet when current.
func TestRecordContainerSyncsTheMarkerWithoutSystemctl(t *testing.T) {
	marker := markerHost(t)
	inContainer := true
	old := recordContainerDeps
	t.Cleanup(func() { recordContainerDeps = old })
	recordContainerDeps = func() setupDeps {
		return setupDeps{containerMarker: marker,
			readFile: func(p string) ([]byte, error) {
				switch {
				case p == machineIDPath:
					return []byte(testMachineID + "\n"), nil
				case p == "/run/systemd/container" && inContainer:
					return []byte("lxc\n"), nil
				}
				return nil, os.ErrNotExist
			},
			stat:      func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
			systemctl: func(args ...string) error { t.Fatalf("systemctl %v", args); return nil },
			show:      func(string, string) (string, error) { t.Fatal("systemctl show"); return "", nil },
		}
	}
	setCLIHost(t, cliHost{euid: 0, cfgErr: os.ErrInvalid}, passwdWithRunner) // loading the configuration would fail

	run := func(args ...string) error {
		return runCLI(context.Background(), append([]string{"setup"}, args...), strings.NewReader(""))
	}
	if err := run("--record-container"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != markerText("lxc", testMachineID) {
		t.Fatalf("marker %q %v", data, err)
	}
	if !containerAtRuntime() {
		t.Fatal("the runner does not see the marker")
	}
	before, _ := os.Stat(marker)
	if err := run("--record-container"); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(marker); !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("an unchanged marker was rewritten")
	}
	inContainer = false
	if err := run("--record-container"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker not removed: %v", err)
	}
	// Anything else on the command line is refused, and so is a caller that is not root.
	if err := run("--record-container", "--runner-user"); err == nil {
		t.Fatal("extra flags accepted")
	}
	setCLIHost(t, cliHost{euid: testRunnerUID, cfgErr: os.ErrInvalid}, passwdWithRunner)
	if err := run("--record-container"); err == nil {
		t.Fatal("a non-root caller was accepted")
	}
}

// A failing refresh reports an error (the unit's "-" ignores it) and leaves the stale marker alone for the fail-closed rules.
func TestRecordContainerFailureIsAnError(t *testing.T) {
	d := setupDeps{containerMarker: t.TempDir() + "/missing/container",
		readFile: func(p string) ([]byte, error) {
			if p == "/run/systemd/container" {
				return []byte("lxc\n"), nil
			}
			return nil, os.ErrNotExist
		},
		stat: func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }}
	if err := runRecordContainer(d, &bytes.Buffer{}); err == nil {
		t.Fatal("an unwritable marker must be an error")
	}
}

// The drop-in does not trip the setup checks of Phase 2 and Phase 3: no ReadWritePaths= override, no capability or user
// signal, and both switches still pass with it present.
func TestRecordContainerDropInPassesTheSetupChecks(t *testing.T) {
	f := newFlipRun(t)
	deps := f.deps()
	deps.containerDropIn = true
	if err := installRecordContainerDropIn(deps, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	path := recordContainerDropInPath(f.dir)
	f.setupRun.dropList = append(f.setupRun.dropList, path)
	if f.setupRun.dropIns == nil {
		f.setupRun.dropIns = map[string]string{}
	}
	f.setupRun.dropIns[path] = recordContainerText
	// No ReadWritePaths= is set by the file, so the effective value stays empty.
	if o, err := readWritePathOverrides(f.deps()); err != nil || len(o.Paths) != 0 || len(o.Files) != 0 {
		t.Fatalf("override %+v %v", o, err)
	}
	var out bytes.Buffer
	if failed := catalogLauncherChecks(f.cfg, f.deps(), &out); failed != 0 {
		t.Fatalf("Phase 2 checks failed with the drop-in:\n%s", out.String())
	}
	if err := f.flip(false, true); err != nil {
		t.Fatalf("Phase 2 switch: %v\n%s", err, f.out.String())
	}
	r := newRURun(t)
	rdeps := r.deps()
	rdeps.containerDropIn = true
	if err := installRecordContainerDropIn(rdeps, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	rpath := recordContainerDropInPath(r.dir)
	r.dropList = append(r.dropList, rpath)
	r.dropIns[rpath] = recordContainerText
	out.Reset()
	if failed, _ := runnerUserChecks(context.Background(), r.cfg, shippedConfigPath, r.deps(), &out); failed != 0 {
		t.Fatalf("Phase 3 checks failed with the drop-in:\n%s", out.String())
	}
	if filepath.Base(rpath) != recordContainerDropIn {
		t.Fatal(rpath)
	}
}

// The real host installs the drop-in and records the marker.
func TestRealSetupDepsRecordTheContainer(t *testing.T) {
	d := realSetupDeps()
	if !d.containerDropIn || d.containerMarker != containerMarkerPath {
		t.Fatalf("containerDropIn %v marker %q", d.containerDropIn, d.containerMarker)
	}
}
