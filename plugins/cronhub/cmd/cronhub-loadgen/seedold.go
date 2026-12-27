package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// seedOldLedger gives the 30 day ledger retention (cronhub.archive_reconcile) something to delete while the load runs.
// It inserts finished history 31 to 61 days old for the jobs and runners of the run: executions, targets, attempts,
// events and results, about n attempts in total, one day per transaction.
//
// The seeded executions have trigger_kind 'manual' (random actor and idempotency key, no scheduled_for_utc), so the
// loadgen's own ledger checks, which count 'schedule' executions of the run, do not see them; retention does not look
// at the trigger kind. Every attempt has a runner_id, a terminal status and finished_at (no unknown: one old unknown
// attempt would pin its execution for ever). Rows are thinned by a hash of the (job, minute) so that a kept execution
// keeps all its targets. Not seeded: attempt_log_chunks, online_claims, attempt_lease_renewals (the deletion cost per
// attempt is therefore a little lower than with every child table filled).
func seedOldLedger(ctx context.Context, db *pgxpool.Pool, scope string, n int64, out string, logf func(string, ...any)) error {
	tables := []string{"cronhub.job_executions", "cronhub.execution_targets", "cronhub.execution_attempts", "cronhub.execution_events", "cronhub.attempt_results"}
	var b strings.Builder
	say := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...); logf(f, a...) }
	counts := func(tag string) {
		for _, t := range tables {
			c, _ := one[int64](ctx, db, `SELECT count(*) FROM `+t)
			say("seed-old %s: %s %d", tag, t, c)
		}
		old, _ := one[int64](ctx, db, `SELECT count(*) FROM cronhub.execution_attempts WHERE finished_at < now() - interval '30 days'`)
		say("seed-old %s: attempts finished more than 30 days ago %d", tag, old)
	}
	counts("before")
	// Expected attempts for one day without thinning: ticks per day (5 minute jobs 288, 2 minute 720, others 1440) times targets.
	perDay, err := one[int64](ctx, db, `SELECT coalesce(sum((CASE WHEN j.slug LIKE 'burst-%' THEN 288 WHEN j.slug LIKE 'fanout-%' THEN 720 ELSE 1440 END) * cardinality(r.target_ids)), 0)::bigint
 FROM cronhub.jobs j JOIN cronhub.job_revisions r ON r.id=j.active_revision_id WHERE j.scope_id::text=$1`, scope)
	if err != nil {
		return err
	}
	if perDay == 0 {
		return fmt.Errorf("seed-old: no jobs with targets in scope %s", scope)
	}
	const days = 30 // days 31..60: the day d slice spans (d+1)..d days back, so ages are 31 to 61 days
	keep := min(int64(10000), max(int64(1), n*10000/(perDay*days)))
	say("seed-old: %d attempts per day unthinned, keep %d/10000 of the ticks to reach about %d", perDay, keep, n)
	now := time.Now().UTC().Truncate(time.Minute)
	t0 := time.Now()
	var total int64
	for d := 31; d <= 60; d++ {
		hi := now.Add(-time.Duration(d) * 24 * time.Hour)
		lo := hi.Add(-24 * time.Hour)
		got, err := seedOldDay(ctx, db, scope, lo, hi, keep)
		if err != nil {
			return fmt.Errorf("seed-old day %d: %w", d, err)
		}
		total += got
		if d%5 == 0 {
			logf("seed-old: day %d done, %d attempts so far, %s", d, total, time.Since(t0).Round(time.Second))
		}
	}
	if _, err = db.Exec(ctx, `ANALYZE cronhub.job_executions; ANALYZE cronhub.execution_targets; ANALYZE cronhub.execution_attempts; ANALYZE cronhub.execution_events; ANALYZE cronhub.attempt_results`); err != nil {
		return err
	}
	say("seed-old: inserted %d attempts in %s (at %s UTC)", total, time.Since(t0).Round(time.Second), time.Now().UTC().Format(time.RFC3339))
	counts("after")
	return os.WriteFile(filepath.Join(out, "seed-old.txt"), []byte(b.String()), 0o644)
}

func seedOldDay(ctx context.Context, db *pgxpool.Pool, scope string, lo, hi time.Time, keep int64) (int64, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
		return 0, err
	}
	var n int64
	err = tx.QueryRow(ctx, `
WITH ticks AS (
  SELECT j.id AS job_id, j.scope_id, j.env, j.active_revision_id AS revision_id, g.t, r.target_ids
  FROM cronhub.jobs j JOIN cronhub.job_revisions r ON r.id=j.active_revision_id
  CROSS JOIN LATERAL generate_series(date_trunc('minute', $2::timestamptz), date_trunc('minute', $3::timestamptz) - interval '1 minute', interval '1 minute') g(t)
  WHERE j.scope_id::text=$1 AND (extract(minute FROM g.t)::int % CASE WHEN j.slug LIKE 'burst-%' THEN 5 WHEN j.slug LIKE 'fanout-%' THEN 2 ELSE 1 END) = 0
    AND abs(hashtextextended(j.id::text || g.t::text, 7)) % 10000 < $4
), ex AS (
  INSERT INTO cronhub.job_executions (id, scope_id, env, job_id, revision_id, trigger_kind, actor_id, idempotency_key, created_at)
  SELECT gen_random_uuid(), scope_id, env, job_id, revision_id, 'manual', gen_random_uuid(), gen_random_uuid(), t + interval '2 seconds' FROM ticks
  RETURNING id, job_id, scope_id, env, revision_id, created_at
), tg AS (
  INSERT INTO cronhub.execution_targets (id, execution_id, job_id, runner_id, runner_name, scope_id, env, revision_id)
  SELECT gen_random_uuid(), ex.id, ex.job_id, rn.id, rn.name, ex.scope_id, ex.env, ex.revision_id
  FROM ex JOIN cronhub.job_revisions r ON r.id=ex.revision_id CROSS JOIN LATERAL unnest(r.target_ids) AS tid(id) JOIN cronhub.runners rn ON rn.id=tid.id
  RETURNING id, execution_id, scope_id, runner_id
), at AS (
  SELECT tg.id AS target_id, tg.runner_id, ex.created_at - interval '2 seconds' AS t, (abs(hashtextextended(tg.id::text, 1)) % 100000) / 100000.0 AS roll,
         (abs(hashtextextended(tg.id::text, 2)) % 40) + 1 AS secs
  FROM tg JOIN ex ON ex.id=tg.execution_id
), ins AS (
  INSERT INTO cronhub.execution_attempts (id, target_id, runner_id, attempt_no, version, status, started_at, finished_at)
  SELECT gen_random_uuid(), target_id, runner_id, 1, 3,
         CASE WHEN roll < 0.90 THEN 'succeeded' WHEN roll < 0.94 THEN 'failed' WHEN roll < 0.96 THEN 'missed'
              WHEN roll < 0.975 THEN 'timed_out' WHEN roll < 0.99 THEN 'skipped_overlap' ELSE 'succeeded' END,
         CASE WHEN NOT (roll >= 0.94 AND roll < 0.96) AND NOT (roll >= 0.975 AND roll < 0.99) THEN t + interval '1 second' END,
         t + make_interval(secs => secs)
  FROM at RETURNING id, status, started_at, finished_at
), ev AS (
  INSERT INTO cronhub.execution_events (attempt_id, source_id, version, status, occurred_at, lease_until, received_at)
  SELECT id, gen_random_uuid(), 2, 'claimed', started_at, started_at + interval '3 minutes', started_at FROM ins WHERE started_at IS NOT NULL
  UNION ALL
  SELECT id, gen_random_uuid(), CASE WHEN started_at IS NULL THEN 2 ELSE 3 END, status, finished_at, NULL, finished_at FROM ins
  RETURNING 1
), rs AS (
  INSERT INTO cronhub.attempt_results (attempt_id, source_id, status, fingerprint, exit_code, output, truncated)
  SELECT id, gen_random_uuid(), status, decode(md5(id::text), 'hex'), CASE WHEN status = 'succeeded' THEN 0 ELSE 1 END, 'seeded', false
  FROM ins WHERE status IN ('succeeded', 'failed', 'timed_out')
  RETURNING 1
)
SELECT (SELECT count(*) FROM ins) + 0 * (SELECT count(*) FROM ev) + 0 * (SELECT count(*) FROM rs)`, scope, lo, hi, keep).Scan(&n)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit(ctx)
}
