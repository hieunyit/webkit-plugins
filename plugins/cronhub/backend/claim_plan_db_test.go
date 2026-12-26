package backend

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Migrations 00032 and 00033 give the claim statement the runner's own open attempts. The attempt carries runner_id
// when the ledger inserts it, and the candidate list is read through attempts_open_by_runner, never through the status index of
// the whole table or the runner's target history, whose cost follows other runners' open work or the age of the ledger
// (docs/load/report-2026-12-29-claim-plan.md).
func TestClaimReadsOnlyTheRunnersOpenAttempts(t *testing.T) {
	h := newLongRunHarness(t)
	var runners []uuid.UUID
	for i := 0; i < 6; i++ {
		runners = append(runners, h.bind(fmt.Sprintf("plan%d", i)).id)
	}
	busy, idle := runners[:5], runners[5]
	job, _ := h.job("plan", nil, busy...)
	h.run(job)
	h.run(job)

	var open, filled int
	if err := h.db.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE a.runner_id=t.runner_id) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id`).Scan(&open, &filled); err != nil {
		t.Fatal(err)
	}
	if open == 0 || filled != open {
		t.Fatalf("%d attempts, %d with runner_id equal to the target's runner: the ledger insert must fill it", open, filled)
	}
	h.exec(`ANALYZE cronhub.execution_attempts`)
	h.exec(`ANALYZE cronhub.execution_targets`)

	ctx := context.Background()
	var generation int64
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &generation, idle)
	for _, runner := range []uuid.UUID{busy[0], idle} {
		tx, err := h.db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		// The generic plan is the one a pooled connection keeps after five calls; seqscan off makes the
		// assertion about which index serves the predicate, not about the size of this small table.
		for _, set := range []string{"SET LOCAL plan_cache_mode = force_generic_plan", "SET LOCAL enable_seqscan = off"} {
			if _, err = tx.Exec(ctx, set); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := tx.Query(ctx, "EXPLAIN (COSTS OFF) "+claimQuery, runner, h.scope, "test", generation, longRunThresholdSeconds, longRunCapability, []string{}, 1, managedScriptCapability, taskLauncherCapability)
		if err != nil {
			t.Fatal(err)
		}
		var plan strings.Builder
		for rows.Next() {
			var line string
			if err = rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			plan.WriteString(line + "\n")
		}
		rows.Close()
		_ = tx.Rollback(ctx)
		p := plan.String()
		if !strings.Contains(p, "attempts_open_by_runner") {
			t.Errorf("the candidate list does not use attempts_open_by_runner:\n%s", p)
		}
		for _, bad := range []string{"attempts_by_status"} {
			if strings.Contains(p, bad) {
				t.Errorf("the claim plan reads %s (its cost follows every runner's open work):\n%s", bad, p)
			}
		}
	}
	// The statement itself still offers the runner its own attempt and nothing to a runner with none.
	if m, _ := (&longRunner{h: h, id: busy[0]}).claim(); m == nil {
		t.Error("the runner with open work was offered nothing")
	}
	if m, _ := (&longRunner{h: h, id: idle}).claim(); m != nil {
		t.Errorf("a runner with no attempt was offered %v", m.Attempt)
	}
}
