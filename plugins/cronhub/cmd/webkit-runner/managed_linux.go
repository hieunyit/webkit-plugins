package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Runner side of managed scripts and root tasks (docs/architecture/managed-scripts.md 4.4): every script and every
// root task runs in a transient unit cronhub-task-<id> that the task launcher starts, with the task-exec helper as its
// main process. The runner waits for the helper on its exec socket, hands it the sealed script and the output pipe,
// and reads the final status. Kill is a message on that socket; the launcher's stop is the backup.

const (
	// helperConnectTimeout: on systemd 239 (Type=simple) a failing ExecStart is not a start-job failure, so this wait
	// is what detects it.
	helperConnectTimeout = 30 * time.Second
	// killGrace: how long a kill message may take before the launcher is asked to stop the unit.
	killGrace = 10 * time.Second
	// outputGrace: how long the output may keep flowing after the final status.
	outputGrace = 5 * time.Second
	// launcherProbeInterval: the launcher check (and, until it succeeded once, the startup sweep) is retried this often.
	launcherProbeInterval = 30 * time.Second
	maxLauncherReply      = 64 << 10
	launcherCallTimeout   = 90 * time.Second
)

var (
	execUnitCgroup     = regexp.MustCompile(`^/system\.slice/cronhub-task-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.service$`)
	errLauncherVersion = errors.New("the task launcher answered another launcher schema version")
)

// --- exec socket ---------------------------------------------------------------------------------------------------

type execConn struct {
	conn    *net.UnixConn
	recheck func() (string, error)
	cgroup  string
}

// execServer accepts the helpers' connections: uid 0 in exactly the cgroup of a task unit this runner is waiting for,
// once per attempt. Everything else is closed.
type execServer struct {
	path     string
	identify peerIdentify
	// groupAccess is set when the runner is not root (runner-privilege.md 2.3): the directory of the socket is made by
	// systemd-tmpfiles (setgid 2750, group root), and the socket is 0660.
	groupAccess bool
	mu          sync.Mutex
	waiting     map[string]chan execConn
	ln          *net.UnixListener
}

func newExecServer(path string, identify peerIdentify) *execServer {
	return &execServer{path: path, identify: identify, waiting: map[string]chan execConn{}}
}

// dirStat is what execDirProblem needs from the exec socket's directory (an Lstat, so a link is not followed).
type dirStat struct {
	mode     fs.FileMode
	uid, gid uint32
}

// execDirProblem says why the directory of the exec socket is not acceptable, or nil. selfUID is the runner's euid.
//   - euid 0: owned by the caller's trust as before, a directory with no group or other permission (0700);
//   - otherwise: a directory owned by the runner user, group root, mode exactly 02750 (setgid, so that the socket takes
//     group root, no write for the group, nothing for others). Any other mode, group or owner is refused: a group other
//     than root would let that group connect, and a wider mode would let others traverse or replace the socket.
func execDirProblem(st dirStat, selfUID uint32) error {
	if !st.mode.IsDir() {
		return errors.New("is not a directory")
	}
	if selfUID == 0 {
		if st.mode.Perm()&0o077 != 0 {
			return errors.New("must be a directory with mode 0700")
		}
		return nil
	}
	if st.uid != selfUID {
		return fmt.Errorf("is owned by uid %d, not by the runner (uid %d)", st.uid, selfUID)
	}
	if st.gid != 0 {
		return fmt.Errorf("is owned by group %d, not root", st.gid)
	}
	const want = fs.ModeSetgid | 0o750
	if got := st.mode & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky); got != want {
		return fmt.Errorf("must have mode 2750 (setgid, group root), has %o", uint32(got.Perm())|modeBits(st.mode))
	}
	return nil
}

// modeBits is the setuid, setgid and sticky bits of m in their octal positions.
func modeBits(m fs.FileMode) uint32 {
	var b uint32
	if m&fs.ModeSetuid != 0 {
		b |= 0o4000
	}
	if m&fs.ModeSetgid != 0 {
		b |= 0o2000
	}
	if m&fs.ModeSticky != 0 {
		b |= 0o1000
	}
	return b
}

// execSocketMode is 0660 for a runner that is not root (the file's group is root through the setgid directory), 0600
// for root.
func execSocketMode(groupAccess bool) os.FileMode {
	if groupAccess {
		return 0o660
	}
	return 0o600
}

func (s *execServer) listen() error {
	dir := filepath.Dir(s.path)
	self := uint32(os.Geteuid())
	if !s.groupAccess {
		self = 0 // the root rule: tests and a root runner
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st := dirStat{mode: info.Mode()}
	if sys, ok := info.Sys().(*syscall.Stat_t); ok {
		st.uid, st.gid = sys.Uid, sys.Gid
	}
	if err := execDirProblem(st, self); err != nil {
		return fmt.Errorf("%s %w", dir, err)
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ln, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: s.path, Net: "unixpacket"})
	if err != nil {
		return err
	}
	if err := os.Chmod(s.path, execSocketMode(s.groupAccess)); err != nil {
		ln.Close()
		return err
	}
	s.ln = ln
	return nil
}

func (s *execServer) serve(ctx context.Context) {
	go func() { <-ctx.Done(); s.ln.Close() }()
	for {
		conn, err := s.ln.AcceptUnix()
		if err != nil {
			return
		}
		go s.route(conn)
	}
}

func (s *execServer) route(conn *net.UnixConn) {
	cgroup, recheck, err := s.identify(conn)
	var id string
	if err == nil {
		if m := execUnitCgroup.FindStringSubmatch(cgroup); m != nil {
			id = m[1]
		} else {
			err = fmt.Errorf("peer cgroup %q is not a task unit", cgroup)
		}
	}
	if err == nil {
		s.mu.Lock()
		ch := s.waiting[id]
		delete(s.waiting, id) // once per attempt
		if ch != nil {
			ch <- execConn{conn: conn, recheck: recheck, cgroup: cgroup} // buffered, never blocks
		}
		s.mu.Unlock()
		if ch != nil {
			return
		}
		err = fmt.Errorf("no task %s is waiting for its helper", id)
	}
	log.Printf("exec socket: refused a connection: %v", err)
	conn.Close()
}

// expect registers the wait for the helper of id. The returned function ends the wait and closes a connection that
// arrived too late.
func (s *execServer) expect(id string) (<-chan execConn, func()) {
	ch := make(chan execConn, 1)
	s.mu.Lock()
	s.waiting[id] = ch
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		if s.waiting[id] == ch {
			delete(s.waiting, id)
		}
		s.mu.Unlock()
		select {
		case c := <-ch:
			c.conn.Close()
		default:
		}
	}
}

// --- launcher client -----------------------------------------------------------------------------------------------

type launcherClient interface {
	call(ctx context.Context, req launcherRequest) (launcherReply, error)
}

type socketLauncher struct{ path string }

// call sends one request, launcher/1 unless req.V says 2, and reads the reply. A reply must carry the request's
// version; the one exception is an older launcher's refusal of a version it does not speak, which carries v 1.
func (l socketLauncher) call(ctx context.Context, req launcherRequest) (launcherReply, error) {
	var reply launcherReply
	if req.V == 0 {
		req.V = launcherSchema
	}
	ctx, cancel := context.WithTimeout(ctx, launcherCallTimeout)
	defer cancel()
	var dialer net.Dialer
	c, err := dialer.DialContext(ctx, "unix", l.path)
	if err != nil {
		return reply, err
	}
	conn := c.(*net.UnixConn)
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	data, err := json.Marshal(req)
	if err != nil {
		return reply, err
	}
	if _, err := conn.Write(data); err != nil {
		return reply, err
	}
	if err := conn.CloseWrite(); err != nil {
		return reply, err
	}
	raw, err := readBounded(conn, maxLauncherReply)
	if err != nil {
		return reply, err
	}
	if err := decodeJSON(bytes.NewReader(raw), &reply); err != nil {
		return reply, fmt.Errorf("invalid launcher reply: %w", err)
	}
	if reply.V != req.V && (reply.V != launcherSchema || reply.Error != launcherErrVersion) {
		return reply, errLauncherVersion
	}
	return reply, nil
}

// --- managed execution ---------------------------------------------------------------------------------------------

// managedExec is the runner's handle on the launcher and the exec socket.
type managedExec struct {
	launcher launcherClient
	exec     *execServer
	// available: the launcher answered and the startup sweep is done. Without it the runner neither advertises nor
	// starts scripts or root tasks (4.4, "Launcher unavailable").
	available atomic.Bool
	swept     atomic.Bool
	// memoryMax: the launcher answered the features probe with memory_max, so a per-job limit reaches the unit. The
	// runner advertises memory_max/1 only while it is true (an older launcher, for example one that was not restarted
	// by the package upgrade, would refuse the request member and fail every limited start).
	memoryMax atomic.Bool
	// capUnknown: the launcher's features reply says it cannot compute the machine memory cap and runner.json sets no
	// fixed one (fixedCap), so every managed or launcher catalog start would be refused. The runner then treats the
	// launcher as unable to run them (usable) until a later probe says otherwise.
	capUnknown atomic.Bool
	// capUnknownRoot: only the root class's cap is uncomputable (the non-root one is). The launcher then works for
	// non-root managed and catalog starts; root starts through it are refused by the runner (usableFor).
	capUnknownRoot atomic.Bool
	// fixedCap: runner.json sets a fixed memory_max for every class the launcher serves; the launcher's report is then
	// ignored.
	fixedCap bool
	// needV2: catalog entries run through the launcher (execution.catalog_exec "launcher"), which takes launcher/2. The
	// launcher then counts as available only once it answered a launcher/2 request (runner-privilege.md 2.5: an older
	// launcher process answers unsupported_version, and that is "launcher unavailable").
	needV2 bool
	cause  atomic.Value // string: why the launcher is unavailable
	// blocked is a reason the runner cannot work with any launcher (hidepid on /proc, 3B): every probe then reports the
	// launcher unavailable with that reason and asks the launcher nothing.
	blocked atomic.Value // string
	// peerWarned: peerRefusedHint was logged for the current streak of peer_refused replies.
	peerWarned atomic.Bool
	// onChange is called when availability changes (the runner sends a heartbeat at once).
	onChange func()

	connectTimeout, killGrace, outputGrace time.Duration
	after                                  func(time.Duration) <-chan time.Time

	mu      sync.Mutex
	running map[string]*managedTask
	// recheck asks probeLoop to check the launcher now (after a failed request), not only every 30 s.
	recheck chan struct{}
}

// managedTask is a running managed task, for the kill switch.
type managedTask struct {
	script, root bool
	cancel       context.CancelCauseFunc
}

func newManagedExec(l launcherClient, s *execServer) *managedExec {
	return &managedExec{launcher: l, exec: s, connectTimeout: helperConnectTimeout, killGrace: killGrace,
		outputGrace: outputGrace, after: time.After, running: map[string]*managedTask{}, recheck: make(chan struct{}, 1)}
}

// usable: the launcher answers and can compute the memory cap. Everything that offers or starts a managed or launcher
// catalog task asks this and not available alone.
func (m *managedExec) usable() bool { return m.available.Load() && !m.capUnknown.Load() }

// usableFor is usable for one class: a root start also needs the root class's cap (capUnknownRoot).
func (m *managedExec) usableFor(root bool) bool {
	return m.usable() && !(root && m.capUnknownRoot.Load())
}

func (m *managedExec) setAvailable(ok bool, cause string) {
	if !ok {
		m.cause.Store(cause)
	}
	if m.available.Swap(ok) != ok {
		if ok {
			log.Printf("task launcher available: managed scripts and root tasks are offered again")
		} else {
			log.Printf("task launcher unavailable (%s): managed scripts and root tasks are neither offered nor started", cause)
		}
		if m.onChange != nil {
			m.onChange()
		}
	}
}

// peerRefusedHint is the runner's side of F1: the launcher refuses a runner it cannot identify, and the one cause that is
// not a wrong cgroup is /proc mounted hidepid with a gid= exemption that the launcher is not in.
const peerRefusedHint = "launcher_peer_refused: the task launcher refused this runner's connection (peer_refused), so nothing managed or catalog is offered or started. " +
	"If /proc is mounted with hidepid and gid=<the " + runnerUserName + " group id>, the launcher must be in that group too: run `webkit-runner setup --runner-user` " +
	"(it installs the launcher drop-in " + launcherRunnerGroupDropIn + " with SupplementaryGroups=" + runnerUserName + ") or add that drop-in by hand, then `systemctl restart " + launcherServiceUnit +
	"`. The launcher's journal names the detail of each refusal"

// warnPeerRefused logs peerRefusedHint once per refusal streak: the launcher already logs every refusal, and the probe asks
// every 30 s.
func (m *managedExec) warnPeerRefused() {
	if m.peerWarned.CompareAndSwap(false, true) {
		log.Print(peerRefusedHint)
	}
}

// block records a permanent reason for "launcher unavailable": nothing managed or catalog is offered or started.
func (m *managedExec) block(why string) {
	m.blocked.Store(why)
	m.setAvailable(false, why)
}

// unavailableCause is the last recorded reason.
func (m *managedExec) unavailableCause() string {
	s, _ := m.cause.Load().(string)
	return s
}

// probe asks the launcher for its list. Until it has succeeded once, it also sweeps: every cronhub-task unit left by a
// previous runner process is stopped before any script or root work is claimed or fired (4.4, "Runner death").
func (m *managedExec) probe(ctx context.Context) {
	if why, _ := m.blocked.Load().(string); why != "" {
		m.setAvailable(false, why)
		return
	}
	reply, err := m.launcher.call(ctx, launcherRequest{Op: "list"})
	switch {
	case ctx.Err() != nil:
		return
	case err != nil:
		m.setAvailable(false, err.Error())
		return
	case !reply.OK:
		if reply.Error == launcherErrPeer {
			m.warnPeerRefused()
		}
		m.setAvailable(false, "list refused: "+reply.Error)
		return
	}
	m.peerWarned.Store(false)
	// The first successful probe stops every task unit (all are left by an earlier process). Later probes stop the
	// orphans only: units of no task of this process, for example one whose start the launcher completed after the
	// runner had given up on it (the launcher stopped in the middle of the request).
	first := !m.swept.Load()
	for _, unit := range reply.Units {
		match := taskUnitPattern.FindStringSubmatch(unit)
		if match == nil {
			continue
		}
		m.mu.Lock()
		_, mine := m.running[match[1]]
		m.mu.Unlock()
		if mine {
			continue
		}
		stopped, err := m.launcher.call(ctx, launcherRequest{Op: "stop", AttemptID: match[1]})
		if err != nil || !stopped.OK {
			cause := fmt.Sprintf("startup sweep could not stop %s", unit)
			if err != nil {
				cause += ": " + err.Error()
			}
			m.setAvailable(false, cause)
			return
		}
		if first {
			log.Printf("startup sweep stopped %s, left by an earlier runner process (its attempt is reported unknown)", unit)
		} else {
			log.Printf("sweep stopped %s, a task unit of no running task", unit)
		}
	}
	m.swept.Store(true)
	if !m.probeFeatures(ctx) && m.needV2 {
		if ctx.Err() != nil {
			return
		}
		m.setAvailable(false, "the task launcher does not answer launcher/2 (an older launcher process? restart cronhub-task-launcher.service)")
		return
	}
	m.setAvailable(true, "")
}

// probeFeatures asks the launcher what it understands, in launcher/2 when catalog entries need it (needV2). An older
// launcher answers unknown_op (or unsupported_version to launcher/2) and a failed call is treated the same way:
// nothing is advertised until a probe gets the answer. It reports whether the launcher answered the request.
func (m *managedExec) probeFeatures(ctx context.Context) bool {
	v := launcherSchema
	if m.needV2 {
		v = launcherSchemaV2
	}
	reply, err := m.launcher.call(ctx, launcherRequest{V: v, Op: "features"})
	if ctx.Err() != nil {
		return false
	}
	answered := err == nil && reply.OK
	ok := answered && slices.Contains(reply.Features, launcherFeatureMemoryMax)
	rootOnly := answered && !m.fixedCap && slices.Contains(reply.Features, launcherFeatureMemoryCapUnknownRoot)
	// The root-only string says non-root is computable, so memory_cap_unknown next to it is the compatibility copy for
	// older runners; without it the non-root class (and so everything) is uncomputable.
	unknown := answered && !m.fixedCap && !rootOnly && slices.Contains(reply.Features, launcherFeatureMemoryCapUnknown)
	if err != nil {
		unknown, rootOnly = m.capUnknown.Load(), m.capUnknownRoot.Load() // no answer says nothing: keep the last report
	}
	changed := false
	// Raise whichever flag turns on before lowering the other, so a concurrent heartbeat or start never sees both off
	// during a move between "everything unknown" and "root only unknown" (the launcher would still refuse at limit()).
	syncAll := func() {
		if m.capUnknown.Swap(unknown) != unknown {
			changed = true
			if unknown {
				m.cause.Store("the launcher cannot compute the machine memory cap")
				log.Printf("task launcher cannot compute the machine memory cap (host RAM unreadable or the cap is below 64 MiB): managed scripts and launcher catalog tasks are not offered; set execution.limits.non_root.memory_max (and root) to a fixed size such as \"2G\" in runner.json, or fix the host memory reading")
			} else {
				log.Printf("task launcher can compute the machine memory cap again: managed scripts and launcher catalog tasks are offered again")
			}
		}
	}
	syncRoot := func() {
		if m.capUnknownRoot.Swap(rootOnly) != rootOnly {
			changed = true
			if rootOnly {
				log.Printf("task launcher cannot compute the root memory cap (host RAM unreadable or the cap is below 64 MiB): root managed scripts and root catalog tasks are withheld and refused; non-root work keeps running; set execution.limits.root.memory_max to a fixed size such as \"2G\" in runner.json, or fix the host memory reading")
			} else {
				log.Printf("task launcher can compute the root memory cap again: root managed scripts and root catalog tasks are offered again")
			}
		}
	}
	if unknown {
		syncAll()
		syncRoot()
	} else {
		syncRoot()
		syncAll()
	}
	if changed && m.onChange != nil {
		m.onChange()
	}
	if m.memoryMax.Swap(ok) != ok {
		if ok {
			log.Printf("task launcher supports per-job memory limits: advertising memory_max/1")
		} else {
			log.Printf("task launcher does not support per-job memory limits (an older launcher process? restart cronhub-task-launcher.service): not advertising memory_max/1")
		}
		if m.onChange != nil {
			m.onChange()
		}
	}
	return answered
}

func (m *managedExec) probeLoop(ctx context.Context, interval time.Duration) {
	for {
		m.probe(ctx)
		select {
		case <-ctx.Done():
			return
		case <-m.after(interval):
		case <-m.recheck:
		}
	}
}

// enforce cancels the running tasks that a kill switch now covers.
func (m *managedExec) enforce(denyRoot, denyScripts bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.running {
		if (t.root && denyRoot) || (t.script && denyScripts) {
			log.Printf("kill switch: stopping managed task %s", id)
			t.cancel(errKillSwitch)
		}
	}
}

// managedRequest is one task to run through the launcher.
type managedRequest struct {
	// id names the unit (the Central attempt id, or the event id of a Local run).
	id, jobID string
	script    bool
	account   string // an account name, or root
	content   []byte // the verified script (script only)
	path      string // interpreter (script) or executable (catalog)
	args      []string
	dir       string
	env       []string
	limit     time.Duration
	memory    uint64 // the job's memory_max (script only, 0: none)
	// task is the catalog key of an entry that runs through launcher/2 (catalog_exec "launcher"): the launcher and the
	// helper take everything but the key from runner.json. nil for scripts and for launcher/1 root catalog entries.
	task     *taskKey
	capture  bool
	logLimit int
	patterns []*regexp.Regexp
}

func (q managedRequest) kind() string {
	if q.script {
		return "script"
	}
	return "catalog"
}

// deadlineSeconds is the request's deadline_seconds: the run limit rounded up, at least the launcher's minimum.
func (q managedRequest) deadlineSeconds() int {
	s := int((q.limit + time.Second - 1) / time.Second)
	return max(s, minTaskDeadline)
}

// run starts the task and waits for its outcome. ctx carries the kill: its cause decides the outcome of a killed task
// (canceledOutcome).
func (m *managedExec) run(ctx context.Context, q managedRequest) outcome {
	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	m.mu.Lock()
	m.running[q.id] = &managedTask{script: q.script, root: q.account == runAsRoot, cancel: cancel}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.running, q.id)
		m.mu.Unlock()
	}()
	result := m.runUnit(runCtx, q)
	// Whatever happened, the unit is stopped and a failed one reset (CollectMode=inactive keeps it loaded otherwise).
	stopCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), launcherCallTimeout)
	defer stop()
	if reply, err := m.launcher.call(stopCtx, launcherRequest{Op: "stop", AttemptID: q.id}); err != nil || !reply.OK {
		log.Printf("unable to stop the unit of task %s after it ended (%v %s)", q.id, err, reply.Error)
	}
	return result
}

// unitOutcome reads the outcome of a unit whose helper reported nothing (4.4 step 7): killed for an OOM kill or a
// signal (reported failed), timed_out when RuntimeMaxSec stopped it, unknown otherwise.
func unitOutcome(reply launcherReply) outcome {
	switch reply.Result {
	case "oom-kill", "signal":
		return outcome{status: "failed"}
	case "timeout":
		return outcome{status: "timed_out"}
	}
	return outcome{status: "unknown"}
}

func (m *managedExec) runUnit(ctx context.Context, q managedRequest) outcome {
	var memfd *os.File
	if q.script {
		f, err := sealedMemfd("cronhub-script", q.content)
		if err != nil {
			log.Printf("task %s: cannot seal the script in memory: %v", q.id, err)
			return outcome{status: "failed"}
		}
		memfd = f
		defer memfd.Close()
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return outcome{status: "failed"}
	}
	defer pr.Close()
	defer pw.Close()

	arrived, stopWaiting := m.exec.expect(q.id)
	defer stopWaiting()
	start := launcherRequest{Op: "start", AttemptID: q.id, Kind: q.kind(), JobID: q.jobID, Account: q.account,
		DeadlineSeconds: q.deadlineSeconds(), MemoryMax: q.memory}
	if q.task != nil {
		key := *q.task
		start.V, start.Task, start.Account = launcherSchemaV2, &key, ""
	}
	reply, err := m.launcher.call(ctx, start)
	switch {
	case err != nil:
		if ctx.Err() == nil {
			m.setAvailable(false, "start failed: "+err.Error())
			// A launcher restart or upgrade ends requests in flight: look again at once instead of 30 s later.
			select {
			case m.recheck <- struct{}{}:
			default:
			}
		}
		log.Printf("task %s: the launcher did not start the unit: %v", q.id, err)
		var dial *net.OpError
		if errors.As(err, &dial) && dial.Op == "dial" {
			// The launcher was never reached, so nothing started: the caller reports it as not started where it can
			// (a Local tick); a Central attempt already started at the center ends failed (see runAssignment).
			return outcome{status: "policy_denied", reason: reasonLauncherUnavailable}
		}
		return outcome{status: "failed"}
	case reply.Error == launcherErrVersion:
		// An older launcher process (not restarted after the upgrade): nothing started. The probe confirms and the
		// catalog is withheld until the launcher speaks launcher/2.
		m.setAvailable(false, "the task launcher refused launcher/2 (an older launcher process? restart cronhub-task-launcher.service)")
		select {
		case m.recheck <- struct{}{}:
		default:
		}
		return outcome{status: "policy_denied", reason: reasonLauncherUnavailable}
	case reply.Error == launcherErrUnknownTask:
		// The launcher's runner.json has no such entry: it changed after this runner started.
		log.Printf("task %s: the task launcher does not find the catalog entry in runner.json (changed since the runner started? restart the runner)", q.id)
		return outcome{status: "policy_denied", log: "not started: the task launcher does not find this catalog entry in runner.json\n"}
	case reply.Error == launcherErrDenyRoot || reply.Error == launcherErrDenyScripts:
		return outcome{status: "failed", reason: reasonKillSwitch}
	case reply.Error == launcherErrConfigRefused:
		// Nothing started (policy_denied; a started Central attempt ends failed, see startedOutcome), and the log says
		// why. The launcher's own log names the check.
		return *configRefused(q.id, "the task launcher refused the account or root directory on this host; see its log")
	case reply.Error == launcherErrMemory:
		// Also a host-configuration refusal: nothing started and runner.json needs a fixed memory_max (the launcher
		// returns it too for a default or percentage cap below 64 MiB).
		return *configRefused(q.id, "the task launcher cannot determine the host memory (or the computed cap is below 64 MiB) and runner.json sets no fixed memory_max")
	case !reply.OK:
		log.Printf("task %s: the launcher refused the unit: %s", q.id, reply.Error)
		return outcome{status: "failed"}
	}

	var helper execConn
	select {
	case helper = <-arrived:
	case <-ctx.Done():
		return canceledOutcome(ctx)
	case <-m.after(m.connectTimeout):
		log.Printf("task %s: the task helper did not connect within %s; stopping its unit", q.id, m.connectTimeout)
		return outcome{status: "failed"}
	}
	defer helper.conn.Close()

	spec := execRequest{V: execSchema, Kind: q.kind(), Path: q.path, Args: q.args, Dir: q.dir, Env: q.env}
	data, _ := json.Marshal(spec)
	fds := []int{int(pw.Fd())}
	if memfd != nil {
		fds = []int{int(memfd.Fd()), int(pw.Fd())}
	}
	if _, _, err := helper.conn.WriteMsgUnix(data, syscall.UnixRights(fds...), nil); err != nil {
		log.Printf("task %s: cannot hand the task to its helper: %v", q.id, err)
		return outcome{status: "failed"}
	}
	pw.Close() // the helper and the task hold the write end now

	var logs *logCapture
	sink := io.Discard
	if q.capture {
		logs = &logCapture{limit: q.logLimit, patterns: q.patterns, headTail: q.limit > legacyMaxRunSeconds*time.Second}
		sink = logs
	}
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		_, _ = io.Copy(sink, pr)
	}()
	statuses := make(chan *execStatus, 1)
	go func() {
		buf := make([]byte, 4096)
		n, err := helper.conn.Read(buf)
		var st execStatus
		if err != nil || n == 0 || json.Unmarshal(buf[:n], &st) != nil {
			statuses <- nil // the helper vanished without a status
			return
		}
		statuses <- &st
	}()

	var result outcome
	var status *execStatus
	select {
	case status = <-statuses:
		result = m.statusOutcome(ctx, q, status, helper)
	case <-ctx.Done():
		// One kill message; the helper kills the task's process group and still reports.
		kill, _ := json.Marshal(execControl{Kill: true})
		_, _ = helper.conn.Write(kill)
		select {
		case <-statuses:
		case <-m.after(m.killGrace):
			log.Printf("task %s: no status %s after the kill message; asking the launcher to stop the unit", q.id, m.killGrace)
		}
		result = canceledOutcome(ctx)
		// Release the helper now: it waits for this close after its status, and the kill path never reaches
		// statusOutcome. Without it the helper (and the unit) would stay up until runUnit returns, up to outputGrace.
		helper.conn.Close()
	}
	select {
	case <-copied:
	case <-m.after(m.outputGrace):
		pr.Close()
		<-copied
	}
	if logs != nil {
		logs.flush()
		result.log, result.logTruncated = logs.output.String(), logs.truncated
	}
	return result
}

// statusOutcome maps the helper's final status, or its absence, to an outcome.
func (m *managedExec) statusOutcome(ctx context.Context, q managedRequest, st *execStatus, helper execConn) outcome {
	// The helper stays alive after its final status until this connection closes (taskexec_linux.go, awaitRelease), so
	// that the second cgroup read below still sees it inside its unit. Closing releases it, whatever the verdict.
	defer helper.conn.Close() // the caller's own defer closes again: the first close wins and ends the helper's wait
	if st == nil {
		reply, err := m.launcher.call(context.WithoutCancel(ctx), launcherRequest{Op: "status", AttemptID: q.id})
		if err != nil || !reply.OK {
			return outcome{status: "unknown"}
		}
		return unitOutcome(reply)
	}
	if helper.recheck != nil {
		// No pidfd (kernels before 6.5): the cgroup is read a second time now, after the final status, as 4.4 step 3
		// says ("re-checks the cgroup after receiving the first message"; the helper sends nothing before it). The
		// descriptors were therefore handed over after a single read. A PID reused in between would have to be a uid 0
		// process inside this task unit's own cgroup, which only the helper and its children are; the second read
		// turns a peer that left the unit into an unknown outcome. The pidfd path has no such window.
		if again, err := helper.recheck(); err != nil || again != helper.cgroup {
			log.Printf("task %s: the exec peer left its unit before the status (%v); the outcome is unknown", q.id, err)
			return outcome{status: "unknown"}
		}
	}
	switch {
	case st.Error != "":
		log.Printf("task %s: the task helper could not run the task: %s", q.id, st.Error)
		return outcome{status: "failed"}
	case st.ExitCode != nil:
		code := *st.ExitCode
		if code == 0 {
			return outcome{status: "succeeded", exitCode: &code}
		}
		return outcome{status: "failed", exitCode: &code}
	}
	return outcome{status: "failed"} // ended by a signal
}
