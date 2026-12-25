package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// cronhub-task-launcher (managed-scripts.md 4.4, D10): a small root service, started by its socket, that starts, stops,
// kills and lists cronhub-task-<uuid> transient units for the runner and nothing else. It is the only CronHub process
// that talks to systemd; the runner's unit cannot reach the bus. It authenticates its caller (uid 0 in
// webkit-runner.service's cgroup), re-reads and re-validates runner.json and the kill-switch files on every request, and
// builds every unit property from that configuration and the parsed attempt UUID, never from free text.

const (
	// launcherSchema is the launcher/1 request schema version ("v"). A package upgrade that keeps the schema keeps 1,
	// so a runner still draining keeps stop, kill, status and list against a newer launcher.
	launcherSchema = 1
	// launcherSchemaV2 is launcher/1 plus the catalog start of runner-privilege.md 2.1: "start" with kind "catalog"
	// carries the catalog key ("task") instead of an account, and the launcher takes everything else from its own
	// runner.json. The launcher accepts both versions; a reply carries the version of the request it answers. An older
	// launcher answers unsupported_version to v 2, which the runner reads as "launcher unavailable".
	launcherSchemaV2 = 2
	launcherSocket   = "/run/cronhub-task-launcher.sock"
	maxLauncherReq   = 4096
	// runnerUnit and runnerCgroup identify the only caller the launcher serves.
	runnerUnit   = "webkit-runner.service"
	runnerCgroup = "/system.slice/" + runnerUnit
	taskPrefix   = "cronhub-task-"
	// execSocketPath is where the runner waits for the task-exec helpers (RuntimeDirectory=webkit-runner).
	execSocketPath = "/run/webkit-runner/exec.sock"
	// deadline_seconds bounds: at least a minute, at most the machine cap plus a minute.
	minTaskDeadline  = 60
	runtimeMaxMargin = 60
	// maxLauncherConns bounds concurrent requests; more wait in the accept queue (never closed): a runner holds at
	// most maxCentralSlots + maxLocalSlots tasks, each with at most one request in flight, plus its probe.
	maxLauncherConns  = 128
	launcherIOTimeout = 30 * time.Second

	capSetgid    = 6
	capSetuid    = 7
	capWakeAlarm = 35
)

// Stable error codes of a launcher reply.
const (
	launcherErrPeer        = "peer_refused"
	launcherErrTooLarge    = "request_too_large"
	launcherErrMalformed   = "malformed"
	launcherErrVersion     = "unsupported_version"
	launcherErrOp          = "unknown_op"
	launcherErrBadRequest  = "bad_request"
	launcherErrConfig      = "config_invalid"
	launcherErrDenyScripts = "deny_scripts"
	launcherErrScriptsOff  = "managed_scripts_disabled"
	launcherErrDenyRoot    = "deny_root"
	launcherErrRootOff     = "root_not_allowed"
	launcherErrJob         = "job_not_allowed"
	launcherErrAccount     = "unknown_account"
	launcherErrDeadline    = "deadline_out_of_range"
	launcherErrSystemd     = "systemd_error"
	// launcherErrConfigRefused: the host checks refused the requested account or the root working directory (L2).
	launcherErrConfigRefused = "config_refused"
	// launcherErrMemory: the machine's memory cap cannot be decided (the host RAM is unknown and runner.json has no fixed
	// byte value, or the cap is below the floor). Nothing starts; the log says why.
	launcherErrMemory = "memory_cap_unknown"
	// launcherErrUnknownTask: launcher/2 named a catalog key that the launcher's runner.json does not have.
	launcherErrUnknownTask = "unknown_task"
)

// launcherFeatureMemoryMax: the launcher accepts memory_max in a start request and applies min(memory_max, machine cap).
const launcherFeatureMemoryMax = "memory_max"

// launcherFeatureMemoryCapUnknown is a negative member of the features reply: the launcher cannot compute the machine
// memory cap now (host RAM unreadable, or the computed cap below the floor, and runner.json has no fixed memory_max),
// so every start would be refused with memory_cap_unknown. It is a members string and not a new reply field because
// the runner decodes replies strictly (decodeJSON disallows unknown fields): a new field would make an older runner
// reject the whole features reply. An older runner ignores the unknown string; its absence (an older launcher, or a
// computable cap) means "unknown / fine" to a newer runner.
const launcherFeatureMemoryCapUnknown = "memory_cap_unknown"

// launcherFeatureMemoryCapUnknownRoot is the narrower report: the cap of the non-root class is computable and only the
// root class's is not (allow_root is set and its cap needs the RAM or falls below the floor). The launcher sends it
// together with memory_cap_unknown (a runner that does not know this string then stays conservative and withdraws
// everything, as before), and a runner that knows it withdraws only root work. When the non-root class fails (alone or
// with root) the launcher sends memory_cap_unknown alone, so the presence of this string means "non-root is fine".
const launcherFeatureMemoryCapUnknownRoot = "memory_cap_unknown_root"

var taskUnitPattern = regexp.MustCompile(`^cronhub-task-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.service$`)

func taskUnitName(id string) string { return taskPrefix + id + ".service" }

// launcherRequest is the launcher/1 schema: one JSON object per connection, at most 4 KiB, unknown fields refused.
type launcherRequest struct {
	V               int    `json:"v"`
	Op              string `json:"op"`
	AttemptID       string `json:"attempt_id,omitempty"`
	Kind            string `json:"kind,omitempty"`
	JobID           string `json:"job_id,omitempty"`
	Account         string `json:"account,omitempty"`
	DeadlineSeconds int    `json:"deadline_seconds,omitempty"`
	// MemoryMax is the job's own memory limit in bytes (script start only; absent: the machine cap). The launcher uses
	// min(MemoryMax, machine cap): a request can lower the cap of its unit, never raise it.
	MemoryMax uint64 `json:"memory_max,omitempty"`
	// Task is the catalog key of a launcher/2 catalog start, and nothing else: no executable, arguments, identity,
	// directory or writable path travels in the request (runner-privilege.md 2.1).
	Task *taskKey `json:"task,omitempty"`
	// peer is what the launcher's peer check learned about the sender (never on the wire); the launcher/1 catalog
	// refusal reads its capabilities.
	peer peerInfo
}

type launcherReply struct {
	V              int      `json:"v"`
	OK             bool     `json:"ok"`
	Error          string   `json:"error,omitempty"`
	Units          []string `json:"units,omitempty"`
	Features       []string `json:"features,omitempty"`
	Loaded         bool     `json:"loaded,omitempty"`
	ActiveState    string   `json:"active_state,omitempty"`
	Result         string   `json:"result,omitempty"`
	ExecMainCode   int32    `json:"exec_main_code,omitempty"`
	ExecMainStatus int32    `json:"exec_main_status,omitempty"`
}

type launcher struct {
	// capLogged: the uncomputable memory cap was logged already (memoryCapClass logs the change, not each probe).
	capLogged  atomic.Bool
	configPath string
	// load reads and validates runner.json on every request (loadConfig; tests replace it, they do not run as root).
	load    func(path string) (config, error)
	manager unitManager
	helper  string
	peer    peerInspect
	// dropIn is the Phase 2 drop-in of the runner unit (catalogLauncherDropInPath); while it exists the runner runs the
	// launcher model and launcher/1 catalog starts are refused.
	dropIn string
	// userDropIn is the Phase 3 drop-in (runnerUserDropInPath): it makes the runner a non-root user, which also means the
	// launcher model, whatever the capability read of the peer says (belt and braces).
	userDropIn string
	// version is the systemd major version, read once at start; 0 if it could not be read (then the properties of
	// the oldest supported version, 239, are used: Type=simple and no OOMPolicy).
	version int
	// unified reports a pure cgroup v2 host; elsewhere MemoryLimit= is set next to MemoryMax=.
	unified func() bool
	// memTotal reads the host's RAM in bytes for the default memory cap (80 % of it); readMemTotal when unset, tests
	// replace it.
	memTotal func() (uint64, error)
	// host is what the host checks read (systemHost when unset; tests replace it).
	host hostView
	// trust replaces trustedExecutable in tests.
	trust func(path string) (string, error)
	conns chan struct{}
}

// launcherModel says why the requesting runner runs the launcher model (runner-privilege.md 3.1), or "" when it does
// not. Any one signal is enough, and a signal that cannot be read counts as present:
//   - runner.json sets execution.catalog_exec "launcher";
//   - the Phase 2 drop-in is installed (a file: no PID race, T26);
//   - the peer process lacks CAP_SETUID, or its capabilities could not be read (the runner resolves "launcher"
//     without it; an in-process runner always holds it).
func (l *launcher) launcherModel(cfg config, peer peerInfo) string {
	if cfg.Execution.catalogLauncher() {
		return "execution.catalog_exec is launcher"
	}
	for _, path := range []string{l.dropIn, l.userDropIn} {
		if path == "" {
			continue
		}
		if _, err := os.Lstat(path); err == nil {
			return path + " is installed"
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Sprintf("cannot tell whether %s is installed (%v)", path, err)
		}
	}
	if peer.capsErr != nil {
		return fmt.Sprintf("the runner's capabilities cannot be read (%v)", peer.capsErr)
	}
	if !peer.setuid {
		return "the runner does not hold CAP_SETUID"
	}
	return ""
}

func (l *launcher) denyFile(name string) string {
	return filepath.Join(filepath.Dir(l.configPath), name)
}

// newProductionLauncher is the launcher of `webkit-runner launcher`, apart from its systemd version (read at start). A
// function of its own so that a test can check the wiring of the peer check and the drop-in path (T21).
func newProductionLauncher(configPath, helper string) *launcher {
	return &launcher{configPath: configPath, load: loadConfig, manager: newSystemdBus(), helper: helper, peer: inspectLauncherPeer, unified: cgroupUnified,
		dropIn: catalogLauncherDropInPath(defaultUnitDir), userDropIn: runnerUserDropInPath(defaultUnitDir),
		conns: make(chan struct{}, maxLauncherConns)}
}

// runLauncher is `webkit-runner launcher`. It never opens a network socket.
func runLauncher(args []string) error {
	if err := setNonDumpable(); err != nil {
		return err
	}
	if len(args) != 2 || args[0] != "--config" || !cleanAbs(args[1]) {
		return errors.New("usage: webkit-runner launcher --config PATH")
	}
	if os.Geteuid() != 0 {
		return errors.New("the task launcher must run as root")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	helper, err := trustedExecutable(self)
	if err != nil {
		return fmt.Errorf("the launcher binary is not a protected root-owned executable: %w", err)
	}
	listener, err := activatedListener()
	if err != nil {
		return err
	}
	l := newProductionLauncher(args[1], helper)
	if v, err := l.manager.Version(); err != nil {
		log.Printf("launcher: cannot read the systemd version (%v); using the systemd 239 property set", err)
	} else {
		l.version = v
	}
	log.Printf("launcher: serving launcher/%d and launcher/%d for %s (systemd %d)", launcherSchema, launcherSchemaV2, runnerCgroup, l.version)
	for {
		l.conns <- struct{}{} // a free place first, then accept: excess requests wait, none is dropped
		conn, err := listener.AcceptUnix()
		if err != nil {
			return err
		}
		go func() {
			defer func() { <-l.conns }()
			l.serve(conn)
		}()
	}
}

// activatedListener takes the socket systemd passes (LISTEN_FDS=1, fd 3). The launcher is only started by its socket
// unit, which owns the path and its mode (0600, root).
func activatedListener() (*net.UnixListener, error) {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1" {
		return nil, errors.New("start the launcher through cronhub-task-launcher.socket")
	}
	_ = os.Unsetenv("LISTEN_PID")
	_ = os.Unsetenv("LISTEN_FDS")
	_ = os.Unsetenv("LISTEN_FDNAMES")
	syscall.CloseOnExec(3)
	file := os.NewFile(3, "cronhub-task-launcher.socket")
	ln, err := net.FileListener(file)
	file.Close()
	if err != nil {
		return nil, err
	}
	unix, ok := ln.(*net.UnixListener)
	if !ok {
		ln.Close()
		return nil, errors.New("the activation socket is not a unix stream socket")
	}
	return unix, nil
}

func cgroupUnified() bool {
	_, err := os.Stat("/sys/fs/cgroup/cgroup.controllers")
	return err == nil
}

// setNonDumpable is the first action of the launcher and of task-exec (4.4, "Not readable by the runner").
func setNonDumpable() error {
	const prSetDumpable = 4
	if _, _, errno := syscall.RawSyscall6(syscall.SYS_PRCTL, prSetDumpable, 0, 0, 0, 0, 0); errno != 0 {
		return fmt.Errorf("prctl(PR_SET_DUMPABLE, 0): %w", errno)
	}
	return nil
}

// serve handles one connection: peer check, one request, one reply.
func (l *launcher) serve(conn *net.UnixConn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(launcherIOTimeout))
	reply, _ := l.handle(conn)
	data, _ := encodeJSONLine(reply)
	_ = conn.SetDeadline(time.Now().Add(launcherIOTimeout))
	_, _ = conn.Write(data)
}

// handle authenticates the peer, reads one request and answers it. The reply carries the version of the request when
// that version was decoded and is one the launcher speaks, launcher/1 otherwise (every runner reads that one).
func (l *launcher) handle(conn *net.UnixConn) (reply launcherReply, req launcherRequest) {
	defer func() {
		reply.V = launcherSchema
		if req.V == launcherSchemaV2 {
			reply.V = launcherSchemaV2
		}
	}()
	peer, err := l.peer(conn)
	cgroup, recheck := peer.cgroup, peer.recheck
	if err == nil && cgroup != runnerCgroup {
		err = fmt.Errorf("peer cgroup %q is not %q", cgroup, runnerCgroup)
	}
	if err != nil {
		log.Printf("launcher: refused a connection: outcome=%s detail=%q", launcherErrPeer, err.Error())
		return launcherReply{Error: launcherErrPeer}, req
	}
	raw, err := io.ReadAll(io.LimitReader(conn, maxLauncherReq+1))
	if err != nil || len(raw) > maxLauncherReq {
		log.Printf("launcher: refused a request: outcome=%s", launcherErrTooLarge)
		return launcherReply{Error: launcherErrTooLarge}, req
	}
	if recheck != nil {
		again, err := recheck()
		if err == nil && again != runnerCgroup {
			err = fmt.Errorf("peer cgroup changed to %q", again)
		}
		if err != nil {
			log.Printf("launcher: refused a connection on the second read: outcome=%s detail=%q", launcherErrPeer, err.Error())
			return launcherReply{Error: launcherErrPeer}, req
		}
	}
	reply = l.process(raw, &req, peer)
	outcome := "ok"
	if !reply.OK {
		outcome = reply.Error
	}
	task := "-"
	if req.Task != nil {
		task = logToken(req.Task.ID) + "@" + logToken(req.Task.Version) + "/" + logToken(req.Task.PolicyID) + "@" + logToken(req.Task.PolicyVersion)
	}
	log.Printf("launcher: v=%d op=%s attempt=%s kind=%s job=%s account=%s task=%s outcome=%s", req.V, logToken(req.Op), logToken(req.AttemptID),
		logToken(req.Kind), logToken(req.JobID), logToken(req.Account), task, outcome)
	return reply, req
}

// logToken keeps a request value printable in the journal: only the shapes the schema accepts are shown verbatim.
func logToken(s string) string {
	if s == "" {
		return "-"
	}
	if len(s) > 64 || !namePattern.MatchString(s) {
		return "(invalid)"
	}
	return s
}

// process decodes and runs one request. The caller has authenticated the peer. *req is set only when the request
// decoded completely.
func (l *launcher) process(raw []byte, req *launcherRequest, peer peerInfo) launcherReply {
	// encoding/json matches member names case-insensitively and keeps the last of duplicate members; launcher/1 and 2
	// take neither, so the names are checked exactly, once each, before the decode (and inside the task member too).
	if err := exactMembers(raw, launcherMembers); err != nil {
		return launcherReply{Error: launcherErrMalformed}
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return launcherReply{Error: launcherErrMalformed}
	}
	if task, ok := members["task"]; ok {
		if err := exactMembers(task, taskKeyMembers); err != nil {
			return launcherReply{Error: launcherErrMalformed}
		}
	}
	var decoded launcherRequest
	if err := decodeJSON(bytes.NewReader(raw), &decoded); err != nil {
		return launcherReply{Error: launcherErrMalformed}
	}
	*req = decoded
	req.peer = peer
	switch req.V {
	case launcherSchema:
		// launcher/1 is unchanged: the catalog key is not one of its members.
		if req.Task != nil {
			return launcherReply{Error: launcherErrMalformed}
		}
	case launcherSchemaV2:
	default:
		return launcherReply{Error: launcherErrVersion}
	}
	switch req.Op {
	case "start":
		if req.V == launcherSchemaV2 && req.Kind == "catalog" {
			// launcher/2 catalog start: the key and nothing the launcher can take from runner.json. job_id is optional
			// (a non-root entry has no use for it; a root entry needs it, see startCatalog), valid when present.
			if !validUUID(req.AttemptID) || req.Task == nil || !req.Task.valid() || req.Account != "" || req.MemoryMax != 0 ||
				(req.JobID != "" && !validUUID(req.JobID)) {
				return launcherReply{Error: launcherErrBadRequest}
			}
			return l.start(req)
		}
		if !validUUID(req.AttemptID) || !validUUID(req.JobID) || (req.Kind != "script" && req.Kind != "catalog") || req.Account == "" || req.Task != nil {
			return launcherReply{Error: launcherErrBadRequest}
		}
		// A per-job limit belongs to a script revision and stays within the platform bounds of memory_max.
		if req.MemoryMax != 0 && (req.Kind != "script" || req.MemoryMax < minJobMemory || req.MemoryMax > maxJobMemory) {
			return launcherReply{Error: launcherErrBadRequest}
		}
		return l.start(req)
	case "stop", "kill", "status":
		if !validUUID(req.AttemptID) || req.Kind != "" || req.JobID != "" || req.Account != "" || req.DeadlineSeconds != 0 || req.MemoryMax != 0 || req.Task != nil {
			return launcherReply{Error: launcherErrBadRequest}
		}
		unit := taskUnitName(req.AttemptID)
		switch req.Op {
		case "stop":
			return l.stop(unit)
		case "kill":
			if err := l.manager.Kill(unit, syscall.SIGKILL); err != nil {
				log.Printf("launcher: kill %s: %v", unit, err)
				return launcherReply{Error: launcherErrSystemd}
			}
			return launcherReply{OK: true}
		default:
			st, err := l.manager.Status(unit)
			if err != nil {
				log.Printf("launcher: status %s: %v", unit, err)
				return launcherReply{Error: launcherErrSystemd}
			}
			return statusReply(st)
		}
	case "features":
		// What this launcher understands beyond launcher/1 (the runner asks once per probe). An older launcher answers
		// unknown_op, which the runner reads as "none": it then does not advertise memory_max/1. Only a reply to this op
		// carries the member, so a runner that does not ask never sees a reply shape it cannot decode.
		if req.AttemptID != "" || req.Kind != "" || req.JobID != "" || req.Account != "" || req.DeadlineSeconds != 0 || req.MemoryMax != 0 || req.Task != nil {
			return launcherReply{Error: launcherErrBadRequest}
		}
		features := []string{launcherFeatureMemoryMax}
		switch l.memoryCapClass() {
		case capClassNonRoot:
			features = append(features, launcherFeatureMemoryCapUnknown)
		case capClassRoot:
			// Both: an older runner reads the first and stays conservative, a newer one reads the second and narrows.
			features = append(features, launcherFeatureMemoryCapUnknown, launcherFeatureMemoryCapUnknownRoot)
		}
		return launcherReply{OK: true, Features: features}
	case "list":
		if req.AttemptID != "" || req.Kind != "" || req.JobID != "" || req.Account != "" || req.DeadlineSeconds != 0 || req.MemoryMax != 0 || req.Task != nil {
			return launcherReply{Error: launcherErrBadRequest}
		}
		names, err := l.manager.List(taskPrefix + "*.service")
		if err != nil {
			log.Printf("launcher: list: %v", err)
			return launcherReply{Error: launcherErrSystemd}
		}
		units := []string{}
		for _, n := range names {
			if taskUnitPattern.MatchString(n) {
				units = append(units, n)
			}
		}
		return launcherReply{OK: true, Units: units}
	}
	return launcherReply{Error: launcherErrOp}
}

var launcherMembers = map[string]bool{"v": true, "op": true, "attempt_id": true, "kind": true, "job_id": true, "account": true,
	"deadline_seconds": true, "memory_max": true, "task": true}

// taskKeyMembers are the members of launcher/2's task object, all required.
var taskKeyMembers = map[string]bool{"task_id": true, "task_version": true, "policy_id": true, "policy_version": true}

// valid: every part of the key has the shape config validation gives catalog IDs and versions. They become separate
// ExecStart= arguments of the helper, and a name never starts with '-'.
func (k taskKey) valid() bool {
	return namePattern.MatchString(k.ID) && namePattern.MatchString(k.Version) && namePattern.MatchString(k.PolicyID) &&
		namePattern.MatchString(k.PolicyVersion)
}

// exactMembers checks that raw is one JSON object whose member names are all in allowed, spelled exactly, each once.
func exactMembers(raw []byte, allowed map[string]bool) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return errors.New("not a JSON object")
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		name, _ := tok.(string)
		if !allowed[name] || seen[name] {
			return fmt.Errorf("member %q is unknown or repeated", name)
		}
		seen[name] = true
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return err
		}
	}
	return nil
}

func statusReply(st unitStatus) launcherReply {
	return launcherReply{OK: true, Loaded: st.Loaded, ActiveState: st.ActiveState, Result: st.Result, ExecMainCode: st.ExecMainCode, ExecMainStatus: st.ExecMainStatus}
}

// stop stops the unit and waits for it; a unit that does not stop gets SIGKILL and a second stop. The answer is the
// status seen before the failed state is reset, so a runner that asks for stop still learns the Result.
func (l *launcher) stop(unit string) launcherReply {
	if err := l.manager.Stop(unit); err != nil {
		log.Printf("launcher: stop %s: %v", unit, err)
	}
	st, err := l.manager.Status(unit)
	if err == nil && (st.ActiveState == "active" || st.ActiveState == "deactivating" || st.ActiveState == "activating") {
		_ = l.manager.Kill(unit, syscall.SIGKILL)
		if err := l.manager.Stop(unit); err != nil {
			log.Printf("launcher: second stop %s: %v", unit, err)
		}
		st, err = l.manager.Status(unit)
	}
	if err != nil {
		log.Printf("launcher: status %s: %v", unit, err)
		return launcherReply{Error: launcherErrSystemd}
	}
	if st.ActiveState != "inactive" && st.ActiveState != "failed" {
		return launcherReply{Error: launcherErrSystemd, Loaded: st.Loaded, ActiveState: st.ActiveState}
	}
	if st.ActiveState == "failed" {
		if err := l.manager.ResetFailed(unit); err != nil {
			log.Printf("launcher: reset-failed %s: %v", unit, err)
		}
	}
	return statusReply(st)
}

// switchOn is the kill-switch rule (4.5): on when the file exists, whatever its owner or mode, and also when stat fails
// with anything but "not found" (fail closed).
func switchOn(path string) bool {
	_, err := os.Lstat(path)
	return err == nil || !errors.Is(err, os.ErrNotExist)
}

// taskSpec is what the launcher decided for a task unit, from its own reading of the configuration.
type taskSpec struct {
	attempt          string
	root             bool
	uid, gid         uint32
	writable         []string
	memoryMax, tasks uint64
	deadline         time.Duration
	// catalog is the key of a launcher/2 catalog entry, and config the runner.json path the helper reads it from: the
	// helper then runs that entry's executable, arguments and directory, never the runner's.
	catalog *taskKey
	config  string
}

func (l *launcher) start(req *launcherRequest) launcherReply {
	cfg, err := l.load(l.configPath)
	if err != nil {
		log.Printf("launcher: runner configuration refused: %v", err)
		return launcherReply{Error: launcherErrConfig}
	}
	if req.Task != nil {
		return l.startCatalog(req, cfg)
	}
	if req.Kind == "catalog" {
		if why := l.launcherModel(cfg, req.peer); why != "" {
			// T21: in the launcher model every catalog entry starts through launcher/2, pinned to runner.json. A
			// launcher/1 catalog start lets the runner name the executable, so on such a machine it can only come from a
			// compromised or stale runner (an in-process runner still draining after the switch; the switch needs a
			// runner restart anyway). It is refused.
			log.Printf("launcher: refused launcher/1 catalog start %s: %s, catalog entries start through launcher/2 only", req.AttemptID, why)
			return launcherReply{Error: launcherErrConfigRefused}
		}
	}
	e := cfg.Execution
	if req.Kind == "script" {
		if switchOn(l.denyFile(denyScriptsFile)) {
			return launcherReply{Error: launcherErrDenyScripts}
		}
		if !e.ManagedScripts {
			return launcherReply{Error: launcherErrScriptsOff}
		}
	}
	if req.DeadlineSeconds < minTaskDeadline || req.DeadlineSeconds > e.maxRun()+runtimeMaxMargin {
		return launcherReply{Error: launcherErrDeadline}
	}
	spec := taskSpec{attempt: req.AttemptID, deadline: time.Duration(req.DeadlineSeconds+runtimeMaxMargin) * time.Second}
	if req.Account == runAsRoot {
		switch {
		case switchOn(l.denyFile(denyRootFile)):
			return launcherReply{Error: launcherErrDenyRoot}
		case e.AllowRoot == nil:
			return launcherReply{Error: launcherErrRootOff}
		case !e.AllowRoot.jobAllowed(req.JobID):
			return launcherReply{Error: launcherErrJob}
		}
		// Only the root directory of this request is checked: a root script's (allow_root.working_directory). A root
		// catalog entry's directory reaches the helper from the runner, which checks it (prepareRunConfig).
		if req.Kind == "script" {
			if err := rootDirProblem(l.hostView(), e.AllowRoot.rootDir()); err != nil {
				log.Printf("launcher: refused root start %s: the root working directory %s %v", req.AttemptID, e.AllowRoot.rootDir(), err)
				return launcherReply{Error: launcherErrConfigRefused}
			}
		}
		spec.root = true
	} else {
		a, ok := e.account(req.Account)
		if !ok {
			return launcherReply{Error: launcherErrAccount}
		}
		// Only the requested account is checked against the host: another account's problem never blocks this one.
		facts, err := readHostFacts(l.hostView())
		if err == nil {
			_, err = checkAccountHost(l.hostView(), facts, a, cfg.protectedPaths())
		}
		if err != nil {
			log.Printf("launcher: refused start %s for account %q: %v", req.AttemptID, a.Name, err)
			return launcherReply{Error: launcherErrConfigRefused}
		}
		spec.uid, spec.gid, spec.writable = a.UID, a.GID, a.writablePaths()
	}
	var limitErr error
	spec.memoryMax, spec.tasks, limitErr = e.limit(spec.root, l.hostMemory())
	if limitErr != nil {
		log.Printf("launcher: refused start %s: %v", req.AttemptID, limitErr)
		return launcherReply{Error: launcherErrMemory}
	}
	spec.memoryMax = jobMemory(spec.memoryMax, req.MemoryMax)
	return l.startUnit(spec)
}

func (l *launcher) startUnit(spec taskSpec) launcherReply {
	props := taskUnitProperties(spec, l.helper, l.version, l.unified())
	if err := l.manager.StartTransient(taskUnitName(spec.attempt), props); err != nil {
		log.Printf("launcher: start %s: %v", taskUnitName(spec.attempt), err)
		return launcherReply{Error: launcherErrSystemd}
	}
	return launcherReply{OK: true}
}

// catalogEntry is the entry of the configuration with this key.
func (c config) catalogEntry(k taskKey) (task, bool) {
	for _, t := range c.Tasks {
		if t.key() == k {
			return t, true
		}
	}
	return task{}, false
}

// startCatalog is the launcher/2 catalog start (runner-privilege.md 2.1). The request names the entry; its uid, gid,
// root flag, writable paths and limits come from the launcher's own reading of runner.json, with the same checks as a
// script of that identity: the root opt-in, deny-root and job_ids for uid 0; the reserved runner identity, the groups,
// the working directory and the writable paths for any other uid. Neither managed_scripts nor allow_root is needed for
// a non-root entry, and deny-scripts does not apply.
func (l *launcher) startCatalog(req *launcherRequest, cfg config) launcherReply {
	e := cfg.Execution
	entry, ok := cfg.catalogEntry(*req.Task)
	if !ok {
		return launcherReply{Error: launcherErrUnknownTask}
	}
	// The runner's run limit of a catalog entry is at most its timeout_seconds (runLimit, Local runLimitSeconds), sent
	// as at least the launcher's minimum (deadlineSeconds): a longer deadline is not the entry's.
	if req.DeadlineSeconds < minTaskDeadline || req.DeadlineSeconds > max(entry.TimeoutSeconds, minTaskDeadline) {
		return launcherReply{Error: launcherErrDeadline}
	}
	key := entry.key()
	spec := taskSpec{attempt: req.AttemptID, deadline: time.Duration(req.DeadlineSeconds+runtimeMaxMargin) * time.Second,
		catalog: &key, config: l.configPath}
	if entry.root() {
		switch {
		case switchOn(l.denyFile(denyRootFile)):
			return launcherReply{Error: launcherErrDenyRoot}
		case e.AllowRoot == nil:
			return launcherReply{Error: launcherErrRootOff}
		case req.JobID == "" || !e.AllowRoot.jobAllowed(req.JobID):
			// A root task always names its job (audit, allow_root.job_ids), as in launcher/1.
			return launcherReply{Error: launcherErrJob}
		}
		if err := rootDirProblem(l.hostView(), filepath.Clean(entry.WorkingDir)); err != nil {
			log.Printf("launcher: refused root catalog start %s: the root working directory %s %v", req.AttemptID, filepath.Clean(entry.WorkingDir), err)
			return launcherReply{Error: launcherErrConfigRefused}
		}
		spec.root = true
	} else {
		facts, err := readHostFacts(l.hostView())
		if err == nil {
			_, err = checkCatalogHost(l.hostView(), facts, entry, cfg.protectedPaths())
		}
		if err != nil {
			log.Printf("launcher: refused catalog start %s for entry %q: %v", req.AttemptID, entry.ID, err)
			return launcherReply{Error: launcherErrConfigRefused}
		}
		spec.uid, spec.gid, spec.writable = entry.UID, entry.GID, entry.ReadWritePaths
	}
	// The helper checks the executable again before it runs it; refusing here keeps a unit from starting for nothing.
	if _, err := l.trusted(entry.Executable); err != nil {
		log.Printf("launcher: refused catalog start %s: the executable of entry %q is not trusted: %v", req.AttemptID, entry.ID, err)
		return launcherReply{Error: launcherErrConfigRefused}
	}
	var limitErr error
	spec.memoryMax, spec.tasks, limitErr = e.limit(spec.root, l.hostMemory())
	if limitErr != nil {
		log.Printf("launcher: refused start %s: %v", req.AttemptID, limitErr)
		return launcherReply{Error: launcherErrMemory}
	}
	return l.startUnit(spec)
}

// trusted is trustedExecutable unless a test replaces it (tests do not own root-owned executables of their own).
func (l *launcher) trusted(path string) (string, error) {
	if l.trust != nil {
		return l.trust(path)
	}
	return trustedExecutable(path)
}

// Classes whose memory cap memoryCapClass can fail to compute.
const (
	capClassNone    = ""
	capClassNonRoot = "non-root" // the non-root class fails (root may too): nothing can start
	capClassRoot    = "root"     // only the root class fails: non-root starts still work
)

// memoryCapClass reports which class of this host cannot compute the machine memory cap (the same
// executionConfig.limit a start uses). A configuration that cannot be loaded says nothing here: the start reports it.
func (l *launcher) memoryCapClass() string {
	if l.load == nil {
		return capClassNone
	}
	cfg, err := l.load(l.configPath)
	if err != nil {
		return capClassNone
	}
	e := cfg.Execution
	mem := l.hostMemory()
	class := capClassNone
	_, _, err = e.limit(false, mem)
	if err != nil {
		class = capClassNonRoot
	} else if e.AllowRoot != nil {
		if _, _, err = e.limit(true, mem); err != nil {
			class = capClassRoot
		}
	}
	if class != capClassNone {
		// Logged on the change only: the runner probes every 30 s.
		if !l.capLogged.Swap(true) {
			log.Printf("launcher: the machine memory cap is not computable (%s): %v", class, err)
		}
		return class
	}
	l.capLogged.Store(false)
	return capClassNone
}

// hostMemory is the host's RAM in bytes, read at every start so that a resized VM is followed; 0 when it cannot be read
// (a cap that needs the RAM is then refused, see executionConfig.limit).
func (l *launcher) hostMemory() uint64 {
	read := l.memTotal
	if read == nil {
		read = readMemTotal
	}
	total, err := read()
	if err != nil {
		log.Printf("launcher: cannot read the host memory: %v", err)
		return 0
	}
	return total
}

// readMemTotal reads MemTotal from /proc/meminfo, in bytes, and asks sysinfo(2) when that fails (no /proc, an
// unexpected format).
func readMemTotal() (uint64, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err == nil {
		total, perr := parseMemTotal(data)
		if perr == nil {
			return total, nil
		}
		err = perr
	}
	var si syscall.Sysinfo_t
	if serr := syscall.Sysinfo(&si); serr != nil {
		return 0, fmt.Errorf("%v; sysinfo: %w", err, serr)
	}
	total := uint64(si.Totalram) * uint64(si.Unit)
	if total == 0 {
		return 0, fmt.Errorf("%v; sysinfo reports no RAM", err)
	}
	return total, nil
}

// parseMemTotal finds the MemTotal line of /proc/meminfo ("MemTotal:  16384000 kB", always kB) and returns bytes.
func parseMemTotal(data []byte) (uint64, error) {
	for _, line := range strings.Split(string(data), "\n") {
		rest, ok := strings.CutPrefix(line, "MemTotal:")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) != 2 || fields[1] != "kB" {
			break
		}
		kb, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil || kb == 0 || kb > (1<<62)/1024 {
			break
		}
		return kb * 1024, nil
	}
	return 0, errors.New("no valid MemTotal in /proc/meminfo")
}

func (l *launcher) hostView() hostView {
	if l.host.readFile == nil {
		return systemHost
	}
	return l.host
}

func variant(sig string, v any) dbusVariant { return dbusVariant{Sig: sig, Value: v} }

func stringList(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}

// taskUnitProperties is the property set of a cronhub-task unit (4.4 step 2). Everything comes from the launcher's
// configuration and the parsed attempt UUID.
func taskUnitProperties(s taskSpec, helper string, version int, unified bool) []unitProperty {
	unitType := "simple" // systemd 239: a failing ExecStart is caught by the runner's wait for the helper instead
	if version >= 240 {
		unitType = "exec"
	}
	args := []string{helper, "task-exec", "--attempt", s.attempt, "--uid", strconv.FormatUint(uint64(s.uid), 10),
		"--gid", strconv.FormatUint(uint64(s.gid), 10)}
	if s.catalog != nil {
		// Separate arguments, each a validated name or the launcher's own configuration path (T22).
		args = append(args, "--config", s.config, "--task-id", s.catalog.ID, "--task-version", s.catalog.Version,
			"--policy-id", s.catalog.PolicyID, "--policy-version", s.catalog.PolicyVersion)
	}
	props := []unitProperty{
		{"Description", variant("s", "CronHub task "+s.attempt)},
		{"Type", variant("s", unitType)},
		{"After", variant("as", stringList([]string{runnerUnit}))},
		{"BindsTo", variant("as", stringList([]string{runnerUnit}))},
		// inactive, not inactive-or-failed: a failed unit stays loaded so its Result can be read, then stop resets it.
		{"CollectMode", variant("s", "inactive")},
		{"RuntimeMaxUSec", variant("t", uint64(s.deadline/time.Microsecond))},
		{"KillMode", variant("s", "control-group")},
		{"NoNewPrivileges", variant("b", true)},
		{"ProtectControlGroups", variant("b", true)},
	}
	if !s.root {
		props = append(props,
			// CAP_WAKE_ALARM keeps the helper's set from being a subset of the runner's (4.4, "Not readable by the runner").
			unitProperty{"CapabilityBoundingSet", variant("t", uint64(1)<<capSetuid|uint64(1)<<capSetgid|uint64(1)<<capWakeAlarm)},
			unitProperty{"ProtectSystem", variant("s", "strict")},
			unitProperty{"ProtectHome", variant("s", "yes")},
			unitProperty{"PrivateTmp", variant("b", true)},
			unitProperty{"PrivateDevices", variant("b", true)},
			unitProperty{"ProtectKernelTunables", variant("b", true)},
			unitProperty{"ProtectKernelModules", variant("b", true)},
		)
		// An account always has its working directory; a catalog entry only its own read_write_paths, if any.
		if len(s.writable) > 0 {
			props = append(props, unitProperty{"ReadWritePaths", variant("as", stringList(s.writable))})
		}
		props = append(props, busHidingProperties()...)
		props = append(props,
			// The runner unit's other restrictions (security review of R3/R4, P2).
			unitProperty{"RestrictNamespaces", variant("t", uint64(0))}, // the allowed namespace types: none
			unitProperty{"LockPersonality", variant("b", true)},
			unitProperty{"RestrictRealtime", variant("b", true)},
			unitProperty{"RestrictAddressFamilies", variant("(bas)", []any{true, stringList([]string{"AF_UNIX", "AF_INET", "AF_INET6"})})},
			unitProperty{"SystemCallFilter", variant("(bas)", []any{false, stringList([]string{"ptrace", "process_vm_readv", "process_vm_writev", "pidfd_getfd"})})},
			unitProperty{"SystemCallErrorNumber", variant("i", int32(syscall.EPERM))},
		)
		if version >= 242 {
			props = append(props, unitProperty{"RestrictSUIDSGID", variant("b", true)})
		}
		if version >= 244 {
			props = append(props, unitProperty{"ProtectKernelLogs", variant("b", true)})
		}
	}
	// A stop (kill message failed, sweep) ends the unit within seconds; then systemd sends SIGKILL to what is left.
	props = append(props, unitProperty{"TimeoutStopUSec", variant("t", uint64(5*time.Second/time.Microsecond))})
	if version >= 243 {
		// The default OOMPolicy=stop would stop the helper with the script, and the runner would get no status.
		props = append(props, unitProperty{"OOMPolicy", variant("s", "continue")})
	}
	// Swap is allowed (owner decision 2026-12-24, Q5): MemorySwapMax= is not set, so a task over MemoryMax= is pushed to
	// swap before it is killed. On cgroup v1 and hybrid hosts MemoryLimit= is the limit, and it does not cover swap.
	props = append(props, unitProperty{"MemoryMax", variant("t", s.memoryMax)})
	if !unified {
		props = append(props, unitProperty{"MemoryLimit", variant("t", s.memoryMax)})
	}
	props = append(props, unitProperty{"TasksMax", variant("t", s.tasks)})
	props = append(props, unitProperty{"ExecStart", variant("a(sasb)", []any{[]any{helper, stringList(args), false}})})
	return props
}

// msRec is MS_REC: the recursive bind that BindReadOnlyPaths= in a unit file uses unless "norbind" is given.
const msRec = 0x4000

// busHidingProperties are the bus-hiding lines of webkit-runner.service as transient properties (managed-scripts.md
// 4.4, T25), for non-root task units only. systemd refuses unit management to a non-root uid, but a task unit's mount
// view is reachable through /proc/<pid>/root by a process with the caller's fsuid and a superset of its capabilities
// (the runner holds CAP_SETUID): without these lines that view still holds the bus socket. Root task units do not get
// them: a root script may use the bus (owner decision). The lines, their order and their '-' prefixes mirror the
// runner unit exactly (TestTaskUnitBusHidingMirrorsTheRunnerUnit): /run/dbus must exist (a missing one fails the unit
// with 226/NAMESPACE, as for the runner), the three bound-back directories are optional.
func busHidingProperties() []unitProperty {
	return []unitProperty{
		{"InaccessiblePaths", variant("as", stringList([]string{"/run/dbus"}))},
		{"TemporaryFileSystem", variant("a(ss)", []any{[]any{"/run/systemd", "ro"}})},
		{"BindReadOnlyPaths", variant("a(ssbt)", []any{
			[]any{"/run/systemd/journal", "/run/systemd/journal", false, uint64(msRec)},
			[]any{"/run/systemd/userdb", "/run/systemd/userdb", true, uint64(msRec)},
			[]any{"/run/systemd/resolve", "/run/systemd/resolve", true, uint64(msRec)},
		})},
	}
}

func encodeJSONLine(v any) ([]byte, error) {
	data, err := json.Marshal(v)
	return append(data, '\n'), err
}
