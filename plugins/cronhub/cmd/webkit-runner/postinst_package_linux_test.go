package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// What the packaged post-install script does beyond an install by hand: the dpkg and rpm arguments, the directories, the
// failure marker and the unit override.

func TestPostinstDpkgUnwindActionsOnlyReload(t *testing.T) {
	for _, action := range []string{"abort-upgrade", "abort-remove", "abort-deconfigure", "triggered"} {
		r := newPostinstRun(t, true)
		rc, calls, stderr := r.runArgs([]string{action, "1.0.0"})
		if rc != 0 || !reflect.DeepEqual(calls, []string{cReload}) {
			t.Fatalf("%s: rc %d calls %v stderr %s", action, rc, calls, stderr)
		}
	}
}

func TestPostinstPackageArgumentsDoTheWholeWork(t *testing.T) {
	want := []string{cReload, cSetup, cLaunch, cFlip, cActive, cDrain, cRestart}
	for _, args := range [][]string{{"configure", ""}, {"configure", "0.0.1"}, {"1"}, {"2"}} {
		r := newPostinstRun(t, true)
		rc, calls, stderr := r.runArgs(args)
		if rc != 0 || !reflect.DeepEqual(calls, want) {
			t.Fatalf("%q: rc %d calls %v stderr %s", args, rc, calls, stderr)
		}
	}
}

func TestPostinstCreatesMissingDirectoriesAndLeavesExistingOnes(t *testing.T) {
	r := newPostinstRun(t, false)
	state := filepath.Join(r.dir, "state")
	if rc, _, stderr := r.run(); rc != 0 {
		t.Fatalf("rc %d stderr %s", rc, stderr)
	}
	for path, mode := range map[string]os.FileMode{state: 0o700, filepath.Join(r.dir, "etc"): 0o755} {
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() || info.Mode().Perm()&^mode != 0 {
			t.Fatalf("%s: %v %v", path, info, err)
		}
	}
	if err := os.Chmod(state, 0o750); err != nil {
		t.Fatal(err)
	}
	r.run()
	if info, err := os.Stat(state); err != nil || info.Mode().Perm() != 0o750 {
		t.Fatalf("an existing state directory was changed: %v %v", info, err)
	}
}

func TestPostinstFailureLeavesAMarkerAndSuccessRemovesIt(t *testing.T) {
	r := newPostinstRun(t, true)
	marker := filepath.Join(r.dir, "failed")
	if rc, _, _ := r.run("STUB_SETUP_RC=1"); rc != 1 {
		t.Fatalf("rc %d", rc)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("no failure marker: %v", err)
	}
	if rc, _, stderr := r.run(); rc != 0 {
		t.Fatalf("rc %d stderr %s", rc, stderr)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the marker survived a successful run: %v", err)
	}
}

func TestPostinstDanglingEnableLinkOfAnEarlierPackageIsReenabled(t *testing.T) {
	const reenable = "systemctl reenable webkit-runner.service"
	for _, c := range []struct {
		name     string
		args     []string
		override bool
		want     bool
	}{
		{"deb", []string{"configure", "0.5.0"}, false, true},
		{"rpm leaves it to posttrans", []string{"2"}, false, false},
		{"a unit copied by hand stays", []string{"configure", "0.5.0"}, true, false},
	} {
		r := newPostinstRun(t, false)
		units := filepath.Join(r.dir, "units")
		if err := os.MkdirAll(filepath.Join(units, "multi-user.target.wants"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(r.dir, "vendor.service"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if c.override {
			if err := os.WriteFile(filepath.Join(units, "webkit-runner.service"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(filepath.Join(units, "gone.service"), filepath.Join(units, "multi-user.target.wants", "webkit-runner.service")); err != nil {
			t.Fatal(err)
		}
		_, calls, stderr := r.runArgs(c.args)
		if got := countCalls(calls, reenable) == 1; got != c.want {
			t.Fatalf("%s: calls %v stderr %s", c.name, calls, stderr)
		}
	}
}
