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
	localCapability   = "local_schedule/1"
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
	Running   *localRun `json:"running,omitempty"`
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
	JobID           string    `json:"job_id"`
	RevisionID      string    `json:"revision_id"`
	State           string    `json:"state"`
	Digest          string    `json:"digest,omitempty"`
	Schedule        string    `json:"schedule,omitempty"`
	Timezone        string    `json:"timezone,omitempty"`
	Dialect         string    `json:"dialect,omitempty"`
	RulesVersion    int       `json:"rules_version,omitempty"`
	TZDataVersion   string    `json:"tz_data_version,omitempty"`
	TaskID          string    `json:"task_id,omitempty"`
	TaskVersion     string    `json:"task_version,omitempty"`
	PolicyID        string    `json:"policy_id,omitempty"`
	PolicyVersion   string    `json:"policy_version,omitempty"`
	OfflineTTL      int       `json:"offline_ttl_seconds,omitempty"`
	EffectiveFrom   time.Time `json:"effective_from,omitempty"`
	ValidForSeconds *int      `json:"valid_for_seconds,omitempty"`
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
	sum := sha256.Sum256([]byte(fmt.Sprintf("cronhub-local-snapshot/1\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\ntask=%s@%s\npolicy=%s@%s\nttl=%d\n",
		g.JobID, g.RevisionID, g.Dialect, g.RulesVersion, g.Schedule, g.Timezone, g.TaskID, g.TaskVersion, g.PolicyID, g.PolicyVersion, g.OfflineTTL)))
	return hex.EncodeToString(sum[:])
}

type localScheduler struct {
	r        *runner
	dir      string
	mu       sync.Mutex
	st       localState
	specs    map[string]*cronSpec // by digest
	running  map[string]bool
	wg       sync.WaitGroup
	nextSync time.Time
	syncFail int
	nextSend time.Time
	sendFail int
	// stoppedSent names the jobs whose "stopped" holding went out in the sync being applied: only a stop answered
	// to that holding may drop the snapshot, because the center has then seen the last tick fired.
	stoppedSent map[string]bool
}

func newLocalScheduler(r *runner) *localScheduler {
	return &localScheduler{r: r, dir: filepath.Join(r.state.dir, localDir), specs: map[string]*cronSpec{}, running: map[string]bool{}}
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
		if job.Running == nil {
			continue
		}
		run := job.Running
		report := s.baseReport(job, run.Tick, run.EventID, "unknown")
		started := run.StartedAt
		report.StartedAt = &started
		if err := s.spool(report); err != nil {
			return err
		}
		job.Running = nil
		// The unknown attempt still holds the machine at the center until it resolves (plan line 48): a tick fired
		// now would be refused and lost, so the job waits for the center's "run" before it fires again.
		if job.Phase == phaseOwned {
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
	if !now.Before(s.nextSync) {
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
	record := func(status string) {
		if s.spoolCount() >= localMaxSpool {
			log.Printf("local report spool is full; tick %s of job %s is not recorded", tick.Format(time.RFC3339), job.JobID)
			return
		}
		if err := s.spool(s.baseReport(job, tick, event, status)); err != nil {
			log.Printf("unable to record %s tick: %v", status, err)
		}
	}
	switch {
	case !current:
		record("missed") // no catch-up burst (plan line 47)
		return
	case job.Running != nil || s.running[job.JobID]:
		record("skipped_overlap") // forbid is the only concurrency policy (plan line 48)
		return
	case s.r.draining.Load():
		// Draining for an upgrade: nothing new starts (managed-scripts.md 2.2). The wire has no reason field before
		// R3 adds it, so the tick is reported skipped_overlap and the reason is in the log.
		log.Printf("local job %s: tick %s is skipped_overlap because the runner is draining", job.JobID, tick.Format(time.RFC3339))
		record("skipped_overlap")
		return
	case s.spoolCount() >= localMaxSpool:
		log.Printf("local report spool is full; job %s is not started", job.JobID)
		return
	}
	t, err := s.r.catalogTask(assignment{TaskID: job.TaskID, TaskVersion: job.TaskVersion, PolicyID: job.PolicyID, PolicyVersion: job.PolicyVersion})
	if err != nil {
		record("policy_denied")
		return
	}
	// The Local pool (default 8 runs, today's localMaxRun) and the machine-wide max_tasks limit.
	if !s.r.pools().tryAcquire(poolLocal) {
		record("skipped_overlap")
		return
	}
	job.Running = &localRun{Tick: tick, EventID: event, StartedAt: now}
	if err := s.saveLocked(); err != nil {
		job.Running = nil
		s.r.pools().release(poolLocal)
		log.Printf("unable to persist the start of a local run: %v", err)
		return
	}
	s.running[job.JobID] = true
	snapshot := *job
	s.wg.Add(1)
	go s.execute(ctx, &snapshot, t, *job.Running)
}

func (s *localScheduler) execute(ctx context.Context, job *localJobState, t task, run localRun) {
	defer s.wg.Done()
	defer s.r.pools().release(poolLocal)
	runCtx, cancel := context.WithCancelCause(ctx)
	timer := time.AfterFunc(time.Duration(t.TimeoutSeconds)*time.Second, func() { cancel(errTimedOut) })
	result := s.r.runTask(runCtx, t, s.r.config.LogLimitBytes, s.r.patterns)
	timer.Stop()
	cancel(nil)
	finished := s.now()
	status := result.status
	switch status {
	case "succeeded", "failed", "timed_out":
	default:
		status = "unknown" // cancelled (shutdown) or unconfirmed: the process may still have done work
	}
	report := s.baseReport(job, run.Tick, run.EventID, status)
	started := run.StartedAt
	report.StartedAt = &started
	if status != "unknown" {
		report.FinishedAt = &finished
		report.ExitCode = result.exitCode
	}
	report.Log, report.LogTruncated = result.log, result.logTruncated
	// The report is durable before the run marker is dropped: a crash in between replays the same event id.
	if err := s.spool(report); err != nil {
		log.Printf("unable to persist the result of local job %s (kept as running, reported unknown after a restart): %v", job.JobID, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, job.JobID)
	if current := s.st.Jobs[job.JobID]; current != nil {
		current.Running = nil
		if current.Phase == phaseStopping {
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
		s.nextSend = s.now().Add(backoffDelay(time.Second, time.Minute, s.sendFail-1, s.r.jitterFunc()))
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
		s.nextSync = received.Add(backoffDelay(5*time.Second, time.Minute, s.syncFail-1, s.r.jitterFunc()))
		log.Printf("local schedule sync failed (running on the cached grant until it expires): %v", err)
		return
	}
	s.syncFail = 0
	s.nextSync = received.Add(localSyncInterval)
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
	s.stoppedSent = stopped
	for _, g := range reply.Grants {
		s.applyLocked(g, sent, reply.ServerTime, trusted)
	}
	s.stoppedSent = nil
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
		if job.Running != nil || s.running[job.JobID] {
			job.Phase = phaseStopping // finishes the run in flight, then reports stopped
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
		if job != nil && (job.Running != nil || s.running[job.JobID]) {
			return
		}
		if job == nil && len(s.st.Jobs) >= localMaxJobs {
			return
		}
		if job == nil || job.Digest != g.Digest {
			job = &localJobState{JobID: g.JobID, RevisionID: g.RevisionID, Digest: g.Digest, Schedule: g.Schedule, Timezone: g.Timezone,
				TaskID: g.TaskID, TaskVersion: g.TaskVersion, PolicyID: g.PolicyID, PolicyVersion: g.PolicyVersion, TTLSeconds: g.OfflineTTL, Phase: phaseOffered}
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
		job.Phase = phaseOwned
		job.OwnedFrom = sent.Add(g.EffectiveFrom.Sub(server))
		job.ValidUntil = validUntil
	case "pause":
		job.Phase = phasePaused
		if trusted && validUntil.After(job.ValidUntil) {
			job.ValidUntil = validUntil
		}
	case "hold":
		job.Phase = phaseHold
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
	if localDigestOf(g) != g.Digest {
		log.Printf("ignoring a local grant for job %s: the digest does not match its content", g.JobID)
		return false
	}
	if _, err := parseCron(g.Schedule, g.Timezone); err != nil {
		log.Printf("ignoring a local grant for job %s: %v", g.JobID, err)
		return false
	}
	if _, err := s.r.catalogTask(assignment{TaskID: g.TaskID, TaskVersion: g.TaskVersion, PolicyID: g.PolicyID, PolicyVersion: g.PolicyVersion}); err != nil {
		log.Printf("ignoring a local grant for job %s: %v", g.JobID, err)
		return false
	}
	return true
}
