package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// Phase 3 (runner-privilege.md 2.3, 3.5): the state directory belongs to the runner user, resolved by name from
// /etc/passwd. Nothing here changes a host where that user does not exist: the identity is then not ok, the owner is
// root and every check is the one of Phase 1/2.

// asOwnerFlag is the hidden flag of the re-exec'd child of enroll and drain (execAsStateOwner). It is valid only when
// the process runs as the runner user.
const asOwnerFlag = "as-owner"

// migrateStateHint names the command that fixes a state directory with the wrong owner (sub-PR 3C provides it).
const migrateStateHint = "run `webkit-runner migrate-state --to-user` (or `--to-root` to go back) with the runner stopped"

type runnerIdentity struct {
	uid, gid uint32
	ok       bool
}

// lookupRunnerIdentity resolves runnerUserName from /etc/passwd (never from the euid). No entry is not an error: ok is
// false. More than one entry is ambiguous and an error.
func lookupRunnerIdentity(readFile func(string) ([]byte, error)) (runnerIdentity, error) {
	data, err := readFile("/etc/passwd")
	if err != nil {
		return runnerIdentity{}, fmt.Errorf("resolve the %s user: %w", runnerUserName, err)
	}
	uids, gids := passwdByName(data, runnerUserName)
	switch len(uids) {
	case 0:
		return runnerIdentity{}, nil
	case 1:
		return runnerIdentity{uid: uids[0], gid: gids[0], ok: true}, nil
	}
	return runnerIdentity{}, fmt.Errorf("/etc/passwd has %d entries named %s", len(uids), runnerUserName)
}

// checkCaller decides who may run a subcommand. Root runs everything except the hidden --as-owner. The runner user runs
// `run`, and `enroll` and `drain` only as the re-exec'd child of a root parent. Anyone else is refused with the message
// of Phase 1/2.
func checkCaller(euid uint32, cmd string, asOwner bool, id runnerIdentity, idErr error) error {
	if euid == 0 {
		if asOwner {
			return fmt.Errorf("--%s is valid only when running as the %s user", asOwnerFlag, runnerUserName)
		}
		return nil
	}
	if idErr != nil {
		return idErr
	}
	if !id.ok || euid != id.uid {
		return errors.New("runner supervisor requires root to isolate task credentials")
	}
	switch cmd {
	case "run":
		return nil
	case "enroll", "drain", "probe-read":
		if asOwner {
			return nil
		}
		return fmt.Errorf("%s must be started as root (it then continues as the %s user)", cmd, runnerUserName)
	}
	return fmt.Errorf("%s requires root", cmd)
}

// stateOwner is the uid that must own state_dir and the files in it, for this caller.
//
//	caller is the runner user                    -> the runner uid
//	root, run                                    -> 0; a runner-owned directory is refused with the migrate hint
//	root, enroll/drain                           -> the owner of the directory if it is 0 or the runner uid
func stateOwner(euid uint32, cmd string, dirUID uint32, id runnerIdentity) (uint32, error) {
	if euid != 0 {
		if !id.ok || euid != id.uid {
			return 0, errors.New("runner supervisor requires root to isolate task credentials")
		}
		return id.uid, nil
	}
	if dirUID == 0 {
		return 0, nil
	}
	if id.ok && dirUID == id.uid {
		if cmd == "enroll" || cmd == "drain" {
			return id.uid, nil
		}
		return 0, fmt.Errorf("the state directory is owned by the %s user (uid %d) and this process runs as root: %s", runnerUserName, id.uid, migrateStateHint)
	}
	if cmd == "enroll" || cmd == "drain" {
		return 0, fmt.Errorf("the state directory is owned by uid %d, neither root nor the %s user", dirUID, runnerUserName)
	}
	return 0, nil // `run` as root: the Phase 1/2 check reports it
}

// resolveStateAccess decides, for a caller and a command, which uid must own the state directory and whether this root
// process must instead continue as the runner user (enroll and drain on a runner-owned directory): root never writes
// below a directory the runner user owns, since a compromised runner could swap a path for a symlink.
func resolveStateAccess(euid uint32, cmd, stateDir string, id runnerIdentity) (owner uint32, reexec bool, err error) {
	var dirUID uint32
	if euid == 0 && id.ok {
		if info, err := lstatFn(stateDir); err == nil {
			dirUID, _ = ownerOf(info)
		}
	}
	owner, err = stateOwner(euid, cmd, dirUID, id)
	if err != nil {
		return 0, false, err
	}
	if euid == 0 && owner != 0 {
		if err := trustedParents(stateDir); err != nil {
			return 0, false, fmt.Errorf("check runner state directory: %w", err)
		}
		return owner, true, nil
	}
	return owner, false, nil
}

// lstatFn is the file-status seam of the ownership checks (a test fakes the owner).
var lstatFn = os.Lstat

func ownerOf(info os.FileInfo) (uint32, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return st.Uid, true
}

// trustedParents requires every ancestor of path (not path itself) to be a root-owned directory that neither the group
// nor others can write.
func trustedParents(path string) error {
	for {
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
		info, err := lstatFn(path)
		if err != nil {
			return err
		}
		uid, ok := ownerOf(info)
		if !info.IsDir() || !ok || uid != 0 || info.Mode().Perm()&0022 != 0 {
			return errors.New("expected root-owned directories with protected permissions")
		}
	}
}

// trustedStateDir accepts the state directory when its ancestors are trusted and it is itself a directory (not a
// symlink) owned by owner with mode 0700. With owner 0 it is the Phase 1/2 rule.
func trustedStateDir(dir string, owner uint32) error {
	if err := trustedParents(dir); err != nil {
		return err
	}
	info, err := lstatFn(dir)
	if err != nil {
		return err
	}
	uid, ok := ownerOf(info)
	if !info.IsDir() || !ok || uid != owner || info.Mode().Perm() != 0700 {
		return fmt.Errorf("the runner state directory must be a directory owned by uid %d with mode 0700", owner)
	}
	return nil
}

// stateSubdirs are the directories under state_dir that hold runner-written files.
var stateSubdirs = []string{
	"", attemptsDir, rejectedDir, scriptsDir, localDir, filepath.Join(localDir, rejectedDir), filepath.Join(localDir, localSpoolDir),
}

// refuseForeignStateFiles walks the top level of the state directory and its known subdirectories once and refuses any
// entry owned by someone else: such a file (a root-created runner.lock, credentials.json) would fail later with a
// permission error, and systemd's recursive chown skips a tree whose top directory already has the right owner.
func refuseForeignStateFiles(dir string, owner uint32) error {
	for _, sub := range stateSubdirs {
		d := filepath.Join(dir, sub)
		entries, err := os.ReadDir(d)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, e := range entries {
			path := filepath.Join(d, e.Name())
			info, err := lstatFn(path)
			if err != nil {
				return err
			}
			if uid, ok := ownerOf(info); !ok || uid != owner {
				return fmt.Errorf("%s is not owned by the %s user (uid %d): %s, or `chown -R %s: %s`",
					path, runnerUserName, owner, migrateStateHint, runnerUserName, dir)
			}
		}
	}
	return nil
}

// readTrustedFileOwned is readTrustedFile with the owner of the file as a parameter and the directory rule injected.
// private is mode 0600-or-stricter; owner 0 with trustedDirectories is the Phase 1/2 rule.
func readTrustedFileOwned(path string, maxBytes int64, private bool, owner uint32, dirCheck func(string) error) ([]byte, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("expected an absolute clean file path")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	forbidden := os.FileMode(0022)
	if private {
		forbidden = 0077
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&forbidden != 0 || info.Sys().(*syscall.Stat_t).Uid != owner {
		if owner == 0 {
			return nil, errors.New("expected a root-owned regular file with protected permissions")
		}
		return nil, fmt.Errorf("expected a regular file owned by uid %d with protected permissions", owner)
	}
	if err := dirCheck(filepath.Dir(path)); err != nil {
		return nil, err
	}
	return readBounded(file, maxBytes)
}

// stateDirCheck is the directory rule of files inside the state directory for the given owner.
func stateDirCheck(owner uint32) func(string) error {
	if owner == 0 {
		return trustedDirectories
	}
	return func(d string) error { return trustedStateDir(d, owner) }
}

// stateDirOKForSetup is the setup checks' view of the state directory: root-owned as before, or owned by the runner
// user when it exists.
func stateDirOKForSetup(dir string) error {
	rootErr := trustedDirectories(dir)
	if rootErr == nil {
		return nil
	}
	if id, err := lookupRunnerIdentity(readPasswdFn); err == nil && id.ok && trustedStateDir(dir, id.uid) == nil {
		return nil
	}
	return rootErr
}

// exitCodes maps the exit statuses of runCLI to errors; exitStatus and the re-exec share it.
var exitCodes = []struct {
	err  error
	code int
}{
	{errReenrollRequired, exitReenrollRequired},
	{errDrainPending, exitDrainPending},
	{errDrainUnsupported, exitDrainUnsupported},
	{errBusReachableAtStart, exitBusReachableAtStart},
	{errBusReachable, exitBusReachable},
	{errCatalogInProcessWithoutSetuid, exitCatalogModel},
	{errCatalogInProcessUnderSystemd, exitCatalogModel},
	{errSetupInProcessRefusal, exitSetupNeedsLauncherSwitch},
}

// ownerDrainProbe is the drain probe of the setup flips for a runner-owned state directory: the probe runs as the
// runner user (drain --wait --timeout 0), never in this root process, whose reads (ReadFile, ReadDir, Stat) would
// follow a symlink or open a FIFO the runner planted. handled is false when the directory is not runner-owned (the
// caller then probes in process, as before Phase 3).
func ownerDrainProbe(ctx context.Context, stateDir string, out io.Writer) (handled bool, err error) {
	id, idErr := lookupRunnerIdentity(readPasswdFn)
	if idErr != nil || !id.ok {
		return false, nil
	}
	info, lerr := lstatFn(stateDir)
	if lerr != nil {
		return false, nil
	}
	if uid, ok := ownerOf(info); !ok || uid != id.uid {
		return false, nil
	}
	if err := trustedParents(stateDir); err != nil {
		return true, fmt.Errorf("check runner state directory: %w", err)
	}
	args := ownerArgs("drain", defaultConfigPath, true, "0s", false)
	return true, execAsStateOwner(ctx, id, args, nil, out, out)
}

// defaultConfigPath is the configuration path the packaged unit and the operator messages use.
const defaultConfigPath = "/etc/webkit-runner/runner.json"

// sanitizeWriter relays the child's text with control characters removed (the escape sequences of a terminal, C0, DEL
// and C1), keeping newline and tab, so that nothing the runner user prints can drive the terminal of root.
type sanitizeWriter struct {
	w       io.Writer
	pending []byte
}

func (s *sanitizeWriter) Write(p []byte) (int, error) {
	data := append(s.pending, p...)
	s.pending = nil
	var out []byte
	for len(data) > 0 {
		if !utf8.FullRune(data) {
			s.pending = append([]byte{}, data...)
			break
		}
		r, size := utf8.DecodeRune(data)
		data = data[size:]
		switch {
		case r == utf8.RuneError && size == 1:
			out = append(out, '?')
		case r == '\n' || r == '\t':
			out = append(out, byte(r))
		case unicode.IsControl(r):
		default:
			out = utf8.AppendRune(out, r)
		}
	}
	if len(out) > 0 {
		if _, err := s.w.Write(out); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

const (
	sysCloseRange     = 436 // the same number on every architecture
	closeRangeCloexec = 4
	ownerWaitDelay    = 5 * time.Second
)

// markFDsCloexec sets close-on-exec on every descriptor from 3 up, so that nothing root inherited (a log, a socket)
// reaches the child. close_range(3, ~0, CLOSE_RANGE_CLOEXEC) when the kernel has it, else a walk of /proc/self/fd.
func markFDsCloexec() error {
	if _, _, errno := syscall.Syscall(sysCloseRange, 3, ^uintptr(0), closeRangeCloexec); errno == 0 {
		return nil
	}
	return markFDsCloexecFromProc("/proc/self/fd")
}

func markFDsCloexecFromProc(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		fd, err := strconv.Atoi(e.Name())
		if err != nil || fd < 3 {
			continue
		}
		// An error (the descriptor of the directory read itself is already closed) is not one: the rest is marked.
		_, _, _ = syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, syscall.FD_CLOEXEC)
	}
	return nil
}

// buildOwnerCmd is the command execAsStateOwner starts: the same binary, as the runner user and its primary group,
// with no supplementary group (root's must not leak), a scrubbed environment, the working directory /, a session of
// its own (no controlling terminal) and standard output and error that are pipes the parent copies from, never root's
// terminal. ctx cancels it with SIGTERM.
func buildOwnerCmd(ctx context.Context, id runnerIdentity, exe string, args []string, stdin io.Reader, stdout, stderr io.Writer) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, append(append([]string{}, args...), "--"+asOwnerFlag)...)
	cmd.Cancel = termCancel(cmd)
	cmd.WaitDelay = ownerWaitDelay
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	cmd.Dir = "/"
	cmd.Stdin = stdin
	cmd.Stdout, cmd.Stderr = &sanitizeWriter{w: stdout}, &sanitizeWriter{w: stderr}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Credential: &syscall.Credential{Uid: id.uid, Gid: id.gid, Groups: []uint32{}}}
	return cmd
}

// termCancel stops a command with SIGTERM, so the child can finish its own cleanup; WaitDelay bounds the rest.
func termCancel(cmd *exec.Cmd) func() error {
	return func() error { return cmd.Process.Signal(syscall.SIGTERM) }
}

// startAsOwner runs the child; a test replaces it.
var startAsOwner = func(cmd *exec.Cmd) error { return cmd.Run() }

// execAsStateOwner runs args (the arguments after the binary name, without --as-owner) as the runner user and waits.
// The parent trusts nothing from the child but its exit status and the text it printed (control characters removed).
func execAsStateOwner(ctx context.Context, id runnerIdentity, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := markFDsCloexec(); err != nil {
		return fmt.Errorf("close inherited descriptors: %w", err)
	}
	err = startAsOwner(buildOwnerCmd(ctx, id, exe, args, stdin, stdout, stderr))
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		for _, m := range exitCodes {
			if ee.ExitCode() == m.code {
				return m.err
			}
		}
		return fmt.Errorf("the %s user's process exited with status %d", runnerUserName, ee.ExitCode())
	}
	return err
}

// ownerArgs is the command line of the child for enroll or drain. The enrollment token is passed on standard input
// (--token -), never as an argument or as a path the runner user would have to read.
func ownerArgs(cmd, configPath string, drainWait bool, drainTimeout string, haveToken bool) []string {
	args := []string{cmd, "--config", configPath}
	if cmd == "enroll" && haveToken {
		args = append(args, "--token", "-")
	}
	if cmd == "drain" {
		if drainWait {
			args = append(args, "--wait")
		}
		if drainTimeout != "" {
			args = append(args, "--timeout", drainTimeout)
		}
	}
	return args
}
