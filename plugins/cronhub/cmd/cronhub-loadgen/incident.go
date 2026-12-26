package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// incidentBench measures the cronhub.incidents derivation at fleet scale (CH12 job cost). It seeds about a day of
// finished attempts for the jobs and runners an earlier load run left in the database, runs the very statement of
// backend/incidents.go (extracted by scripts/load.sh, never copied) once cold and ten times warm inside the
// transaction shape of the real pass, and records EXPLAIN (ANALYZE, BUFFERS) of it. With the incremental derivation
// (CH14 F7) it first builds the state tables from the seeded attempts (the first reconciliation, timed), measures the
// steady-state pass (prune, then the derivation over the state), the reconciliation that repeats every hour, and, for
// comparison, the full derivation of CH12 that the incremental one replaced. Nothing is changed outside the
// cronhub schema of the throwaway stack the -pg URL points to.
func incidentBench(args []string) error {
	fs := flag.NewFlagSet("incident-bench", flag.ExitOnError)
	pg := fs.String("pg", "", "PostgreSQL URL of the throwaway stack")
	sqlFile := fs.String("sql-file", "", "file with the incidentReconcileSQL statement text")
	fullFile := fs.String("full-sql-file", "", "file with the incidentFullReconcileSQL text (the full derivation, measured for comparison)")
	rebuildFile := fs.String("rebuild-sql-file", "", "file with the incidentRebuildSQL text (state reconciliation, one parameter: the state horizon)")
	pruneFile := fs.String("prune-sql-file", "", "comma-separated files with the incidentPruneEventsSQL and incidentPrunePairsSQL texts (run, in that order, before the derivation on every steady-state pass)")
	out := fs.String("out", "", "output directory")
	seed := fs.Bool("seed", true, "seed 24 h of attempts before measuring")
	runs := fs.Int("runs", 10, "warm passes")
	wait := fs.Duration("wait", 0, "afterwards, wait this long and report the durations of the real periodic jobs at this volume")
	remote := fs.Bool("allow-remote-db", false, "allow a -pg host that is not loopback or a unix socket (the bench seeds 500 k rows and deletes by label)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := requireLoopbackDB(*pg, *remote); err != nil {
		return err
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, *pg)
	if err != nil {
		return err
	}
	defer db.Close()
	raw, err := os.ReadFile(*sqlFile)
	if err != nil {
		return err
	}
	stmt := string(raw)
	readOpt := func(name string) string {
		if name == "" {
			return ""
		}
		b, err := os.ReadFile(name)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return string(b)
	}
	fullStmt, rebuildStmt := readOpt(*fullFile), readOpt(*rebuildFile)
	var pruneStmts []string
	for _, f := range strings.Split(*pruneFile, ",") {
		if f != "" {
			pruneStmts = append(pruneStmts, readOpt(f))
		}
	}
	var b strings.Builder
	say := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...); fmt.Printf(f+"\n", a...) }

	var scope string
	var runnersN, jobsN int64
	if err = db.QueryRow(ctx, `SELECT scope_id::text, count(*) FROM cronhub.jobs GROUP BY 1 ORDER BY 2 DESC LIMIT 1`).Scan(&scope, &jobsN); err != nil {
		return fmt.Errorf("no jobs to seed against (run the load first): %w", err)
	}
	runnersN, _ = one[int64](ctx, db, `SELECT count(*) FROM cronhub.runners WHERE scope_id::text=$1`, scope)
	say("scope %s: %d runners, %d jobs", scope, runnersN, jobsN)

	if *seed {
		t0 := time.Now()
		tag, err := seedAttempts(ctx, db, scope)
		if err != nil {
			return fmt.Errorf("seed: %w", err)
		}
		say("seeded %s in %s", tag, time.Since(t0).Round(time.Second))
		if _, err = db.Exec(ctx, `ANALYZE cronhub.execution_attempts; ANALYZE cronhub.execution_targets; ANALYZE cronhub.job_executions`); err != nil {
			return err
		}
	}
	att, _ := one[int64](ctx, db, `SELECT count(*) FROM cronhub.execution_attempts WHERE finished_at > now() - interval '24 hours'`)
	tot, _ := one[int64](ctx, db, `SELECT count(*) FROM cronhub.execution_attempts`)
	say("attempts finished in the last 24 h: %d (table total %d)", att, tot)

	incrStmt := stmt
	pass := func(stmt string, commit bool, explain bool) (time.Duration, string, error) {
		tx, err := db.Begin(ctx)
		if err != nil {
			return 0, "", err
		}
		defer tx.Rollback(ctx)
		var locked int16
		if err = tx.QueryRow(ctx, `SELECT id FROM cronhub.incident_pass_lock FOR UPDATE SKIP LOCKED`).Scan(&locked); err != nil {
			return 0, "", err
		}
		var now time.Time
		if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
			return 0, "", err
		}
		params := []any{now, now.Add(-24 * time.Hour), now.Add(-5 * time.Minute), now.Add(-5 * time.Minute), now.Add(-time.Hour)}
		start := time.Now()
		if stmt == incrStmt {
			for _, ps := range pruneStmts {
				if _, err = tx.Exec(ctx, ps, now.Add(-25*time.Hour)); err != nil {
					return 0, "", err
				}
			}
		}
		var plan string
		if explain {
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, COSTS OFF) "+stmt, params...)
			if err != nil {
				return 0, "", err
			}
			var lines []string
			for rows.Next() {
				var l string
				if err = rows.Scan(&l); err != nil {
					return 0, "", err
				}
				lines = append(lines, l)
			}
			rows.Close()
			if err = rows.Err(); err != nil {
				return 0, "", err
			}
			plan = strings.Join(lines, "\n")
		} else {
			var o, r, s int64
			if err = tx.QueryRow(ctx, stmt, params...).Scan(&o, &r, &s); err != nil {
				return 0, "", err
			}
			plan = fmt.Sprintf("opened=%d refreshed=%d resolved=%d", o, r, s)
		}
		d := time.Since(start)
		if commit && !explain {
			return d, plan, tx.Commit(ctx)
		}
		return d, plan, nil
	}

	// reconcile runs the state reconciliation in the transaction shape of the pass and returns its counts.
	reconcile := func(commit bool, explain bool) (time.Duration, string, error) {
		tx, err := db.Begin(ctx)
		if err != nil {
			return 0, "", err
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
			return 0, "", err
		}
		var locked int16
		if err = tx.QueryRow(ctx, `SELECT id FROM cronhub.incident_pass_lock FOR UPDATE SKIP LOCKED`).Scan(&locked); err != nil {
			return 0, "", err
		}
		var now time.Time
		if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
			return 0, "", err
		}
		start := time.Now()
		var res string
		if explain {
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, COSTS OFF) "+rebuildStmt, now.Add(-25*time.Hour))
			if err != nil {
				return 0, "", err
			}
			var lines []string
			for rows.Next() {
				var l string
				if err = rows.Scan(&l); err != nil {
					return 0, "", err
				}
				lines = append(lines, l)
			}
			rows.Close()
			if err = rows.Err(); err != nil {
				return 0, "", err
			}
			res = strings.Join(lines, "\n")
		} else {
			var c [6]int64
			if err = tx.QueryRow(ctx, rebuildStmt, now.Add(-25*time.Hour)).Scan(&c[0], &c[1], &c[2], &c[3], &c[4], &c[5]); err != nil {
				return 0, "", err
			}
			res = fmt.Sprintf("events +%d ~%d -%d, pairs +%d ~%d -%d", c[0], c[1], c[2], c[3], c[4], c[5])
		}
		d := time.Since(start)
		if commit && !explain {
			if _, err = tx.Exec(ctx, `UPDATE cronhub.incident_pass_lock SET reconciled_at=$1`, now); err != nil {
				return 0, "", err
			}
			return d, res, tx.Commit(ctx)
		}
		return d, res, nil
	}
	if rebuildStmt != "" {
		d, res, err := reconcile(true, false)
		if err != nil {
			return fmt.Errorf("first reconciliation: %w", err)
		}
		say("first reconciliation (builds the state tables from the attempts, committed): %s  %s", d.Round(time.Millisecond), res)
		var rs []float64
		for i := 0; i < *runs; i++ {
			d, res, err := reconcile(true, false)
			if err != nil {
				return err
			}
			rs = append(rs, d.Seconds())
			if i == 0 {
				say("first repeat reconciliation result: %s (all zero = no drift)", res)
			}
		}
		sort.Float64s(rs)
		say("hourly reconciliation (n=%d): p50=%.2fs p95=%.2fs max=%.2fs", len(rs), quantile(rs, .5), quantile(rs, .95), rs[len(rs)-1])
		var ne, np int64
		_ = db.QueryRow(ctx, `SELECT (SELECT count(*) FROM cronhub.incident_events), (SELECT count(*) FROM cronhub.incident_pair_state)`).Scan(&ne, &np)
		say("state tables: %d failing-attempt events, %d pair rows (attempts in window: %d)", ne, np, att)
	}

	cold, res, err := pass(stmt, true, false)
	if err != nil {
		return fmt.Errorf("cold pass: %w", err)
	}
	say("cold pass (opens everything the volume implies, committed): %s  %s", cold.Round(time.Millisecond), res)
	var ds []float64
	for i := 0; i < *runs; i++ {
		d, res, err := pass(stmt, true, false)
		if err != nil {
			return err
		}
		ds = append(ds, d.Seconds())
		if i == 0 {
			say("first warm pass result: %s", res)
		}
	}
	sort.Float64s(ds)
	say("warm passes (n=%d): p50=%.2fs p95=%.2fs max=%.2fs", len(ds), quantile(ds, .5), quantile(ds, .95), ds[len(ds)-1])
	_, plan, err := pass(stmt, false, true)
	if err != nil {
		return err
	}
	say("\nEXPLAIN (ANALYZE, BUFFERS, COSTS OFF), executed in a rolled back transaction:\n%s", plan)
	seq := strings.Count(plan, "Seq Scan on execution_attempts")
	say("\nsequential scans over execution_attempts in the plan: %d", seq)
	if fullStmt != "" {
		var fs []float64
		for i := 0; i < *runs; i++ {
			d, _, err := pass(fullStmt, false, false)
			if err != nil {
				return err
			}
			fs = append(fs, d.Seconds())
		}
		sort.Float64s(fs)
		say("\nfor comparison, the full derivation of CH12 (rolled back, n=%d): p50=%.2fs p95=%.2fs max=%.2fs", len(fs), quantile(fs, .5), quantile(fs, .95), fs[len(fs)-1])
	}
	if rebuildStmt != "" {
		_, rplan, err := reconcile(false, true)
		if err != nil {
			return err
		}
		say("\nEXPLAIN (ANALYZE, BUFFERS, COSTS OFF) of the state reconciliation, rolled back:\n%s", rplan)
	}

	if *wait > 0 {
		say("\nwaiting %s for the real periodic jobs to run at this volume ...", *wait)
		time.Sleep(*wait)
		rows, err := db.Query(ctx, `SELECT name, status, count(*), coalesce(percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM (finished_at-started_at))),0),
 coalesce(max(extract(epoch FROM (finished_at-started_at))),0) FROM core.jobs WHERE name IN ('cronhub.incidents','cronhub.dispatch') AND created_at >= now() - $1::interval GROUP BY 1,2 ORDER BY 1,2`, fmt.Sprintf("%d seconds", int(wait.Seconds())))
		if err != nil {
			return err
		}
		for rows.Next() {
			var n, st string
			var c int64
			var p95, mx float64
			if err = rows.Scan(&n, &st, &c, &p95, &mx); err != nil {
				return err
			}
			say("core job %s %s: n=%d p95=%.2fs max=%.2fs", n, st, c, p95, mx)
		}
		rows.Close()
	}
	if *out != "" {
		if err = os.MkdirAll(*out, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(*out, "incident-bench.txt"), []byte(b.String()), 0o644)
	}
	return nil
}

// seedAttempts inserts executions, targets and attempts for every tick of every job of the scope over the last 24 h,
// ending before the first tick the load run itself produced (the per-tick unique index would refuse an overlap). The
// status mix is the one a healthy fleet shows: 90 % succeeded, 4 % failed, 2 % missed, 1.5 % timed out, 1.5 %
// skipped (overlap) and a handful unknown. Events are not seeded: the incident pass does not read them.
func seedAttempts(ctx context.Context, db *pgxpool.Pool, scope string) (string, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
		return "", err
	}
	var n int64
	err = tx.QueryRow(ctx, `
WITH bound AS (
  SELECT coalesce(min(scheduled_for_utc), now()) - interval '2 minutes' AS upto FROM cronhub.job_executions WHERE scope_id::text=$1 AND trigger_kind='schedule'
), ticks AS (
  SELECT j.id AS job_id, j.scope_id, j.env, j.active_revision_id AS revision_id, g.t, r.target_ids
  FROM cronhub.jobs j JOIN cronhub.job_revisions r ON r.id=j.active_revision_id CROSS JOIN bound
  CROSS JOIN LATERAL generate_series(date_trunc('minute', now() - interval '24 hours'), date_trunc('minute', bound.upto), interval '1 minute') g(t)
  WHERE j.scope_id::text=$1 AND (extract(minute FROM g.t)::int % CASE WHEN j.slug LIKE 'burst-%' THEN 5 WHEN j.slug LIKE 'fanout-%' THEN 2 ELSE 1 END) = 0
), ex AS (
  INSERT INTO cronhub.job_executions (id, scope_id, env, job_id, revision_id, trigger_kind, scheduled_for_utc, created_at)
  SELECT gen_random_uuid(), scope_id, env, job_id, revision_id, 'schedule', t, t + interval '2 seconds' FROM ticks
  RETURNING id, job_id, scope_id, env, revision_id, scheduled_for_utc
), tg AS (
  INSERT INTO cronhub.execution_targets (id, execution_id, job_id, runner_id, runner_name, scope_id, env, revision_id)
  SELECT gen_random_uuid(), ex.id, ex.job_id, rn.id, rn.name, ex.scope_id, ex.env, ex.revision_id
  FROM ex JOIN cronhub.job_revisions r ON r.id=ex.revision_id CROSS JOIN LATERAL unnest(r.target_ids) AS tid(id) JOIN cronhub.runners rn ON rn.id=tid.id
  RETURNING id, execution_id, scope_id, runner_id
), at AS (
  SELECT tg.id AS target_id, tg.runner_id, ex.scheduled_for_utc AS t, (abs(hashtextextended(tg.id::text, 1)) % 100000) / 100000.0 AS roll,
         (abs(hashtextextended(tg.id::text, 2)) % 40) + 1 AS secs
  FROM tg JOIN ex ON ex.id=tg.execution_id
), ins AS (
  INSERT INTO cronhub.execution_attempts (id, target_id, runner_id, attempt_no, version, status, lease_until, started_at, finished_at)
  SELECT gen_random_uuid(), target_id, runner_id, 1, 2,
         CASE WHEN roll < 0.0001 THEN 'unknown' WHEN roll < 0.90 THEN 'succeeded' WHEN roll < 0.94 THEN 'failed' WHEN roll < 0.96 THEN 'missed'
              WHEN roll < 0.975 THEN 'timed_out' WHEN roll < 0.99 THEN 'skipped_overlap' ELSE 'succeeded' END,
         CASE WHEN roll < 0.0001 THEN t + interval '3 minutes' END,
         CASE WHEN roll >= 0.0001 AND NOT (roll >= 0.94 AND roll < 0.96) AND NOT (roll >= 0.975 AND roll < 0.99) THEN t + interval '1 second' END,
         CASE WHEN roll >= 0.0001 THEN t + make_interval(secs => secs) END
  FROM at RETURNING 1
)
SELECT count(*) FROM ins`, scope).Scan(&n)
	if err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d attempts", n), nil
}

var _ = pgx.ErrNoRows

// requireLoopbackDB refuses a DSN whose host is not this machine unless the caller said so: the bench writes about
// 500 000 rows, so a mistyped URL must not reach a shared database.
func requireLoopbackDB(dsn string, allowRemote bool) error {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("-pg: %w", err)
	}
	hosts := []string{cfg.Host}
	for _, fb := range cfg.Fallbacks {
		hosts = append(hosts, fb.Host)
	}
	for _, h := range hosts {
		if allowRemote || strings.HasPrefix(h, "/") || h == "localhost" {
			continue
		}
		if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
			continue
		}
		return fmt.Errorf("-pg host %q is not loopback or a unix socket: refusing to seed it; pass -allow-remote-db to override", h)
	}
	return nil
}
