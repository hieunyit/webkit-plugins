package backend

import (
	"context"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

// claimOnce runs claimAttempt in its own transaction and commits it. It reports whether the transaction made a first
// claim (evidence) and whether it was offered an attempt at all (a replay is offered too).
func claimOnce(ctx context.Context, h *longRunHarness, r *longRunner, generation int64) (first, offered bool, err error) {
	tx, err := h.db.Begin(ctx)
	if err != nil {
		return false, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	m := r.base()
	reply, evidence, err := claimAttempt(ctx, tx, &m, generation)
	if err != nil {
		return false, false, err
	}
	return evidence, reply != nil, tx.Commit(ctx)
}

// An uncommitted claim holds the attempt: a second transaction of the same runner skips the locked row instead of
// waiting or claiming it again, and after the commit it only replays the same offer.
func TestConcurrentClaimOfOneAttempt(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("racer")
	job, _ := h.job("race", nil, r.id)
	h.run(job)
	var generation int64
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &generation, r.id)
	ctx := context.Background()

	txA, err := h.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txA.Rollback(ctx) }()
	mA := r.base()
	reply, first, err := claimAttempt(ctx, txA, &mA, generation)
	if err != nil || reply == nil || !first {
		t.Fatalf("first claim: reply=%v first=%v err=%v", reply, first, err)
	}
	txB, err := h.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txB.Rollback(ctx) }()
	mB := r.base()
	if reply, first, err = claimAttempt(ctx, txB, &mB, generation); err != nil || reply != nil || first {
		t.Fatalf("second claim while the first is uncommitted: reply=%v first=%v err=%v", reply, first, err)
	}
	if err = txB.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = txA.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	first, offered, err := claimOnce(ctx, h, r, generation)
	if err != nil || first || !offered {
		t.Fatalf("replay after commit: first=%v offered=%v err=%v", first, offered, err)
	}
	h.noDuplicates()
}

// Many transactions of one runner claim at once: exactly one makes the claim, the others skip or replay, none fails.
func TestParallelClaimsMakeOneClaim(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("racer")
	job, _ := h.job("race", nil, r.id)
	h.run(job)
	var generation int64
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &generation, r.id)
	ctx := context.Background()
	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	firsts := make([]bool, workers)
	errs := make([]error, workers)
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			firsts[i], _, errs[i] = claimOnce(ctx, h, r, generation)
		}()
	}
	close(start)
	wg.Wait()
	made := 0
	for i := range workers {
		if errs[i] != nil {
			t.Fatalf("claim %d: %v", i, errs[i])
		}
		if firsts[i] {
			made++
		}
	}
	if made != 1 {
		t.Fatalf("%d transactions made the claim, want 1", made)
	}
	var claims int
	h.scalar(`SELECT count(*) FROM cronhub.online_claims WHERE attempt_id IN (SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1)`, &claims, job)
	if claims != 1 {
		t.Fatalf("%d online claims, want 1", claims)
	}
	h.noDuplicates()
}
