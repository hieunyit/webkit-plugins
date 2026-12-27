package main

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ledgerReport is the post-run reconciliation of the plugin's ledger. Every query is read-only.
type ledgerReport struct {
	Executions        int64                 `json:"executions"`
	RequestedTargets  int64                 `json:"requested_targets"`
	Attempts          int64                 `json:"attempts"`
	ByStatus          map[string]int64      `json:"attempts_by_status"`
	NonFinal          int64                 `json:"non_final_attempts"`
	ExtraAttempts     int64                 `json:"targets_with_more_than_one_attempt"`
	DuplicateTicks    int64                 `json:"duplicate_ticks"`
	DuplicateTargets  int64                 `json:"duplicate_targets"`
	MultiRunning      int64                 `json:"attempts_with_multiple_running_events"`
	MultiClaim        int64                 `json:"attempts_claimed_more_than_once"`
	AssignmentsMulti  int64                 `json:"jobs_with_two_unreleased_assignments"`
	AssignmentOverlap int64                 `json:"overlapping_assignments"`
	TickGaps          []tickGap             `json:"tick_gaps"`
	DropAttempts      int                   `json:"dropped_attempts_checked"`
	DropNotUnknown    int                   `json:"dropped_attempts_not_unknown"`
	UnknownLatency    quant                 `json:"unknown_after_start_seconds"`
	ClaimDelay        map[string]quant      `json:"claim_delay_after_tick_seconds"`
	QueueDrain        map[string]quant      `json:"last_claim_after_tick_seconds_by_job_kind"`
	TickToCreate      quant                 `json:"tick_to_execution_created_seconds"`
	ClaimedInMinute   map[string]any        `json:"claimed_inside_own_minute"`
	Incidents         map[string]int64      `json:"incidents_by_kind"`
	CoreJobs          []coreJob             `json:"core_jobs"`
	CoreJobDuplicates int64                 `json:"core_jobs_duplicate_minutes"`
	ByMinute          []ledgerMinute        `json:"-"` // ledger-by-minute.csv
	Deadlocks         int64                 `json:"pg_deadlocks"`
	MaxLiveLeases     int64                 `json:"max_runners_with_two_live_leases_sampled"`
	TopStatements     []statement           `json:"top_statements"`
	StatementClasses  map[string]classTotal `json:"statement_classes,omitempty"`
	StatementSources  map[string]classTotal `json:"statements_excluded_by_source,omitempty"`
	StatementWarnings []string              `json:"statement_warnings,omitempty"`
	StatementsRead    int                   `json:"statements_read"`
	Retention         retentionReport       `json:"retention"`
}

// ledgerMinute is the fast-host view of the Central ticks scheduled in one minute (D2 and D1 over time).
type ledgerMinute struct {
	Minute        time.Time
	Expected      int64
	ClaimedOrRun  int64
	Missed        int64
	Skipped       int64
	MaxClaimDelay float64
}

type quant struct {
	N   int64   `json:"n"`
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	Max float64 `json:"max"`
}

type tickGap struct {
	Job     string `json:"job"`
	Missing int    `json:"missing"`
	First   string `json:"first_missing"`
}

type coreJob struct {
	Name     string  `json:"name"`
	Status   string  `json:"status"`
	N        int64   `json:"n"`
	P95      float64 `json:"p95_seconds"`
	Max      float64 `json:"max_seconds"`
	Attempts int64   `json:"max_attempt"`
	// Retried counts runs with attempt > 1 (a failure or timeout that was requeued and then ran again);
	// RunningOver counts unfinished runs started more than 10.5 s before the reconciliation, RunningAge is the oldest.
	Retried     int64   `json:"runs_with_attempt_gt_1"`
	RunningOver int64   `json:"unfinished_runs_older_than_10_5s"`
	RunningAge  float64 `json:"oldest_unfinished_run_seconds"`
}

type statement struct {
	Query   string  `json:"query"`
	Calls   int64   `json:"calls"`
	MeanMS  float64 `json:"mean_ms"`
	MaxMS   float64 `json:"max_ms"`
	Class   string  `json:"class,omitempty"`
	TotalMS float64 `json:"total_ms,omitempty"`
}

func one[T any](ctx context.Context, db *pgxpool.Pool, sql string, args ...any) (T, error) {
	var v T
	err := db.QueryRow(ctx, sql, args...).Scan(&v)
	return v, err
}

func q(ctx context.Context, db *pgxpool.Pool, sql string, args ...any) (pgx.Rows, error) {
	return db.Query(ctx, sql, args...)
}

func quantRow(ctx context.Context, db *pgxpool.Pool, sql string, args ...any) (quant, error) {
	var x quant
	var p50, p95, mx *float64
	err := db.QueryRow(ctx, sql, args...).Scan(&x.N, &p50, &p95, &mx)
	if p50 != nil {
		x.P50, x.P95, x.Max = *p50, *p95, *mx
	}
	return x, err
}

const qStats = `count(*), percentile_cont(0.5) WITHIN GROUP (ORDER BY v), percentile_cont(0.95) WITHIN GROUP (ORDER BY v), max(v)`

// reconcile checks the ledger of the whole run against the plan's rules: processed == requested, no duplicate
// execution, no double owner, no lost tick, plus the latency of the server side steps.
func reconcile(ctx context.Context, db *pgxpool.Pool, f *fixture, w *world, since time.Time, drops map[string]bool, profiles map[string]profile, paused []window, windowEnd time.Time) (*ledgerReport, error) {
	r := &ledgerReport{ByStatus: map[string]int64{}, ClaimDelay: map[string]quant{}, QueueDrain: map[string]quant{}, Incidents: map[string]int64{}, ClaimedInMinute: map[string]any{}}
	scope := f.scopeID
	var err error
	if r.Executions, err = one[int64](ctx, db, `SELECT count(*) FROM cronhub.job_executions WHERE scope_id=$1 AND trigger_kind='schedule'`, scope); err != nil {
		return nil, err
	}
	if r.RequestedTargets, err = one[int64](ctx, db, `SELECT count(*) FROM cronhub.execution_targets t JOIN cronhub.job_executions e ON e.id=t.execution_id
 WHERE e.scope_id=$1 AND e.trigger_kind='schedule'`, scope); err != nil {
		return nil, err
	}
	rows, err := q(ctx, db, `SELECT a.status, count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id WHERE e.scope_id=$1 AND e.trigger_kind='schedule' GROUP BY 1`, scope)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s string
		var n int64
		if err = rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		r.ByStatus[s] = n
		r.Attempts += n
		switch s {
		case "queued", "claimed", "running", "cancel_requested":
			r.NonFinal += n
		}
	}
	rows.Close()
	scalar := func(dst *int64, sql string, args ...any) {
		if err != nil {
			return
		}
		*dst, err = one[int64](ctx, db, sql, args...)
	}
	scalar(&r.ExtraAttempts, `SELECT count(*) FROM (SELECT a.target_id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 WHERE t.scope_id=$1 GROUP BY 1 HAVING count(*)>1) x`, scope)
	scalar(&r.DuplicateTicks, `SELECT count(*) FROM (SELECT job_id, scheduled_for_utc FROM cronhub.job_executions WHERE scope_id=$1 AND trigger_kind='schedule'
 GROUP BY 1,2 HAVING count(*)>1) x`, scope)
	scalar(&r.DuplicateTargets, `SELECT count(*) FROM (SELECT execution_id, runner_id FROM cronhub.execution_targets WHERE scope_id=$1 GROUP BY 1,2 HAVING count(*)>1) x`, scope)
	scalar(&r.MultiRunning, `SELECT count(*) FROM (SELECT ev.attempt_id FROM cronhub.execution_events ev JOIN cronhub.execution_attempts a ON a.id=ev.attempt_id
 JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1 AND ev.status='running' GROUP BY 1 HAVING count(*)>1) x`, scope)
	scalar(&r.MultiClaim, `SELECT count(*) FROM (SELECT ev.attempt_id FROM cronhub.execution_events ev JOIN cronhub.execution_attempts a ON a.id=ev.attempt_id
 JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1 AND ev.status='claimed' GROUP BY 1 HAVING count(*)>1) x`, scope)
	scalar(&r.AssignmentsMulti, `SELECT count(*) FROM (SELECT s.job_id FROM cronhub.schedule_assignments s JOIN cronhub.jobs j ON j.id=s.job_id WHERE j.scope_id=$1
 AND s.stopped_at IS NULL GROUP BY 1 HAVING count(*)>1) x`, scope)
	scalar(&r.AssignmentOverlap, `SELECT count(*) FROM cronhub.schedule_assignments a JOIN cronhub.schedule_assignments b ON a.job_id=b.job_id AND a.runner_id<>b.runner_id
 AND a.effective_from<b.effective_until AND b.effective_from<a.effective_until JOIN cronhub.jobs j ON j.id=a.job_id WHERE j.scope_id=$1`, scope)
	scalar(&r.Deadlocks, `SELECT deadlocks FROM pg_stat_database WHERE datname=current_database()`)
	if err != nil {
		return nil, err
	}

	// Tick coverage: every minute that the schedule names between the first and the last tick of a job has an execution.
	for _, j := range f.jobs {
		step := map[string]int{"burst": 5, "fanout": 2, "steady": 1}[j.Kind]
		var first, last *time.Time
		var n int64
		if err = db.QueryRow(ctx, `SELECT min(scheduled_for_utc),max(scheduled_for_utc),count(*) FROM cronhub.job_executions WHERE job_id=$1 AND trigger_kind='schedule'`, j.ID).Scan(&first, &last, &n); err != nil {
			return nil, err
		}
		if first == nil {
			// A job whose schedule names no minute in the observed span (a 5 minute job in a 3 minute smoke) has no tick to miss.
			due := false
			for t := since.UTC().Truncate(time.Minute); t.Before(time.Now().UTC().Add(-2 * time.Minute)); t = t.Add(time.Minute) {
				if t.Minute()%step == 0 && !inWindows(paused, t) {
					due = true
					break
				}
			}
			if !due {
				continue
			}
			r.TickGaps = append(r.TickGaps, tickGap{Job: j.Slug, Missing: -1, First: "no execution at all"})
			continue
		}
		have := map[time.Time]bool{}
		trs, e := q(ctx, db, `SELECT scheduled_for_utc FROM cronhub.job_executions WHERE job_id=$1 AND trigger_kind='schedule'`, j.ID)
		if e != nil {
			return nil, e
		}
		for trs.Next() {
			var t time.Time
			if err = trs.Scan(&t); err != nil {
				return nil, err
			}
			have[t.UTC()] = true
		}
		trs.Close()
		missing, firstMissing := 0, ""
		// A scheduler that stopped for good leaves no later tick to compare against: coverage runs to the end of the window.
		upTo := last.UTC()
		if e := windowEnd.UTC().Add(-time.Minute).Truncate(time.Minute); e.After(upTo) {
			upTo = e
		}
		for t := first.UTC(); !t.After(upTo); t = t.Add(time.Minute) {
			if t.Minute()%step != 0 || inWindows(paused, t) {
				continue
			}
			if !have[t] {
				if missing == 0 {
					firstMissing = t.Format(time.RFC3339)
				}
				missing++
			}
		}
		if missing > 0 {
			r.TickGaps = append(r.TickGaps, tickGap{Job: j.Slug, Missing: missing, First: firstMissing})
		}
	}

	// Dropped attempts must end unknown and never be retried or reported as succeeded.
	ids := make([]string, 0, len(drops))
	for id := range drops {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	r.DropAttempts = len(ids)
	if len(ids) > 0 {
		var bad int64
		if bad, err = one[int64](ctx, db, `SELECT count(*) FROM cronhub.execution_attempts WHERE id::text = ANY($1) AND status<>'unknown'`, ids); err != nil {
			return nil, err
		}
		r.DropNotUnknown = int(bad)
		if r.UnknownLatency, err = quantRow(ctx, db, `SELECT `+qStats+` FROM (SELECT extract(epoch FROM (u.received_at - s.occurred_at)) v
 FROM cronhub.execution_events u JOIN cronhub.execution_events s ON s.attempt_id=u.attempt_id AND s.status='running'
 WHERE u.status='unknown' AND u.attempt_id::text = ANY($1)) x`, ids); err != nil {
			return nil, err
		}
	}

	// Delay between the tick and the claim by the host, only for hosts that are fast (the others are slow by design).
	fast := []string{}
	for id, p := range profiles {
		if p == profFast {
			fast = append(fast, id)
		}
	}
	for _, kind := range []string{"burst", "fanout", "steady"} {
		slugPrefix := map[string]string{"burst": "burst-%", "fanout": "fanout-%", "steady": "steady-%"}[kind]
		if r.ClaimDelay[kind], err = quantRow(ctx, db, `SELECT `+qStats+` FROM (SELECT extract(epoch FROM (c.occurred_at - e.scheduled_for_utc)) v
 FROM cronhub.execution_events c JOIN cronhub.execution_attempts a ON a.id=c.attempt_id JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id JOIN cronhub.jobs j ON j.id=e.job_id
 WHERE c.status='claimed' AND e.scope_id=$1 AND j.slug LIKE $2 AND e.created_at >= $3 AND t.runner_id::text = ANY($4)) x`, scope, slugPrefix, since, fast); err != nil {
			return nil, err
		}
		// Queue drain: the last claim of a tick, per tick.
		if r.QueueDrain[kind], err = quantRow(ctx, db, `SELECT `+qStats+` FROM (SELECT max(extract(epoch FROM (c.occurred_at - e.scheduled_for_utc))) v
 FROM cronhub.execution_events c JOIN cronhub.execution_attempts a ON a.id=c.attempt_id JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id JOIN cronhub.jobs j ON j.id=e.job_id
 WHERE c.status='claimed' AND e.scope_id=$1 AND j.slug LIKE $2 AND e.created_at >= $3 AND t.runner_id::text = ANY($4) GROUP BY e.id) x`, scope, slugPrefix, since, fast); err != nil {
			return nil, err
		}
	}
	if r.TickToCreate, err = quantRow(ctx, db, `SELECT `+qStats+` FROM (SELECT extract(epoch FROM (created_at - scheduled_for_utc)) v FROM cronhub.job_executions
 WHERE scope_id=$1 AND trigger_kind='schedule' AND created_at >= $2) x`, scope, since); err != nil {
		return nil, err
	}
	// Claimed inside the tick's own minute, for fast hosts, where the host was not busy with its previous attempt.
	var claimed, expected int64
	if err = db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE a.status NOT IN ('missed','skipped_overlap','policy_denied')),count(*)
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id JOIN cronhub.job_executions e ON e.id=t.execution_id
 WHERE e.scope_id=$1 AND e.trigger_kind='schedule' AND e.created_at >= $2 AND t.runner_id::text = ANY($3)`, scope, since, fast).Scan(&claimed, &expected); err != nil {
		return nil, err
	}
	r.ClaimedInMinute = map[string]any{"claimed_or_run": claimed, "attempts_of_fast_hosts": expected}
	// The same, per scheduled minute, so a long run can show drift (soak report).
	mrows, err := q(ctx, db, `SELECT date_trunc('minute', e.scheduled_for_utc), count(*), count(*) FILTER (WHERE a.status NOT IN ('missed','skipped_overlap','policy_denied')),
 count(*) FILTER (WHERE a.status='missed'), count(*) FILTER (WHERE a.status='skipped_overlap')
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id JOIN cronhub.job_executions e ON e.id=t.execution_id
 WHERE e.scope_id=$1 AND e.trigger_kind='schedule' AND e.created_at >= $2 AND t.runner_id::text = ANY($3) GROUP BY 1 ORDER BY 1`, scope, since, fast)
	if err != nil {
		return nil, err
	}
	idx := map[time.Time]int{}
	for mrows.Next() {
		var m ledgerMinute
		if err = mrows.Scan(&m.Minute, &m.Expected, &m.ClaimedOrRun, &m.Missed, &m.Skipped); err != nil {
			mrows.Close()
			return nil, err
		}
		idx[m.Minute] = len(r.ByMinute)
		r.ByMinute = append(r.ByMinute, m)
	}
	mrows.Close()
	drows, err := q(ctx, db, `SELECT date_trunc('minute', e.scheduled_for_utc), max(extract(epoch FROM (c.occurred_at - e.scheduled_for_utc)))
 FROM cronhub.execution_events c JOIN cronhub.execution_attempts a ON a.id=c.attempt_id JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id
 WHERE c.status='claimed' AND e.scope_id=$1 AND e.trigger_kind='schedule' AND e.created_at >= $2 AND t.runner_id::text = ANY($3) GROUP BY 1`, scope, since, fast)
	if err != nil {
		return nil, err
	}
	for drows.Next() {
		var min time.Time
		var d float64
		if err = drows.Scan(&min, &d); err != nil {
			drows.Close()
			return nil, err
		}
		if i, ok := idx[min]; ok {
			r.ByMinute[i].MaxClaimDelay = d
		}
	}
	drows.Close()
	// Incidents and the core job runs of the plugin.
	irows, err := q(ctx, db, `SELECT kind, count(*) FROM cronhub.incidents WHERE scope_id=$1 GROUP BY 1`, scope)
	if err != nil {
		return nil, err
	}
	for irows.Next() {
		var k string
		var n int64
		if err = irows.Scan(&k, &n); err != nil {
			return nil, err
		}
		r.Incidents[k] = n
	}
	irows.Close()
	crows, err := q(ctx, db, `SELECT name, status, count(*), coalesce(percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM (finished_at-started_at))),0),
 coalesce(max(extract(epoch FROM (finished_at-started_at))),0), max(attempt), count(*) FILTER (WHERE attempt > 1),
 count(*) FILTER (WHERE finished_at IS NULL AND started_at < now() - interval '10.5 seconds'),
 coalesce(max(extract(epoch FROM (now()-started_at))) FILTER (WHERE finished_at IS NULL AND started_at IS NOT NULL),0) FROM core.jobs WHERE name LIKE 'cronhub.%' AND created_at >= $1 GROUP BY 1,2 ORDER BY 1,2`, since)
	if err != nil {
		return nil, err
	}
	for crows.Next() {
		var c coreJob
		if err = crows.Scan(&c.Name, &c.Status, &c.N, &c.P95, &c.Max, &c.Attempts, &c.Retried, &c.RunningOver, &c.RunningAge); err != nil {
			return nil, err
		}
		r.CoreJobs = append(r.CoreJobs, c)
	}
	crows.Close()
	scalar(&r.CoreJobDuplicates, `SELECT count(*) FROM (SELECT name, date_trunc('minute', run_at) FROM core.jobs WHERE name LIKE 'cronhub.%' AND created_at >= $1
 GROUP BY 1,2 HAVING count(*)>1) x`, since)
	if err != nil {
		return nil, err
	}
	return r, nil
}

func fmtDur(d time.Duration) string { return fmt.Sprintf("%.1fs", d.Seconds()) }

func inWindows(ws []window, t time.Time) bool {
	for _, w := range ws {
		if !t.Before(w.from) && t.Before(w.to) {
			return true
		}
	}
	return false
}

// statementReport rebuilds the split of the R5 statements from the report fields (they are what the JSON keeps).
func (r *ledgerReport) statementReport() statementReport {
	return statementReport{Top: r.TopStatements, Class: r.StatementClasses, BySource: r.StatementSources, Examined: r.StatementsRead, DeletedAttempts: r.Retention.DeletedAttempts, Warnings: r.StatementWarnings}
}

// setStatements stores a classified pg_stat_statements read in the report.
func (r *ledgerReport) setStatements(sr statementReport) {
	r.TopStatements, r.StatementClasses, r.StatementSources, r.StatementsRead = sr.Top, sr.Class, sr.BySource, sr.Examined
	r.Retention.DeletedAttempts = sr.DeletedAttempts
	r.StatementWarnings = sr.Warnings
}
