package backend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/calendar"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

// Local (offline) mode, docs/architecture/local-mode.md. The runner owns the schedule of a Local job for a bounded
// window; the center only decides, per machine, whether the runner may run (grant) and records what it reports.
//
// One sync round trip does the whole handover protocol. The runner states what it holds (holdings); the server answers
// with one grant per job it must know about:
//
//	offer  the runner should persist this snapshot and acknowledge it (hold it) in its next sync; it must not run yet.
//	run    the runner owns the schedule inside [effective_from, valid_until) and may fire ticks.
//	pause  the runner keeps the snapshot and fires nothing; it acknowledges with status "paused".
//	hold   the runner keeps the snapshot and fires nothing (an unresolved attempt blocks new work, plan line 48).
//	stop   the runner stops firing, finishes running work, drops the snapshot and acknowledges by no longer holding it.
const (
	localSnapshotVersion = "cronhub-local-snapshot/1"
	// localOverlapCapability is what a runner advertises when it keeps the per-job overlap state of PR R2 (skip, queue and
	// parallel, the run maximum of a Local grant, snapshot formats 3 and 4). The center never sends such a grant to a
	// runner without it.
	localOverlapCapability = "local_overlap/1"
	// localSkew is how far a runner clock may run ahead of the server before a report is refused (plan line 38,
	// "abnormal clock"). The runner suspends itself earlier (one minute).
	localSkew = 2 * time.Minute
	// localRunnerSkew is how far ahead of the server a runner may believe it is while still firing (the runner suspends
	// itself beyond a minute, cmd/webkit-runner localSkewGuard). A runner that was 59 s fast fires the tick of the next
	// minute 59 s early, so the center must not tick anything that label could cover after a release.
	localRunnerSkew = time.Minute

	codeLocalRefused = "local_report_refused"
	codeLocalNotDue  = "local_report_not_due"
	maxHoldings      = 256
)

func init() {
	apierr.Register(codeLocalRefused, http.StatusConflict, "Local report is not accepted")
	apierr.Register(codeLocalNotDue, http.StatusConflict, "Local report is ahead of the server clock")
}

func errLocalRefused() *apierr.Error { return apierr.New(codeLocalRefused) }
func errLocalNotDue() *apierr.Error  { return apierr.New(codeLocalNotDue) }

// localHolding is what a runner says it holds for one job.
type localHolding struct {
	Job      uuid.UUID `json:"job_id"`
	Revision uuid.UUID `json:"revision_id"`
	Digest   string    `json:"digest"`
	// Status is active (may fire), paused, stopped (will not fire, snapshot dropped soon), expired or suspended
	// (clock anomaly). Only active and paused confirm that the runner is alive and holds the exact snapshot.
	Status string `json:"status"`
	// LastFired is the latest tick the runner handled (fired, skipped or reported missed) for this job. It lets the
	// center release the schedule without ever ticking a label the runner may have fired on its own clock.
	LastFired *time.Time `json:"last_fired_tick,omitempty"`
}

var holdingStatuses = []string{"active", "paused", "stopped", "expired", "suspended"}

// localDigest is the integrity token of a catalog snapshot in format 1; the runner recomputes it from the grant it
// receives. A revision that is not plain skip with a 3600 s maximum uses localOverlapDigest instead.
func localDigest(job, revision uuid.UUID, schedule, timezone string, ref taskRef, ttl int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\ntask=%s@%s\npolicy=%s@%s\nttl=%d\n",
		localSnapshotVersion, job, revision, calendar.Dialect, calendar.RulesVersion, schedule, timezone, ref.TaskID, ref.TaskVersion, ref.PolicyID, ref.PolicyVersion, ttl)))
	return hex.EncodeToString(sum[:])
}

// localOverlapSnapshotVersion is the catalog snapshot format of PR R2: format 1 plus the run maximum and the overlap
// policy pair, so a runner that does not know them (no local_overlap/1) can never be given a grant that depends on
// them (managed-scripts.md 3.3). Grants in format 1 keep their digest, so a runner holding one is not disturbed.
const localOverlapSnapshotVersion = "cronhub-local-snapshot/3"

// localOverlapDigest is the integrity token of a catalog snapshot in format 3.
func localOverlapDigest(job, revision uuid.UUID, schedule, timezone string, ref taskRef, ttl, maxRun int, policy string, parallel int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\ntask=%s@%s\npolicy=%s@%s\nttl=%d\nmax_run=%d\nconcurrency=%s\nmax_parallel=%d\n",
		localOverlapSnapshotVersion, job, revision, calendar.Dialect, calendar.RulesVersion, schedule, timezone, ref.TaskID, ref.TaskVersion, ref.PolicyID, ref.PolicyVersion, ttl, maxRun, policy, parallel)))
	return hex.EncodeToString(sum[:])
}

// localScriptSnapshotVersion is the snapshot format of a script revision (B6). A catalog revision keeps
// localSnapshotVersion and its digest, so the grants of runners that hold one do not change on upgrade.
const localScriptSnapshotVersion = "cronhub-local-snapshot/2"

// localScriptOverlapSnapshotVersion is a script snapshot whose overlap policy is not skip (PR R2): format 2 plus the
// policy pair. A script revision with the skip policy keeps format 2 and its digest.
const localScriptOverlapSnapshotVersion = "cronhub-local-snapshot/4"

// localScriptDigest is the integrity token of a script snapshot: it covers the script digest, the interpreter, the
// account, the effective arguments (canonical JSON, the same bytes as effective_args_digest hashes) and the run
// maximum, so one byte changed in the script changes the grant (section 6.5). The runner recomputes it from the grant.
func localScriptDigest(job, revision uuid.UUID, schedule, timezone string, d scriptDelivery, policyID, policyVersion string, ttl, maxRun int, policy string, parallel int) string {
	version, tail := localScriptSnapshotVersion, ""
	if policy != policySkip {
		version, tail = localScriptOverlapSnapshotVersion, fmt.Sprintf("concurrency=%s\nmax_parallel=%d\n", policy, parallel)
	}
	if d.MemoryMax != nil {
		// Only a snapshot that carries a limit has the line, so the digest of every other snapshot is unchanged. A
		// runner receives such a snapshot only when it advertises memory_max/1, and then verifies the line.
		tail += fmt.Sprintf("memory_max=%d\n", *d.MemoryMax)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\nscript=%s@sha256:%s\ninterpreter=%s\nrun_as=%s\narguments=%s\npolicy=%s@%s\nttl=%d\nmax_run=%d\n%s",
		version, job, revision, calendar.Dialect, calendar.RulesVersion, schedule, timezone, d.VersionID, d.SHA256, d.Interpreter, d.RunAs,
		canonicalJSON(d.Arguments), policyID, policyVersion, ttl, maxRun, tail)))
	return hex.EncodeToString(sum[:])
}

// localOwnership is the unreleased assignment of one (job, runner).
type localOwnership struct {
	Revision       uuid.UUID
	From, Until    time.Time
	Digest         string
	PauseConfirmed bool
}

// localInput is everything the handover decision depends on, read under the job row lock.
type localInput struct {
	Now        time.Time
	Held       *localHolding
	Owned      *localOwnership
	Active     uuid.UUID // the job's active revision
	Eligible   bool      // active revision is Local, the job is live and this runner may own it
	Digest     string    // digest of the active revision's snapshot
	TTL        time.Duration
	Paused     bool
	Unresolved bool // an unfinished or unknown attempt of this job on this runner
}

// localDecision is the grant state and the ownership changes that go with it. State "" sends nothing.
type localDecision struct {
	State      string
	Assign     bool       // create a new assignment [Now, Now+TTL)
	CloseAt    *time.Time // close the previous (expired) row at this instant before assigning
	ExtendTo   *time.Time // confirmation: valid_until moves to this instant
	Release    bool       // close the assignment at Now (the stop was acknowledged)
	AckPause   bool
	ClearPause bool
}

// decideLocal is the whole handover state machine. It is pure so every transition is testable with a fake clock.
// Invariants it keeps: ownership starts only after the runner acknowledged the exact snapshot; it ends only after
// the runner stopped and nothing is unresolved; an expired window is never extended retroactively.
func decideLocal(in localInput) localDecision {
	var d localDecision
	holds := func(rev uuid.UUID, digest string) bool {
		return in.Held != nil && in.Held.Revision == rev && in.Held.Digest == digest
	}
	if o := in.Owned; o != nil {
		// A change of snapshot format (or of any digest input) for the same revision is a handover like a new revision:
		// the runner stops, the assignment is released on its "stopped" holding, and a fresh offer follows. Offering it
		// the new digest while it still owns the old one would loop forever (it never holds the stored digest).
		if !in.Eligible || o.Revision != in.Active || o.Digest != in.Digest {
			d.State = "stop"
			if (in.Held == nil || in.Held.Status == "stopped") && !in.Unresolved {
				d.Release = true
			}
			return d
		}
		if !holds(o.Revision, o.Digest) {
			// The runner lost its state or has not applied the snapshot: offer it again, no confirmation.
			d.State = "offer"
			return d
		}
		alive := in.Held.Status == "active" || in.Held.Status == "paused"
		switch {
		case !in.Now.Before(o.Until):
			// Expired during an outage. The old window is closed where it ended, and a new one starts only now.
			if !alive || in.Unresolved {
				d.State = "hold"
				return d
			}
			until := o.Until
			d.CloseAt, d.Assign = &until, true
		case alive:
			if to := in.Now.Add(in.TTL); to.After(o.Until) {
				d.ExtendTo = &to
			}
		}
		switch {
		case in.Paused:
			d.State = "pause"
			d.AckPause = in.Held.Status == "paused" && !o.PauseConfirmed
		case in.Unresolved:
			d.State = "hold"
		default:
			d.State = "run"
		}
		d.ClearPause = !in.Paused && o.PauseConfirmed
		return d
	}
	if !in.Eligible {
		if in.Held != nil {
			d.State = "stop"
		}
		return d
	}
	if in.Paused || in.Unresolved {
		if in.Held != nil {
			d.State = "hold"
		}
		return d
	}
	// Only a runner that is alive and holds the exact snapshot starts owning (a stopped, expired or suspended
	// holding is offered again, never assigned).
	if !holds(in.Active, in.Digest) || (in.Held.Status != "active" && in.Held.Status != "paused") {
		d.State = "offer"
		return d
	}
	d.Assign, d.State = true, "run"
	return d
}

// needsOverlap says whether the grant of this revision is in a format that carries the overlap policy: a policy other
// than skip, or (catalog revisions, whose format 1 has no run maximum) a maximum other than the old 3600 s. A script
// snapshot always carries its maximum, so only the policy decides.
func (j localJob) needsOverlap() bool {
	if j.policy != policySkip {
		return true
	}
	return j.script == nil && j.maxRun != longRunThresholdSeconds
}

// localJob is the part of a job row the sync needs.
type localJob struct {
	id, scope, active         uuid.UUID
	paused, archived          bool
	mode                      governance.Mode
	schedule, timezone        string
	ref                       taskRef
	ttl                       *int
	maxRun                    int
	policy                    string
	parallel                  int
	targets                   []uuid.UUID
	publishedAt               time.Time
	found, hasRevision, exact bool
	// script is the delivery of a script revision (nil for a catalog revision); revoked says its version is revoked.
	script  *scriptDelivery
	revoked bool
}

type auditNote struct {
	action string
	target uuid.UUID
	job    uuid.UUID
	rev    uuid.UUID
	// extra holds allowlisted fields of the action (run_as and script_digest of a Local report of a script).
	extra map[string]any
}

// localSync answers one sync. The caller holds the runner binding lock and has verified the machine identity.
func localSync(ctx context.Context, tx pgx.Tx, m machineMessage, scope uuid.UUID, env string, generation int64, now time.Time) (any, []auditNote, error) {
	if len(m.Holdings) > maxHoldings {
		return nil, nil, invalidField("/holdings", apierr.FieldTooLong, "Too many holdings")
	}
	held := make(map[uuid.UUID]*localHolding, len(m.Holdings))
	for i := range m.Holdings {
		h := &m.Holdings[i]
		if h.Job == uuid.Nil || h.Revision == uuid.Nil || len(h.Digest) != 64 || !contains(holdingStatuses, h.Status) {
			return nil, nil, invalidField(fmt.Sprintf("/holdings/%d", i), apierr.FieldInvalidFormat, "Invalid holding")
		}
		if held[h.Job] != nil {
			return nil, nil, invalidField(fmt.Sprintf("/holdings/%d", i), apierr.FieldDuplicate, "Duplicate holding")
		}
		held[h.Job] = h
	}
	var caps []string
	var catalogJSON []byte
	var offlineMax, maxRunCap int
	var rootOffered bool
	if err := tx.QueryRow(ctx, `SELECT b.capabilities,b.catalog,coalesce((SELECT s.offline_max_seconds FROM cronhub.scope_settings s WHERE s.scope_id=$2),0),
 coalesce((SELECT s.max_run_cap_seconds FROM cronhub.scope_settings s WHERE s.scope_id=$2),0),coalesce(b.profile @> '{"root":true}'::jsonb,false)
 FROM cronhub.runner_bindings b WHERE b.runner_id=$1`, m.Runner, scope).Scan(&caps, &catalogJSON, &offlineMax, &maxRunCap, &rootOffered); err != nil {
		return nil, nil, err
	}
	var catalog []taskRef
	if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
		return nil, nil, err
	}
	capable := contains(caps, localCapability)
	// Settings must still name the revision's catalog and policy (the same rule as publishing and claiming).
	var settings taskRef
	// A workspace without settings simply has nothing eligible; any other failure must not look like "nothing to do".
	if err := tx.QueryRow(ctx, `SELECT catalog_id,catalog_version,policy_id,policy_version FROM cronhub.scope_settings WHERE scope_id=$1`, scope).
		Scan(&settings.TaskID, &settings.TaskVersion, &settings.PolicyID, &settings.PolicyVersion); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}

	rows, err := tx.Query(ctx, `SELECT j.id FROM cronhub.jobs j WHERE j.scope_id=$1 AND j.env=$2 AND (
   EXISTS(SELECT FROM cronhub.schedule_assignments a WHERE a.job_id=j.id AND a.runner_id=$3 AND a.stopped_at IS NULL)
   OR (j.archived_at IS NULL AND EXISTS(SELECT FROM cronhub.job_revisions r WHERE r.id=j.active_revision_id AND r.mode='local' AND $3=ANY(r.target_ids)))
   OR j.id=ANY($4::uuid[]))`, scope, env, m.Runner, heldJobs(held))
	if err != nil {
		return nil, nil, err
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, nil, err
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].String() < jobs[j].String() })

	grants := []map[string]any{}
	var notes []auditNote
	for _, id := range jobs {
		job, err := loadLocalJob(ctx, tx, scope, id)
		if err != nil {
			return nil, nil, err
		}
		in := localInput{Now: now, Held: held[id]}
		delete(held, id)
		if job.found {
			in.Active, in.Paused = job.active, job.paused
		}
		var ttl int
		if job.ttl != nil {
			ttl = *job.ttl
		}
		in.TTL = time.Duration(ttl) * time.Second
		// The task half: a catalog revision needs the workspace and the runner to name its entry; a script revision
		// needs the policy in the settings, managed_script/1, root only with profile.root, and a version that is not
		// revoked (a revoke stops a held grant at the next sync, section 6.7). An older runner never gets a script grant.
		taskOK := settings.PolicyID == job.ref.PolicyID && settings.PolicyVersion == job.ref.PolicyVersion
		if job.script == nil {
			taskOK = taskOK && settings.TaskID == job.ref.TaskID && settings.TaskVersion == job.ref.TaskVersion && containsRef(catalog, job.ref)
		} else {
			taskOK = taskOK && contains(caps, managedScriptCapability) && !job.revoked && (job.script.RunAs != runAsRoot || rootOffered) &&
				(job.script.MemoryMax == nil || contains(caps, memoryMaxCapability))
		}
		in.Eligible = job.found && !job.archived && job.hasRevision && job.mode == governance.Local && capable &&
			contains(job.targets, m.Runner) && ttl > 0 && ttl <= offlineMax && taskOK &&
			// A runner without long_run/1 only takes exactly 3600 s (managed-scripts.md 2.1), and a lowered workspace cap
			// stops the schedule like offline_max_seconds does (the run in flight is never killed).
			(job.maxRun == longRunThresholdSeconds || contains(caps, longRunCapability)) && job.maxRun <= maxRunCap &&
			// A grant that depends on the overlap policy or on a run maximum the catalog grant cannot carry goes only to
			// a runner that advertises local_overlap/1 (PR R2): an older one never owns such a schedule.
			(!job.needsOverlap() || contains(caps, localOverlapCapability))
		if in.Eligible {
			switch {
			case job.script != nil:
				in.Digest = localScriptDigest(id, job.active, job.schedule, job.timezone, *job.script, job.ref.PolicyID, job.ref.PolicyVersion, ttl, job.maxRun, job.policy, job.parallel)
			case job.needsOverlap():
				in.Digest = localOverlapDigest(id, job.active, job.schedule, job.timezone, job.ref, ttl, job.maxRun, job.policy, job.parallel)
			default:
				in.Digest = localDigest(id, job.active, job.schedule, job.timezone, job.ref, ttl)
			}
		}
		var o localOwnership
		var digest []byte
		var pauseAck *time.Time
		err = tx.QueryRow(ctx, `SELECT revision_id,effective_from,valid_until,digest,pause_acked_at FROM cronhub.schedule_assignments
 WHERE job_id=$1 AND runner_id=$2 AND stopped_at IS NULL`, id, m.Runner).Scan(&o.Revision, &o.From, &o.Until, &digest, &pauseAck)
		switch {
		case err == nil:
			o.Digest, o.PauseConfirmed = hex.EncodeToString(digest), pauseAck != nil
			in.Owned = &o
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, nil, err
		}
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM cronhub.job_executions e JOIN cronhub.execution_targets t ON t.execution_id=e.id
 JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE e.job_id=$1 AND t.runner_id=$2 AND a.finished_at IS NULL)`, id, m.Runner).Scan(&in.Unresolved); err != nil {
			return nil, nil, err
		}

		d := decideLocal(in)
		ref := ledger.Revision{ScopeID: scope, JobID: id, RevisionID: job.active, Mode: governance.Local}
		if d.Assign {
			var prior time.Time
			if d.CloseAt != nil {
				prior = *d.CloseAt
			}
			if err = ledger.Assign(ctx, tx, ref, m.Runner, now, now.Add(in.TTL), prior, now); err != nil {
				return nil, nil, err
			}
			if _, err = tx.Exec(ctx, `UPDATE cronhub.schedule_assignments SET digest=decode($3,'hex'),confirmed_at=$4 WHERE job_id=$1 AND runner_id=$2 AND stopped_at IS NULL`,
				id, m.Runner, in.Digest, now); err != nil {
				return nil, nil, err
			}
			notes = append(notes, auditNote{"cronhub.machine_local_assign", id, id, job.active, nil})
			o = localOwnership{Revision: job.active, From: now, Until: now.Add(in.TTL), Digest: in.Digest}
			in.Owned = &o
		}
		if d.ExtendTo != nil {
			if _, err = tx.Exec(ctx, `UPDATE cronhub.schedule_assignments SET valid_until=$3,confirmed_at=$4,version=version+1
 WHERE job_id=$1 AND runner_id=$2 AND stopped_at IS NULL AND valid_until>$4`, id, m.Runner, *d.ExtendTo, now); err != nil {
				return nil, nil, err
			}
			o.Until = *d.ExtendTo
		}
		if d.AckPause || d.ClearPause {
			var at *time.Time
			if d.AckPause {
				at = &now
			}
			if _, err = tx.Exec(ctx, `UPDATE cronhub.schedule_assignments SET pause_acked_at=$3,version=version+1 WHERE job_id=$1 AND runner_id=$2 AND stopped_at IS NULL`, id, m.Runner, at); err != nil {
				return nil, nil, err
			}
			if d.AckPause {
				notes = append(notes, auditNote{"cronhub.machine_local_pause_ack", id, id, job.active, nil})
			}
		}
		if d.Release {
			// A runner whose clock is ahead fires a label before the server reaches it, so the interval ends, and the
			// center resumes, only after every label that runner can have fired: its own last tick, and anything
			// up to localRunnerSkew ahead of now (a runner that lost its state cannot say).
			stoppedAt, resumeAfter := releaseBounds(in.Held, now)
			tag, e := tx.Exec(ctx, `UPDATE cronhub.schedule_assignments SET stopped_at=greatest($3::timestamptz,effective_from+interval '1 microsecond'),version=version+1
 WHERE job_id=$1 AND runner_id=$2 AND stopped_at IS NULL`, id, m.Runner, stoppedAt)
			if e != nil {
				return nil, nil, e
			}
			if tag.RowsAffected() == 1 {
				// The center never replays ticks that belonged to the runner (single owner, plan lines 37 and 40).
				if _, e = tx.Exec(ctx, `UPDATE cronhub.schedule_cursors SET checked_at=greatest(checked_at,$2) WHERE job_id=$1`, id, resumeAfter); e != nil {
					return nil, nil, e
				}
				notes = append(notes, auditNote{"cronhub.machine_local_release", id, id, in.heldRevision(), nil})
			}
		}
		if g := localGrant(id, d.State, job, in, o, now); g != nil {
			grants = append(grants, g)
		}
	}
	// Anything held that the loop above did not cover is unknown to the center: tell the runner to drop it.
	var orphans []uuid.UUID
	for id := range held {
		orphans = append(orphans, id)
	}
	sort.Slice(orphans, func(i, j int) bool { return orphans[i].String() < orphans[j].String() })
	for _, id := range orphans {
		grants = append(grants, map[string]any{"job_id": id, "revision_id": held[id].Revision, "state": "stop"})
	}
	return map[string]any{"protocol_version": 1, "server_time": now, "grants": grants}, notes, nil
}

// releaseBounds returns where a released assignment ends and the instant after which the center may tick again. The
// runner's reported last tick is clamped to the skew the center tolerates, so a wrong report cannot park the schedule.
func releaseBounds(held *localHolding, now time.Time) (stoppedAt, resumeAfter time.Time) {
	stoppedAt, resumeAfter = now, now.Add(localRunnerSkew)
	if held == nil || held.LastFired == nil {
		return
	}
	last := held.LastFired.UTC().Truncate(time.Minute)
	if limit := now.Add(localSkew).Truncate(time.Minute); last.After(limit) {
		last = limit
	}
	if end := last.Add(time.Microsecond); end.After(stoppedAt) {
		stoppedAt = end
	}
	if last.After(resumeAfter) {
		resumeAfter = last
	}
	return
}

func (in localInput) heldRevision() uuid.UUID {
	switch {
	case in.Held != nil:
		return in.Held.Revision
	case in.Owned != nil:
		return in.Owned.Revision
	}
	return uuid.Nil
}

// localGrant builds one grant. Offer and run carry the snapshot, so the runner never invents a schedule.
func localGrant(id uuid.UUID, state string, job localJob, in localInput, o localOwnership, now time.Time) map[string]any {
	if state == "" {
		return nil
	}
	g := map[string]any{"job_id": id, "state": state}
	switch state {
	case "stop":
		if rev := in.heldRevision(); rev != uuid.Nil {
			g["revision_id"] = rev
		}
		return g
	}
	g["revision_id"] = job.active
	g["digest"] = in.Digest
	if state == "offer" || state == "run" || state == "pause" || state == "hold" {
		g["schedule"], g["timezone"] = job.schedule, job.timezone
		g["dialect"], g["rules_version"], g["tz_data_version"] = calendar.Dialect, calendar.RulesVersion, calendar.TZDataVersion
		g["task_id"], g["task_version"], g["policy_id"], g["policy_version"] = job.ref.TaskID, job.ref.TaskVersion, job.ref.PolicyID, job.ref.PolicyVersion
		g["offline_ttl_seconds"] = int(in.TTL / time.Second)
		if job.script != nil {
			// A script snapshot (only ever sent to a managed_script/1 runner): no catalog entry, the script, the account,
			// the arguments and the run maximum, all covered by the digest (localScriptDigest).
			delete(g, "task_id")
			delete(g, "task_version")
			for k, v := range job.script.fields() {
				g[k] = v
			}
			g["max_run_seconds"] = job.maxRun
		}
		if job.needsOverlap() {
			// The snapshot of format 3 or 4 (only ever sent to a local_overlap/1 runner): the run maximum of a catalog
			// revision (a script snapshot has it already) and the policy pair, all covered by the digest.
			g["max_run_seconds"] = job.maxRun
			g["concurrency_policy"], g["max_parallel"] = job.policy, job.parallel
		}
	}
	if state != "offer" && in.Owned != nil {
		g["effective_from"] = o.From
		g["valid_for_seconds"] = max(0, int(o.Until.Sub(now)/time.Second))
	}
	return g
}

func loadLocalJob(ctx context.Context, tx pgx.Tx, scope, id uuid.UUID) (localJob, error) {
	j := localJob{id: id, scope: scope}
	var active *uuid.UUID
	err := tx.QueryRow(ctx, `SELECT j.active_revision_id,j.pause_requested_at IS NOT NULL,j.archived_at IS NOT NULL FROM cronhub.jobs j
 WHERE j.id=$1 AND j.scope_id=$2 FOR UPDATE`, id, scope).Scan(&active, &j.paused, &j.archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, nil
	}
	if err != nil {
		return j, err
	}
	j.found = true
	if active == nil {
		return j, nil
	}
	j.active = *active
	var schedule, timezone *string
	var kind string
	err = tx.QueryRow(ctx, `SELECT r.mode,r.schedule,r.timezone,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.offline_ttl_seconds,r.target_ids,p.published_at,r.max_run_seconds,
 r.task_kind,NOT `+notRevokedSQL+`,r.concurrency_policy,r.max_parallel
 FROM cronhub.job_revisions r JOIN cronhub.job_publications p ON p.job_id=r.job_id AND p.revision_id=r.id WHERE r.id=$1`, *active).
		Scan(&j.mode, &schedule, &timezone, &j.ref.TaskID, &j.ref.TaskVersion, &j.ref.PolicyID, &j.ref.PolicyVersion, &j.ttl, &j.targets, &j.publishedAt, &j.maxRun, &kind, &j.revoked, &j.policy, &j.parallel)
	if err != nil {
		return j, err
	}
	if kind == taskKindScript {
		d, err := loadScriptDelivery(ctx, tx, *active, uuid.Nil)
		if err != nil {
			return j, err
		}
		j.script = &d
	}
	j.hasRevision = true
	if schedule != nil && timezone != nil {
		j.schedule, j.timezone = *schedule, *timezone
	}
	return j, nil
}

func heldJobs(held map[uuid.UUID]*localHolding) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(held))
	for id := range held {
		out = append(out, id)
	}
	return out
}

func contains[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func containsRef(catalog []taskRef, ref taskRef) bool {
	for _, c := range catalog {
		if c.TaskID == ref.TaskID && c.TaskVersion == ref.TaskVersion && c.PolicyID == ref.PolicyID && c.PolicyVersion == ref.PolicyVersion {
			return true
		}
	}
	return false
}

// Outcomes of a local report. Started outcomes carry the instants the process ran; the others only record why the
// tick did not run (plan lines 47-48).
var (
	localStarted    = []ledger.Status{ledger.Succeeded, ledger.Failed, ledger.TimedOut, ledger.Unknown}
	localNotStarted = []ledger.Status{ledger.Missed, ledger.SkippedOverlap, ledger.PolicyDenied}
)

// reportedRunAs is the run_as of a Local report that counts: only from a runner that advertises local_run_as/1.
func reportedRunAs(ctx context.Context, tx pgx.Tx, m machineMessage) (string, error) {
	if m.RunAs == "" {
		return "", nil
	}
	var capable bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(b.capabilities @> ARRAY['`+localRunAsCapability+`'],false) FROM cronhub.runner_bindings b WHERE b.runner_id=$1`, m.Runner).Scan(&capable); err != nil {
		return "", err
	}
	if !capable {
		return "", nil
	}
	return m.RunAs, nil
}

// localReport records one tick of a Local job that the runner executed (or deliberately did not), idempotent by
// event_id (plan lines 52-62). A late terminal result for a tick the runner reported unknown resolves it.
func localReport(ctx context.Context, tx pgx.Tx, m machineMessage, scope uuid.UUID, env string, now time.Time) (any, []auditNote, error) {
	started := contains(localStarted, m.Status)
	if !started && !contains(localNotStarted, m.Status) {
		return nil, nil, invalidField("/status", apierr.FieldNotInEnum, "Unsupported local outcome")
	}
	if m.Job == uuid.Nil || m.Revision == uuid.Nil || m.Event == uuid.Nil || m.ScheduledFor == nil {
		return nil, nil, errInput
	}
	if len(m.Log) > 65536 || (m.ExitCode != nil && (*m.ExitCode < -1<<31 || *m.ExitCode > 1<<31-1)) {
		return nil, nil, errInput
	}
	tick := m.ScheduledFor.UTC()
	if !tick.Equal(tick.Truncate(time.Minute)) {
		return nil, nil, invalidField("/scheduled_for", apierr.FieldInvalidFormat, "scheduled_for must be a whole minute")
	}
	if tick.After(now.Add(localSkew)) {
		return nil, nil, invalidField("/scheduled_for", apierr.FieldOutOfRange, "scheduled_for is too far ahead of the server clock")
	}
	if tick.After(now) {
		return nil, nil, errLocalNotDue()
	}
	if tick.Before(now.Add(-ledgerRetention)) {
		// The ledger keeps an execution 30 days (ledger_retention.go). A report of an older tick is a replay of one that was
		// recorded and has since been deleted, or a first report that arrived too late to keep: the dedupe through
		// attempt_results below would find nothing and the report would create the execution again, which the next pass
		// would delete. Answering duplicate lets the runner clear its spool; nothing is written to the ledger, so no
		// root_first_starts row either. The trace is one audit entry (job, revision, event, tick, outcome, the run_as the
		// runner reported and what the revision says: root mark, script digest) and one warning, never the report body.
		// Nothing of the revision is read or written before the job belongs to the runner's workspace and environment and
		// the revision belongs to the job: the ids are the runner's claim, and another workspace's script digest or root
		// mark must never reach this workspace's audit log. The refusal is the normal path's.
		var owned bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cronhub.jobs j JOIN cronhub.job_revisions r ON r.job_id=j.id
 WHERE j.id=$1 AND j.scope_id=$2 AND j.env=$3 AND r.id=$4)`, m.Job, scope, env, m.Revision).Scan(&owned); err != nil {
			return nil, nil, err
		}
		if !owned {
			return nil, nil, errLocalRefused()
		}
		expiredRunAs, err := reportedRunAs(ctx, tx, m)
		if err != nil {
			return nil, nil, err
		}
		extra, err := machineScriptAudit(ctx, tx, m.Revision, m.Runner, expiredRunAs)
		if err != nil {
			return nil, nil, err
		}
		if extra == nil {
			extra = map[string]any{}
		}
		extra["event_id"], extra["scheduled_for"], extra["status"] = m.Event.String(), tick.Format(time.RFC3339), string(m.Status)
		if expiredRunAs != "" {
			extra["reported_run_as"] = expiredRunAs
		}
		if log := unavailableLog.Load(); log != nil {
			log.Warn("cronhub: a Local report older than the ledger retention was dropped", "reason", "report_expired", "job_id", m.Job.String())
		}
		return map[string]any{"status": "duplicate"}, []auditNote{{"cronhub.machine_local_report_expired", uuid.Nil, m.Job, m.Revision, extra}}, nil
	}
	var startedAt, finishedAt time.Time
	if started {
		if m.StartedAt == nil || (m.Status != ledger.Unknown && m.FinishedAt == nil) {
			return nil, nil, invalidField("/started_at", apierr.FieldRequired, "A started outcome needs started_at and, unless unknown, finished_at")
		}
		clamp := func(t time.Time) (time.Time, error) {
			t = t.UTC()
			if t.After(now.Add(localSkew)) {
				return t, invalidField("/started_at", apierr.FieldOutOfRange, "Time is too far ahead of the server clock")
			}
			if limit := now.Add(-time.Millisecond); t.After(limit) {
				t = limit
			}
			if t.Before(tick) {
				t = tick
			}
			return t, nil
		}
		var err error
		if startedAt, err = clamp(*m.StartedAt); err != nil {
			return nil, nil, err
		}
		if m.FinishedAt != nil {
			if finishedAt, err = clamp(*m.FinishedAt); err != nil {
				return nil, nil, err
			}
			if finishedAt.Before(startedAt) {
				finishedAt = startedAt
			}
		}
	} else if m.StartedAt != nil || m.FinishedAt != nil {
		return nil, nil, invalidField("/started_at", apierr.FieldInvalidFormat, "A tick that did not start has no started_at or finished_at")
	}

	// run_as (local_run_as/1) counts only from a runner that advertises the capability, like the root marks of the
	// heartbeat. It is left out of the fingerprint, so a replay is a duplicate whether or not the capability, or the
	// field (a runner that stepped down), is still there.
	runAs, err := reportedRunAs(ctx, tx, m)
	if err != nil {
		return nil, nil, err
	}
	m.RunAs = ""
	data, _ := json.Marshal(m)
	fp := sha256.Sum256(data)
	// Lock the job first: every writer of ownership and executions serializes here (single owner).
	var env2 string
	if err := tx.QueryRow(ctx, `SELECT env FROM cronhub.jobs WHERE id=$1 AND scope_id=$2 FOR UPDATE`, m.Job, scope).Scan(&env2); err != nil {
		return nil, nil, errLocalRefused().WithCause(err)
	}
	if env2 != env {
		return nil, nil, errLocalRefused()
	}
	var prior []byte
	err = tx.QueryRow(ctx, `SELECT ar.fingerprint FROM cronhub.attempt_results ar JOIN cronhub.execution_attempts a ON a.id=ar.attempt_id
 JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND t.runner_id=$2 AND ar.source_id=$3`, m.Job, m.Runner, m.Event).Scan(&prior)
	if err == nil {
		if !bytesEqual(prior, fp[:]) {
			return nil, nil, errLocalRefused().WithDetail("The event id was already used with different content")
		}
		return map[string]any{"status": "duplicate"}, nil, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}

	ref := ledger.Revision{ScopeID: scope, JobID: m.Job, RevisionID: m.Revision, Mode: governance.Local}
	execution, created, err := ledger.Record(ctx, tx, ledger.Request{Revision: ref, ScheduledFor: tick, ReportingRunnerID: m.Runner}, now)
	if err != nil {
		return nil, nil, refuse(err)
	}
	if created {
		// The first report of the tick creates the execution: a script execution gets its effective arguments digest.
		if err = stampExecution(ctx, tx, execution, nil, false); err != nil {
			return nil, nil, err
		}
	}
	addr := ledger.Address{ScopeID: scope, ExecutionID: execution, RevisionID: m.Revision, RunnerID: m.Runner, Environment: env}
	var status ledger.Status
	if err = tx.QueryRow(ctx, `SELECT t.id,a.id,a.status FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id
 WHERE t.execution_id=$1 AND t.runner_id=$2 ORDER BY a.attempt_no DESC LIMIT 1`, execution, m.Runner).Scan(&addr.TargetID, &addr.AttemptID, &status); err != nil {
		return nil, nil, errLocalRefused().WithCause(err)
	}
	derive := func(part string) uuid.UUID { return uuid.NewSHA1(m.Event, []byte(part)) }
	ingest := func(e ledger.Event) error {
		_, err := ledger.Ingest(ctx, tx, addr, e, now)
		return refuse(err)
	}
	switch {
	case !started && status == ledger.Queued:
		at := tick
		if now.Before(at) {
			at = now
		}
		if err = ingest(ledger.Event{SourceID: m.Event, Status: m.Status, At: now}); err != nil {
			return nil, nil, err
		}
	case started && status == ledger.Queued:
		lease := startedAt.Add(time.Microsecond)
		if err = ingest(ledger.Event{SourceID: derive("claimed"), Status: ledger.Claimed, At: startedAt, LeaseUntil: lease}); err != nil {
			return nil, nil, err
		}
		if err = ingest(ledger.Event{SourceID: derive("running"), Status: ledger.Running, At: startedAt}); err != nil {
			return nil, nil, err
		}
		at := finishedAt
		if m.Status == ledger.Unknown {
			at = now
		}
		if err = ingest(ledger.Event{SourceID: m.Event, Status: m.Status, At: at}); err != nil {
			return nil, nil, err
		}
	case started && status == ledger.Unknown && m.Status != ledger.Unknown:
		// A late result resolves a tick the runner had reported unknown (plan line 62).
		if err = ingest(ledger.Event{SourceID: m.Event, Status: m.Status, At: finishedAt}); err != nil {
			return nil, nil, err
		}
	default:
		return nil, nil, errLocalRefused().WithDetail("This tick already has a different outcome")
	}
	if _, err = tx.Exec(ctx, `INSERT INTO cronhub.attempt_results(attempt_id,source_id,status,fingerprint,exit_code,output,truncated,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		addr.AttemptID, m.Event, m.Status, fp[:], m.ExitCode, strings.ReplaceAll(m.Log, "\x00", "?"), m.Truncated, nilIfEmpty(m.Reason)); err != nil {
		return nil, nil, err
	}
	extra, err := machineScriptAudit(ctx, tx, m.Revision, m.Runner, runAs)
	if err != nil {
		return nil, nil, err
	}
	if started && extra != nil && extra["run_as"] == runAsRoot {
		// A Local root run is only known at its report, which can be hours after the start (section 4.3, T1). For a
		// catalog entry, root is what the report says the run was (local_run_as/1) OR what the runner's catalog says at the
		// report; a report without run_as (an older runner, a run recovered after a restart) has only the catalog.
		if _, catalog := extra["code_ref"]; catalog {
			err = recordRootCatalogStart(ctx, tx, m.Runner, addr.AttemptID, m.Revision, now, runAs)
		} else {
			err = recordRootStart(ctx, tx, m.Runner, addr.AttemptID, execution, now)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	notes := []auditNote{{"cronhub.machine_local_report", addr.AttemptID, m.Job, m.Revision, extra}}
	if started && runAs == runAsCatalog {
		// The report says the run was not root while the catalog still marks the entry: the start counts as root (OR
		// semantics) and the disagreement is kept for the operator.
		var marked bool
		if err = tx.QueryRow(ctx, `SELECT `+catalogRootSQL+` FROM cronhub.job_revisions r LEFT JOIN cronhub.runner_bindings b ON b.runner_id=$2 WHERE r.id=$1`, m.Revision, m.Runner).Scan(&marked); err != nil {
			return nil, nil, err
		}
		if marked {
			notes = append(notes, auditNote{"cronhub.machine_local_run_as_mismatch", addr.AttemptID, m.Job, m.Revision, map[string]any{"run_as": runAsCatalog, "catalog_root": true}})
		}
	}
	return map[string]any{"status": "recorded", "execution_id": execution, "attempt_id": addr.AttemptID}, notes, nil
}

// refuse maps a ledger refusal of a runner report (not owner of the tick, stale revision, wrong state) to the stable
// local_report_refused code; anything else keeps its own mapping.
func refuse(err error) error {
	if errors.Is(err, ledger.ErrOwner) || errors.Is(err, ledger.ErrConflict) || errors.Is(err, ledger.ErrTransition) || errors.Is(err, ledger.ErrNotFound) {
		return errLocalRefused().WithCause(err)
	}
	return err
}

func bytesEqual(a, b []byte) bool { return string(a) == string(b) }

// localOwners lists, for one job, each machine that owns or is about to own its Local schedule and where the
// handover stands. It is read live (never cached): ownership changes without touching the job version.
func (p *Plugin) localOwners(w http.ResponseWriter, r *http.Request) {
	scope, err := exactScope(r)
	if err == nil {
		err = p.authorize(r.Context(), cronhubReadPermission, scope)
	}
	var id uuid.UUID
	if err == nil {
		if id, err = uuid.Parse(r.PathValue("id")); err != nil || id == uuid.Nil || id.String() != r.PathValue("id") {
			err = apierr.InvalidRequest("Invalid job identifier")
		}
	}
	if err == nil && p.deps.DB == nil {
		err = errUnavailable
	}
	var body json.RawMessage
	if err == nil {
		err = p.deps.DB.QueryRow(r.Context(), localOwnersSQL, scope.ID, id).Scan(&body)
	}
	if err != nil {
		controlError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, body)
}

// States: pending_handover (published, the machine has not acknowledged the snapshot yet), active, paused_pending
// (pause requested, machine has not confirmed), paused, expired (offline window ended, no new runs), releasing
// (the revision is superseded, waiting for the machine to stop).
const localOwnersSQL = `SELECT jsonb_build_object('job_id',j.id,'mode',r.mode,'offline_ttl_seconds',r.offline_ttl_seconds,'now',clock_timestamp(),
 'items',coalesce((SELECT jsonb_agg(o ORDER BY o->>'runner_name',o->>'runner_id') FROM (
   SELECT jsonb_build_object('runner_id',u.runner_id,'runner_name',rn.name,'revision_id',a.revision_id,'effective_from',a.effective_from,
     'valid_until',a.valid_until,'confirmed_at',a.confirmed_at,'pause_acked_at',a.pause_acked_at,
     'state',CASE WHEN a.job_id IS NULL THEN 'pending_handover'
                  WHEN a.revision_id IS DISTINCT FROM j.active_revision_id OR r.mode<>'local' THEN 'releasing'
                  WHEN a.valid_until<=clock_timestamp() THEN 'expired'
                  WHEN j.pause_requested_at IS NOT NULL AND a.pause_acked_at IS NULL THEN 'paused_pending'
                  WHEN j.pause_requested_at IS NOT NULL THEN 'paused'
                  ELSE 'active' END) AS o
   FROM (SELECT runner_id FROM cronhub.schedule_assignments WHERE job_id=j.id AND stopped_at IS NULL
         UNION SELECT unnest(r.target_ids) WHERE r.mode='local') u
   JOIN cronhub.runners rn ON rn.id=u.runner_id
   LEFT JOIN cronhub.schedule_assignments a ON a.job_id=j.id AND a.runner_id=u.runner_id AND a.stopped_at IS NULL) q),'[]'::jsonb))
 FROM cronhub.jobs j LEFT JOIN cronhub.job_revisions r ON r.id=j.active_revision_id WHERE j.scope_id=$1 AND j.id=$2`
