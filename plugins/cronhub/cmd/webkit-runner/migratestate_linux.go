package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
)

// `webkit-runner migrate-state --to-user|--to-root [--config PATH]` (runner-privilege.md 3.5, sub-PR 3C): hand the state
// directory of the runner to the runner user, or back to root. It is the only root process that writes into a tree the
// runner user owns, so it is built for a hostile tree:
//
//   - nothing of the runner user may be alive (no process with its uid, the unit not active, the state lock free), so the
//     tree cannot change while it is walked;
//   - the walk starts from a descriptor of the state directory and goes down with openat(O_NOFOLLOW); a symlink, a FIFO, a
//     socket or a device is refused, never followed or opened for I/O, and so is a regular file with more than one link
//     (a hard link to a file outside the tree would hand that file over) or with a setuid or setgid bit;
//   - ownership and mode change on the opened descriptor (fchown, fchmod), never on a path;
//   - a group- or other-writable entry and a POSIX ACL (system.posix_acl_access, system.posix_acl_default) are not
//     refused: the check pass records them and the second pass, under the held lock with no live owner-uid process,
//     clears them on the descriptor (fchmod to 0700/0600, removexattr through /proc/self/fd/N), printing each repair.
//     `setup --runner-user` (checkTreeOwnedBy) runs while the runner may run and so still refuses them, with a hint;
//   - a first pass only checks, so a refusal changes nothing; the second pass changes what is not already right.
//
// It also serves the default directory (OQ3): as a repair tool when the unit is inactive.

// oPath is O_PATH (the same value on amd64 and arm64; the syscall package does not export it).
const oPath = 0o10000000

const (
	migrateDirMode  os.FileMode = 0o700
	migrateFileMode os.FileMode = 0o600
)

type migrateDeps struct {
	procDir   string
	lookupID  func() (runnerIdentity, error)
	unitState func() (string, error) // ActiveState of the runner unit
	parentsOK func(dir string) error // every ancestor of the state directory is trusted
	chown     func(f *os.File, rel string, uid, gid uint32) error
	// ownerOK says who may own the top directory: root or the runner user.
	ownerOK func(uid uint32, id runnerIdentity) bool
	// afterProbe is a test hook, run between the examination of an entry and its opening.
	afterProbe func(dir *os.File, name string)
	// afterOpen is a test hook, run after an entry is opened and compared with its examination, before it is repaired.
	afterOpen func(dir *os.File, name string)
	// betweenPasses is a test hook, run after the check pass and before the pass that repairs.
	betweenPasses func()
	// beforeList is a test hook, run just before a directory is listed.
	beforeList func(dir *os.File, rel string)
}

func rootOrRunner(uid uint32, id runnerIdentity) bool { return uid == 0 || (id.ok && uid == id.uid) }

func realMigrateDeps() migrateDeps {
	return migrateDeps{
		procDir:  "/proc",
		lookupID: func() (runnerIdentity, error) { return lookupRunnerIdentity(readPasswdFn) },
		unitState: func() (string, error) {
			v, err := execSystemctlShow("ActiveState", runnerUnit)
			return strings.TrimSpace(v), err
		},
		parentsOK: trustedParents,
		chown:     func(f *os.File, _ string, uid, gid uint32) error { return f.Chown(int(uid), int(gid)) },
		ownerOK:   rootOrRunner,
	}
}

// runMigrateState is the command. It prints each change it makes.
func runMigrateState(cfg config, toUser bool, d migrateDeps, out io.Writer) error {
	id, err := d.lookupID()
	if err != nil {
		return err
	}
	var uid, gid uint32
	if toUser {
		if !id.ok || id.uid == 0 {
			return fmt.Errorf("--to-user needs the %s user (a non-zero uid in /etc/passwd); it is created by the package or by the operator", runnerUserName)
		}
		uid, gid = id.uid, id.gid
	}
	dir := cfg.StateDir
	if dir == "" || !strings.HasPrefix(dir, "/") || path.Clean(dir) != dir || dir == "/" {
		return fmt.Errorf("state_dir %q must be an absolute clean path", dir)
	}
	if err := d.parentsOK(dir); err != nil {
		return fmt.Errorf("check runner state directory: %w", err)
	}
	state, err := d.unitState()
	if err != nil {
		return fmt.Errorf("cannot read the state of %s: %w", runnerUnit, err)
	}
	if state != "inactive" && state != "failed" {
		return fmt.Errorf("%s is %q: stop it first (after a drain); the tree must not change while it is migrated", runnerUnit, state)
	}
	// Everything that locks the tree down comes before anything is listed. The top directory is only opened and
	// examined (never read) until the unit is inactive, no process of the owner's uid exists and the lock is held.
	first, top, err := openStateRoot(dir)
	if err != nil {
		return err
	}
	defer first.Close()
	if !d.ownerOK(top.Uid, id) {
		return fmt.Errorf("the state directory %s is owned by uid %d, neither root nor the %s user: refused", dir, top.Uid, runnerUserName)
	}
	if perm := top.Mode & 0o7777; perm != 0o700 {
		return fmt.Errorf("the state directory %s has mode %04o, not 0700: refused (a process of another user could have it open or enter it)", dir, perm)
	}
	// The uid whose processes must be gone: the runner user, or when it no longer exists, whoever owns the directory.
	scan := uint32(0)
	switch {
	case id.ok && id.uid != 0:
		scan = id.uid
	case top.Uid != 0:
		scan = top.Uid
	}
	if scan != 0 {
		if err := noRunnerProcess(d.procDir, scan); err != nil {
			return err
		}
	}
	lock, err := stateLockFree(first) // held until this function returns
	if err != nil {
		return err
	}
	defer lock()
	m := &migrator{d: d, uid: uid, gid: gid, dev: uint64(top.Dev), out: out}
	for _, apply := range []bool{false, true} { // pass 1 only checks, so a refusal changes nothing
		if apply && d.betweenPasses != nil {
			d.betweenPasses()
		}
		root, st, err := openStateRoot(dir)
		if err != nil {
			return err
		}
		if st.Ino != top.Ino || st.Dev != top.Dev {
			root.Close()
			return fmt.Errorf("the state directory %s was replaced while it was examined: refused", dir)
		}
		m.apply = apply
		err = m.visit(root, ".", &st)
		root.Close()
		if err != nil && !apply {
			return fmt.Errorf("%w: nothing was changed", err)
		}
		if err != nil {
			return err
		}
	}
	if m.changed == 0 {
		fmt.Fprintf(out, "%s already belongs to uid %d gid %d with the expected modes: nothing to change\n", dir, uid, gid)
	} else {
		fmt.Fprintf(out, "migrate-state: %d change(s) under %s (owner uid %d gid %d, directories 0700, files 0600); repaired %d group- or other-writable entr(ies) and %d POSIX ACL(s)\n", m.changed, dir, uid, gid, m.writableFixed, m.aclsFixed)
	}
	return nil
}

// openStateRoot opens the state directory itself: a directory, never a link.
func openStateRoot(dir string) (*os.File, syscall.Stat_t, error) {
	var st syscall.Stat_t
	fd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, st, fmt.Errorf("open the state directory %s (it must be a directory, not a link): %w", dir, err)
	}
	if err := syscall.Fstat(fd, &st); err != nil {
		syscall.Close(fd)
		return nil, st, err
	}
	return os.NewFile(uintptr(fd), dir), st, nil
}

// noRunnerProcess refuses when any process holds the uid (real, effective, saved or filesystem id). A /proc entry that
// cannot be read is a refusal too.
func noRunnerProcess(procDir string, uid uint32) error {
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return fmt.Errorf("cannot scan %s for processes of uid %d: %w", procDir, uid, err)
	}
	for _, e := range entries {
		if _, err := strconv.ParseUint(e.Name(), 10, 32); err != nil {
			continue
		}
		data, err := os.ReadFile(path.Join(procDir, e.Name(), "status"))
		if errors.Is(err, os.ErrNotExist) {
			continue // exited meanwhile
		}
		if err != nil {
			return fmt.Errorf("cannot read the status of process %s: %w", e.Name(), err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			rest, ok := strings.CutPrefix(line, "Uid:")
			if !ok {
				continue
			}
			for _, f := range strings.Fields(rest) {
				if n, err := strconv.ParseUint(f, 10, 32); err == nil && uint32(n) == uid {
					return fmt.Errorf("process %s runs as uid %d (the %s user): stop everything of that user first", e.Name(), uid, runnerUserName)
				}
			}
		}
	}
	return nil
}

// stateLockFree refuses while another process holds runner.lock (an old runner, a drain probe, an enroll) and otherwise
// holds the lock itself until the returned function is called.
func stateLockFree(dir *os.File) (release func(), err error) {
	fd, err := syscall.Openat(int(dir.Fd()), "runner.lock", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if errors.Is(err, syscall.ENOENT) {
		return func() {}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open runner.lock (a link or a special file is refused): %w", err)
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		syscall.Close(fd)
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("runner.lock is held: a runner, enroll or drain still uses this state directory")
		}
		return nil, fmt.Errorf("lock runner.lock: %w", err)
	}
	return func() { syscall.Close(fd) }, nil
}

// checkTreeOwnedBy is the check pass of migrate-state with an expected owner, for `setup --runner-user`: every entry
// of the tree below dir is walked from a descriptor (openat with O_NOFOLLOW, O_NONBLOCK), so nothing the runner user
// planted (a symlink, a FIFO, a device) is followed or opened for I/O by this root process, and each must belong to uid.
// The runner may be running: a name that vanishes or is replaced meanwhile is skipped.
func checkTreeOwnedBy(dir string, uid uint32) error {
	root, st, err := openStateRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	m := &migrator{uid: uid, dev: uint64(st.Dev), requireOwner: true, out: io.Discard}
	return m.visit(root, ".", &st)
}

type migrator struct {
	d     migrateDeps
	uid   uint32
	gid   uint32
	dev   uint64
	apply bool
	// requireOwner (check pass only, a running runner allowed): every entry must belong to uid.
	requireOwner bool
	changed      int
	// repaired entries, for the summary line
	writableFixed int
	aclsFixed     int
	out           io.Writer
}

// visit checks one opened directory and its entries; with apply it also fixes owner and mode. f stays open.
func (m *migrator) visit(f *os.File, rel string, st *syscall.Stat_t) error {
	acls, err := m.inspect(f, rel, st)
	if err != nil {
		return err
	}
	// The owner and the mode of a directory change before it is listed, so that nothing is read through a mode or an
	// ACL a third party could have used.
	if err := m.fix(f, rel, st, migrateDirMode, acls); err != nil {
		return err
	}
	if m.d.beforeList != nil {
		m.d.beforeList(f, rel)
	}
	names, err := f.Readdirnames(-1)
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	for _, name := range names {
		child := path.Join(rel, name)
		if rel == "." {
			child = name
		}
		if err := m.entry(f, name, child); err != nil {
			return err
		}
	}
	return nil
}

func (m *migrator) entry(dir *os.File, name, rel string) error {
	dfd := int(dir.Fd())
	// O_PATH|O_NOFOLLOW names the entry itself, even a symlink or a FIFO, without opening it for I/O.
	pfd, err := syscall.Openat(dfd, name, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil && m.requireOwner && errors.Is(err, syscall.ENOENT) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	var probe syscall.Stat_t
	err = syscall.Fstat(pfd, &probe)
	syscall.Close(pfd)
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	if m.d.afterProbe != nil {
		m.d.afterProbe(dir, name)
	}
	flags := syscall.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK | syscall.O_CLOEXEC
	mode := migrateFileMode
	switch probe.Mode & syscall.S_IFMT {
	case syscall.S_IFDIR:
		flags |= syscall.O_DIRECTORY
		mode = migrateDirMode
	case syscall.S_IFREG:
	case syscall.S_IFLNK:
		return fmt.Errorf("%s is a symbolic link: refused, links are never followed (remove it)", rel)
	default:
		return fmt.Errorf("%s is not a regular file or directory (FIFO, socket or device): refused", rel)
	}
	fd, err := syscall.Openat(dfd, name, flags, 0)
	if err != nil && m.requireOwner && (errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ELOOP)) {
		return nil // a running runner replaced it; whatever it is now, nothing here opens it
	}
	if err != nil {
		return fmt.Errorf("%s: %w (it changed after it was examined?)", rel, err)
	}
	f := os.NewFile(uintptr(fd), rel)
	defer f.Close()
	if m.d.afterOpen != nil {
		m.d.afterOpen(dir, name)
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	if st.Ino != probe.Ino || st.Dev != probe.Dev || st.Mode&syscall.S_IFMT != probe.Mode&syscall.S_IFMT {
		if m.requireOwner {
			return nil
		}
		return fmt.Errorf("%s changed while it was examined: refused", rel)
	}
	if uint64(st.Dev) != m.dev {
		return fmt.Errorf("%s is on another filesystem than the state directory (a mount point): refused", rel)
	}
	if mode == migrateDirMode {
		return m.visit(f, rel, &st)
	}
	if st.Nlink > 1 {
		return fmt.Errorf("%s has %d hard links: refused, because changing its owner would also hand over the other names", rel, st.Nlink)
	}
	if st.Mode&(syscall.S_ISUID|syscall.S_ISGID) != 0 {
		return fmt.Errorf("%s has a setuid or setgid bit: refused (a state directory holds no such file)", rel)
	}
	acls, err := m.inspect(f, rel, &st)
	if err != nil {
		return err
	}
	return m.fix(f, rel, &st, mode, acls)
}

// writableRepairHint names the fix for a refusal of the setup check (the runner may be running there).
const writableRepairHint = "stop the runner, then run `webkit-runner migrate-state --to-user`, which clears it on the opened entry"

var aclAttrs = []string{"system.posix_acl_access", "system.posix_acl_default"}

// inspect examines one opened entry. It returns the POSIX ACL attributes the entry carries. In a check with an expected
// owner (setup --runner-user, a runner that may be running) the owner must match and a writable bit or an ACL is an
// error that names migrate-state. Otherwise they are recorded, not refused: fix clears them in the second pass.
func (m *migrator) inspect(f *os.File, rel string, st *syscall.Stat_t) ([]string, error) {
	if m.requireOwner && st.Uid != m.uid {
		return nil, fmt.Errorf("%s is owned by uid %d, not by the %s user (uid %d): %s", rel, st.Uid, runnerUserName, m.uid, migrateStateHint)
	}
	if m.requireOwner && st.Mode&0o022 != 0 {
		return nil, fmt.Errorf("%s is writable by its group or by others (mode %04o): refused: %s", rel, st.Mode&0o7777, writableRepairHint)
	}
	var found []string
	for _, attr := range aclAttrs {
		_, err := syscall.Getxattr(fmt.Sprintf("/proc/self/fd/%d", f.Fd()), attr, nil)
		switch {
		case err == nil:
			if m.requireOwner {
				return nil, fmt.Errorf("%s has a POSIX ACL (%s): refused: %s", rel, attr, writableRepairHint)
			}
			found = append(found, attr)
		case errors.Is(err, syscall.ENODATA), errors.Is(err, syscall.ENOTSUP), errors.Is(err, syscall.ENOSYS):
		default:
			return nil, fmt.Errorf("%s: cannot read %s: %w", rel, attr, err)
		}
	}
	return found, nil
}

// fix makes owner, mode and ACLs right on an opened descriptor (apply only; pass 1 counts nothing).
func (m *migrator) fix(f *os.File, rel string, st *syscall.Stat_t, mode os.FileMode, acls []string) error {
	if !m.apply || m.requireOwner {
		return nil
	}
	if st.Uid != m.uid || st.Gid != m.gid {
		if err := m.d.chown(f, rel, m.uid, m.gid); err != nil {
			return fmt.Errorf("chown %s: %w", rel, err)
		}
		fmt.Fprintf(m.out, "chown %s: %d:%d -> %d:%d\n", rel, st.Uid, st.Gid, m.uid, m.gid)
		m.changed++
	}
	// ACLs go first (an access ACL's mask lives in the group bits), through the descriptor's own /proc link, which names
	// the inode that was opened and checked, whatever the path means by now.
	for _, attr := range acls {
		if err := syscall.Removexattr(fmt.Sprintf("/proc/self/fd/%d", f.Fd()), attr); err != nil && !errors.Is(err, syscall.ENODATA) {
			return fmt.Errorf("remove %s of %s: %w", attr, rel, err)
		}
		fmt.Fprintf(m.out, "repaired %s: removed the POSIX ACL (%s)\n", rel, attr)
		m.changed++
		m.aclsFixed++
	}
	cur := os.FileMode(st.Mode & 0o7777)
	if len(acls) > 0 {
		var now syscall.Stat_t
		if err := syscall.Fstat(int(f.Fd()), &now); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		cur = os.FileMode(now.Mode & 0o7777)
	}
	if cur != mode {
		if err := f.Chmod(mode); err != nil {
			return fmt.Errorf("chmod %s: %w", rel, err)
		}
		if cur&0o022 != 0 {
			fmt.Fprintf(m.out, "repaired %s: chmod %04o -> %04o (was writable by its group or by others)\n", rel, uint32(cur), uint32(mode))
			m.writableFixed++
		} else {
			fmt.Fprintf(m.out, "chmod %s: %04o -> %04o\n", rel, uint32(cur), uint32(mode))
		}
		m.changed++
	}
	return nil
}
