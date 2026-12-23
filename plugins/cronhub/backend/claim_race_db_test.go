package backend

import (
	"context"
	"strconv"
	"strings"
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

// claimHookKey is the advisory lock key the snapshot test uses to hold a claim statement inside its candidate list.
const claimHookKey = 880021

// A claim whose candidate list was read before another claim committed must not be offered the attempt: the outer
// query rechecks status and lease on the locked row. The test pauses transaction B inside cand (after B's statement
// snapshot is taken) on an advisory lock the test holds, commits A's claim, then lets B go on to lock the row.
func TestClaimRechecksAttemptAfterSnapshot(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("racer")
	job, _ := h.job("race", nil, r.id)
	h.run(job)
	var generation int64
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &generation, r.id)
	ctx := context.Background()

	hooked := strings.Replace(claimQuery, "a.status IN ('queued','claimed')",
		"a.status IN ('queued','claimed') AND (SELECT true FROM (SELECT pg_advisory_xact_lock_shared("+strconv.Itoa(claimHookKey)+")) hook)", 1)
	if hooked == claimQuery {
		t.Fatal("the candidate list has no status filter to attach the hook to")
	}
	original := claimQuery
	claimQuery = hooked
	t.Cleanup(func() { claimQuery = original })

	holder, err := h.db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err = holder.Exec(ctx, `SELECT pg_advisory_lock($1)`, claimHookKey); err != nil {
		t.Fatal(err)
	}
	released := false
	defer func() {
		if !released {
			_, _ = holder.Exec(ctx, `SELECT pg_advisory_unlock($1)`, claimHookKey)
		}
	}()

	txA, err := h.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txA.Rollback(ctx) }()
	// A is a transaction of the same runner that claims first; its statement also passes the hook, so use the plain query.
	claimQuery = original
	mA := r.base()
	reply, first, err := claimAttempt(ctx, txA, &mA, generation)
	if err != nil || reply == nil || !first {
		t.Fatalf("first claim: reply=%v first=%v err=%v", reply, first, err)
	}
	claimQuery = hooked

	txB, err := h.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txB.Rollback(ctx) }()
	type result struct {
		reply any
		first bool
		err   error
	}
	done := make(chan result, 1)
	go func() {
		mB := r.base()
		rep, f, e := claimAttempt(ctx, txB, &mB, generation)
		done <- result{rep, f, e}
	}()
	// Wait until B is inside the hook: its statement snapshot exists and it queues for the advisory lock.
	waiting := 0
	for waiting == 0 {
		select {
		case res := <-done:
			t.Fatalf("claim B returned before the hook was released: %+v", res)
		default:
		}
		if err = h.db.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND objid::bigint=$1 AND NOT granted`, int64(claimHookKey)).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err = txA.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	released = true
	if _, err = holder.Exec(ctx, `SELECT pg_advisory_unlock($1)`, claimHookKey); err != nil {
		t.Fatal(err)
	}
	res := <-done
	if res.err != nil || res.reply != nil || res.first {
		t.Fatalf("claim B after A committed: reply=%v first=%v err=%v", res.reply, res.first, res.err)
	}
	if err = txB.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	h.noDuplicates()
}
