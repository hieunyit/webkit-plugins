package backend

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
)

// Ledger retention (ledger_retention.go): finished executions older than 30 days go with their children, unfinished work
// never goes. Age is simulated by moving the stored instants back, never by sleeping.

var retentionAttemptTables = []struct{ table, col string }{
	{"attempt_lease_renewals", "attempt_id"}, {"online_claims", "attempt_id"}, {"attempt_results", "attempt_id"},
	{"attempt_log_chunks", "attempt_id"}, {"execution_events", "attempt_id"},
}

// finishedRun runs one manual job to a terminal result on the runner and returns its execution and attempt.
func (h *longRunHarness) finishedRun(r *longRunner, slug string) (exec, attempt uuid.UUID) {
	h.t.Helper()
	job, _ := h.job(slug, ptr(7200), r.id)
	h.run(job)
	a, _ := r.claim()
	r.start(*a)
	if code, c := r.renew(*a); code != 200 {
		h.t.Fatalf("renew: %d %s", code, c)
	}
	a.Event, a.Status = uuid.New(), ledger.Succeeded
	if code, _ := r.send("result", *a); code != 204 {
		h.t.Fatalf("result %d", code)
	}
	h.exec(`INSERT INTO cronhub.attempt_log_chunks (attempt_id,event_id,seq,output) VALUES ($1,$2,0,'x')`, a.Attempt, uuid.New())
	return a.Execution, a.Attempt
}

// ageExecution moves an execution and its attempts d back in time.
func (h *longRunHarness) ageExecution(exec uuid.UUID, d time.Duration) {
	h.t.Helper()
	h.exec(`UPDATE cronhub.job_executions SET created_at=created_at-$2::interval WHERE id=$1`, exec, d.String())
	h.exec(`UPDATE cronhub.execution_attempts SET started_at=started_at-$2::interval,finished_at=finished_at-$2::interval
 WHERE target_id IN (SELECT id FROM cronhub.execution_targets WHERE execution_id=$1)`, exec, d.String())
}

func (h *longRunHarness) executionRows(exec uuid.UUID) (n int) {
	h.scalar(`SELECT count(*) FROM cronhub.job_executions WHERE id=$1`, &n, exec)
	return n
}

// childRows counts every row that hangs off the execution, in all tables.
func (h *longRunHarness) childRows(exec uuid.UUID) (n int) {
	h.t.Helper()
	h.scalar(`SELECT (SELECT count(*) FROM cronhub.execution_targets WHERE execution_id=$1)
 +(SELECT count(*) FROM cronhub.execution_attempts WHERE target_id IN (SELECT id FROM cronhub.execution_targets WHERE execution_id=$1))`, &n, exec)
	var m int
	for _, c := range retentionAttemptTables {
		h.scalar(`SELECT count(*) FROM cronhub.`+c.table+` WHERE attempt_id IN
 (SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.execution_id=$1)`, &m, exec)
		n += m
	}
	return n
}

// noOrphans checks the foreign keys by hand: every child row still has its parent.
func (h *longRunHarness) noOrphans() {
	h.t.Helper()
	for _, c := range retentionAttemptTables {
		var n int
		h.scalar(`SELECT count(*) FROM cronhub.`+c.table+` c WHERE NOT EXISTS (SELECT 1 FROM cronhub.execution_attempts a WHERE a.id=c.attempt_id)`, &n)
		if n != 0 {
			h.t.Fatalf("%d orphan rows in %s", n, c.table)
		}
	}
	var n int
	h.scalar(`SELECT (SELECT count(*) FROM cronhub.execution_attempts a WHERE NOT EXISTS (SELECT 1 FROM cronhub.execution_targets t WHERE t.id=a.target_id))
 +(SELECT count(*) FROM cronhub.execution_targets t WHERE NOT EXISTS (SELECT 1 FROM cronhub.job_executions e WHERE e.id=t.execution_id))`, &n)
	if n != 0 {
		h.t.Fatalf("%d orphan attempts or targets", n)
	}
}

func (h *longRunHarness) prune(batch, maxBatches int) (int64, bool) {
	h.t.Helper()
	n, more, err := pruneLedger(context.Background(), h.p.deps.Tx, time.Now, batch, time.Hour, maxBatches)
	if err != nil {
		h.t.Fatal(err)
	}
	return n, more
}

const retentionAge = ledgerRetention + 24*time.Hour

func TestLedgerRetentionDeletesOnlyFinishedOldWithChildren(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	oldDone, _ := h.finishedRun(r, "old-done")
	recentDone, _ := h.finishedRun(r, "recent-done")
	justInside, _ := h.finishedRun(r, "just-inside")
	// A run that is claimed and running, and one that is only queued: both unfinished.
	runJob, _ := h.job("old-running", ptr(7200), r.id)
	h.run(runJob)
	a, _ := r.claim()
	r.start(*a)
	oldRunning := a.Execution
	queuedJob, _ := h.job("old-queued", ptr(7200), r.id)
	h.run(queuedJob)
	var oldQueued uuid.UUID
	h.scalar(`SELECT id FROM cronhub.job_executions WHERE job_id=$1`, &oldQueued, queuedJob)

	h.ageExecution(oldDone, retentionAge)
	h.ageExecution(justInside, ledgerRetention-time.Hour)
	for _, e := range []uuid.UUID{oldRunning, oldQueued} {
		h.exec(`UPDATE cronhub.job_executions SET created_at=created_at-$2::interval WHERE id=$1`, e, retentionAge.String())
	}
	h.exec(`UPDATE cronhub.execution_attempts SET started_at=started_at-$1::interval WHERE id=$2`, retentionAge.String(), a.Attempt)
	before := map[uuid.UUID]int{}
	for _, e := range []uuid.UUID{oldDone, recentDone, justInside, oldRunning, oldQueued} {
		before[e] = h.childRows(e)
	}
	if before[oldDone] < 6 {
		t.Fatalf("the finished run has only %d child rows; the fixture does not cover the tables", before[oldDone])
	}

	n, more := h.prune(100, 10)
	if n != 1 || more {
		t.Fatalf("deleted=%d more=%v, want exactly the old finished execution", n, more)
	}
	if h.executionRows(oldDone) != 0 || h.childRows(oldDone) != 0 {
		t.Fatal("the old finished execution or one of its children is left")
	}
	for _, e := range []uuid.UUID{recentDone, justInside, oldRunning, oldQueued} {
		if h.executionRows(e) != 1 || h.childRows(e) != before[e] {
			t.Fatalf("execution %s was touched: rows=%d children=%d want %d", e, h.executionRows(e), h.childRows(e), before[e])
		}
	}
	h.noOrphans()
	// A second pass finds nothing, and the running attempt can still finish after the pass.
	if n, _ := h.prune(100, 10); n != 0 {
		t.Fatalf("second pass deleted %d", n)
	}
	a.Event, a.Status = uuid.New(), ledger.Succeeded
	if code, _ := r.send("result", *a); code != 204 {
		t.Fatalf("result of the kept running attempt: %d", code)
	}
	// The readers that join executions keep working over the remaining rows.
	if err := h.p.incidentJob(context.Background(), module.Job{}); err != nil {
		t.Fatalf("incident pass after retention: %v", err)
	}
	h.noDuplicates()
}

func TestLedgerRetentionBatchLimit(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	var all []uuid.UUID
	for _, s := range []string{"a", "b", "c", "d", "e"} {
		e, _ := h.finishedRun(r, "job-"+s)
		h.ageExecution(e, retentionAge)
		all = append(all, e)
	}
	n, more := h.prune(2, 1)
	if n != 2 || !more {
		t.Fatalf("one batch of 2: deleted=%d more=%v", n, more)
	}
	n, more = h.prune(2, 1)
	if n != 2 || !more {
		t.Fatalf("second batch: deleted=%d more=%v", n, more)
	}
	n, more = h.prune(2, 5)
	if n != 1 || more {
		t.Fatalf("last pass: deleted=%d more=%v", n, more)
	}
	for _, e := range all {
		if h.executionRows(e) != 0 || h.childRows(e) != 0 {
			t.Fatalf("execution %s left", e)
		}
	}
	h.noOrphans()
}

// One target finished long ago, a sibling target of the same execution has not: the execution stays whole.
func TestLedgerRetentionKeepsExecutionWithAnUnfinishedSiblingTarget(t *testing.T) {
	h := newLongRunHarness(t)
	r1 := h.bind("one", longRunCapability)
	r2 := h.bind("two", longRunCapability)
	job, _ := h.job("fan", ptr(7200), r1.id, r2.id)
	h.run(job)
	a, _ := r1.claim()
	r1.start(*a)
	a.Event, a.Status = uuid.New(), ledger.Succeeded
	if code, _ := r1.send("result", *a); code != 204 {
		t.Fatalf("result %d", code)
	}
	h.ageExecution(a.Execution, retentionAge)
	before := h.childRows(a.Execution)
	if n, _ := h.prune(100, 10); n != 0 {
		t.Fatalf("deleted %d executions with an unfinished target", n)
	}
	if h.executionRows(a.Execution) != 1 || h.childRows(a.Execution) != before {
		t.Fatal("the execution changed")
	}
}

// A rerun references its parent: the parent stays while the rerun does, and goes right after it.
func TestLedgerRetentionParentWaitsForRerun(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	parent, _ := h.finishedRun(r, "parent")
	h.ageExecution(parent, retentionAge)
	rerun := uuid.New()
	h.exec(`INSERT INTO cronhub.job_executions (id,scope_id,env,job_id,revision_id,trigger_kind,actor_id,idempotency_key,parent_id,created_at)
 SELECT $2,scope_id,env,job_id,revision_id,'rerun',gen_random_uuid(),gen_random_uuid(),id,now() FROM cronhub.job_executions WHERE id=$1`, parent, rerun)
	if n, _ := h.prune(100, 10); n != 0 || h.executionRows(parent) != 1 {
		t.Fatalf("parent of a live rerun deleted: n=%d", n)
	}
	h.exec(`UPDATE cronhub.job_executions SET created_at=created_at-$2::interval WHERE id=$1`, rerun, retentionAge.String())
	n, more := h.prune(100, 1)
	if n != 1 || h.executionRows(rerun) != 0 || h.executionRows(parent) != 1 || more {
		t.Fatalf("pass 1: n=%d more=%v rerun=%d parent=%d", n, more, h.executionRows(rerun), h.executionRows(parent))
	}
	if n, _ = h.prune(100, 1); n != 1 || h.executionRows(parent) != 0 {
		t.Fatalf("pass 2: n=%d parent=%d", n, h.executionRows(parent))
	}
	h.noOrphans()
}

// A sweeper never waits for, or deletes, rows another sweeper holds, and two sweepers never double-delete.
func TestLedgerRetentionConcurrentSweepers(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	var all []uuid.UUID
	for i := range 8 {
		e, _ := h.finishedRun(r, "c"+string(rune('a'+i)))
		h.ageExecution(e, retentionAge)
		all = append(all, e)
	}
	// Deterministic: a transaction holds the whole candidate set; the other sweeper skips it and returns at once.
	cutoff := time.Now().Add(-ledgerRetention)
	hold, err := h.db.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := hold.Query(context.Background(), ledgerPruneCandidatesSQL, cutoff, 100)
	if err != nil {
		t.Fatal(err)
	}
	held, err := collectUUIDs(rows)
	if err != nil || len(held) != 8 {
		t.Fatalf("held %d rows, err=%v", len(held), err)
	}
	if n, _ := h.prune(100, 10); n != 0 {
		t.Fatalf("a sweeper deleted %d rows another one holds", n)
	}
	if err := hold.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Free-running: two sweepers with small batches share the work exactly.
	var wg sync.WaitGroup
	var mu sync.Mutex
	var total int64
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, _, err := pruneLedger(context.Background(), h.p.deps.Tx, time.Now, 1, time.Hour, 100)
			mu.Lock()
			total += n
			mu.Unlock()
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if total != 8 {
		t.Fatalf("two sweepers deleted %d executions, want 8 (no double delete, none missed)", total)
	}
	for _, e := range all {
		if h.executionRows(e) != 0 || h.childRows(e) != 0 {
			t.Fatalf("execution %s left", e)
		}
	}
	h.noOrphans()
}

// The job wires the prune in next to the renewal sweep.
func TestArchiveReconcilePrunesTheLedger(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	e, _ := h.finishedRun(r, "via-job")
	h.ageExecution(e, retentionAge)
	if err := h.p.archiveReconcile(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	if h.executionRows(e) != 0 {
		t.Fatal("archive_reconcile did not prune the ledger")
	}
}

