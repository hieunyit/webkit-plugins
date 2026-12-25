package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Local (offline) scheduling, docs/architecture/local-mode.md. The runner fires the ticks of a schedule the center
// granted to it, inside a bounded window, and reports every tick afterwards. It never receives a command: a grant
// names a catalog task and policy that must already exist in this machine's own catalog.
const (
	localCapability = "local_schedule/1"
	// localOverlapCapability says the runner keeps the per-job overlap state (skip, queue, parallel), reads the run
	// maximum of a grant and verifies the snapshot formats 3 (docs/architecture/managed-scripts.md 3.3, PR R2). The
	// center never sends such a grant to a runner without it.
	localOverlapCapability = "local_overlap/1"
	// localQueueSlack is added to the run maximum in the deadline of a pending (queued) tick: the predecessor may use
	// its whole maximum and still be reaped, then the pending run may start (the same 300 s as the center's queue).
	localQueueSlack   = 300 * time.Second
	policySkip        = "skip"
	policyQueue       = "queue"
	policyParallel    = "parallel"
	maxLocalParallel  = 8
	localSyncInterval = 30 * time.Second
	// localSkewGuard is the clock difference tolerated against the center, both ways. Beyond it the runner suspends
	// itself; inside it, ticks too close to the window edges are not fired so the server never refuses a run.
	localSkewGuard    = time.Minute
	localExpiryMargin = 5 * time.Second
	// localCatchUp is how many past minutes are looked at after a pause in scheduling (no catch-up burst: those
	// ticks are reported missed, never run).
	localCatchUp   = 10 * time.Minute
	localMaxJobs   = 64
	localMaxRun    = 8 // the default of execution.local_slots
	localMaxSpool  = 100
	localDir       = "local"
	localStateFile = "state.json"
	localSpoolDir  = "spool"
	maxSpoolBytes  = 96 << 10

	phaseOffered  = "offered"
	phaseOwned    = "owned"
	phasePaused   = "paused"
	phaseHold     = "hold"
	phaseStopping = "stopping" // a stop was received while a run is in flight; it finishes, nothing new fires
	phaseStopped  = "stopped"  // nothing fires and nothing runs; the center is told, then the snapshot is dropped
)

type localRun struct {
	Tick      time.Time `json:"tick"`
	EventID   string    `json:"event_id"`
	StartedAt time.Time `json:"started_at"`
	// RunAs is what the run was, for a catalog tick (runAsRoot or runAsCatalog), known from the start. It is kept in
	// memory only: the state file is decoded strictly, so a runner downgrade must not meet a member it does not know.
	// A run recovered after a restart has none and its report carries none (the center then falls back to its catalog).
	RunAs string `json:"-"`
}

// localPending is the one tick a queue job keeps while its predecessor runs (managed-scripts.md 3.2): it starts when
// the previous run ends, only inside the offline window and before NotAfter (tick + max run + 300 s); otherwise it is
// reported missed. It is on the runner clock like the rest of the state.
type localPending struct {
	Tick     time.Time `json:"tick"`
	EventID  string    `json:"event_id"`
	NotAfter time.Time `json:"not_after"`
}

// localJobState is the durable snapshot of one job plus its progress. Times are on the runner clock.
type localJobState struct {
	JobID         string    `json:"job_id"`
	RevisionID    string    `json:"revision_id"`
	Digest        string    `json:"digest"`
	Schedule      string    `json:"schedule"`
	Timezone      string    `json:"timezone"`
	TaskID        string    `json:"task_id"`
	TaskVersion   string    `json:"task_version"`
	PolicyID      string    `json:"policy_id"`
	PolicyVersion string    `json:"policy_version"`
	TTLSeconds    int       `json:"offline_ttl_seconds"`
	Phase         string    `json:"phase"`
	OwnedFrom     time.Time `json:"owned_from,omitempty"`
	ValidUntil    time.Time `json:"valid_until,omitempty"`
	LastTick      time.Time `json:"last_tick,omitempty"`
	// LastFired is the latest tick this runner handled (fired, skipped or reported missed), on the tick's own label.
	// It is reported to the center so a release never lets the center tick a label this runner may have fired.
	LastFired time.Time `json:"last_fired,omitempty"`
	// Policy, MaxParallel and MaxRunSeconds come from a snapshot in format 3 (empty and 0 for format 1, which is skip with
	// the catalog timeout).
	Policy        string `json:"concurrency_policy,omitempty"`
	MaxParallel   int    `json:"max_parallel,omitempty"`
	MaxRunSeconds int    `json:"max_run_seconds,omitempty"`
	// MemoryMax is the job's memory limit in bytes from a script snapshot that carries one (0: the machine default).
	MemoryMax int64 `json:"memory_max,omitempty"`
	// Runs are the runs in flight (at most maxRuns) and Pending the queued tick. Running is the one-run field of earlier
	// state files: it is read and turned into a Runs entry at load, and never written again.
	Runs    []localRun    `json:"runs,omitempty"`
	Pending *localPending `json:"pending,omitempty"`
	Running *localRun     `json:"running,omitempty"`
	// A script snapshot (format 2 or 4, managed-scripts.md 6.9): the pinned version, the account and the effective
	// arguments of a scheduled run. The script itself is in the cache, verified before the snapshot was held.
	TaskKind  string          `json:"task_kind,omitempty"`
	Script    *scriptRef      `json:"script,omitempty"`
	RunAs     string          `json:"run_as,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// policy is the effective overlap policy: a snapshot without one is skip.
func (j *localJobState) policy() string {
	if j.Policy == "" {
		return policySkip
	}
	return j.Policy
}

// maxRuns is how many runs of this job may be in flight: max_parallel under parallel, otherwise one.
func (j *localJobState) maxRuns() int {
	if j.policy() == policyParallel && j.MaxParallel >= 2 {
		return min(j.MaxParallel, maxLocalParallel)
	}
	return 1
}

// removeRun drops the run with this event id and reports whether it was there.
func (j *localJobState) removeRun(event string) bool {
	for i, run := range j.Runs {
		if run.EventID == event {
			j.Runs = append(j.Runs[:i:i], j.Runs[i+1:]...)
			return true
		}
	}
	return false
}

type localState struct {
	Version   int                       `json:"version"`
	Jobs      map[string]*localJobState `json:"jobs"`
	Suspended string                    `json:"suspended,omitempty"`
	LastSeen  time.Time                 `json:"last_seen,omitempty"`
}

// localReport is one tick's outcome waiting for delivery. It is a file of its own: a log can be 64 KiB.
type localReport struct {
	binding
	JobID        string     `json:"job_id"`
	RevisionID   string     `json:"revision_id"`
	EventID      string     `json:"event_id"`
	ScheduledFor time.Time  `json:"scheduled_for"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	Status       string     `json:"status"`
	ExitCode     *int       `json:"exit_code,omitempty"`
	Log          string     `json:"log,omitempty"`
	LogTruncated bool       `json:"log_truncated,omitempty"`
	// Reason says why (kill_switch, draining, launcher_unavailable); omitted for a server that does not know it.
	Reason string `json:"reason,omitempty"`
	// RunAs, local_run_as/1: what a started catalog tick actually was, "root" or "catalog" (the entry's own account).
	// It is sent only with a started outcome of a catalog job, and dropped for good by a server that refuses it.
	RunAs string `json:"run_as,omitempty"`
}

type localHolding struct {
	JobID      string `json:"job_id"`
	RevisionID string `json:"revision_id"`
	Digest     string `json:"digest"`
	Status     string `json:"status"`
	// LastFiredTick is the latest tick handled for the job; the center resumes its own ticks only after it.
	LastFiredTick *time.Time `json:"last_fired_tick,omitempty"`
}

type localGrant struct {
	JobID         string `json:"job_id"`
	RevisionID    string `json:"revision_id"`
	State         string `json:"state"`
	Digest        string `json:"digest,omitempty"`
	Schedule      string `json:"schedule,omitempty"`
	Timezone      string `json:"timezone,omitempty"`
	Dialect       string `json:"dialect,omitempty"`
	RulesVersion  int    `json:"rules_version,omitempty"`
	TZDataVersion string `json:"tz_data_version,omitempty"`
	TaskID        string `json:"task_id,omitempty"`
	TaskVersion   string `json:"task_version,omitempty"`
	PolicyID      string `json:"policy_id,omitempty"`
	PolicyVersion string `json:"policy_version,omitempty"`
	OfflineTTL    int    `json:"offline_ttl_seconds,omitempty"`
	// Format 3 (local_overlap/1): all three or none. They are covered by the digest.
	MaxRunSeconds     *int    `json:"max_run_seconds,omitempty"`
	ConcurrencyPolicy *string `json:"concurrency_policy,omitempty"`
	MaxParallel       *int    `json:"max_parallel,omitempty"`
	// A script grant (managed_script/1): format 2, or 4 with an overlap policy other than skip. No task_id/task_version.
	TaskKind        string          `json:"task_kind,omitempty"`
	Script          *scriptRef      `json:"script,omitempty"`
	RunAs           string          `json:"run_as,omitempty"`
	Arguments       json.RawMessage `json:"arguments,omitempty"`
	MemoryMax       *int64          `json:"memory_max,omitempty"` // script grants only, covered by the digest
	EffectiveFrom   time.Time       `json:"effective_from,omitempty"`
	ValidForSeconds *int            `json:"valid_for_seconds,omitempty"`
}

type localSyncReply struct {
	ProtocolVersion int          `json:"protocol_version"`
	ServerTime      time.Time    `json:"server_time"`
	Grants          []localGrant `json:"grants"`
}

type localReportReply struct {
	Status      string `json:"status"`
	ExecutionID string `json:"execution_id,omitempty"`
	AttemptID   string `json:"attempt_id,omitempty"`
}

// localDigestOf mirrors the server's snapshot digest (backend localDigest); the grant is refused when it differs.
func localDigestOf(g localGrant) string {
	if g.TaskKind == taskKindScript {
		return localScriptDigestOf(g)
	}
	if g.TaskKind != "" || g.Script != nil || g.RunAs != "" || g.Arguments != nil || g.MemoryMax != nil {
		return ""
	}
	switch {
	case g.MaxRunSeconds == nil && g.ConcurrencyPolicy == nil && g.MaxParallel == nil:
	case g.MaxRunSeconds != nil && g.ConcurrencyPolicy != nil && g.MaxParallel != nil:
		sum := sha256.Sum256([]byte(fmt.Sprintf("cronhub-local-snapshot/3\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\ntask=%s@%s\npolicy=%s@%s\nttl=%d\nmax_run=%d\nconcurrency=%s\nmax_parallel=%d\n",
			g.JobID, g.RevisionID, g.Dialect, g.RulesVersion, g.Schedule, g.Timezone, g.TaskID, g.TaskVersion, g.PolicyID, g.PolicyVersion, g.OfflineTTL, *g.MaxRunSeconds, *g.ConcurrencyPolicy, *g.MaxParallel)))
		return hex.EncodeToString(sum[:])
	default:
		return "" // half a format 3 grant has no digest it can match
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("cronhub-local-snapshot/1\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\ntask=%s@%s\npolicy=%s@%s\nttl=%d\n",
		g.JobID, g.RevisionID, g.Dialect, g.RulesVersion, g.Schedule, g.Timezone, g.TaskID, g.TaskVersion, g.PolicyID, g.PolicyVersion, g.OfflineTTL)))
	return hex.EncodeToString(sum[:])
}

// localScriptDigestOf mirrors the server's localScriptDigest: format 2, or 4 when the policy is not skip.
func localScriptDigestOf(g localGrant) string {
	args, err := parseArguments(g.Arguments)
	if err != nil || g.Script == nil || g.MaxRunSeconds == nil || g.TaskID != "" || g.TaskVersion != "" {
		return ""
	}
	version, tail := "cronhub-local-snapshot/2", ""
	switch {
	case g.ConcurrencyPolicy == nil && g.MaxParallel == nil:
	case g.ConcurrencyPolicy != nil && g.MaxParallel != nil && *g.ConcurrencyPolicy != policySkip:
		version, tail = "cronhub-local-snapshot/4", fmt.Sprintf("concurrency=%s\nmax_parallel=%d\n", *g.ConcurrencyPolicy, *g.MaxParallel)
	default:
		return ""
	}
	if g.MemoryMax != nil {
		tail += fmt.Sprintf("memory_max=%d\n", *g.MemoryMax)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\nscript=%s@sha256:%s\ninterpreter=%s\nrun_as=%s\narguments=%s\npolicy=%s@%s\nttl=%d\nmax_run=%d\n%s",
		version, g.JobID, g.RevisionID, g.Dialect, g.RulesVersion, g.Schedule, g.Timezone, g.Script.VersionID, g.Script.SHA256, g.Script.Interpreter,
		g.RunAs, canonicalArguments(args), g.PolicyID, g.PolicyVersion, g.OfflineTTL, *g.MaxRunSeconds, tail)))
	return hex.EncodeToString(sum[:])
}

type localScheduler struct {
	r     *runner
	dir   string
	mu    sync.Mutex
	st    localState
	specs map[string]*cronSpec // by digest
	wg    sync.WaitGroup
	// afterFunc arms the deadline of a run (time.AfterFunc; tests record the duration instead of waiting for it).
	afterFunc func(time.Duration, func()) *time.Timer
	// runEnded, when set, is called after a run's goroutine has finished with the state (tests wait on it instead of
	// sleeping; nil in production).
	runEnded func(event string)
	nextSync time.Time
	syncFail int
	nextSend time.Time
	sendFail int
	// stoppedSent names the jobs whose "stopped" holding went out in the sync being applied: only a stop answered
	// to that holding may drop the snapshot, because the center has then seen the last tick fired.
	stoppedSent map[string]bool
	// unknownSpooled names the jobs with an undelivered unknown report, read once per sync.
	unknownSpooled map[string]bool
}

func newLocalScheduler(r *runner) *localScheduler {
	return &localScheduler{r: r, dir: filepath.Join(r.state.dir, localDir), specs: map[string]*cronSpec{}, afterFunc: time.AfterFunc}
}

func (s *localScheduler) now() time.Time { return s.r.nowFunc()() }

// load restores the durable state. A missing or unreadable file means the runner holds nothing (plan line 38: lost
// state is reconciled, never trusted): it schedules nothing until the center offers its snapshots again. A run that
// was in flight when the process ended is turned into an unknown report.
func (s *localScheduler) load() error {
	if err := os.MkdirAll(filepath.Join(s.dir, localSpoolDir), 0700); err != nil {
		return err
	}
	s.st = localState{Version: 1, Jobs: map[string]*localJobState{}}
	data, err := os.ReadFile(filepath.Join(s.dir, localStateFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		var st localState
		if derr := decodeJSON(bytes.NewReader(data), &st); derr != nil || st.Jobs == nil {
			log.Printf("local schedule state is unreadable (%v); holding nothing until the center offers the snapshots again", derr)
			_ = os.Rename(filepath.Join(s.dir, localStateFile), filepath.Join(s.dir, localStateFile+".corrupt"))
		} else {
			s.st = st
		}
	}
	now := s.now()
	for _, job := range s.st.Jobs {
		runs := job.Runs
		if job.Running != nil {
			runs = append(runs, *job.Running) // a state file written before the overlap policy existed
		}
		job.Runs, job.Running = nil, nil
		for _, run := range runs {
			report := s.baseReport(job, run.Tick, run.EventID, "unknown")
			started := run.StartedAt
			report.StartedAt = &started
			if err := s.spool(report); err != nil {
				return err
			}
		}
		if p := job.Pending; p != nil {
			// A queued tick never starts behind an unknown run (managed-scripts.md 3.2): reported missed.
			if err := s.spool(s.baseReport(job, p.Tick, p.EventID, "missed")); err != nil {
				return err
			}
			job.Pending = nil
		}
		// The unknown attempts still hold the machine at the center until they resolve (plan line 48): a tick fired
		// now would be refused and lost, so the job waits for the center's "run" before it fires again.
		if len(runs) > 0 && job.Phase == phaseOwned {
			job.Phase = phaseHold
		}
	}
	if !s.st.LastSeen.IsZero() && now.Before(s.st.LastSeen.Add(-2*time.Second)) {
		s.st.Suspended = "the system clock moved backwards"
	}
	return s.saveLocked()
}

func (s *localScheduler) saveLocked() error {
	return s.r.state.writeIn(s.dir, localStateFile, s.st)
}

func (s *localScheduler) baseReport(job *localJobState, tick time.Time, event, status string) localReport {
	return localReport{binding: s.r.api().runner, JobID: job.JobID, RevisionID: job.RevisionID, EventID: event, ScheduledFor: tick.UTC(), Status: status}
}

func (s *localScheduler) spoolCount() int {
	entries, _ := os.ReadDir(filepath.Join(s.dir, localSpoolDir))
	n := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			n++
		}
	}
	return n
}

func (s *localScheduler) spool(report localReport) error {
	if len(report.Log) > maxLogBytes {
		report.Log, report.LogTruncated = report.Log[:maxLogBytes], true
	}
	name := fmt.Sprintf("%020d-%s.json", report.ScheduledFor.Unix(), report.EventID)
	return s.r.state.writeIn(filepath.Join(s.dir, localSpoolDir), name, report)
}

// step is one pass of the scheduler: clock check, due ticks, report delivery, sync. The loop calls it every second.
func (s *localScheduler) step(ctx context.Context) {
	now := s.now()
	s.mu.Lock()
	if !s.st.LastSeen.IsZero() && now.Before(s.st.LastSeen.Add(-2*time.Second)) && s.st.Suspended == "" {
		s.st.Suspended = "the system clock moved backwards"
		log.Printf("local schedule suspended: %s", s.st.Suspended)
	}
	if now.After(s.st.LastSeen) {
		s.st.LastSeen = now
	}
	s.tickLocked(ctx, now)
	s.mu.Unlock()
	if !now.Before(s.nextSend) {
		s.flush(ctx)
	}
	// local_sync refreshes the runner's last_seen_at and is answered from the capabilities and catalog the center holds,
	// which only a heartbeat sets. Syncing first may be answered from a stale or empty catalog (after a restart the center still holds the previous one) and shows the runner as seen with an empty catalog,
	// because the first cycle waits its random start offset (startOffset) before the heartbeat.
	if !now.Before(s.nextSync) && s.r.heartbeatSent.Load() {
		s.sync(ctx)
	}
}

func (s *localScheduler) run(ctx context.Context) {
	for ctx.Err() == nil {
		s.step(ctx)
		_ = s.r.sleepFunc()(ctx, time.Second)
	}
	s.wg.Wait()
}

func (s *localScheduler) spec(job *localJobState) (*cronSpec, error) {
	if spec := s.specs[job.Digest]; spec != nil {
		return spec, nil
	}
	spec, err := parseCron(job.Schedule, job.Timezone)
	if err != nil {
		return nil, err
	}
	s.specs[job.Digest] = spec
	return spec, nil
}

// tickLocked fires or records the ticks of the current minute and of the few before it. The caller holds s.mu.
func (s *localScheduler) tickLocked(ctx context.Context, now time.Time) {
	cur := now.UTC().Truncate(time.Minute)
	ids := make([]string, 0, len(s.st.Jobs))
	for id := range s.st.Jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	dirty := false
	for _, id := range ids {
		job := s.st.Jobs[id]
		// A pending tick starts, waits or is reported missed before any new tick is looked at.
		if s.promoteLocked(ctx, job, now) {
			dirty = true
		}
		if job.Phase == phaseOffered || job.Phase == phaseStopping || job.Phase == phaseStopped {
			continue
		}
		from := cur
		if !job.LastTick.IsZero() {
			from = job.LastTick.Add(time.Minute)
		}
		if limit := cur.Add(-localCatchUp); from.Before(limit) {
			from = limit
		}
		if !from.After(cur) {
			job.LastTick = cur
			dirty = true
		}
		if s.st.Suspended != "" || job.Phase != phaseOwned || !now.Before(job.ValidUntil.Add(-localExpiryMargin)) {
			continue
		}
		spec, err := s.spec(job)
		if err != nil {
			log.Printf("local job %s has an unusable schedule: %v", job.JobID, err)
			continue
		}
		for _, tick := range spec.between(from, cur) {
			// Ticks near the window edges could be refused by a server whose clock differs a little: not fired.
			if tick.Before(job.OwnedFrom.Add(localSkewGuard)) || !tick.Add(localSkewGuard).Before(job.ValidUntil.Add(-localExpiryMargin)) {
				continue
			}
			if tick.After(job.LastFired) {
				job.LastFired = tick // durable with the Running marker or the progress save below, before anything is sent
				dirty = true
			}
			s.handleTick(ctx, job, tick, tick.Equal(cur), now)
		}
	}
	if dirty {
		if err := s.saveLocked(); err != nil {
			log.Printf("unable to persist local schedule progress: %v", err)
		}
	}
}

func (s *localScheduler) handleTick(ctx context.Context, job *localJobState, tick time.Time, current bool, now time.Time) {
	event, err := newEventID()
	if err != nil {
		return
	}
	// recordOutcome records a tick that did not start: its status, reason and (for a host-check refusal) the log.
	recordOutcome := func(status string, o outcome) {
		if s.spoolCount() >= localMaxSpool {
			log.Printf("local report spool is full; tick %s of job %s is not recorded", tick.Format(time.RFC3339), job.JobID)
			return
		}
		report := s.baseReport(job, tick, event, status)
		report.Reason, report.Log = o.reason, o.log
		if err := s.spool(report); err != nil {
			log.Printf("unable to record %s tick: %v", status, err)
		}
	}
	record := func(status, reason string) { recordOutcome(status, outcome{reason: reason}) }
	switch {
	case !current:
		record("missed", "") // no catch-up burst (plan line 47)
		return
	case s.r.draining.Load():
		// Draining for an upgrade: nothing new starts (managed-scripts.md 2.2), reported with reason draining.
		log.Printf("local job %s: tick %s is skipped_overlap because the runner is draining", job.JobID, tick.Format(time.RFC3339))
		record("skipped_overlap", reasonDraining)
		return
	case len(job.Runs) >= job.maxRuns():
		// The policy table of managed-scripts.md 3.2: skip and a full parallel job skip the tick; queue keeps the oldest
		// pending one and skips the later ones. (An unknown run puts the job in hold, so no tick reaches this point.)
		if job.policy() == policyQueue && job.Pending == nil && s.spoolCount() < localMaxSpool {
			job.Pending = &localPending{Tick: tick, EventID: event, NotAfter: tick.Add(time.Duration(job.runLimitSeconds(nil)) * time.Second).Add(localQueueSlack)}
			if err := s.saveLocked(); err != nil {
				job.Pending = nil
				log.Printf("unable to persist the pending local run: %v", err)
				record("skipped_overlap", "")
			}
			return
		}
		record("skipped_overlap", "")
		return
	case s.spoolCount() >= localMaxSpool:
		log.Printf("local report spool is full; job %s is not started", job.JobID)
		return
	}
	if started, refusal := s.startLocked(ctx, job, tick, event, now); started != startedRun {
		switch started {
		case noCatalogTask:
			recordOutcome("policy_denied", refusal)
		default:
			record("skipped_overlap", "")
		}
	}
}

type startOutcome int

const (
	startedRun    startOutcome = iota
	noCatalogTask              // the task, policy, script or account of the grant cannot run on this machine (policy_denied)
	noSlot                     // the Local pool or max_tasks has no free token
	notPersisted               // the start could not be made durable
)

// startLocked starts one run of the job. The caller holds s.mu and has checked the policy. A refusal of the machine
// (policy_denied) comes with its reason and log, if any.
func (s *localScheduler) startLocked(ctx context.Context, job *localJobState, tick time.Time, event string, now time.Time) (startOutcome, outcome) {
	var t task
	var run func(context.Context) outcome
	limit := time.Duration(min(job.runLimitSeconds(nil), s.r.config.Execution.maxRun())) * time.Second
	if job.TaskKind == taskKindScript {
		args, err := parseArguments(job.Arguments)
		if err != nil {
			return noCatalogTask, outcome{}
		}
		// Only the cache is used here (the scheduler lock is held): a lost entry is policy_denied offline and is
		// fetched again at the next sync (managed-scripts.md 6.6).
		q, refused := s.r.prepareManaged(ctx, managedPlan{id: event, jobID: job.JobID, script: job.Script, runAs: job.RunAs, args: args,
			ids: map[string]string{"CRONHUB_JOB_ID": job.JobID, "CRONHUB_SCHEDULED_FOR": tick.UTC().Format(time.RFC3339)}, limit: limit, memory: uint64(job.MemoryMax), cacheOnly: true})
		if refused != nil {
			return noCatalogTask, *refused
		}
		run = func(ctx context.Context) outcome { return s.r.runManagedTask(ctx, q) }
	} else {
		var err error
		t, err = s.r.catalogTask(assignment{TaskID: job.TaskID, TaskVersion: job.TaskVersion, PolicyID: job.PolicyID, PolicyVersion: job.PolicyVersion})
		if err != nil {
			return noCatalogTask, outcome{}
		}
		if refused := s.r.refusedEntry(event, t); refused != nil {
			return noCatalogTask, *refused
		}
		limit = time.Duration(min(job.runLimitSeconds(&t), s.r.config.Execution.maxRun())) * time.Second
		if s.r.catalogViaLauncher(t) {
			q, refused := s.r.prepareManaged(ctx, managedPlan{id: event, jobID: job.JobID, runAs: catalogRunAs(t), catalog: &t, limit: limit})
			if refused != nil {
				return noCatalogTask, *refused
			}
			run = func(ctx context.Context) outcome { return s.r.runManagedTask(ctx, q) }
		} else {
			task := t
			run = func(ctx context.Context) outcome {
				return s.r.runTask(ctx, task, s.r.config.LogLimitBytes, s.r.patterns)
			}
		}
	}
	// The Local pool (default 8 runs, today's localMaxRun) and the machine-wide max_tasks limit.
	if !s.r.pools().tryAcquire(poolLocal) {
		return noSlot, outcome{}
	}
	started := localRun{Tick: tick, EventID: event, StartedAt: now}
	if job.TaskKind != taskKindScript {
		// What this run is, decided with the entry that is about to run (local_run_as/1): the center does not have to
		// guess it later from a catalog that may have changed.
		started.RunAs = runAsCatalog
		if t.root() {
			started.RunAs = runAsRoot
		}
	}
	job.Runs = append(job.Runs, started)
	if err := s.saveLocked(); err != nil {
		job.removeRun(event)
		s.r.pools().release(poolLocal)
		log.Printf("unable to persist the start of a local run: %v", err)
		return notPersisted, outcome{}
	}
	snapshot := *job
	snapshot.Runs, snapshot.Pending = nil, nil
	s.wg.Add(1)
	go s.execute(ctx, &snapshot, limit, run, started)
	return startedRun, outcome{}
}

// runLimitSeconds is the longest a run of this job may last from its start: the smallest of the catalog entry's
// timeout (when the task is known), the grant's max_run_seconds (format 3) and this machine's cap. Local has no lease
// and so no server ceiling to count down from: the offline window limits when a run may start, never how long it
// lasts (local-mode.md 2.3), and this limit is the only deadline.
//
// A snapshot without the field (format 1) is capped at legacyMaxRunSeconds, the 3600 s the center assumes for it in the
// sibling horizon (managed-scripts.md 2.2): the center sends format 1 only for a revision of exactly that maximum, and
// a run that outlived the horizon would let a fan-out sibling be declared missed while it is still valid.
//
// With t == nil (the deadline of a pending tick, computed before any task is looked up) only the grant counts; a queue
// grant always carries max_run_seconds, so the 6 h fallback is never used in practice.
func (j *localJobState) runLimitSeconds(t *task) int {
	limit := defaultMaxRunSeconds
	if t != nil {
		limit = t.TimeoutSeconds
	}
	if j.MaxRunSeconds > 0 {
		limit = min(limit, j.MaxRunSeconds)
	} else {
		limit = min(limit, legacyMaxRunSeconds)
	}
	return limit
}

// promoteLocked settles the pending tick of a job: it is dropped and reported missed when the job no longer owns its
// schedule (stop, pause, hold, suspension, drain), when the offline window is over, or at not_after; it starts when the
// predecessor is gone and a slot is free; otherwise it keeps waiting. It reports whether the state changed.
func (s *localScheduler) promoteLocked(ctx context.Context, job *localJobState, now time.Time) bool {
	p := job.Pending
	if p == nil {
		return false
	}
	switch {
	case ctx.Err() != nil:
		// The runner is shutting down: the tick was never started, so it is a missed tick, not an unknown run.
		return s.dropPendingLocked(job, "the runner is shutting down")
	case job.Phase != phaseOwned || s.st.Suspended != "":
		return s.dropPendingLocked(job, "the job no longer owns its schedule")
	case s.r.draining.Load():
		return s.dropPendingLocked(job, "the runner is draining")
	case !now.Before(job.ValidUntil.Add(-localExpiryMargin)):
		return s.dropPendingLocked(job, "the offline window is over")
	case !now.Before(p.NotAfter):
		return s.dropPendingLocked(job, "its deadline passed")
	case len(job.Runs) >= job.maxRuns():
		return false // the predecessor is still running
	}
	job.Pending = nil
	switch started, refusal := s.startLocked(ctx, job, p.Tick, p.EventID, now); started {
	case startedRun:
		return true
	case noCatalogTask:
		if s.spoolCount() < localMaxSpool {
			report := s.baseReport(job, p.Tick, p.EventID, "policy_denied")
			report.Reason, report.Log = refusal.reason, refusal.log
			_ = s.spool(report)
		}
	default:
		job.Pending = p // no free slot yet (or not persisted): wait for the next pass, not_after bounds it
		return false
	}
	return true
}

// dropPendingLocked reports the pending tick missed and forgets it. The tick stays inside LastFired, so the center never
// ticks it again after a release. The caller persists the state.
func (s *localScheduler) dropPendingLocked(job *localJobState, reason string) bool {
	p := job.Pending
	if p == nil {
		return false
	}
	job.Pending = nil
	log.Printf("local job %s: the pending tick %s is reported missed: %s", job.JobID, p.Tick.Format(time.RFC3339), reason)
	if s.spoolCount() >= localMaxSpool {
		log.Printf("local report spool is full; the missed pending tick %s of job %s is not recorded", p.Tick.Format(time.RFC3339), job.JobID)
		return true
	}
	report := s.baseReport(job, p.Tick, p.EventID, "missed")
	if s.r.draining.Load() {
		report.Reason = reasonDraining
	}
	if err := s.spool(report); err != nil {
		log.Printf("unable to record the missed pending tick: %v", err)
	}
	return true
}

func (s *localScheduler) execute(ctx context.Context, job *localJobState, limit time.Duration, task func(context.Context) outcome, run localRun) {
	defer s.wg.Done()
	defer func() {
		if s.runEnded != nil {
			s.runEnded(run.EventID)
		}
	}()
	released := false
	release := func() {
		if !released {
			released = true
			s.r.pools().release(poolLocal)
		}
	}
	defer release()
	runCtx, cancel := context.WithCancelCause(ctx)
	timer := s.afterFunc(limit, func() { cancel(errTimedOut) })
	result := task(runCtx)
	timer.Stop()
	cancel(nil)
	release() // before the pending tick is looked at: its predecessor's token is the one it may take
	finished := s.now()
	status := result.status
	switch status {
	case "succeeded", "failed", "timed_out", "policy_denied":
	default:
		status = "unknown" // cancelled (shutdown) or unconfirmed: the process may still have done work
	}
	report := s.baseReport(job, run.Tick, run.EventID, status)
	started := run.StartedAt
	if status == "policy_denied" {
		// Nothing started (the launcher could not be reached): a tick that did not run, with its reason.
		report.Reason = result.reason
	} else {
		report.StartedAt = &started
		report.RunAs = run.RunAs
	}
	if status != "unknown" && status != "policy_denied" {
		report.FinishedAt = &finished
		report.ExitCode = result.exitCode
	}
	report.Log, report.LogTruncated = result.log, result.logTruncated
	if status == "failed" {
		report.Reason = result.reason // kill_switch
	}
	// The report is durable before the run marker is dropped: a crash in between replays the same event id.
	if err := s.spool(report); err != nil {
		log.Printf("unable to persist the result of local job %s (kept as running, reported unknown after a restart): %v", job.JobID, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.st.Jobs[job.JobID]; current != nil {
		current.removeRun(run.EventID)
		if status == "unknown" && current.Phase == phaseOwned {
			// An unknown run blocks every policy (managed-scripts.md 3.2): the process may still be working, so
			// nothing new starts, and the pending tick is dropped, until the center answers run again.
			current.Phase = phaseHold
		}
		s.promoteLocked(ctx, current, finished)
		if current.Phase == phaseStopping && len(current.Runs) == 0 {
			current.Phase = phaseStopped // idle now: the next sync tells the center it may release
		}
	}
	if err := s.saveLocked(); err != nil {
		log.Printf("unable to persist the end of a local run: %v", err)
	}
}

// flush delivers spooled reports oldest first and stops at the first transient failure so order is kept.
func (s *localScheduler) flush(ctx context.Context) {
	dir := filepath.Join(s.dir, localSpoolDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(dir, name)
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		data, rerr := readBounded(file, maxSpoolBytes)
		file.Close()
		var report localReport
		if rerr != nil || decodeJSON(bytes.NewReader(data), &report) != nil || report.binding != s.r.api().runner || !validUUID(report.EventID) {
			log.Printf("local report %s is unreadable or for another binding; moving it aside", name)
			s.reject(path, name, 0)
			continue
		}
		err = s.r.api().localReport(ctx, report)
		if err == nil {
			_ = os.Remove(path)
			_ = syncDir(dir)
			s.sendFail = 0
			continue
		}
		var status *statusError
		if code, ok := rejected(err); ok && !(errors.As(err, &status) && status.code == "local_report_not_due") {
			log.Printf("server permanently refused local report %s with status %d; audit copy kept in %s/", name, code, rejectedDir)
			s.reject(path, name, code)
			continue
		}
		s.sendFail++
		s.nextSend = s.now().Add(max(backoffDelay(time.Second, time.Minute, s.sendFail-1, s.r.jitterFunc()), retryAfterDelay(err, s.r.jitterFunc())))
		return
	}
}

func (s *localScheduler) reject(path, name string, status int) {
	dir := filepath.Join(s.dir, rejectedDir)
	if err := os.MkdirAll(dir, 0700); err == nil {
		if data, err := os.ReadFile(path); err == nil {
			_ = s.r.state.writeIn(dir, fmt.Sprintf("%s-%d-%s", s.now().UTC().Format("20060102T150405Z"), status, name), json.RawMessage(data))
			s.r.state.pruneRejected(dir, s.now())
		}
	}
	_ = os.Remove(path)
}

// sync tells the center what the runner holds and applies its grants.
func (s *localScheduler) sync(ctx context.Context) {
	s.mu.Lock()
	sent := s.now()
	holdings := s.holdingsLocked(sent)
	stopped := map[string]bool{}
	for _, h := range holdings {
		if h.Status == "stopped" {
			stopped[h.JobID] = true
		}
	}
	s.mu.Unlock()
	reply, err := s.r.api().localSync(ctx, holdings)
	received := s.now()
	if err != nil {
		s.syncFail++
		s.nextSync = received.Add(max(backoffDelay(5*time.Second, time.Minute, s.syncFail-1, s.r.jitterFunc()), retryAfterDelay(err, s.r.jitterFunc())))
		log.Printf("local schedule sync failed (running on the cached grant until it expires): %v", err)
		return
	}
	s.syncFail = 0
	s.nextSync = received.Add(localSyncInterval)
	s.prefetchScripts(ctx, reply.Grants)
	defer func() { s.r.cache.evict(s.r.referencedScripts()) }()
	unknown := s.unknownJobs() // one pass over the spool per sync, outside the lock
	s.mu.Lock()
	defer s.mu.Unlock()
	midpoint := sent.Add(received.Sub(sent) / 2)
	skew := reply.ServerTime.Sub(midpoint)
	trusted := skew < localSkewGuard && skew > -localSkewGuard
	switch {
	case !trusted:
		if s.st.Suspended == "" {
			log.Printf("local schedule suspended: the clock differs from the server by %s", skew.Round(time.Second))
		}
		s.st.Suspended = fmt.Sprintf("the clock differs from the server by %s", skew.Round(time.Second))
	case s.st.Suspended != "":
		log.Printf("local schedule resumed: %s", "the clock agrees with the server again")
		s.st.Suspended = ""
		// No catch-up for the suspended time.
		for _, job := range s.st.Jobs {
			job.LastTick = received.UTC().Truncate(time.Minute)
		}
	}
	s.stoppedSent, s.unknownSpooled = stopped, unknown
	for _, g := range reply.Grants {
		s.applyLocked(g, sent, reply.ServerTime, trusted)
	}
	s.stoppedSent, s.unknownSpooled = nil, nil
	if err := s.saveLocked(); err != nil {
		log.Printf("unable to persist local schedule state: %v", err)
	}
}

func (s *localScheduler) holdingsLocked(now time.Time) []localHolding {
	out := make([]localHolding, 0, len(s.st.Jobs))
	for _, job := range s.st.Jobs {
		status := "active"
		switch {
		case job.Phase == phaseStopped:
			status = "stopped" // idle and not firing: the center may release (never while a run is in flight)
		case s.st.Suspended != "":
			status = "suspended"
		case job.Phase == phasePaused:
			status = "paused"
		case job.Phase == phaseOwned && !now.Before(job.ValidUntil.Add(-localExpiryMargin)):
			status = "expired"
		}
		h := localHolding{JobID: job.JobID, RevisionID: job.RevisionID, Digest: job.Digest, Status: status}
		if !job.LastFired.IsZero() {
			last := job.LastFired
			h.LastFiredTick = &last
		}
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JobID < out[j].JobID })
	return out
}

// applyLocked applies one grant. Anything that would start or extend work needs a trusted clock and a snapshot whose
// digest matches its fields; stopping and pausing are always honoured.
func (s *localScheduler) applyLocked(g localGrant, sent, server time.Time, trusted bool) {
	if !validUUID(g.JobID) || (g.RevisionID != "" && !validUUID(g.RevisionID)) {
		return
	}
	job := s.st.Jobs[g.JobID]
	switch g.State {
	case "stop":
		if job == nil {
			return
		}
		// A pending tick is dropped and reported missed at stop (managed-scripts.md 3.3), before anything else.
		s.dropPendingLocked(job, "the center asked the runner to stop")
		if len(job.Runs) > 0 {
			job.Phase = phaseStopping // finishes the runs in flight, then reports stopped
			return
		}
		// Nothing fires from here on, before any acknowledgement. The snapshot stays until the center has seen the
		// stopped holding with the last tick (the next sync) and answers stop to it.
		if job.Phase == phaseStopped && s.stoppedSent[job.JobID] {
			delete(s.st.Jobs, g.JobID)
			return
		}
		job.Phase = phaseStopped
		return
	case "offer", "run", "pause", "hold":
	default:
		return
	}
	if g.State == "offer" || job == nil || job.Digest != g.Digest {
		if !trusted || !s.acceptSnapshot(g) {
			return
		}
		if job != nil && len(job.Runs) > 0 {
			return
		}
		if job == nil && len(s.st.Jobs) >= localMaxJobs {
			return
		}
		if job == nil || job.Digest != g.Digest {
			if job != nil {
				s.dropPendingLocked(job, "the snapshot was replaced") // no run is in flight here, a pending tick must not vanish unreported
			}
			job = &localJobState{JobID: g.JobID, RevisionID: g.RevisionID, Digest: g.Digest, Schedule: g.Schedule, Timezone: g.Timezone,
				TaskID: g.TaskID, TaskVersion: g.TaskVersion, PolicyID: g.PolicyID, PolicyVersion: g.PolicyVersion, TTLSeconds: g.OfflineTTL, Phase: phaseOffered,
				TaskKind: g.TaskKind, Script: g.Script, RunAs: g.RunAs, Arguments: g.Arguments}
			if g.ConcurrencyPolicy != nil {
				job.Policy, job.MaxParallel = *g.ConcurrencyPolicy, *g.MaxParallel
			}
			if g.MaxRunSeconds != nil {
				job.MaxRunSeconds = *g.MaxRunSeconds // format 3, or any script snapshot
			}
			if g.MemoryMax != nil {
				job.MemoryMax = *g.MemoryMax
			}
			s.st.Jobs[g.JobID] = job
		}
		if g.State == "offer" {
			job.Phase = phaseOffered // persisted, then acknowledged by holding it in the next sync
			return
		}
		return // run/pause/hold for a snapshot just taken: wait for the acknowledgement round
	}
	if g.ValidForSeconds == nil {
		return
	}
	validUntil := sent.Add(time.Duration(*g.ValidForSeconds) * time.Second)
	switch g.State {
	case "run":
		if !trusted {
			return
		}
		if s.unknownSpooled[job.JobID] {
			// An unknown report of this job is still waiting for delivery: the center has not seen the unresolved
			// attempt yet, so it can answer run. Nothing may start until the report is delivered and the center holds.
			job.Phase = phaseHold
			if validUntil.After(job.ValidUntil) {
				job.ValidUntil = validUntil
			}
			break
		}
		job.Phase = phaseOwned
		job.OwnedFrom = sent.Add(g.EffectiveFrom.Sub(server))
		job.ValidUntil = validUntil
	case "pause":
		job.Phase = phasePaused
		s.dropPendingLocked(job, "the job is paused")
		if trusted && validUntil.After(job.ValidUntil) {
			job.ValidUntil = validUntil
		}
	case "hold":
		job.Phase = phaseHold
		s.dropPendingLocked(job, "an unresolved attempt holds the job")
		if trusted && validUntil.After(job.ValidUntil) {
			job.ValidUntil = validUntil
		}
	}
	if g.State != "run" && job.OwnedFrom.IsZero() {
		job.OwnedFrom = sent.Add(g.EffectiveFrom.Sub(server))
	}
}

// acceptSnapshot checks that a grant is self-consistent and runnable here: known dialect and rules, the digest of
// its own fields, a schedule this runner can evaluate, and a task and policy present in the local catalog.
func (s *localScheduler) acceptSnapshot(g localGrant) bool {
	if g.Dialect != cronDialect || g.RulesVersion != cronRulesVersion || g.OfflineTTL < 1 || !validUUID(g.RevisionID) {
		log.Printf("ignoring a local grant for job %s: unsupported dialect or rules", g.JobID)
		return false
	}
	if g.Digest == "" || localDigestOf(g) != g.Digest {
		log.Printf("ignoring a local grant for job %s: the digest does not match its content", g.JobID)
		return false
	}
	if g.ConcurrencyPolicy != nil && !validOverlap(g) {
		log.Printf("ignoring a local grant for job %s: the overlap policy or the run maximum is out of range", g.JobID)
		return false
	}
	if _, err := parseCron(g.Schedule, g.Timezone); err != nil {
		log.Printf("ignoring a local grant for job %s: %v", g.JobID, err)
		return false
	}
	if g.TaskKind == taskKindScript {
		if err := s.acceptScript(g); err != nil {
			log.Printf("ignoring a local grant for job %s: %v", g.JobID, err)
			return false
		}
		return true
	}
	if _, err := s.r.catalogTask(assignment{TaskID: g.TaskID, TaskVersion: g.TaskVersion, PolicyID: g.PolicyID, PolicyVersion: g.PolicyVersion}); err != nil {
		log.Printf("ignoring a local grant for job %s: %v", g.JobID, err)
		return false
	}
	return true
}

// acceptScript checks a script grant against this machine: the version is valid and in the cache (fetched and verified
// by the sync before the grant is applied, so ownership never starts without the code on disk, 6.6), and the
// interpreter and the account are configured here. Conditions that come and go (the launcher, a kill switch) do not
// refuse the snapshot: its ticks are then reported policy_denied with their reason.
func (s *localScheduler) acceptScript(g localGrant) error {
	e := s.r.config.Execution
	if err := g.Script.validate(); err != nil {
		return err
	}
	if g.MaxRunSeconds == nil || *g.MaxRunSeconds < minMaxRunSeconds || *g.MaxRunSeconds > defaultMaxRunSeconds {
		return errors.New("the run maximum of the script grant is out of range")
	}
	if g.MemoryMax != nil && (*g.MemoryMax < minJobMemory || *g.MemoryMax > maxJobMemory) {
		return errors.New("the memory limit of the script grant is out of range")
	}
	if _, err := parseArguments(g.Arguments); err != nil {
		return err
	}
	if !e.ManagedScripts {
		return errors.New("managed scripts are not enabled on this machine")
	}
	if _, ok := e.Interpreters[g.Script.Interpreter]; !ok {
		return fmt.Errorf("interpreter %s is not configured on this machine", g.Script.Interpreter)
	}
	if g.RunAs == runAsRoot {
		if e.AllowRoot == nil || !e.AllowRoot.jobAllowed(g.JobID) {
			return errors.New("root is not allowed for this job on this machine")
		}
	} else if _, ok := e.account(g.RunAs); !ok {
		return fmt.Errorf("account %q is not configured on this machine", g.RunAs)
	}
	if content, ok := s.r.cache.get(g.Script.SHA256); !ok || len(content) != g.Script.Size {
		return errors.New("the script is not cached and verified")
	}
	return nil
}

// prefetchScripts fetches and verifies the scripts of the grants of a sync reply that are not cached yet. It runs
// before the grants are applied and without the scheduler lock (a fetch is a network call).
func (s *localScheduler) prefetchScripts(ctx context.Context, grants []localGrant) {
	for _, g := range grants {
		if g.TaskKind != taskKindScript || g.Script.validate() != nil || g.State == "stop" {
			continue
		}
		if _, ok := s.r.cache.get(g.Script.SHA256); ok {
			continue
		}
		if _, err := s.r.scriptContent(ctx, *g.Script); err != nil {
			log.Printf("local job %s: %v", g.JobID, err)
		}
	}
}

// validOverlap checks the format 3 fields of a grant (all three are present, the digest has already matched): a known
// policy, max_parallel 2-8 exactly with parallel and 1 otherwise, and a run maximum inside the platform bounds.
func validOverlap(g localGrant) bool {
	if g.MaxParallel == nil || g.MaxRunSeconds == nil {
		return false
	}
	if *g.MaxRunSeconds < minMaxRunSeconds || *g.MaxRunSeconds > defaultMaxRunSeconds {
		return false
	}
	switch *g.ConcurrencyPolicy {
	case policySkip, policyQueue:
		return *g.MaxParallel == 1
	case policyParallel:
		return *g.MaxParallel >= 2 && *g.MaxParallel <= maxLocalParallel
	}
	return false
}

// unknownJobs lists the jobs that have a report with status unknown still waiting for delivery in the spool.
func (s *localScheduler) unknownJobs() map[string]bool {
	out := map[string]bool{}
	dir := filepath.Join(s.dir, localSpoolDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		file, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		data, rerr := readBounded(file, maxSpoolBytes)
		file.Close()
		var report localReport
		if rerr == nil && decodeJSON(bytes.NewReader(data), &report) == nil && report.Status == "unknown" {
			out[report.JobID] = true
		}
	}
	return out
}
