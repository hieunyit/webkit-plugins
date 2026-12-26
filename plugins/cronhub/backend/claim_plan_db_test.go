package backend

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// claimPlan returns the generic plan of the claim statement for runner (the plan a pooled connection keeps after five
// calls), planned on the real statistics: no enable_seqscan trick, the tables hold a ledger-sized history.
func (h *longRunHarness) claimPlan(runner uuid.UUID) string {
	h.t.Helper()
	ctx := context.Background()
	var generation int64
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &generation, runner)
	tx, err := h.db.Begin(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, "SET LOCAL plan_cache_mode = force_generic_plan"); err != nil {
		h.t.Fatal(err)
	}
	name := "claimplan_" + strings.ReplaceAll(uuid.NewString(), "-", "") // PREPARE outlives the transaction
	// PREPARE and EXPLAIN EXECUTE under force_generic_plan: the parameters stay parameters ($1), as in the plan a
	// pooled connection keeps after five calls.
	if _, err = tx.Exec(ctx, "PREPARE "+name+"(uuid,uuid,text,bigint,int,text,text[],int,text,text) AS "+claimQuery); err != nil {
		h.t.Fatal(err)
	}
	rows, err := tx.Query(ctx, fmt.Sprintf("EXPLAIN (COSTS OFF) EXECUTE %s('%s','%s','test',%d,%d,'%s','{}',1,'%s','%s')",
		name, runner, h.scope, generation, longRunThresholdSeconds, longRunCapability, managedScriptCapability, taskLauncherCapability))
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var line string
		if err = rows.Scan(&line); err != nil {
			h.t.Fatal(err)
		}
		b.WriteString(line + "\n")
	}
	if err = rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	return b.String()
}

// cteBlock returns the plan lines under "CTE name".
func cteBlock(plan, name string) string {
	lines := strings.Split(plan, "\n")
	var out []string
	for i, l := range lines {
		if strings.TrimSpace(l) != "CTE "+name {
			continue
		}
		indent := len(l) - len(strings.TrimLeft(l, " "))
		for _, m := range lines[i+1:] {
			if len(m)-len(strings.TrimLeft(m, " ")) <= indent && strings.TrimSpace(m) != "" {
				break
			}
			out = append(out, m)
		}
		break
	}
	return strings.Join(out, "\n")
}

// seedClaimHistory writes finished history the way the ledger tables hold it: executions spread over the jobs, each with
// one to four targets (every 100th targets every runner) and one finished attempt per target. runner_id stays NULL when
// nullRunner is set: that is what an upgraded database holds before migration 00033 backfills it.
func (h *longRunHarness) seedClaimHistory(executions int, nullRunner bool) {
	h.t.Helper()
	runnerExpr := "tg.rid"
	if nullRunner {
		runnerExpr = "NULL::uuid"
	}
	h.exec(`WITH jb AS (SELECT row_number() OVER (ORDER BY id)-1 AS n, id, active_revision_id AS rev, scope_id, env FROM cronhub.jobs),
 rn AS (SELECT row_number() OVER (ORDER BY id)-1 AS n, id, name FROM cronhub.runners),
 ex AS (SELECT e, gen_random_uuid() AS id, (e % (SELECT count(*) FROM jb)) AS jn, now() - interval '14 hours' + (e::float8/$1)*interval '14 hours' AS ts,
        CASE WHEN e % 100 = 0 THEN (SELECT count(*) FROM rn) ELSE 1 + (e % 4) END AS k FROM generate_series(1,$1::int) e),
 ie AS (INSERT INTO cronhub.job_executions(id,scope_id,env,job_id,revision_id,trigger_kind,actor_id,idempotency_key,created_at)
        SELECT ex.id, jb.scope_id, jb.env, jb.id, jb.rev, 'manual', gen_random_uuid(), gen_random_uuid(), ex.ts FROM ex JOIN jb ON jb.n=ex.jn RETURNING 1),
 tg AS (SELECT gen_random_uuid() AS tid, ex.id AS eid, ex.jn, ex.ts, rn.id AS rid, rn.name FROM ex CROSS JOIN LATERAL generate_series(0, ex.k-1) i
        JOIN rn ON rn.n = (ex.e*13+i) % (SELECT count(*) FROM rn)),
 it AS (INSERT INTO cronhub.execution_targets(id,execution_id,job_id,runner_id,runner_name,scope_id,env,revision_id)
        SELECT tg.tid, tg.eid, jb.id, tg.rid, tg.name, jb.scope_id, jb.env, jb.rev FROM tg JOIN jb ON jb.n=tg.jn RETURNING 1)
 INSERT INTO cronhub.execution_attempts(id,target_id,runner_id,attempt_no,status,started_at,finished_at)
 SELECT gen_random_uuid(), tid, `+runnerExpr+`, 1, CASE WHEN random()<0.95 THEN 'succeeded' ELSE 'failed' END, ts+interval '2 s', ts+interval '4 s' FROM tg`, executions)
}

// backfillSQL is the Up part of migration 00033 (sixteen UPDATE statements; the extended protocol takes one at a time, so
// they are returned separately), so the test runs the statements the upgrade runs.
func backfillSQL(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("migrations", "00033_attempt_runner_backfill.sql"))
	if err != nil {
		t.Fatal(err)
	}
	up := strings.SplitN(strings.SplitN(string(b), "-- +goose Down", 2)[0], "-- +goose Up", 2)[1]
	var sql []string
	for _, l := range strings.Split(up, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "--") {
			sql = append(sql, l)
		}
	}
	var stmts []string
	for _, st := range strings.Split(strings.Join(sql, "\n"), ";") {
		if st = strings.TrimSpace(st); st != "" {
			stmts = append(stmts, st)
		}
	}
	if len(stmts) != 16 {
		t.Fatalf("migration 00033 has %d statements, want 16 UUID ranges", len(stmts))
	}
	return stmts
}

// The candidate list must start at the runner's own open attempts, and the unfinished list must not walk the runner's
// target history, with ledger-sized history and real statistics, both on a database upgraded from before 00032 (history
// runner_id NULL, only the open rows backfilled by 00032) and after 00033.
func TestClaimPlanStartsAtTheRunnersOpenAttempts(t *testing.T) {
	h := newLongRunHarness(t)
	var runners []uuid.UUID
	for i := 0; i < 60; i++ {
		runners = append(runners, h.bind(fmt.Sprintf("plan%02d", i)).id)
	}
	busy, idle := runners[:40], runners[59]
	for j := 0; j < 3; j++ {
		h.job(fmt.Sprintf("plan%d", j), nil, busy...)
	}
	h.seedClaimHistory(8000, true)
	var jobs []uuid.UUID
	rows, err := h.db.Query(context.Background(), `SELECT id FROM cronhub.jobs ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, id)
	}
	rows.Close()
	h.run(jobs[0]) // open attempts written by the ledger carry runner_id
	var open, withRunner int
	if err = h.db.QueryRow(context.Background(), `SELECT count(*), count(runner_id) FROM cronhub.execution_attempts WHERE finished_at IS NULL`).Scan(&open, &withRunner); err != nil || open == 0 || open != withRunner {
		t.Fatalf("open attempts %d, with runner_id %d (err %v): the ledger insert must set runner_id", open, withRunner, err)
	}
	check := func(state string, strict bool) {
		h.exec(`VACUUM ANALYZE cronhub.execution_attempts`)
		h.exec(`VACUUM ANALYZE cronhub.execution_targets`)
		for _, runner := range []uuid.UUID{busy[0], idle} {
			plan := h.claimPlan(runner)
			mine, cand, unf := cteBlock(plan, "mine"), cteBlock(plan, "cand"), cteBlock(plan, "unf")
			if !strings.Contains(mine, "Index Scan using attempts_open_by_runner") || !strings.Contains(mine, "(runner_id = $1)") {
				t.Errorf("%s: the open list of the runner is not read through attempts_open_by_runner with runner_id = $1:\n%s", state, plan)
			}
			if !strings.Contains(cand, "CTE Scan on mine") || strings.Contains(cand, "attempts_by_status") {
				t.Errorf("%s: the candidate list does not start at the runner's open attempts:\n%s", state, plan)
			}
			if strict && strings.Contains(unf, "targets_by_runner") {
				t.Errorf("%s: the unfinished list walks the runner's target history:\n%s", state, plan)
			}
		}
	}
	check("history runner_id NULL (after 00032)", false)
	for _, st := range backfillSQL(t) {
		h.exec(st)
	}
	check("after 00033", true)
}

// An open attempt written without runner_id (a replica on the previous build) is still offered, to its own runner only:
// the target's runner check stays in the candidate list.
func TestClaimNullRunnerAttemptIsOfferedOnlyToItsRunner(t *testing.T) {
	h := newLongRunHarness(t)
	a, b := h.bind("null-a"), h.bind("null-b")
	job, _ := h.job("null-runner", nil, a.id)
	h.run(job)
	h.exec(`UPDATE cronhub.execution_attempts SET runner_id=NULL WHERE finished_at IS NULL`)
	if m, _ := b.claim(); m != nil {
		t.Fatalf("runner B was offered %v, an attempt of runner A", m.Attempt)
	}
	if m, _ := a.claim(); m == nil {
		t.Fatal("runner A was not offered its attempt written with a NULL runner_id")
	}
}
