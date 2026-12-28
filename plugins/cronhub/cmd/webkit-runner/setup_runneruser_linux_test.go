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
	"reflect"
	"strings"
	"syscall"
	"testing"
)

// ruRun is a flipRun on a host where the Phase 2 switch is done and the runner user exists (its uid is the test's own, so
// that the temporary state directory counts as owned by it), with fakes for everything setup --runner-user touches.
type ruRun struct {
	*flipRun
	uid, gid uint32
	tmpDir   string
	passwd   string
	group    string
	events   []string
	// runtime is what lstat answers for /run/webkit-runner after systemd-tmpfiles ran (nil: it is missing).
	runtime             fs.FileInfo
	tmpfilesErr         error
	probeErr            error
	probeUID            []uint32
	migrateErr          error
	migrations          []bool
	mainGroups          string // Groups: of the new main process
	restores            int
	stateOwner          uint32 // what lstat says owns the state directory (0: the real owner)
	mainUID             string // Uid: of the new main process after try-restart ("" leaves the process as it was)
	mainCapEff          string
	effective           map[string]string // what systemd shows after the reload
	startUID            string            // Uid: of the main process after `start`
	foreignOwner        map[string]uint32
	hidepidMount        string // the mount table of the shell that runs setup (/proc/self/mountinfo)
	unitMount           string // the mount table in the runner unit's namespace (/proc/<MainPID>/mountinfo)
	runnerStopped       bool   // MainPID 0
	procProbe           func(props []string) (visible bool, detail string, err error)
	procProbeProps      [][]string
	procProbeBinary     string
	launcherCaps        string                                                        // CapabilityBoundingSet of the launcher unit as systemd shows it
	mountAfterRestart   string                                                        // the unit mount table of the process that try-restart starts ("" leaves it)
	launcherProbe       func(props []string) (visible bool, detail string, err error) // nil: visible
	launcherProbeProps  [][]string
	launcherProbeBinary string
	noGIDMap            bool              // /proc/self/gid_map cannot be read
	gidMap              *string           // setup's /proc/self/gid_map (nil: the identity map)
	pid1Mount           *string           // PID 1's mount table (nil: missing, the shell's decides)
	exes                map[string]string // /proc/<pid>/exe targets; the runner and launcher run the installed binary by default
	reloadFailures      int
	shadow, loginDefs   string // "" means the usual
}

func newRURun(t *testing.T) *ruRun {
	if os.Geteuid() == 0 {
		t.Skip("the tests use the uid of the test process as the runner uid, which must not be 0")
	}
	f := newFlipRun(t)
	r := &ruRun{flipRun: f, uid: uint32(os.Getuid()), gid: 4242, tmpDir: t.TempDir()}
	r.passwd = fmt.Sprintf("root:x:0:0::/root:/bin/bash\n%s:x:%d:%d::/nonexistent:/usr/sbin/nologin\n", runnerUserName, r.uid, r.gid)
	r.group = fmt.Sprintf("root:x:0:\n%s:x:%d:\ndocker:x:998:dev\n", runnerUserName, r.gid)
	r.runtime = fakeDir{uid: r.uid, gid: 0, mode: fs.ModeDir | fs.ModeSetgid | 0o750}
	r.mainUID, r.mainCapEff = fmt.Sprint(r.uid), capsNone
	r.launcherCaps = "cap_wake_alarm"
	r.effective = map[string]string{"User": runnerUserName, "Group": runnerUserName, "CapabilityBoundingSet": "", "RuntimeDirectory": "", "SupplementaryGroups": "", "ReadWritePaths": runnerUserRWPath}
	// Phase 2 is switched: its drop-in is there and systemd shows the empty bounding set.
	if err := os.MkdirAll(filepath.Dir(f.dropIn()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.dropIn(), []byte(catalogLauncherDropInText), 0o644); err != nil {
		t.Fatal(err)
	}
	f.stateDir = f.cfg.StateDir
	f.setupRun.dropIns = map[string]string{}
	f.setupRun.dropList = []string{runnerUserDropInPath(f.dir)}
	f.setupRun.dropIns[runnerUserDropInPath(f.dir)] = "[Service]\nReadWritePaths=" + runnerUserRWPath + "\n"
	r.apply()
	return r
}

// apply publishes the fake files and systemd properties of this run.
func (r *ruRun) apply() {
	r.dropIns["/etc/passwd"] = r.passwd
	r.dropIns["/etc/group"] = r.group
	r.dropIns["/etc/shadow"] = runnerUserName + ":!:19000:0:99999:7:::\n"
	r.dropIns["/etc/login.defs"] = fmt.Sprintf("UID_MIN\t%d\n", r.uid+1) // the test uid is a "system" uid
	if r.shadow != "" {
		r.dropIns["/etc/shadow"] = r.shadow
	}
	if r.loginDefs != "" {
		r.dropIns["/etc/login.defs"] = r.loginDefs
	}
	r.dropIns[filepath.Join("/fakeproc", "self", "mountinfo")] = r.hidepidMount
	delete(r.dropIns, "/fakeproc/1/mountinfo")
	r.dropIns["/fakeproc/self/gid_map"] = "         0          0 4294967295\n"
	if r.gidMap != nil {
		r.dropIns["/fakeproc/self/gid_map"] = *r.gidMap
	}
	if r.noGIDMap {
		delete(r.dropIns, "/fakeproc/self/gid_map")
	}
	if r.pid1Mount != nil {
		r.dropIns["/fakeproc/1/mountinfo"] = *r.pid1Mount
	}
	r.setProp("MainPID "+runnerUnit, "4242")
	if r.runnerStopped {
		r.setProp("MainPID "+runnerUnit, "0")
	}
	r.dropIns["/fakeproc/4242/mountinfo"] = r.unitMount
	r.dropIns["/fakeproc/4242/status"] = fmt.Sprintf("Name:\twebkit-runner\nUid:\t%s\t%s\t%s\t%s\nGroups:\t%s\nCapEff:\t%s\n", r.mainUID, r.mainUID, r.mainUID, r.mainUID, r.mainGroups, r.mainCapEff)
	if r.launcherCaps != "" {
		r.setProp("CapabilityBoundingSet "+launcherServiceUnit, r.launcherCaps)
	}
	for k, v := range r.effective {
		r.setProp(k+" "+runnerUnit, v)
	}
}

func (r *ruRun) tmpfiles() string { return filepath.Join(r.tmpDir, runnerTmpfilesFile) }
func (r *ruRun) socket() string   { return r.path(launcherSocketUnit) }
func (r *ruRun) userDrop() string { return runnerUserDropInPath(r.dir) }

func (r *ruRun) deps() setupDeps {
	d := r.flipRun.deps()
	systemctl, show := d.systemctl, d.show
	r.flipRun.events = nil
	d.systemctl = func(args ...string) error {
		event := strings.Join(args, " ")
		if args[0] == "daemon-reload" {
			event += " (drop-in " + presence(r.userDrop()) + ")"
			if r.reloadFailures > 0 {
				r.reloadFailures--
				r.events = append(r.events, event+" FAILS")
				return errors.New("reload failed")
			}
		}
		r.events = append(r.events, event)
		if args[0] == "try-restart" && args[1] == runnerUnit && r.mainUID != "" {
			if r.mountAfterRestart != "" {
				r.unitMount = r.mountAfterRestart
			}
			r.apply()
		}
		if args[0] == "start" && args[1] == runnerUnit && r.startUID != "" {
			r.mainUID = r.startUID
			r.apply()
		}
		return systemctl(args...)
	}
	d.show = func(property, unit string) (string, error) {
		// The drop-in decides what systemd shows: without it the unit is what the Phase 2 switch left.
		if unit == runnerUnit && !fileExists(r.userDrop()) {
			switch {
			case property == "User" || property == "Group":
				return "\n", nil
			case property == "ReadWritePaths" && r.effective["ReadWritePaths"] == runnerUserRWPath:
				return "\n", nil
			}
		}
		return show(property, unit)
	}
	d.stateDirOK = func(dir string) error {
		r.events = append(r.events, "drain probe")
		return nil
	}
	d.tmpfilesDir = r.tmpDir
	d.tmpfilesCreate = func(path string) error {
		r.events = append(r.events, "tmpfiles --create")
		return r.tmpfilesErr
	}
	d.lstat = func(path string) (fs.FileInfo, error) {
		if path == runnerRuntimeDir {
			if r.runtime == nil {
				return nil, fs.ErrNotExist
			}
			return r.runtime, nil
		}
		if path == r.stateDir && r.stateOwner != 0 {
			return fakeDir{uid: r.stateOwner, mode: fs.ModeDir | 0o700}, nil
		}
		return os.Lstat(path)
	}
	d.probeRunner = func(_ context.Context, id runnerIdentity, _ string, out io.Writer) error {
		r.events = append(r.events, "probe")
		r.probeUID = append(r.probeUID, id.uid)
		if r.probeErr != nil {
			fmt.Fprintln(out, "cannot read /etc/webkit-runner/ca.pem: permission denied")
		}
		return r.probeErr
	}
	d.restoreRuntime = func(string, fs.FileInfo, error) error { r.restores++; return nil }
	d.readlink = func(path string) (string, error) {
		if target, ok := r.exes[path]; ok {
			return target, nil
		}
		if path == "/fakeproc/4242/exe" || path == "/fakeproc/5151/exe" {
			return installedBinary, nil
		}
		return os.Readlink(path)
	}
	d.probeProc = func(_ context.Context, binary string, id runnerIdentity, props []string) (bool, string, error) {
		if id.uid == 0 { // the launcher: root, group 0, the runner group added as a property
			r.launcherProbeBinary = binary
			if id.gid != 0 {
				r.t.Fatalf("launcher probe with gid %d, want 0", id.gid)
			}
			r.launcherProbeProps = append(r.launcherProbeProps, props)
			if r.launcherProbe != nil {
				return r.launcherProbe(props)
			}
			return true, "(uid 0; /proc rw - proc proc rw)", nil
		}
		r.procProbeBinary = binary
		if id.uid != r.uid || id.gid != r.gid {
			r.t.Fatalf("probe as %d:%d, want the runner %d:%d", id.uid, id.gid, r.uid, r.gid)
		}
		if r.procProbe == nil {
			return false, "", errors.New("no probe in this build")
		}
		r.procProbeProps = append(r.procProbeProps, props)
		return r.procProbe(props)
	}
	d.migrateState = func(_ context.Context, _ config, toUser bool, _ io.Writer) error {
		r.events = append(r.events, fmt.Sprintf("migrate-state toUser=%v", toUser))
		r.migrations = append(r.migrations, toUser)
		return r.migrateErr
	}
	return d
}

func presence(path string) string {
	if fileExists(path) {
		return "present"
	}
	return "absent"
}

func (r *ruRun) switchTo(undo, noRestart bool) error {
	r.out.Reset()
	r.events, r.calls = nil, nil
	r.apply()
	return runRunnerUserFlip(context.Background(), r.cfg, shippedConfigPath, undo, noRestart, r.deps(), &r.out)
}

func (r *ruRun) check() error {
	r.out.Reset()
	r.events = nil
	r.apply()
	return runRunnerUserCheck(context.Background(), r.cfg, shippedConfigPath, r.deps(), &r.out)
}

func (r *ruRun) wantRunEvents(want ...string) {
	r.t.Helper()
	if !reflect.DeepEqual(r.events, want) {
		r.t.Fatalf("events\n  %q\nwant\n  %q\noutput:\n%s", r.events, want, r.out.String())
	}
}

func (r *ruRun) snapshot() string {
	var b strings.Builder
	for _, root := range []string{r.dir, r.tmpDir} {
		filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				data, _ := os.ReadFile(p)
				info, _ := e.Info()
				fmt.Fprintf(&b, "%s %v %x\n", p, info.ModTime().UnixNano(), data)
			}
			return nil
		})
	}
	return b.String()
}

// runnerIsAnotherUID makes the runner user's uid differ from the owner of the (real) files of the state directory, which
// systemd-free tests cannot chown: the directory then "belongs to the runner" by the fake lstat, and every file in it is foreign.
func (r *ruRun) runnerIsAnotherUID() {
	r.t.Helper()
	old := r.uid
	r.uid++
	r.passwd = strings.Replace(r.passwd, fmt.Sprintf(":%d:%d:", old, r.gid), fmt.Sprintf(":%d:%d:", r.uid, r.gid), 1)
	r.stateOwner = r.uid
	r.runtime = fakeDir{uid: r.uid, gid: 0, mode: fs.ModeDir | fs.ModeSetgid | 0o750}
}

const rootStatus = "Uid:\t0\t0\t0\t0\nGroups:\t\nCapEff:\t0000000000000000\n"

var wantFlipEvents = []string{
	"probe", "tmpfiles --create", "daemon-reload (drop-in absent)", "restart " + launcherSocketUnit,
	"daemon-reload (drop-in absent)", "try-restart " + launcherServiceUnit,
	"daemon-reload (drop-in present)", "drain probe", "try-restart " + runnerUnit,
}

func TestRunnerUserDropInText(t *testing.T) {
	path := filepath.Join(t.TempDir(), runnerUserDropIn)
	if err := os.WriteFile(path, []byte(runnerUserDropInText), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := serviceSettings(t, path)
	want := map[string][]string{
		"User": {"webkit-runner"}, "Group": {"webkit-runner"}, "CapabilityBoundingSet": {""}, "AmbientCapabilities": {""},
		"RuntimeDirectory": {""}, "ReadWritePaths": {"-/run/webkit-runner"},
	}
	if !reflect.DeepEqual(settings, want) {
		t.Fatalf("settings %q, want %q", settings, want)
	}
	// User= only together with an empty bounding set (the plan's rule for the shipped texts), and no ProtectProc=.
	if _, ok := settings["ProtectProc"]; ok {
		t.Fatal("the drop-in sets ProtectProc=, which hides the task helpers from the runner")
	}
	// The lab fixture is the same unit settings.
	if lab := serviceSettings(t, "../../lab/units/webkit-runner.service.d/20-runner-user.conf"); !reflect.DeepEqual(lab, want) {
		t.Fatalf("lab fixture %q differs from the product drop-in", lab)
	}
	if got := runnerUserDropInPath("/etc/systemd/system"); got != "/etc/systemd/system/webkit-runner.service.d/20-runner-user.conf" {
		t.Fatal(got)
	}
	// It sorts after the Phase 2 drop-in.
	if !(catalogLauncherDropIn < runnerUserDropIn) {
		t.Fatal("20-runner-user.conf must sort after 10-catalog-launcher.conf")
	}
	if !strings.Contains(runnerTmpfilesText, "d /run/webkit-runner 2750 webkit-runner root -") {
		t.Fatalf("tmpfiles text %q", runnerTmpfilesText)
	}
}

// Every check failing alone: nothing is written, no systemctl, no tmpfiles, no migrate, exit non-zero.
func TestRunnerUserSwitchChangesNothingWhenACheckFails(t *testing.T) {
	for name, prepare := range map[string]func(r *ruRun){
		"user does not exist":     func(r *ruRun) { r.passwd = "root:x:0:0::/root:/bin/bash\n" },
		"user is uid 0":           func(r *ruRun) { r.passwd = "webkit-runner:x:0:0::/root:/bin/bash\n" },
		"group missing":           func(r *ruRun) { r.group = "root:x:0:\n" },
		"user in docker":          func(r *ruRun) { r.group += "lxd:x:999:webkit-runner\n" },
		"user in a foreign group": func(r *ruRun) { r.group += "staff:x:50:webkit-runner\n" },
		"phase 2 drop-in missing": func(r *ruRun) { os.Remove(r.dropIn()) },
		"phase 2 not in effect":   func(r *ruRun) { r.effective["CapabilityBoundingSet"] = "cap_setuid cap_setgid" },
		"launcher not installed":  func(r *ruRun) { os.Remove(r.path(launcherSocketUnit)) },
		"catalog_exec in_process": func(r *ruRun) { r.cfg.Execution.CatalogExec = catalogExecInProcess },
		"ReadWritePaths override": func(r *ruRun) {
			r.effective["ReadWritePaths"] = "/srv/data"
			r.dropList = append(r.dropList, dropInDir+"rw.conf")
			r.dropIns[dropInDir+"rw.conf"] = "[Service]\nReadWritePaths=/srv/data\n"
		},
		"catalog entry with the reserved uid": func(r *ruRun) {
			h := fakeHost(nil, nil)
			orig := h.readFile
			h.readFile = func(p string) ([]byte, error) {
				switch p {
				case "/etc/passwd":
					return []byte(fakePasswd + r.passwd), nil
				case "/etc/group":
					return []byte(fakeGroups + r.group), nil
				}
				return orig(p)
			}
			r.host = h
			e := catalogTask("e")
			e.UID, e.GID = r.uid, 1901
			r.cfg.Tasks = append(r.cfg.Tasks, e)
		},
		"state dir owned by root (non-default)": func(r *ruRun) {
			r.uid = r.uid + 1
			r.passwd = strings.Replace(r.passwd, fmt.Sprint(r.uid-1), fmt.Sprint(r.uid), 1)
		},
		"state dir holds a foreign file": func(r *ruRun) {
			os.WriteFile(filepath.Join(r.stateDir, "credentials.json"), nil, 0o600)
			r.runnerIsAnotherUID()
		},
		"hidepid without exemption": func(r *ruRun) {
			// The runner's namespace shows the host's mount (kernel 4.18, 5.4): the shell's view does not matter.
			r.unitMount = "1 0 0:5 / /proc rw - proc proc rw,hidepid=2\n"
		},
		"probe cannot read":         func(r *ruRun) { r.probeErr = errors.New("1 path(s) unreadable") },
		"systemctl show is failing": func(r *ruRun) { r.showErr = errors.New("no bus") },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRURun(t)
			prepare(r)
			r.apply()
			before := r.snapshot()
			err := r.switchTo(false, false)
			if err == nil || !strings.Contains(err.Error(), "switch refused") || !strings.Contains(r.out.String(), "[FAIL]") || !strings.Contains(r.out.String(), "nothing was changed") {
				t.Fatalf("%v\n%s", err, r.out.String())
			}
			if after := r.snapshot(); after != before {
				t.Fatalf("a file changed:\nbefore\n%s\nafter\n%s", before, after)
			}
			for _, e := range r.events {
				if e != "probe" {
					t.Fatalf("event %q after a failed check (events %q)", e, r.events)
				}
			}
			if len(r.migrations) != 0 || fileExists(r.userDrop()) || fileExists(r.tmpfiles()) {
				t.Fatal("something was written")
			}
		})
	}
}

// All checks pass: tmpfiles, then the socket variant, then the drop-in, then the drain probe and the restart.
func TestRunnerUserSwitchOrderAndFiles(t *testing.T) {
	r := newRURun(t)
	r.mainUID, r.mainCapEff = "0", capsNone // the Phase 2 runner: root, no capability; it is "root" until try-restart
	r.apply()
	// After the restart the process is the runner.
	deps := r.deps()
	r.mainUID = fmt.Sprint(r.uid)
	r.out.Reset()
	r.events = nil
	// the process still shows root until try-restart applies the new values
	r.dropIns["/fakeproc/4242/status"] = rootStatus
	if err := runRunnerUserFlip(context.Background(), r.cfg, shippedConfigPath, false, false, deps, &r.out); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	r.wantRunEvents(wantFlipEvents...)
	if !reflect.DeepEqual(r.probeUID, []uint32{r.uid}) {
		t.Fatalf("probe ids %v", r.probeUID)
	}
	for path, want := range map[string]string{r.tmpfiles(): runnerTmpfilesText, r.socket(): launcherSocketTextRunnerGroup, r.userDrop(): runnerUserDropInText} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatalf("%s: %v %q", path, err, data)
		}
		if st, _ := os.Stat(path); st.Mode().Perm() != 0o644 {
			t.Fatalf("%s mode %v", path, st.Mode())
		}
	}
	out := r.out.String()
	for _, want := range []string{"[PASS] user", "[PASS] Phase 2", "[PASS] launcher", "[PASS] runner.json", "[PASS] ReadWritePaths", "[PASS] catalog and accounts", "[PASS] state directory", "[PASS] readable by the webkit-runner user", "2750", "installed the runner-group variant", "installed ", "restarted with the new runner user"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "warning") {
		t.Fatalf("output:\n%s", out)
	}
}

// --check prints the same report and changes nothing, also when everything passes.
func TestRunnerUserCheckIsReadOnly(t *testing.T) {
	r := newRURun(t)
	before := r.snapshot()
	if err := r.check(); err != nil || !strings.Contains(r.out.String(), "result: PASS") {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	r.wantRunEvents("probe")
	if r.snapshot() != before {
		t.Fatal("--check changed a file")
	}
	r.probeErr = errors.New("x")
	if err := r.check(); err == nil || !strings.Contains(r.out.String(), "[FAIL] readable by the webkit-runner user") || !strings.Contains(r.out.String(), "permission denied") {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	if fileExists(r.userDrop()) || fileExists(r.tmpfiles()) {
		t.Fatal("--check wrote")
	}
}

// A step that fails after something was written takes back what this run wrote.
func TestRunnerUserSwitchTakesBackWhatItWroteWhenAStepFails(t *testing.T) {
	t.Run("tmpfiles fails", func(t *testing.T) {
		r := newRURun(t)
		r.tmpfilesErr = errors.New("boom")
		if err := r.switchTo(false, false); err == nil || fileExists(r.tmpfiles()) || fileExists(r.userDrop()) {
			t.Fatalf("%v", err)
		}
		r.wantRunEvents("probe", "tmpfiles --create")
		if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketText || r.restores != 1 {
			t.Fatal("the socket was touched, or the runtime directory was not restored")
		}
	})
	setgid := fs.ModeDir | fs.ModeSetgid
	for name, mk := range map[string]func(uid uint32) fs.FileInfo{
		"directory missing":     func(uint32) fs.FileInfo { return nil },
		"no setgid":             func(u uint32) fs.FileInfo { return fakeDir{uid: u, mode: fs.ModeDir | 0o750} },
		"mode 2755":             func(u uint32) fs.FileInfo { return fakeDir{uid: u, mode: setgid | 0o755} },
		"mode 2770":             func(u uint32) fs.FileInfo { return fakeDir{uid: u, mode: setgid | 0o770} },
		"sticky":                func(u uint32) fs.FileInfo { return fakeDir{uid: u, mode: setgid | fs.ModeSticky | 0o750} },
		"owned by root":         func(uint32) fs.FileInfo { return fakeDir{uid: 0, mode: setgid | 0o750} },
		"group is the runner's": func(u uint32) fs.FileInfo { return fakeDir{uid: u, gid: 4242, mode: setgid | 0o750} },
		"a symlink":             func(u uint32) fs.FileInfo { return fakeDir{uid: u, mode: fs.ModeSymlink | fs.ModeSetgid | 0o750} },
	} {
		t.Run("runtime dir "+name, func(t *testing.T) {
			r := newRURun(t)
			r.runtime = mk(r.uid)
			err := r.switchTo(false, false)
			if err == nil || !strings.Contains(err.Error(), "did not take effect") || fileExists(r.tmpfiles()) || fileExists(r.userDrop()) {
				t.Fatalf("%v\n%s", err, r.out.String())
			}
			if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketText {
				t.Fatal("the socket was touched before the directory was right")
			}
			r.wantRunEvents("probe", "tmpfiles --create")
			if r.restores != 1 {
				t.Fatal("the runtime directory was not restored")
			}
		})
	}
	t.Run("socket restart fails", func(t *testing.T) {
		r := newRURun(t)
		r.fail["restart"] = errors.New("boom")
		if err := r.switchTo(false, false); err == nil || fileExists(r.userDrop()) || fileExists(r.tmpfiles()) || r.restores != 1 {
			t.Fatalf("%v", err)
		}
		if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketText {
			t.Fatalf("the socket variant was not taken back: %q", data)
		}
		// The old text is loaded again.
		last := r.events[len(r.events)-2:]
		if !reflect.DeepEqual(last, []string{"daemon-reload (drop-in absent)", "restart " + launcherSocketUnit}) {
			t.Fatalf("events %q", r.events)
		}
	})
	t.Run("reload fails after the drop-in", func(t *testing.T) {
		r := newRURun(t)
		r.reloadFailures = 0
		r.fail["daemon-reload"] = nil
		failOn := 2
		n := 0
		d := r.deps()
		sc := d.systemctl
		d.systemctl = func(args ...string) error {
			if args[0] == "daemon-reload" {
				n++
				if n == failOn {
					return errors.New("reload failed")
				}
			}
			return sc(args...)
		}
		r.out.Reset()
		err := runRunnerUserFlip(context.Background(), r.cfg, shippedConfigPath, false, false, d, &r.out)
		if err == nil || fileExists(r.userDrop()) || fileExists(r.tmpfiles()) || r.restores != 1 {
			t.Fatalf("%v", err)
		}
		if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketText {
			t.Fatalf("the socket variant was not taken back: %q", data)
		}
	})
	// The effective unit is verified after the reload: each wrong value removes the drop-in again and reloads.
	for property, wrong := range map[string]string{
		"User": "", "Group": "root", "CapabilityBoundingSet": "cap_net_bind_service", "RuntimeDirectory": "webkit-runner", "ReadWritePaths": "", "SupplementaryGroups": "docker",
	} {
		t.Run("effective "+property+" wrong", func(t *testing.T) {
			r := newRURun(t)
			r.effective[property] = wrong
			err := r.switchTo(false, false)
			if err == nil || !strings.Contains(err.Error(), "did not take effect") || fileExists(r.userDrop()) {
				t.Fatalf("%v\n%s", err, r.out.String())
			}
			n := len(r.events)
			// Everything is taken back: the drop-in, the 0660 socket (and the socket restarts with the old text), tmpfiles
			// and the owner and mode of /run/webkit-runner.
			if n < 4 || r.events[n-1] != "try-restart "+launcherServiceUnit || r.events[n-2] != "restart "+launcherSocketUnit || r.events[n-3] != "daemon-reload (drop-in absent)" || strings.Contains(strings.Join(r.events, "|"), "try-restart "+runnerUnit) || !strings.Contains(r.out.String(), "taken back") {
				t.Fatalf("events %q\n%s", r.events, r.out.String())
			}
			if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketText || fileExists(r.tmpfiles()) || r.restores != 1 {
				t.Fatalf("socket %q tmpfiles %v restores %d", data, fileExists(r.tmpfiles()), r.restores)
			}
		})
	}
}

// A second run changes nothing and restarts nothing once the running runner is the user with no capability.
func TestRunnerUserSwitchIsIdempotent(t *testing.T) {
	r := newRURun(t)
	if err := r.switchTo(false, false); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	before := map[string]string{}
	for _, p := range []string{r.tmpfiles(), r.socket(), r.userDrop()} {
		st, _ := os.Stat(p)
		before[p] = st.ModTime().String()
	}
	if err := r.switchTo(false, false); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	r.wantRunEvents("probe", "tmpfiles --create")
	for p, mt := range before {
		if st, _ := os.Stat(p); st.ModTime().String() != mt {
			t.Fatalf("%s was rewritten", p)
		}
	}
	out := r.out.String()
	for _, want := range []string{"already installed", "no restart needed"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
	// A drop-in that differs is rewritten and reloaded; systemd holding an older version reloads too.
	os.WriteFile(r.userDrop(), []byte("[Service]\n"), 0o644)
	if err := r.switchTo(false, false); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(r.userDrop()); string(data) != runnerUserDropInText {
		t.Fatal("not restored")
	}
	r.wantRunEvents("probe", "tmpfiles --create", "daemon-reload (drop-in present)")
	r.setProp("NeedDaemonReload "+runnerUnit, "yes")
	if err := r.switchTo(false, false); err != nil {
		t.Fatal(err)
	}
	r.wantRunEvents("probe", "tmpfiles --create", "daemon-reload (drop-in present)")
}

func TestRunnerUserSwitchNoRestartAndDrain(t *testing.T) {
	t.Run("no restart", func(t *testing.T) {
		r := newRURun(t)
		r.mainUID = ""
		r.dropIns["/fakeproc/4242/status"] = rootStatus
		if err := r.switchTo(false, true); err != nil {
			t.Fatal(err)
		}
		r.wantRunEvents("probe", "tmpfiles --create", "daemon-reload (drop-in absent)", "restart "+launcherSocketUnit, "daemon-reload (drop-in absent)", "try-restart "+launcherServiceUnit, "daemon-reload (drop-in present)")
		if !strings.Contains(r.out.String(), "was not restarted (--no-restart)") {
			t.Fatal(r.out.String())
		}
	})
	t.Run("attempts in flight", func(t *testing.T) {
		r := newRURun(t)
		r.dropIns["/fakeproc/4242/status"] = rootStatus
		r.mainUID = ""
		d := r.deps()
		d.stateDirOK = func(string) error { return nil }
		r.inFlight()
		r.out.Reset()
		err := runRunnerUserFlip(context.Background(), r.cfg, shippedConfigPath, false, false, d, &r.out)
		if !errors.Is(err, errDrainPending) || exitStatus(err) != exitDrainPending {
			t.Fatalf("%v\n%s", err, r.out.String())
		}
		for _, e := range r.events {
			if e == "try-restart "+runnerUnit {
				t.Fatal("restarted with attempts in flight")
			}
		}
		// The unit change is in place and takes effect at the next start.
		if !fileExists(r.userDrop()) || !strings.Contains(r.out.String(), "NOT restarted") {
			t.Fatal(r.out.String())
		}
	})
	t.Run("runner not running", func(t *testing.T) {
		r := newRURun(t)
		r.setProp("ActiveState "+runnerUnit, "inactive")
		if err := r.switchTo(false, false); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.out.String(), "is not running (inactive)") {
			t.Fatal(r.out.String())
		}
	})
	t.Run("restarted but not the runner user", func(t *testing.T) {
		for name, uid := range map[string]string{"root": "0", "other uid": "77"} {
			r := newRURun(t)
			r.dropIns["/fakeproc/4242/status"] = rootStatus
			r.mainUID = uid
			if err := r.switchTo(false, false); err == nil {
				t.Fatalf("%s: a flip whose runner is not the runner user exited 0", name)
			}
			if out := r.out.String(); strings.Contains(out, "restarted with the new runner user") || !strings.Contains(out, "FAIL: "+runnerUnit+" was restarted") {
				t.Fatalf("%s:\n%s", name, out)
			}
		}
		r := newRURun(t)
		r.dropIns["/fakeproc/4242/status"] = rootStatus
		r.mainCapEff = capsShipped
		if err := r.switchTo(false, false); err == nil || !strings.Contains(r.out.String(), "FAIL: "+runnerUnit+" was restarted") {
			t.Fatalf("%v\n%s", err, r.out.String())
		}
	})
	t.Run("restarted with a supplementary group", func(t *testing.T) {
		for name, tc := range map[string]struct {
			groups string
			ok     bool
		}{"none": {"", true}, "its own primary group": {"4242", true}, "docker": {"998", false}, "own and docker": {"4242 998", false}} {
			r := newRURun(t)
			r.dropIns["/fakeproc/4242/status"] = rootStatus
			r.mainGroups = tc.groups
			err := r.switchTo(false, false)
			if (err == nil) != tc.ok {
				t.Fatalf("%s: %v\n%s", name, err, r.out.String())
			}
		}
	})
}

func (r *ruRun) installAll(t *testing.T) {
	t.Helper()
	if err := r.switchTo(false, false); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
}

func TestRunnerUserUndo(t *testing.T) {
	t.Run("running and idle: drain, stop, migrate, remove, start", func(t *testing.T) {
		r := newRURun(t)
		r.installAll(t)
		r.startUID = "0"
		if err := r.switchTo(true, false); err != nil {
			t.Fatalf("%v\n%s", err, r.out.String())
		}
		r.wantRunEvents("drain probe", "stop "+runnerUnit, "migrate-state toUser=false", "daemon-reload (drop-in absent)", "restart "+launcherSocketUnit, "try-restart "+launcherServiceUnit, "start "+runnerUnit)
		if fileExists(r.userDrop()) || fileExists(r.tmpfiles()) || !fileExists(r.dropIn()) {
			t.Fatal("the Phase 3 files must go, the Phase 2 drop-in stay")
		}
		if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketText {
			t.Fatalf("socket %q", data)
		}
		if !strings.Contains(r.out.String(), "started as root again") {
			t.Fatal(r.out.String())
		}
		// Again: nothing to remove.
		r.setProp("ActiveState "+runnerUnit, "inactive")
		if err := r.switchTo(true, false); err != nil || !strings.Contains(r.out.String(), "is not installed") {
			t.Fatalf("%v\n%s", err, r.out.String())
		}
	})
	t.Run("inactive: no drain, no stop, no start", func(t *testing.T) {
		r := newRURun(t)
		r.installAll(t)
		r.setProp("ActiveState "+runnerUnit, "inactive")
		if err := r.switchTo(true, false); err != nil {
			t.Fatal(err)
		}
		r.wantRunEvents("migrate-state toUser=false", "daemon-reload (drop-in absent)", "restart "+launcherSocketUnit, "try-restart "+launcherServiceUnit)
	})
	t.Run("attempts in flight: nothing changes", func(t *testing.T) {
		r := newRURun(t)
		r.installAll(t)
		d := r.deps()
		d.stateDirOK = func(string) error { return nil }
		r.inFlight()
		before := r.snapshot()
		r.out.Reset()
		r.events = nil
		err := runRunnerUserFlip(context.Background(), r.cfg, shippedConfigPath, true, false, d, &r.out)
		if !errors.Is(err, errDrainPending) || r.snapshot() != before || len(r.migrations) != 0 {
			t.Fatalf("%v\n%s", err, r.out.String())
		}
		for _, e := range r.events {
			if strings.HasPrefix(e, "stop") {
				t.Fatal("stopped with attempts in flight")
			}
		}
	})
	t.Run("migrate fails: stays stopped under the Phase 3 unit", func(t *testing.T) {
		r := newRURun(t)
		r.installAll(t)
		r.migrateErr = errors.New("a hard link")
		err := r.switchTo(true, false)
		if err == nil || !strings.Contains(err.Error(), "migrate-state --to-root") || !fileExists(r.userDrop()) || !fileExists(r.tmpfiles()) {
			t.Fatalf("%v", err)
		}
		if strings.Contains(strings.Join(r.events, "|"), "start "+runnerUnit) || !strings.Contains(r.out.String(), "run `webkit-runner setup --runner-user --undo` again") {
			t.Fatalf("events %q\n%s", r.events, r.out.String())
		}
	})
	t.Run("no-restart leaves a running runner alone", func(t *testing.T) {
		r := newRURun(t)
		r.installAll(t)
		if err := r.switchTo(true, true); err != nil {
			t.Fatal(err)
		}
		// The socket is not rewritten or restarted: the runner still runs as the user and needs the group socket.
		r.wantRunEvents("daemon-reload (drop-in absent)")
		if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketTextRunnerGroup || !strings.Contains(r.out.String(), "left in place") {
			t.Fatalf("socket %q\n%s", data, r.out.String())
		}
		if len(r.migrations) != 0 || !strings.Contains(r.out.String(), "migrate-state --to-root") {
			t.Fatal(r.out.String())
		}
	})
	t.Run("a non-default state directory is migrated the same way", func(t *testing.T) {
		r := newRURun(t)
		r.cfg.StateDir = r.stateDir
		r.installAll(t)
		r.setProp("ActiveState "+runnerUnit, "inactive")
		if err := r.switchTo(true, false); err != nil || !reflect.DeepEqual(r.migrations, []bool{false}) {
			t.Fatalf("%v %v", err, r.migrations)
		}
	})
}

// setup --catalog-launcher --undo is refused while the Phase 3 drop-in is installed: nothing changes.
func TestCatalogLauncherUndoRefusedWhilePhase3IsInstalled(t *testing.T) {
	r := newRURun(t)
	if err := os.MkdirAll(filepath.Dir(r.userDrop()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.userDrop(), []byte(runnerUserDropInText), 0o644); err != nil {
		t.Fatal(err)
	}
	before := r.snapshot()
	r.flipRun.out.Reset()
	r.flipRun.events = nil
	err := r.flipRun.flip(true, false)
	if err == nil || !strings.Contains(err.Error(), "setup --runner-user --undo") || r.snapshot() != before {
		t.Fatalf("%v", err)
	}
	r.flipRun.wantEvents()
	if !fileExists(r.dropIn()) {
		t.Fatal("the Phase 2 drop-in was removed")
	}
	// Without the Phase 3 drop-in the rollback of Phase 2 works as before.
	os.Remove(r.userDrop())
	if err := r.flipRun.flip(true, true); err != nil || fileExists(r.dropIn()) {
		t.Fatalf("%v", err)
	}
}

// The ReadWritePaths exemption: exactly the value of the Phase 3 drop-in, from exactly that file.
func TestReadWritePathsExemptionOfThePhase3DropIn(t *testing.T) {
	other := dropInDir + "rw.conf"
	for name, tc := range map[string]struct {
		effective string
		files     func(s *setupRun) []string
		exempt    bool
	}{
		"exact value from the Phase 3 drop-in": {runnerUserRWPath, func(s *setupRun) []string { return []string{runnerUserDropInPath(s.dir)} }, true},
		"same value from another drop-in":      {runnerUserRWPath, func(*setupRun) []string { return []string{other} }, false},
		"same value from both":                 {runnerUserRWPath, func(s *setupRun) []string { return []string{runnerUserDropInPath(s.dir), other} }, false},
		"a path below it":                      {"-/run/webkit-runner/x", func(s *setupRun) []string { return []string{runnerUserDropInPath(s.dir)} }, false},
		"a path with the same prefix":          {"-/run/webkit-runnerx", func(s *setupRun) []string { return []string{runnerUserDropInPath(s.dir)} }, false},
		"without the dash":                     {"/run/webkit-runner", func(s *setupRun) []string { return []string{runnerUserDropInPath(s.dir)} }, false},
		"more than the one value":              {runnerUserRWPath + " /srv/data", func(s *setupRun) []string { return []string{runnerUserDropInPath(s.dir)} }, false},
		"no drop-in names it":                  {runnerUserRWPath, func(*setupRun) []string { return nil }, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetupRun(t)
			s.dropIns = map[string]string{}
			s.setProp("ReadWritePaths", tc.effective)
			for _, f := range tc.files(s) {
				s.dropIns[f] = "[Service]\nReadWritePaths=" + tc.effective + "\n"
				s.dropList = append(s.dropList, f)
			}
			o, err := readWritePathOverrides(s.deps())
			if err != nil || (len(o.Paths) == 0) != tc.exempt {
				t.Fatalf("%+v %v, exempt want %v", o, err, tc.exempt)
			}
		})
	}
}

func TestWarnRunnerUserKnowsThePhase3Runner(t *testing.T) {
	for name, tc := range map[string]struct {
		user, caps string
		warn       bool
	}{
		"User=root":                          {"root", "", true},
		"webkit-runner, empty bounding set":  {runnerUserName, "", false},
		"webkit-runner with CAP_SETUID":      {runnerUserName, "cap_setuid cap_setgid", true},
		"webkit-runner with another cap":     {runnerUserName, "cap_net_bind_service", true},
		"another user, empty bounding set":   {"nobody", "", true},
		"no User=":                           {"", "", false},
		"webkit-runner with key=value shows": {runnerUserName, "CapabilityBoundingSet=", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetupRun(t)
			s.setProp("User", tc.user)
			s.setProp("CapabilityBoundingSet", tc.caps)
			var out bytes.Buffer
			warnRunnerUser(s.deps(), &out)
			if (out.Len() > 0) != tc.warn {
				t.Fatalf("warn=%v, output %q", tc.warn, out.String())
			}
		})
	}
}

func TestSetupFlagsOfTheTwoSwitches(t *testing.T) {
	for name, f := range map[string]setupFlags{
		"both switches":        {catalogLauncher: true, runnerUser: true},
		"undo without switch":  {undo: true},
		"check and undo":       {runnerUser: true, check: true, undo: true},
		"check and no-restart": {runnerUser: true, check: true, noRestart: true},
	} {
		if err := dispatchSetup(context.Background(), config{}, shippedConfigPath, f, setupDeps{}, io.Discard); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The probe runs as the runner user: the child is started with its uid and gid and no supplementary group, never as
// root, and root's own reads decide nothing.
func TestRunnerReadProbeRunsAsTheRunnerUser(t *testing.T) {
	var got *exec.Cmd
	old := startAsOwner
	startAsOwner = func(cmd *exec.Cmd) error { got = cmd; return nil }
	t.Cleanup(func() { startAsOwner = old })
	id := runnerIdentity{uid: 1234, gid: 1235, ok: true}
	var out bytes.Buffer
	if err := probeRunnerReads(context.Background(), id, shippedConfigPath, &out); err != nil {
		t.Fatal(err)
	}
	cred := got.SysProcAttr.Credential
	if cred == nil || cred.Uid != 1234 || cred.Gid != 1235 || len(cred.Groups) != 0 || cred.Groups == nil {
		t.Fatalf("credential %+v", cred)
	}
	if want := []string{"probe-read", "--config", shippedConfigPath, "--as-owner"}; !reflect.DeepEqual(got.Args[1:], want) {
		t.Fatalf("args %q", got.Args[1:])
	}
}

func TestProbeReadChild(t *testing.T) {
	if err := runProbeRead(shippedConfigPath, 0, io.Discard); err == nil || !strings.Contains(err.Error(), "not as root") {
		t.Fatalf("root: %v", err)
	}
	var out bytes.Buffer
	err := runProbeRead(filepath.Join(t.TempDir(), "runner.json"), 1234, &out)
	if err == nil || !strings.Contains(out.String(), "cannot read ") {
		t.Fatalf("%v %q", err, out.String())
	}
	// Only the re-exec'd child of a root parent may run it.
	id := runnerIdentity{uid: 1234, gid: 1234, ok: true}
	if err := checkCaller(1234, "probe-read", false, id, nil); err == nil {
		t.Fatal("the runner user started probe-read itself")
	}
	if err := checkCaller(1234, "probe-read", true, id, nil); err != nil {
		t.Fatal(err)
	}
	if err := checkCaller(1500, "probe-read", true, id, nil); err == nil {
		t.Fatal("another user ran probe-read")
	}
}

// R1: the state-directory check never opens or lists what the runner planted: a FIFO, a symlink to a FIFO or a directory,
// or a device link in the tree is refused by name, and the check returns (a followed FIFO would hang).
func TestStateOwnershipCheckNeverFollowsWhatTheRunnerPlanted(t *testing.T) {
	for name, plant := range map[string]func(dir, outside string){
		"FIFO in a subdirectory": func(dir, outside string) {
			os.MkdirAll(filepath.Join(dir, "attempts"), 0o700)
			syscall.Mkfifo(filepath.Join(dir, "attempts", "x"), 0o600)
		},
		"a subdirectory that is a FIFO": func(dir, outside string) { syscall.Mkfifo(filepath.Join(dir, "scripts"), 0o600) },
		"symlink to a FIFO": func(dir, outside string) {
			syscall.Mkfifo(filepath.Join(outside, "fifo"), 0o600)
			os.Symlink(filepath.Join(outside, "fifo"), filepath.Join(dir, "scripts"))
		},
		"symlink to a directory": func(dir, outside string) { os.Symlink(outside, filepath.Join(dir, "attempts")) },
		"symlink to a device":    func(dir, outside string) { os.Symlink("/dev/zero", filepath.Join(dir, "scripts")) },
		"hard link": func(dir, outside string) {
			os.WriteFile(filepath.Join(outside, "t"), nil, 0o600)
			os.Link(filepath.Join(outside, "t"), filepath.Join(dir, "l"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRURun(t)
			outside := t.TempDir()
			os.Chmod(r.stateDir, 0o700)
			plant(r.stateDir, outside)
			os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o600)
			problem := stateOwnershipProblem(r.stateDir, runnerIdentity{uid: r.uid, gid: r.gid, ok: true}, r.deps())
			if problem == "" {
				t.Fatal("a planted entry was accepted")
			}
			// And through the whole switch: refused, nothing written.
			before := r.snapshot()
			if err := r.switchTo(false, false); err == nil || !strings.Contains(r.out.String(), "[FAIL] state directory") || r.snapshot() != before {
				t.Fatalf("%v\n%s", err, r.out.String())
			}
		})
	}
}

// A tree of the runner's own files, even with a running runner replacing names, passes.
func TestStateOwnershipCheckAcceptsTheRunnersTree(t *testing.T) {
	r := newRURun(t)
	os.Chmod(r.stateDir, 0o700)
	os.MkdirAll(filepath.Join(r.stateDir, "attempts"), 0o700)
	os.Chmod(filepath.Join(r.stateDir, "attempts"), 0o700)
	os.WriteFile(filepath.Join(r.stateDir, "attempts", "a.json"), nil, 0o600)
	if p := stateOwnershipProblem(r.stateDir, runnerIdentity{uid: r.uid, gid: r.gid, ok: true}, r.deps()); p != "" {
		t.Fatal(p)
	}
	// Files of another owner are refused.
	r.runnerIsAnotherUID()
	if p := stateOwnershipProblem(r.stateDir, runnerIdentity{uid: r.uid, gid: r.gid, ok: true}, r.deps()); !strings.Contains(p, "is owned by uid") {
		t.Fatalf("%q", p)
	}
}

// A root-owned default directory is accepted only when systemd will hand it over (StateDirectory=webkit-runner).
func TestStateOwnershipRootDirNeedsTheStateDirectory(t *testing.T) {
	oldDefault := defaultStateDir
	defaultStateDir = "/var/lib/test-runner"
	t.Cleanup(func() { defaultStateDir = oldDefault })
	for name, tc := range map[string]struct {
		dir, stateDirectory string
		ok                  bool
	}{
		"default dir, StateDirectory=webkit-runner": {"/var/lib/test-runner", "webkit-runner", true},
		"default dir, another StateDirectory":       {"/var/lib/test-runner", "other", false},
		"default dir, none":                         {"/var/lib/test-runner", "", false},
		"another dir owned by root":                 {"/srv/state", "webkit-runner", false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRURun(t)
			r.setProp("StateDirectory "+runnerUnit, tc.stateDirectory)
			d := r.deps()
			d.lstat = func(string) (fs.FileInfo, error) { return fakeDir{uid: 0, mode: fs.ModeDir | 0o700}, nil }
			p := stateOwnershipProblem(tc.dir, runnerIdentity{uid: r.uid, gid: r.gid, ok: true}, d)
			if (p == "") != tc.ok {
				t.Fatalf("problem %q, want ok=%v", p, tc.ok)
			}
		})
	}
}

// R2: plain setup keeps the runner-group socket while the Phase 3 drop-in is installed, and the Phase 2 launcher check
// accepts it; without the drop-in the root-only text is written as before.
func TestPlainSetupKeepsTheRunnerGroupSocketWhilePhase3IsInstalled(t *testing.T) {
	r := newRURun(t)
	r.installAll(t)
	if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketTextRunnerGroup {
		t.Fatal("not the variant")
	}
	r.calls = nil
	if err := runSetup(r.cfg, shippedConfigPath, r.deps(), &r.out); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketTextRunnerGroup {
		t.Fatalf("plain setup reverted the socket to %q", data)
	}
	for _, c := range r.calls {
		if c[0] == "daemon-reload" || c[0] == "try-restart" {
			t.Fatalf("plain setup changed something: %v", r.calls)
		}
	}
	// The Phase 2 launcher check accepts it too.
	var out bytes.Buffer
	if failed := catalogLauncherChecks(r.cfg, r.deps(), &out); failed != 0 {
		t.Fatalf("Phase 2 check failed on the Phase 3 socket:\n%s", out.String())
	}
	// Without the drop-in the variant is a difference, as before.
	os.Remove(r.userDrop())
	out.Reset()
	if failed := catalogLauncherChecks(r.cfg, r.deps(), &out); failed == 0 {
		t.Fatalf("the runner-group socket passed without the drop-in:\n%s", out.String())
	}
	if err := runSetup(r.cfg, shippedConfigPath, r.deps(), &r.out); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(r.socket()); string(data) != launcherSocketText {
		t.Fatal("plain setup did not write the root-only socket")
	}
}

// 3D: an existing account of the name webkit-runner is adopted only when it is a plain locked system account.
func TestRunnerUserCheckRefusesAnUnsafeExistingAccount(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(r *ruRun)
		wanted string
	}{
		"login shell":          {func(r *ruRun) { r.passwd = strings.Replace(r.passwd, "/usr/sbin/nologin", "/bin/bash", 1) }, "login shell"},
		"shell false":          {func(r *ruRun) { r.passwd = strings.Replace(r.passwd, "/usr/sbin/nologin", "/bin/false", 1) }, ""},
		"home directory":       {func(r *ruRun) { r.passwd = strings.Replace(r.passwd, ":/nonexistent:", ":/home/webkit-runner:", 1) }, "home directory"},
		"empty home":           {func(r *ruRun) { r.passwd = strings.Replace(r.passwd, ":/nonexistent:", "::", 1) }, ""},
		"password not locked":  {func(r *ruRun) { r.shadow = "webkit-runner:$6$abc$def:19000:0:99999:7:::\n" }, "locked password"},
		"locked with a hash":   {func(r *ruRun) { r.shadow = "webkit-runner:!$6$abc$def:19000:0:99999:7:::\n" }, ""},
		"star password":        {func(r *ruRun) { r.shadow = "webkit-runner:*:19000:0:99999:7:::\n" }, ""},
		"empty password":       {func(r *ruRun) { r.shadow = "webkit-runner::19000:0:99999:7:::\n" }, "locked password"},
		"no shadow entry":      {func(r *ruRun) { r.shadow = "root:*:19000:0:99999:7:::\n" }, "locked password"},
		"uid not a system uid": {func(r *ruRun) { r.loginDefs = fmt.Sprintf("UID_MIN %d\n", r.uid) }, "UID_MIN"},
		"group with members": {func(r *ruRun) {
			r.group = strings.Replace(r.group, runnerUserName+":x:", runnerUserName+":x:", 1)
			r.group = fmt.Sprintf("root:x:0:\n%s:x:%d:alice\n", runnerUserName, r.gid)
		}, "lists members"},
		"shared primary gid": {func(r *ruRun) { r.passwd += fmt.Sprintf("alice:x:1000:%d::/home/alice:/bin/bash\n", r.gid) }, "primary group"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRURun(t)
			tc.mutate(r)
			r.apply()
			var out bytes.Buffer
			failed, _ := runnerUserChecks(context.Background(), r.cfg, shippedConfigPath, r.deps(), &out)
			if tc.wanted == "" && failed != 0 {
				t.Fatalf("a safe account was refused:\n%s", out.String())
			}
			if tc.wanted != "" && (failed == 0 || !strings.Contains(out.String(), tc.wanted)) {
				t.Fatalf("failed %d, want %q in:\n%s", failed, tc.wanted, out.String())
			}
		})

	}
}

// The probe reads the CA file as the runner would: a FIFO, a directory or a missing file is a failure, a regular file is fine.
func TestProbeCAFileMustBeRegular(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "ca.pem")
	os.WriteFile(reg, []byte("x"), 0o600)
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := probeCAFile(reg); err != nil {
		t.Fatalf("regular file: %v", err)
	}
	for name, p := range map[string]string{"FIFO": fifo, "directory": dir, "missing": filepath.Join(dir, "none")} {
		if err := probeCAFile(p); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	if err := probeCAFile(fifo); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("FIFO: %v", err)
	}
}
