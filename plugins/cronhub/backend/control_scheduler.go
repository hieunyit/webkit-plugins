package backend

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// Each cursor advances in the same transaction as its due executions. The
// worker catches up the previous ten minutes and executes only the current
// minute. Earlier ticks in the catch-up window are recorded as missed.
func (p *Plugin) dispatch(ctx context.Context, _ module.Job) error {
	if p.deps.Tx == nil {
		return errUnavailable
	}
	if err := p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error { return reconcileAttempts(ctx, tx) }); err != nil {
		return err
	}
	for i := 0; i < 500; i++ {
		err := p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error { return dispatchOne(ctx, tx) })
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// schedulerNow is the SQL expression dispatchOne reads the current instant from. A variable so a test can pin it and make
// tick setup independent of the wall-clock minute; production never changes it.
var schedulerNow = "clock_timestamp()"

// dispatchSkewTolerance is how far before a minute boundary (by the database clock) dispatch already records that
// minute's tick. Webkit runs the dispatch job at each minute boundary plus 250 ms by the application server's clock; a
// server whose clock is ahead of PostgreSQL by more than the 250 ms and the queue-to-run delay would otherwise see the
// database still in the previous minute, record nothing, and record the tick one run later, after its minute, where
// reconcile marks it missed. 3 s covers NTP-synced hosts with a wide margin (typical skew is milliseconds) and a loaded
// queue, and is small against the 60 s minute: the tick is recorded at most 3 s before it is due, and no runner can
// claim it earlier (claimQuery requires scheduled_for_utc<=clock_timestamp()).
// A variable so the test suite can turn it off (TestMain) and keep every non-skew test independent of the wall-clock second.
var dispatchSkewTolerance = 3 * time.Second

func skewSQL() string {
	return "(" + schedulerNow + "+make_interval(secs=>" + strconv.FormatFloat(dispatchSkewTolerance.Seconds(), 'f', -1, 64) + "))"
}

func dispatchOne(ctx context.Context, tx pgx.Tx) error {
	var ref ledger.Revision
	var since, now, dbNow time.Time
	var kind string
	var maxRun int
	var policy string
	err := tx.QueryRow(ctx, `SELECT j.scope_id,j.id,r.id,r.mode,greatest(c.checked_at,p.published_at),`+skewSQL()+`,`+schedulerNow+`,r.max_run_seconds,r.concurrency_policy,r.task_kind
 FROM cronhub.jobs j JOIN cronhub.job_revisions r ON r.id=j.active_revision_id JOIN cronhub.schedule_cursors c ON c.job_id=j.id
 JOIN cronhub.job_publications p ON p.job_id=j.id AND p.revision_id=r.id
 JOIN cronhub.scope_settings s ON s.scope_id=j.scope_id AND `+settingsMatchSQL+`
 WHERE r.mode='central' AND j.pause_requested_at IS NULL AND j.archived_at IS NULL AND c.checked_at<date_trunc('minute',`+skewSQL()+`)
 AND NOT EXISTS(SELECT FROM cronhub.schedule_assignments owner WHERE owner.job_id=j.id AND owner.stopped_at IS NULL)
 ORDER BY c.checked_at,j.id LIMIT 1 FOR UPDATE OF j,c SKIP LOCKED FOR SHARE OF s SKIP LOCKED`).Scan(&ref.ScopeID, &ref.JobID, &ref.RevisionID, &ref.Mode, &since, &now, &dbNow, &maxRun, &policy, &kind)
	if err != nil {
		return err
	}
	cutoff := now.UTC().Truncate(time.Minute)
	// A tick is missed only when its minute is over by the database clock. The cutoff (shifted by the tolerance) may be
	// the next minute: the current minute's tick, not yet dispatched (a late run, a job published a moment ago), is
	// still due and runnable, and the next minute's is the early tick.
	current := dbNow.UTC().Truncate(time.Minute)
	from := since.Truncate(time.Minute).Add(time.Minute)
	if min := cutoff.Add(-10 * time.Minute); from.Before(min) {
		from = min
	}
	ticks, err := ledger.Forecast(ctx, tx, ref, from, cutoff.Add(time.Nanosecond), 11)
	if err != nil {
		return err
	}
	for _, tick := range ticks {
		// The shifted now only selects the job and sets the cutoff and the cursor. Every row and event of a tick is stamped
		// at max(database now, tick): the real instant, and the tick itself for one recorded up to the tolerance early, so
		// nothing is ever dated in the future of its tick and a tick without skew keeps its pre-tolerance timestamps.
		at := dbNow
		if tick.After(at) {
			at = tick
		}
		id, created, err := ledger.RecordOnlineTick(ctx, tx, ledger.Request{Revision: ref, ScheduledFor: tick, NotAfter: queueNotAfter(policy, tick, maxRun)}, at)
		if err != nil {
			return err
		}
		if !created {
			continue
		}
		if kind == taskKindScript {
			if err = stampExecution(ctx, tx, id, nil, false); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, overlapWith+`SELECT t.id,t.runner_id,t.env,a.id,
 r.concurrency_policy,r.max_parallel,ov.unfinished,ov.unknown,ov.pending,
 coalesce(b.runner_id IS NOT NULL AND b.revoked_at IS NULL AND b.disabled_at IS NULL AND
  `+taskOfferedSQL+`
  AND (r.max_run_seconds=$2 OR b.capabilities @> ARRAY[$3::text])
  AND r.max_run_seconds<=(SELECT s.max_run_cap_seconds FROM cronhub.scope_settings s WHERE s.scope_id=t.scope_id),false)
 FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id
 JOIN cronhub.job_revisions r ON r.id=t.revision_id LEFT JOIN cronhub.runner_bindings b ON b.runner_id=t.runner_id`+overlapLateral+`
 WHERE t.execution_id=$1`, id, longRunThresholdSeconds, longRunCapability)
		if err != nil {
			return err
		}
		type state struct {
			target, runner uuid.UUID
			env            string
			attempt        uuid.UUID
			policy         string
			maxParallel    int
			unfinished     int
			unknown        bool
			pending, ready bool
		}
		var states []state
		for rows.Next() {
			var s state
			if err := rows.Scan(&s.target, &s.runner, &s.env, &s.attempt, &s.policy, &s.maxParallel, &s.unfinished, &s.unknown, &s.pending, &s.ready); err != nil {
				rows.Close()
				return err
			}
			states = append(states, s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, s := range states {
			status := ledger.SkippedOverlap
			if tick.Before(current) {
				status = ledger.Missed
			} else if !s.ready {
				status = ledger.PolicyDenied
			} else if !overlapSkips(s.policy, s.maxParallel, s.unfinished, s.unknown, s.pending) {
				continue
			}
			addr := ledger.Address{ScopeID: ref.ScopeID, ExecutionID: id, RevisionID: ref.RevisionID, RunnerID: s.runner, TargetID: s.target, AttemptID: s.attempt, Environment: s.env}
			if _, err = ledger.Ingest(ctx, tx, addr, ledger.Event{SourceID: uuid.New(), Status: status, At: at}, at); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE cronhub.schedule_cursors SET checked_at=greatest(checked_at,$1) WHERE job_id=$2`, now, ref.JobID)
	return err
}

// reconcileQuery selects the attempts to resolve: expired leases, and queued attempts past their deadline. A constant so
// a load test can EXPLAIN it.
const reconcileQuery = `SELECT t.scope_id,t.execution_id,t.revision_id,t.runner_id,t.id,a.id,t.env,clock_timestamp(),
 CASE WHEN a.status='claimed' THEN 'cancelled'
      WHEN a.status<>'queued' THEN 'unknown'
      WHEN r.mode='local' THEN 'missed'
      WHEN disallowed THEN 'cancelled'
      WHEN unavailable THEN 'policy_denied'
      ELSE 'missed' END
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id JOIN cronhub.jobs j ON j.id=t.job_id
 JOIN cronhub.job_revisions r ON r.id=t.revision_id JOIN cronhub.schedule_cursors sc ON sc.job_id=j.id
 LEFT JOIN cronhub.online_claims claim ON claim.attempt_id=a.id
 LEFT JOIN cronhub.runner_bindings b ON b.runner_id=t.runner_id LEFT JOIN cronhub.scope_settings s ON s.scope_id=t.scope_id
 CROSS JOIN LATERAL (SELECT j.active_revision_id IS DISTINCT FROM t.revision_id OR j.pause_requested_at IS NOT NULL OR j.archived_at IS NOT NULL AS disallowed,
 b.runner_id IS NULL OR b.revoked_at IS NOT NULL OR b.disabled_at IS NOT NULL
 OR NOT ` + taskOfferedSQL + `
 -- A runner without long_run/1 only takes exactly 3600 s (managed-scripts.md 2.1), and nothing above the workspace cap
 -- is started (a lowered cap stops new runs, it never kills a running one).
 OR (r.max_run_seconds<>$1 AND NOT b.capabilities @> ARRAY[$2::text]) OR r.max_run_seconds>s.max_run_cap_seconds
 OR NOT coalesce(` + settingsMatchSQL + `,false) AS unavailable) policy
 WHERE (a.status IN ('claimed','running','cancel_requested') AND claim.attempt_id IS NOT NULL AND a.lease_until<=clock_timestamp())
 OR (a.status='queued' AND CASE WHEN r.mode='local'
      -- A Local sibling is resolved by its own runner's late report (ADR 2.5); it is missed only at the horizon of
      -- managed-scripts.md 2.2, never by the online one-minute rule: the tick, the offline validity of the revision
      -- (the latest start), the queue wait (a full run behind the predecessor under queue), the run itself and 300 s.
      THEN e.scheduled_for_utc+make_interval(secs=>coalesce(r.offline_ttl_seconds,0)+CASE WHEN r.concurrency_policy='queue' THEN r.max_run_seconds ELSE 0 END+r.max_run_seconds+300)<clock_timestamp()
      -- A queued attempt ends at its not_after (overlap policy queue); without one, at the end of the tick's minute
      -- (Manual: never). One behind an unknown attempt of its (job, runner) is never started (ADR 3.2).
      -- Not before the tick: an early tick (dispatchSkewTolerance) is not resolved until its minute, an outcome stamped
      -- before scheduled_for would be refused by Ingest and abort the whole run.
      ELSE (e.scheduled_for_utc IS NULL OR e.scheduled_for_utc<=clock_timestamp()) AND (disallowed OR unavailable
        OR coalesce(CASE WHEN a.not_after IS NOT NULL THEN a.not_after<clock_timestamp() ELSE e.scheduled_for_utc<date_trunc('minute',clock_timestamp()) END,false)
        OR EXISTS(SELECT FROM cronhub.execution_targets ot JOIN cronhub.execution_attempts oa ON oa.target_id=ot.id
                  WHERE ot.job_id=t.job_id AND ot.runner_id=t.runner_id AND oa.finished_at IS NULL AND (oa.status='unknown' OR (oa.status<>'claimed' AND oa.lease_until IS NOT NULL AND oa.lease_until<=clock_timestamp())) AND oa.id<>a.id)) END)
 ORDER BY a.lease_until NULLS LAST,e.created_at,a.id LIMIT 500 FOR UPDATE OF a SKIP LOCKED`

func reconcileAttempts(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, reconcileQuery, longRunThresholdSeconds, longRunCapability)
	if err != nil {
		return err
	}
	type item struct {
		addr   ledger.Address
		now    time.Time
		status ledger.Status
	}
	var items []item
	for rows.Next() {
		var i item
		a := &i.addr
		if err := rows.Scan(&a.ScopeID, &a.ExecutionID, &a.RevisionID, &a.RunnerID, &a.TargetID, &a.AttemptID, &a.Environment, &i.now, &i.status); err != nil {
			rows.Close()
			return err
		}
		items = append(items, i)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, i := range items {
		if _, err := ledger.Ingest(ctx, tx, i.addr, ledger.Event{Status: i.status, At: i.now, SourceID: uuid.New()}, i.now); err != nil {
			return err
		}
	}
	return nil
}
