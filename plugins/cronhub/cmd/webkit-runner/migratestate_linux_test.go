package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// migRun is a migrate-state on a temporary tree. The recorded chown does nothing (a test cannot chown to another uid);
// the "runner" uid is the test's own uid plus an offset, or its own uid for the runs that must really chown.
type migRun struct {
	t       *testing.T
	dir     string
	outside string
	uid     uint32
	gid     uint32
	state   string
	procDir string
	chowns  []string
	parents error
	out     bytes.Buffer
}

func newMigRun(t *testing.T) *migRun {
	base := t.TempDir()
	m := &migRun{t: t, dir: filepath.Join(base, "state"), outside: filepath.Join(base, "outside"), uid: uint32(os.Getuid()) + 7, gid: uint32(os.Getgid()) + 7, state: "inactive", procDir: filepath.Join(base, "proc")}
	for _, d := range []string{m.dir, m.outside, m.procDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		os.Chmod(d, 0o755)
	}
	os.Chmod(m.dir, 0o700)
	return m
}

func (m *migRun) write(rel string, mode os.FileMode) string {
	m.t.Helper()
	p := filepath.Join(m.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		m.t.Fatal(err)
	}
	return p
}

func (m *migRun) deps() migrateDeps {
	return migrateDeps{
		procDir:   m.procDir,
		lookupID:  func() (runnerIdentity, error) { return runnerIdentity{uid: m.uid, gid: m.gid, ok: m.uid != 0}, nil },
		unitState: func() (string, error) { return m.state, nil },
		parentsOK: func(string) error { return m.parents },
		ownerOK:   func(uid uint32, id runnerIdentity) bool { return uid == uint32(os.Getuid()) || rootOrRunner(uid, id) },
		chown: func(f *os.File, rel string, uid, gid uint32) error {
			m.chowns = append(m.chowns, fmt.Sprintf("%s=%d:%d", rel, uid, gid))
			if uid == uint32(os.Getuid()) && gid == uint32(os.Getgid()) {
				return f.Chown(int(uid), int(gid))
			}
			return nil
		},
	}
}

func (m *migRun) run(toUser bool) error {
	m.out.Reset()
	m.chowns = nil
	return runMigrateState(config{StateDir: m.dir}, toUser, m.deps(), &m.out)
}

// put writes a world-readable file whatever the umask of the process (other tests change it).
func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
}

func mode(t *testing.T, p string) os.FileMode {
	t.Helper()
	info, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func (m *migRun) wantRefused(why string, wantErr string) {
	m.t.Helper()
	err := m.run(true)
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		m.t.Fatalf("%s: %v (want %q)", why, err, wantErr)
	}
	if len(m.chowns) != 0 {
		m.t.Fatalf("%s: chown calls %v", why, m.chowns)
	}
}

func TestMigrateStateHandsTheTreeOver(t *testing.T) {
	m := newMigRun(t)
	m.write("credentials.json", 0o644)
	m.write("attempts/a.json", 0o640)
	m.write("scripts/s/blob", 0o755)
	if err := m.run(true); err != nil {
		t.Fatalf("%v\n%s", err, m.out.String())
	}
	want := fmt.Sprintf("%d:%d", m.uid, m.gid)
	got := strings.Join(m.chowns, " ")
	for _, rel := range []string{".", "credentials.json", "attempts", "attempts/a.json", "scripts", "scripts/s", "scripts/s/blob"} {
		if !strings.Contains(got, rel+"="+want) {
			t.Fatalf("no chown of %q in %v", rel, m.chowns)
		}
	}
	if len(m.chowns) != 7 {
		t.Fatalf("chown calls %v", m.chowns)
	}
	for rel, want := range map[string]os.FileMode{".": 0o700, "attempts": 0o700, "scripts/s": 0o700, "credentials.json": 0o600, "attempts/a.json": 0o600, "scripts/s/blob": 0o600} {
		if got := mode(t, filepath.Join(m.dir, rel)); got != want {
			t.Fatalf("%s mode %o, want %o", rel, got, want)
		}
	}
	if out := m.out.String(); !strings.Contains(out, "chown credentials.json") || !strings.Contains(out, "chmod credentials.json: 0644 -> 0600") {
		t.Fatalf("output:\n%s", out)
	}
	// The way back: root.
	if err := m.run(false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(m.chowns, " "), "credentials.json=0:0") {
		t.Fatalf("chown calls %v", m.chowns)
	}
}

// A run that has nothing to change prints so and calls nothing; the second run after a real hand-over is that case.
func TestMigrateStateIsIdempotent(t *testing.T) {
	m := newMigRun(t)
	m.uid, m.gid = uint32(os.Getuid()), uint32(os.Getgid()) // a real chown to oneself
	m.write("credentials.json", 0o644)
	m.write("attempts/a.json", 0o640)
	if err := m.run(true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.out.String(), "chmod ") {
		t.Fatalf("first run changed nothing:\n%s", m.out.String())
	}
	if err := m.run(true); err != nil {
		t.Fatal(err)
	}
	if len(m.chowns) != 0 || !strings.Contains(m.out.String(), "nothing to change") || strings.Contains(m.out.String(), "chmod") {
		t.Fatalf("second run: %v\n%s", m.chowns, m.out.String())
	}
	// A partial run (one file wrong again) fixes just that file.
	os.Chmod(filepath.Join(m.dir, "credentials.json"), 0o644)
	if err := m.run(true); err != nil || !strings.Contains(m.out.String(), "chmod credentials.json") || strings.Contains(m.out.String(), "a.json") {
		t.Fatalf("%v\n%s", err, m.out.String())
	}
}

// The walk never follows a symlink: the target is untouched, nothing in the tree changes either (the first pass refuses).
func TestMigrateStateRefusesSymlinksAndDoesNotFollowThem(t *testing.T) {
	for name, build := range map[string]func(m *migRun, target string){
		"file link":           func(m *migRun, target string) { os.Symlink(target, filepath.Join(m.dir, "x")) },
		"link to a directory": func(m *migRun, target string) { os.Symlink(m.outside, filepath.Join(m.dir, "x")) },
		"nested link": func(m *migRun, target string) {
			os.MkdirAll(filepath.Join(m.dir, "a/b"), 0o755)
			os.Symlink(target, filepath.Join(m.dir, "a/b/x"))
		},
		"dangling link": func(m *migRun, target string) {
			os.Symlink(filepath.Join(m.outside, "nope"), filepath.Join(m.dir, "x"))
		},
		"relative link upwards": func(m *migRun, target string) { os.Symlink("../outside/target", filepath.Join(m.dir, "x")) },
		"link to the state dir": func(m *migRun, target string) { os.Symlink(m.dir, filepath.Join(m.dir, "x")) },
	} {
		t.Run(name, func(t *testing.T) {
			m := newMigRun(t)
			target := filepath.Join(m.outside, "target")
			put(t, target, "t")
			ownerBefore := owner(t, target)
			kept := m.write("kept.json", 0o644)
			build(m, target)
			m.wantRefused(name, "symbolic link")
			if mode(t, target) != 0o644 || owner(t, target) != ownerBefore || mode(t, kept) != 0o644 {
				t.Fatal("something was changed")
			}
		})
	}
	t.Run("the state directory itself is a link", func(t *testing.T) {
		m := newMigRun(t)
		link := filepath.Join(filepath.Dir(m.dir), "link")
		os.Symlink(m.outside, link)
		m.dir = link
		m.wantRefused("link", "open the state directory")
	})
}

func owner(t *testing.T, p string) uint32 {
	t.Helper()
	info, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return info.Sys().(*syscall.Stat_t).Uid*1000 + info.Sys().(*syscall.Stat_t).Gid
}

func TestMigrateStateRefusesHardLinksAndSpecialFiles(t *testing.T) {
	t.Run("hard link to a file outside the tree", func(t *testing.T) {
		m := newMigRun(t)
		target := filepath.Join(m.outside, "target")
		put(t, target, "t")
		kept := m.write("kept.json", 0o644)
		if err := os.Link(target, filepath.Join(m.dir, "x")); err != nil {
			t.Skip(err)
		}
		m.wantRefused("hard link", "hard links")
		if mode(t, target) != 0o644 || mode(t, kept) != 0o644 {
			t.Fatal("something was changed")
		}
	})
	t.Run("two names inside the tree", func(t *testing.T) {
		m := newMigRun(t)
		a := m.write("a", 0o644)
		os.Link(a, filepath.Join(m.dir, "b"))
		m.wantRefused("hard link", "hard links")
	})
	t.Run("FIFO", func(t *testing.T) {
		m := newMigRun(t)
		if err := syscall.Mkfifo(filepath.Join(m.dir, "x"), 0o600); err != nil {
			t.Fatal(err)
		}
		m.wantRefused("fifo", "FIFO, socket or device")
	})
	t.Run("setuid file", func(t *testing.T) {
		m := newMigRun(t)
		p := m.write("x", 0o600)
		os.Chmod(p, os.ModeSetuid|0o755)
		m.wantRefused("setuid", "setuid or setgid")
		if info, _ := os.Stat(p); info.Mode()&os.ModeSetuid == 0 {
			t.Fatal("the mode was changed by a refused run")
		}
	})
}

func TestMigrateStateRefusesWhileTheRunnerIsAlive(t *testing.T) {
	t.Run("unit state", func(t *testing.T) {
		for _, state := range []string{"active", "activating", "deactivating", "reloading", ""} {
			m := newMigRun(t)
			m.write("a", 0o644)
			m.state = state
			m.wantRefused(state, "stop it first")
		}
		for _, state := range []string{"inactive", "failed"} {
			m := newMigRun(t)
			m.state = state
			if err := m.run(true); err != nil {
				t.Fatalf("%s: %v", state, err)
			}
		}
		m := newMigRun(t)
		d := m.deps()
		d.unitState = func() (string, error) { return "", errors.New("no bus") }
		if err := runMigrateState(config{StateDir: m.dir}, true, d, &m.out); err == nil {
			t.Fatal("an unreadable unit state was accepted")
		}
	})
	t.Run("a process of the runner uid", func(t *testing.T) {
		for name, status := range map[string]string{
			"real":      "Name:\tx\nUid:\tUID\t0\t0\t0\n",
			"effective": "Name:\tx\nUid:\t0\tUID\t0\t0\n",
			"saved":     "Name:\tx\nUid:\t0\t0\tUID\t0\n",
			"fs":        "Name:\tx\nUid:\t0\t0\t0\tUID\n",
		} {
			m := newMigRun(t)
			m.write("a", 0o644)
			os.MkdirAll(filepath.Join(m.procDir, "4321"), 0o755)
			os.WriteFile(filepath.Join(m.procDir, "4321", "status"), []byte(strings.ReplaceAll(status, "UID", fmt.Sprint(m.uid))), 0o644)
			m.wantRefused(name, "runs as uid")
		}
		// Other users' processes, and non-process entries, do not block.
		m := newMigRun(t)
		os.MkdirAll(filepath.Join(m.procDir, "1"), 0o755)
		os.WriteFile(filepath.Join(m.procDir, "1", "status"), []byte("Uid:\t0\t0\t0\t0\n"), 0o644)
		os.MkdirAll(filepath.Join(m.procDir, "self"), 0o755)
		if err := m.run(true); err != nil {
			t.Fatal(err)
		}
		// A process whose status cannot be read is not guessed at.
		os.MkdirAll(filepath.Join(m.procDir, "7", "status"), 0o755)
		if err := m.run(true); err == nil || !strings.Contains(err.Error(), "cannot read the status") {
			t.Fatalf("%v", err)
		}
	})
	t.Run("state lock held", func(t *testing.T) {
		m := newMigRun(t)
		lock := m.write("runner.lock", 0o600)
		f, err := os.Open(lock)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		m.wantRefused("lock", "runner.lock is held")
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		if err := m.run(true); err != nil {
			t.Fatal(err)
		}
	})
}

func TestMigrateStateRefusesTheWrongSetup(t *testing.T) {
	m := newMigRun(t)
	m.parents = errors.New("expected root-owned directories")
	m.wantRefused("parents", "check runner state directory")
	m.parents = nil
	m.uid = 0 // no runner user
	if err := m.run(true); err == nil || !strings.Contains(err.Error(), "--to-user needs") {
		t.Fatalf("%v", err)
	}
	// --to-root works without the user (it was deleted): nothing to scan for, root is the target.
	if err := m.run(false); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "relative", "/a/../b", "/"} {
		if err := runMigrateState(config{StateDir: bad}, false, m.deps(), &m.out); err == nil {
			t.Fatalf("state_dir %q accepted", bad)
		}
	}
}

// Only the tree below state_dir is named: no call mentions a path outside it.
func TestMigrateStateTouchesOnlyTheStateDirectory(t *testing.T) {
	m := newMigRun(t)
	m.write("a/b/c", 0o644)
	put(t, filepath.Join(m.outside, "o"), "o")
	before := owner(t, filepath.Join(m.outside, "o"))
	if err := m.run(true); err != nil {
		t.Fatal(err)
	}
	for _, c := range m.chowns {
		if strings.Contains(c, "outside") || strings.Contains(c, "..") || strings.HasPrefix(c, "/") {
			t.Fatalf("chown call %q", c)
		}
	}
	if mode(t, filepath.Join(m.outside, "o")) != 0o644 || owner(t, filepath.Join(m.outside, "o")) != before || mode(t, m.outside) != 0o755 {
		t.Fatal("outside the state directory changed")
	}
}

func TestRunCLIMigrateStateFlags(t *testing.T) {
	for _, args := range [][]string{{"migrate-state"}, {"migrate-state", "--to-user", "--to-root"}} {
		old := geteuidFn
		geteuidFn = func() int { return 0 }
		err := runCLI(t.Context(), args, nil)
		geteuidFn = old
		if err == nil || !strings.Contains(err.Error(), "exactly one") {
			t.Fatalf("%v: %v", args, err)
		}
	}
	// Not root and not the runner: refused before anything is read.
	old := geteuidFn
	geteuidFn = func() int { return 4321 }
	err := runCLI(t.Context(), []string{"migrate-state", "--to-user"}, nil)
	geteuidFn = old
	if err == nil {
		t.Fatal("a non-root caller ran migrate-state")
	}
	if err := checkCaller(1234, "migrate-state", false, runnerIdentity{uid: 1234, ok: true}, nil); err == nil {
		t.Fatal("the runner user ran migrate-state")
	}
}

// testACL builds the xattr value of an access ACL that names uid 12345 (a user entry makes it an extended ACL).
func testACL() []byte {
	le := func(v ...uint32) []byte {
		var b []byte
		for _, x := range v {
			b = append(b, byte(x), byte(x>>8), byte(x>>16), byte(x>>24))
		}
		return b
	}
	ent := func(tag, perm, id uint32) []byte { return le(tag|perm<<16, id) }
	acl := le(2)
	for _, e := range [][]byte{ent(1, 7, 0xffffffff), ent(2, 4, 12345), ent(4, 0, 0xffffffff), ent(0x10, 4, 0xffffffff), ent(0x20, 0, 0xffffffff)} {
		acl = append(acl, e...)
	}
	return acl
}

func hasXattr(p, attr string) bool {
	_, err := syscall.Getxattr(p, attr, nil)
	return err == nil
}

// setACL sets an ACL or skips the test where the filesystem has none.
func setACL(t *testing.T, p, attr string) {
	t.Helper()
	if err := syscall.Setxattr(p, attr, testACL(), 0); err != nil {
		t.Skip("no POSIX ACL support here: ", err)
	}
}

// A writable file or directory is repaired, not refused, and the output names each repair.
func TestMigrateStateRepairsWritableEntries(t *testing.T) {
	m := newMigRun(t)
	os.Chmod(m.write("fo", 0o644), 0o666)
	os.Chmod(m.write("fg", 0o644), 0o664)
	m.write("d/f", 0o600)
	os.Chmod(filepath.Join(m.dir, "d"), 0o777)
	if err := m.run(true); err != nil {
		t.Fatalf("%v\n%s", err, m.out.String())
	}
	for rel, want := range map[string]os.FileMode{"fo": 0o600, "fg": 0o600, "d": 0o700, "d/f": 0o600} {
		if got := mode(t, filepath.Join(m.dir, rel)); got != want {
			t.Fatalf("%s mode %o, want %o", rel, got, want)
		}
	}
	out := m.out.String()
	for _, want := range []string{"repaired fo: chmod 0666 -> 0600 (was writable", "repaired fg: chmod 0664 -> 0600", "repaired d: chmod 0777 -> 0700", "repaired 3 group- or other-writable"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
}

// Access and default ACLs are removed (the default one only exists on a directory).
func TestMigrateStateRepairsACLs(t *testing.T) {
	m := newMigRun(t)
	f := m.write("d/f", 0o640)
	d := filepath.Join(m.dir, "d")
	setACL(t, f, "system.posix_acl_access")
	setACL(t, d, "system.posix_acl_access")
	setACL(t, d, "system.posix_acl_default")
	if err := m.run(true); err != nil {
		t.Fatalf("%v\n%s", err, m.out.String())
	}
	for _, p := range []string{f, d} {
		if hasXattr(p, "system.posix_acl_access") || hasXattr(p, "system.posix_acl_default") {
			t.Fatalf("%s still has an ACL", p)
		}
	}
	if got := mode(t, f); got != 0o600 {
		t.Fatalf("file mode %o", got)
	}
	out := m.out.String()
	for _, want := range []string{"repaired d/f: removed the POSIX ACL (system.posix_acl_access)", "repaired d: removed the POSIX ACL (system.posix_acl_default)", "3 POSIX ACL(s)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
	// Idempotent.
	m.uid, m.gid = uint32(os.Getuid()), uint32(os.Getgid())
	m.run(true)
	if err := m.run(true); err != nil || !strings.Contains(m.out.String(), "nothing to change") {
		t.Fatalf("%v\n%s", err, m.out.String())
	}
}

// A second run after a repair changes nothing and calls nothing.
func TestMigrateStateRepairIsIdempotent(t *testing.T) {
	m := newMigRun(t)
	m.uid, m.gid = uint32(os.Getuid()), uint32(os.Getgid())
	os.Chmod(m.write("f", 0o644), 0o666)
	os.Chmod(m.write("d/g", 0o644), 0o666)
	os.Chmod(filepath.Join(m.dir, "d"), 0o775)
	if err := m.run(true); err != nil {
		t.Fatal(err)
	}
	if err := m.run(true); err != nil {
		t.Fatal(err)
	}
	if out := m.out.String(); !strings.Contains(out, "nothing to change") || strings.Contains(out, "repaired") {
		t.Fatalf("second run:\n%s", out)
	}
}

// The repair acts on the opened descriptor. An entry swapped for a symlink before it is opened is refused and the
// link's target is untouched; one renamed away and replaced after it is opened is repaired by inode, and the
// replacement keeps its mode and ACL.
func TestMigrateStateRepairsTheDescriptorNotThePath(t *testing.T) {
	t.Run("swapped before opening", func(t *testing.T) {
		m := newMigRun(t)
		m.write("victim", 0o600)
		target := filepath.Join(m.outside, "target")
		put(t, target, "t")
		os.Chmod(target, 0o666)
		d := m.deps()
		d.afterProbe = func(_ *os.File, n string) {
			if n == "victim" {
				os.Remove(filepath.Join(m.dir, n))
				os.Symlink(target, filepath.Join(m.dir, n))
			}
		}
		if err := runMigrateState(config{StateDir: m.dir}, true, d, &m.out); err == nil {
			t.Fatal("swap accepted")
		}
		if got := mode(t, target); got != 0o666 {
			t.Fatalf("the link target was changed to %o", got)
		}
	})
	t.Run("replaced after opening", func(t *testing.T) {
		m := newMigRun(t)
		orig := m.write("victim", 0o666)
		os.Chmod(orig, 0o666)
		setACL(t, orig, "system.posix_acl_access")
		moved := filepath.Join(m.outside, "moved")
		decoy := filepath.Join(m.outside, "decoy")
		put(t, decoy, "d")
		os.Chmod(decoy, 0o666)
		setACL(t, decoy, "system.posix_acl_access")
		decoyMode := mode(t, decoy)
		d := m.deps()
		opens := 0
		d.afterOpen = func(_ *os.File, n string) {
			if n != "victim" {
				return
			}
			// the first open is the check pass; the swap comes in the pass that repairs
			if opens++; opens == 2 {
				os.Rename(orig, moved)
				os.Rename(decoy, orig)
			}
		}
		if err := runMigrateState(config{StateDir: m.dir}, true, d, &m.out); err != nil {
			t.Fatalf("%v\n%s", err, m.out.String())
		}
		if got := mode(t, moved); got != 0o600 || hasXattr(moved, "system.posix_acl_access") {
			t.Fatalf("the opened inode: mode %o, acl %v", got, hasXattr(moved, "system.posix_acl_access"))
		}
		if got := mode(t, orig); got != decoyMode || !hasXattr(orig, "system.posix_acl_access") {
			t.Fatalf("the replacement was touched: mode %o, acl %v", got, hasXattr(orig, "system.posix_acl_access"))
		}
	})
}

// A directory's owner and mode change before it is listed (and so before anything below it is read): when the listing
// of the repairing pass starts, the directory already has its new mode, ACL state and owner.
func TestMigrateStateFixesADirectoryBeforeListingIt(t *testing.T) {
	m := newMigRun(t)
	m.write("d/f", 0o600)
	dir := filepath.Join(m.dir, "d")
	os.Chmod(dir, 0o777)
	var modes []os.FileMode
	var chowned []bool
	d := m.deps()
	d.beforeList = func(f *os.File, rel string) {
		if rel != "d" {
			return
		}
		var st syscall.Stat_t
		syscall.Fstat(int(f.Fd()), &st)
		modes = append(modes, os.FileMode(st.Mode&0o7777))
		chowned = append(chowned, strings.Contains(strings.Join(m.chowns, " "), "d="))
	}
	m.chowns = nil
	if err := runMigrateState(config{StateDir: m.dir}, true, d, &m.out); err != nil {
		t.Fatal(err)
	}
	// Two listings: the check pass sees the directory as found, the repairing pass sees it repaired.
	if len(modes) != 2 || modes[0] != 0o777 || modes[1] != 0o700 || chowned[0] || !chowned[1] {
		t.Fatalf("directory state at its two listings: modes %o, chowned %v", modes, chowned)
	}
}

// The top directory is compared again before the repairing pass.
func TestMigrateStateRefusesATopDirectoryReplacedBetweenPasses(t *testing.T) {
	m := newMigRun(t)
	m.write("f", 0o666)
	d := m.deps()
	d.betweenPasses = func() {
		os.Rename(m.dir, m.dir+".old")
		os.Mkdir(m.dir, 0o700)
	}
	err := runMigrateState(config{StateDir: m.dir}, true, d, &m.out)
	if err == nil || !strings.Contains(err.Error(), "was replaced while it was examined") {
		t.Fatalf("%v", err)
	}
	if got := mode(t, filepath.Join(m.dir+".old", "f")); got != 0o666 {
		t.Fatalf("the old tree was changed: %o", got)
	}
}

// The setup check runs while the runner may run, so it still refuses, and names migrate-state.
func TestCheckTreeOwnedByRefusesWritableAndACLEntries(t *testing.T) {
	uid := uint32(os.Getuid())
	for name, build := range map[string]func(m *migRun){
		"file writable by others": func(m *migRun) { os.Chmod(m.write("f", 0o644), 0o666) },
		"file writable by group":  func(m *migRun) { os.Chmod(m.write("f", 0o644), 0o664) },
		"directory writable":      func(m *migRun) { m.write("d/f", 0o600); os.Chmod(filepath.Join(m.dir, "d"), 0o775) },
		"access ACL":              func(m *migRun) { setACL(t, m.write("f", 0o640), "system.posix_acl_access") },
		"default ACL": func(m *migRun) {
			m.write("d/f", 0o600)
			setACL(t, filepath.Join(m.dir, "d"), "system.posix_acl_default")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMigRun(t)
			build(m)
			err := checkTreeOwnedBy(m.dir, uid)
			if err == nil || !strings.Contains(err.Error(), "refused") || !strings.Contains(err.Error(), "migrate-state --to-user") || !strings.Contains(err.Error(), "stop the runner") {
				t.Fatalf("%v", err)
			}
		})
	}
}

func TestMigrateStateRefusesATopDirectoryItDoesNotExpect(t *testing.T) {
	m := newMigRun(t)
	os.Chmod(m.dir, 0o755)
	m.wantRefused("mode", "not 0700")
	os.Chmod(m.dir, 0o700)
	// The real rule: the test user is neither root nor the runner user.
	d := m.deps()
	d.ownerOK = rootOrRunner
	if err := runMigrateState(config{StateDir: m.dir}, true, d, &m.out); err == nil || !strings.Contains(err.Error(), "neither root nor") {
		t.Fatalf("%v", err)
	}
}

// Everything that locks the tree down comes before the first listing: with a refusal condition and a planted symlink,
// the refusal is the lock-down's, never the symlink's.
func TestMigrateStateLocksDownBeforeListing(t *testing.T) {
	plant := func(m *migRun) { os.Symlink(m.outside, filepath.Join(m.dir, "x")) }
	t.Run("unit active", func(t *testing.T) {
		m := newMigRun(t)
		plant(m)
		m.state = "active"
		m.wantRefused("unit", "stop it first")
	})
	t.Run("runner process", func(t *testing.T) {
		m := newMigRun(t)
		plant(m)
		os.MkdirAll(filepath.Join(m.procDir, "9"), 0o755)
		os.WriteFile(filepath.Join(m.procDir, "9", "status"), []byte(fmt.Sprintf("Uid:\t%d\t0\t0\t0\n", m.uid)), 0o644)
		m.wantRefused("process", "runs as uid")
	})
	t.Run("lock held", func(t *testing.T) {
		m := newMigRun(t)
		plant(m)
		f, _ := os.OpenFile(filepath.Join(m.dir, "runner.lock"), os.O_CREATE|os.O_RDWR, 0o600)
		defer f.Close()
		syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		m.wantRefused("lock", "runner.lock is held")
	})
	t.Run("top directory", func(t *testing.T) {
		m := newMigRun(t)
		plant(m)
		os.Chmod(m.dir, 0o755)
		m.wantRefused("mode", "not 0700")
	})
}

// With the runner user gone (a --to-root run), the owner of the top directory is the uid whose processes must be absent.
func TestMigrateStateScansTheOwnerOfTheDirectoryWhenTheUserIsGone(t *testing.T) {
	m := newMigRun(t)
	m.uid = 0 // lookup finds nobody
	os.Symlink(m.outside, filepath.Join(m.dir, "x"))
	os.MkdirAll(filepath.Join(m.procDir, "9"), 0o755)
	os.WriteFile(filepath.Join(m.procDir, "9", "status"), []byte(fmt.Sprintf("Uid:\t0\t%d\t0\t0\n", os.Getuid())), 0o644)
	if err := m.run(false); err == nil || !strings.Contains(err.Error(), "runs as uid") {
		t.Fatalf("%v", err)
	}
}

// runner.lock stays held for the whole migration, not only during the check.
func TestMigrateStateHoldsTheLockWhileItChanges(t *testing.T) {
	m := newMigRun(t)
	m.write("runner.lock", 0o600)
	m.write("a", 0o644)
	var lockErr error
	probed := false
	d := m.deps()
	inner := d.chown
	d.chown = func(f *os.File, rel string, uid, gid uint32) error {
		if !probed {
			probed = true
			other, err := os.Open(filepath.Join(m.dir, "runner.lock"))
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			lockErr = syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		}
		return inner(f, rel, uid, gid)
	}
	if err := runMigrateState(config{StateDir: m.dir}, true, d, &m.out); err != nil {
		t.Fatal(err)
	}
	if !probed || !errors.Is(lockErr, syscall.EWOULDBLOCK) {
		t.Fatalf("probed %v, lock attempt during the change: %v", probed, lockErr)
	}
}

// An entry swapped between its examination and its opening is refused (inode and type are compared).
func TestMigrateStateChecksTheInodeAfterOpening(t *testing.T) {
	for name, swap := range map[string]func(dir, name string){
		"another file of the same type": func(dir, name string) {
			os.WriteFile(filepath.Join(dir, name+".new"), []byte("n"), 0o600)
			os.Rename(filepath.Join(dir, name+".new"), filepath.Join(dir, name))
		},
		"a symlink": func(dir, name string) {
			os.Remove(filepath.Join(dir, name))
			os.Symlink("/etc/passwd", filepath.Join(dir, name))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMigRun(t)
			m.write("victim", 0o600)
			d := m.deps()
			d.afterProbe = func(dir *os.File, n string) {
				if n == "victim" {
					swap(m.dir, n)
				}
			}
			err := runMigrateState(config{StateDir: m.dir}, true, d, &m.out)
			if err == nil || !strings.Contains(err.Error(), "while it was examined") && !strings.Contains(err.Error(), "after it was examined") {
				t.Fatalf("%v", err)
			}
			if len(m.chowns) != 0 {
				t.Fatalf("chown calls %v", m.chowns)
			}
		})
	}
}
