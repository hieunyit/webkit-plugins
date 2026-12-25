package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The exec protocol between the runner and `webkit-runner task-exec` (managed-scripts.md 4.4 steps 3-7). The helper is
// the ExecStart of a cronhub-task unit. It connects to the runner's exec socket (SOCK_SEQPACKET, so every message keeps
// its boundary and its descriptors), and per connection exactly: one request from the runner (with the descriptors),
// at most one kill message from the runner, one final status from the helper. Anything else ends the task.

const (
	execSchema       = 1
	maxExecMessage   = 256 << 10
	maxExecEnv       = 128
	maxExecArgs      = 64
	scriptDescriptor = "/dev/fd/3"
)

// execRequest is what the runner sends with the descriptors: for a script the sealed memfd (fd 3 in the task) and the
// write end of the output pipe, for a catalog task the pipe only. It carries no identity: the helper takes the uid and
// gid from its own ExecStart arguments, set by the launcher, and ignores any other member (a uid, gid or groups member
// sent by a buggy runner is not even decoded). In a launcher/2 catalog unit the helper also takes the executable,
// arguments, directory and environment from runner.json (pinnedCatalog): the request must agree with them.
type execRequest struct {
	V    int      `json:"v"`
	Kind string   `json:"kind"`
	Path string   `json:"path"`
	Args []string `json:"args,omitempty"`
	Dir  string   `json:"dir"`
	Env  []string `json:"env"`
}

// execControl is the one message the runner may send after the request.
type execControl struct {
	Kill bool `json:"kill"`
}

// execStatus is the helper's final message: the exit code, or the signal that ended the process, or a helper error
// (the task could not be started).
type execStatus struct {
	ExitCode *int   `json:"exit_code,omitempty"`
	Signal   int    `json:"signal,omitempty"`
	Error    string `json:"error,omitempty"`
}

func (r execRequest) validate(fds int) error {
	if r.V != execSchema || !absPath(r.Path) || !absPath(r.Dir) || len(r.Env) > maxExecEnv || len(r.Args) > maxExecArgs {
		return errors.New("invalid exec request")
	}
	switch {
	case r.Kind == "script" && fds == 2:
	case r.Kind == "catalog" && fds == 1:
	default:
		return errors.New("exec request kind does not match its descriptors")
	}
	for _, e := range append(append([]string{}, r.Env...), r.Args...) {
		if strings.IndexByte(e, 0) >= 0 {
			return errors.New("exec request contains NUL")
		}
	}
	for _, e := range r.Env {
		if !strings.Contains(e, "=") {
			return errors.New("invalid environment entry")
		}
	}
	return nil
}

func absPath(p string) bool { return strings.HasPrefix(p, "/") && !strings.ContainsRune(p, 0) }

// recvExec reads one message and the descriptors that came with it.
func recvExec(conn *net.UnixConn, maxFDs int) ([]byte, []int, error) {
	buf := make([]byte, maxExecMessage)
	oob := make([]byte, syscall.CmsgSpace(4*maxFDs))
	n, oobn, flags, _, err := conn.ReadMsgUnix(buf, oob)
	if err != nil {
		return nil, nil, err
	}
	var fds []int
	if oobn > 0 {
		msgs, err := syscall.ParseSocketControlMessage(oob[:oobn])
		if err != nil {
			return nil, nil, err
		}
		for i := range msgs {
			rights, err := syscall.ParseUnixRights(&msgs[i])
			if err != nil {
				closeFDs(fds)
				return nil, nil, err
			}
			fds = append(fds, rights...)
		}
	}
	if flags&(syscall.MSG_TRUNC|syscall.MSG_CTRUNC) != 0 {
		closeFDs(fds)
		return nil, nil, errors.New("exec message truncated")
	}
	if n == 0 {
		closeFDs(fds)
		return nil, nil, io.EOF
	}
	return buf[:n], fds, nil
}

func closeFDs(fds []int) {
	for _, fd := range fds {
		_ = syscall.Close(fd)
	}
}

func sendExecStatus(conn *net.UnixConn, st execStatus) {
	data, _ := json.Marshal(st)
	_, _ = conn.Write(data)
}

// catalogEnvironment is the whole environment of a catalog task, in process and in a task unit alike.
var catalogEnvironment = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}

// runTaskExec is `webkit-runner task-exec --attempt <uuid> --uid <n> --gid <n>`, with `--config <path> --task-id <id>
// --task-version <v> --policy-id <id> --policy-version <v>` in a launcher/2 catalog unit. Its exit status only matters
// to systemd: the runner learns the outcome from the final status message.
func runTaskExec(args []string) error {
	if err := setNonDumpable(); err != nil {
		return err
	}
	a, err := parseTaskExecArgs(args)
	if err != nil {
		return err
	}
	conn, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: execSocketPath, Net: "unixpacket"})
	if err != nil {
		return fmt.Errorf("connect to the runner: %w", err)
	}
	defer conn.Close()
	h := taskHelper{conn: conn, uid: a.uid, gid: a.gid, drop: dropIdentity}
	if a.catalog != nil {
		path := a.config
		h.catalog = a.catalog
		h.load = func() (config, error) { return loadConfig(path) }
		h.trusted = trustedExecutable
	}
	return h.run()
}

// taskExecArgs are the helper's ExecStart= arguments, set by the launcher.
type taskExecArgs struct {
	attempt  string
	uid, gid int
	// config and catalog are set together (a launcher/2 catalog unit) or not at all.
	config  string
	catalog *taskKey
}

var errTaskExecUsage = errors.New("usage: webkit-runner task-exec --attempt UUID --uid N --gid N [--config PATH --task-id ID --task-version V --policy-id ID --policy-version V]")

// parseTaskExecArgs reads the helper's arguments. Any one of --config and the four key flags makes the unit a pinned
// catalog unit, and then all five must be present and valid: a partial set is a usage error, never an unpinned run.
func parseTaskExecArgs(args []string) (taskExecArgs, error) {
	flags := flag.NewFlagSet("task-exec", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	attempt := flags.String("attempt", "", "attempt UUID (the unit name)")
	uid := flags.Int("uid", -1, "uid to drop to (0: stay root)")
	gid := flags.Int("gid", -1, "gid to drop to")
	configPath := flags.String("config", "", "runner.json, read for a catalog entry (launcher/2)")
	var key taskKey
	flags.StringVar(&key.ID, "task-id", "", "catalog task id (launcher/2)")
	flags.StringVar(&key.Version, "task-version", "", "catalog task version (launcher/2)")
	flags.StringVar(&key.PolicyID, "policy-id", "", "catalog policy id (launcher/2)")
	flags.StringVar(&key.PolicyVersion, "policy-version", "", "catalog policy version (launcher/2)")
	if err := flags.Parse(args); err != nil {
		return taskExecArgs{}, err
	}
	pinned := *configPath != "" || key != (taskKey{})
	if flags.NArg() != 0 || !validUUID(*attempt) || *uid < 0 || *gid < 0 || *uid > 1<<31-1 || *gid > 1<<31-1 || (*uid == 0) != (*gid == 0) ||
		(pinned && (!cleanAbs(*configPath) || !key.valid())) {
		return taskExecArgs{}, errTaskExecUsage
	}
	a := taskExecArgs{attempt: *attempt, uid: *uid, gid: *gid}
	if pinned {
		a.config, a.catalog = *configPath, &key
	}
	return a, nil
}

// taskHelper runs one task for one exec connection. drop changes the process identity (tests replace it).
type taskHelper struct {
	conn     *net.UnixConn
	uid, gid int
	drop     func(uid, gid int) error
	// statusWait bounds how long the helper stays alive after its final status (0: execStatusWait).
	statusWait time.Duration
	// catalog is set in a launcher/2 catalog unit: the entry whose executable, arguments, directory and environment the
	// helper runs, read with load from runner.json (as uid 0, before the drop) and checked with trusted.
	catalog *taskKey
	load    func() (config, error)
	trusted func(path string) (string, error)
}

// execSpec is what the helper starts: from the request, or from runner.json for a pinned catalog entry.
type execSpec struct {
	path, dir string
	args, env []string
}

// pinnedCatalog looks the unit's catalog entry up in runner.json and returns what to run (runner-privilege.md 2.1,
// helper pinning). The entry's uid and gid must be those of the helper's own arguments (set by the launcher from the
// same file), its executable must pass trustedExecutable, and the runner's request must name exactly that executable,
// arguments, directory and the fixed catalog environment: a runner that asks for anything else is refused, so a
// compromised runner can run a configured entry only as configured (T21).
func (h taskHelper) pinnedCatalog(req execRequest) (execSpec, error) {
	if req.Kind != "catalog" {
		return execSpec{}, errors.New("a catalog unit runs its catalog entry only")
	}
	cfg, err := h.load()
	if err != nil {
		return execSpec{}, fmt.Errorf("read the runner configuration: %v", err)
	}
	entry, ok := cfg.catalogEntry(*h.catalog)
	if !ok {
		return execSpec{}, errors.New("the catalog entry of this unit is not in the runner configuration")
	}
	if int(entry.UID) != h.uid || int(entry.GID) != h.gid {
		return execSpec{}, errors.New("the catalog entry's uid and gid are not those of this unit")
	}
	path, err := h.trusted(entry.Executable)
	if err != nil {
		return execSpec{}, fmt.Errorf("the catalog executable is not trusted: %v", err)
	}
	if req.Path != path || !slices.Equal(req.Args, entry.Args) || req.Dir != entry.WorkingDir || !slices.Equal(req.Env, catalogEnvironment) {
		return execSpec{}, errors.New("the exec request does not match the catalog entry in the runner configuration")
	}
	return execSpec{path: path, dir: entry.WorkingDir, args: slices.Clone(entry.Args), env: slices.Clone(catalogEnvironment)}, nil
}

// execStatusWait is how long the helper waits, after sending its final status, for the runner to close the exec
// connection. On kernels without SO_PEERPIDFD (before 6.5) the runner reads the helper's cgroup a second time after the
// status, and /proc/<pid>/cgroup of an exited process names the root cgroup, not the unit. The runner closes the
// connection as soon as that read is done (milliseconds), so the wait is not noticeable; if the runner never closes, the
// wait ends here and the helper exits anyway (the runner then reads an unknown outcome, never a wrong one).
const execStatusWait = 5 * time.Second

func (h taskHelper) waitFor() time.Duration {
	if h.statusWait > 0 {
		return h.statusWait
	}
	return execStatusWait
}

// awaitRelease holds the helper after its final status until the runner closes the connection or the bound passes.
// Anything the runner still sends is ignored. control, when not nil, is the channel the connection reader reports on
// (it owns the reads; true means the connection ended).
func (h taskHelper) awaitRelease(control <-chan bool) {
	if control == nil {
		_ = h.conn.SetReadDeadline(time.Now().Add(h.waitFor()))
		buf := make([]byte, 64)
		for {
			if n, err := h.conn.Read(buf); err != nil || n == 0 {
				return
			}
		}
	}
	timer := time.NewTimer(h.waitFor())
	defer timer.Stop()
	// When the timer fires the connection reader goroutine stays blocked in Read; the process exits right after, which
	// ends it.
	for {
		select {
		case gone := <-control:
			if gone {
				return
			}
		case <-timer.C:
			return
		}
	}
}

func dropIdentity(uid, gid int) error {
	if uid == 0 {
		return nil
	}
	if err := syscall.Setgroups([]int{}); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("setgid: %w", err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("setuid: %w", err)
	}
	return nil
}

func (h taskHelper) fail(msg string) error {
	sendExecStatus(h.conn, execStatus{Error: msg})
	h.awaitRelease(nil)
	return errors.New(msg)
}

func (h taskHelper) run() error {
	payload, fds, err := recvExec(h.conn, 2)
	if err != nil {
		return fmt.Errorf("read the exec request: %w", err)
	}
	files := make([]*os.File, len(fds))
	for i, fd := range fds {
		syscall.CloseOnExec(fd)
		files[i] = os.NewFile(uintptr(fd), "exec-"+strconv.Itoa(i))
	}
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	var req execRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return h.fail("invalid exec request")
	}
	if err := req.validate(len(files)); err != nil {
		return h.fail(err.Error())
	}
	spec := execSpec{path: req.Path, dir: req.Dir, args: req.Args, env: req.Env}
	if h.catalog != nil {
		// Read as uid 0, before the drop: runner.json may be readable by root only.
		if spec, err = h.pinnedCatalog(req); err != nil {
			return h.fail(err.Error())
		}
	}
	output := files[len(files)-1]
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return h.fail("open /dev/null")
	}
	defer devnull.Close()
	if err := h.drop(h.uid, h.gid); err != nil {
		return h.fail(err.Error())
	}
	syscall.Umask(0o077)

	argv := spec.args
	var extra []*os.File
	if req.Kind == "script" {
		argv = append(append([]string{}, spec.args...), scriptDescriptor)
		extra = []*os.File{files[0]} // descriptor 3 of the interpreter
	}
	cmd := exec.Command(spec.path, argv...)
	cmd.Dir = spec.dir
	cmd.Env = spec.env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, output, output
	cmd.ExtraFiles = extra
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	// Pdeathsig follows the thread that forked: keep this goroutine on it until the task has been waited for.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := cmd.Start(); err != nil {
		return h.fail("start the interpreter: " + err.Error())
	}
	// The interpreter has its copies; the pipe's write end must close here so the runner sees end of output.
	for _, f := range files {
		f.Close()
	}
	files = nil
	pgid := cmd.Process.Pid
	killGroup := func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) }

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	control := make(chan bool, 1) // true: runner gone (EOF) or protocol violation; false: kill message
	go func() {
		buf := make([]byte, 512)
		killed := false
		for {
			n, err := h.conn.Read(buf)
			if err != nil || n == 0 {
				control <- true
				return
			}
			var msg execControl
			if killed || json.Unmarshal(buf[:n], &msg) != nil || !msg.Kill {
				control <- true
				return
			}
			killed = true
			control <- false
		}
	}()
	runnerGone := false
	var waitErr error
	for done := false; !done; {
		select {
		case waitErr = <-exited:
			done = true
		case gone := <-control:
			killGroup()
			if gone {
				runnerGone = true
				log.Printf("task-exec: the exec connection ended; the task's process group was killed")
			}
		}
	}
	killGroup() // whatever the script left behind in its group
	if runnerGone {
		return errors.New("the runner went away")
	}
	st := execStatus{}
	var exitErr *exec.ExitError
	switch {
	case waitErr == nil:
		code := 0
		st.ExitCode = &code
	case errors.As(waitErr, &exitErr):
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			st.Signal = int(ws.Signal())
		} else {
			code := exitErr.ExitCode()
			st.ExitCode = &code
		}
	default:
		st.Error = "wait: " + waitErr.Error()
	}
	sendExecStatus(h.conn, st)
	h.awaitRelease(control)
	return nil
}
