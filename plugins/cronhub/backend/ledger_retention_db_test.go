package backend

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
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

// prune runs one pass. A zero budget stops it after the first batch.
func (h *longRunHarness) prune(batch, attempts int, budget time.Duration) (int64, bool) {
	h.t.Helper()
	n, more, err := pruneLedger(context.Background(), h.p.deps.Tx, time.Now, batch, attempts, budget)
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
	for _, c := range retentionAttemptTables {
		var n int
		h.scalar(`SELECT count(*) FROM cronhub.`+c.table+` WHERE attempt_id IN (SELECT a.id FROM cronhub.execution_attempts a
 JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.execution_id=$1)`, &n, oldDone)
		if n == 0 {
			t.Fatalf("the fixture has no row in %s, so the test would not see it left behind", c.table)
		}
	}

	n, more := h.prune(100, 1500, time.Hour)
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
	if n, _ := h.prune(100, 1500, time.Hour); n != 0 {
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
	n, more := h.prune(2, 1500, 0)
	if n != 2 || !more {
		t.Fatalf("one batch of 2: deleted=%d more=%v", n, more)
	}
	n, more = h.prune(2, 1500, 0)
	if n != 2 || !more {
		t.Fatalf("second batch: deleted=%d more=%v", n, more)
	}
	n, more = h.prune(2, 1500, time.Hour)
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
	if n, _ := h.prune(100, 1500, time.Hour); n != 0 {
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
	if n, _ := h.prune(100, 1500, time.Hour); n != 0 || h.executionRows(parent) != 1 {
		t.Fatalf("parent of a live rerun deleted: n=%d", n)
	}
	h.exec(`UPDATE cronhub.job_executions SET created_at=created_at-$2::interval WHERE id=$1`, rerun, retentionAge.String())
	n, more := h.prune(100, 1500, 0)
	if n != 1 || h.executionRows(rerun) != 0 || h.executionRows(parent) != 1 || more {
		t.Fatalf("pass 1: n=%d more=%v rerun=%d parent=%d", n, more, h.executionRows(rerun), h.executionRows(parent))
	}
	if n, _ = h.prune(100, 1500, 0); n != 1 || h.executionRows(parent) != 0 {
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
	rows, err := hold.Query(context.Background(), `SELECT id FROM cronhub.job_executions WHERE created_at < $1 FOR UPDATE`, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	held, err := collectUUIDs(rows)
	if err != nil || len(held) != 8 {
		_ = hold.Rollback(context.Background())
		t.Fatalf("held %d rows, err=%v", len(held), err)
	}
	if n, _ := h.prune(100, 1500, time.Hour); n != 0 {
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
			n, _, err := pruneLedger(context.Background(), h.p.deps.Tx, time.Now, 1, 1500, time.Hour)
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

// synthetic builds an old execution with n targets, one attempt each in the given state, plus child rows per
// finished attempt (every child table), straight in SQL (a fan-out of hundreds of runners is not worth hundreds of enrollments). An
// unfinished state ('unknown', 'cancel_requested') has a lease and no finished_at.
func (h *longRunHarness) synthetic(job, rev uuid.UUID, n int, status string, created time.Time, finished *time.Time) uuid.UUID {
	h.t.Helper()
	id := uuid.New()
	h.exec(`INSERT INTO cronhub.job_executions (id,scope_id,env,job_id,revision_id,trigger_kind,actor_id,idempotency_key,created_at)
 SELECT $1,scope_id,env,id,$3,'manual',gen_random_uuid(),gen_random_uuid(),$4 FROM cronhub.jobs WHERE id=$2`, id, job, rev, created)
	h.exec(`INSERT INTO cronhub.execution_targets (id,execution_id,job_id,runner_id,runner_name,scope_id,env,revision_id)
 SELECT gen_random_uuid(),e.id,e.job_id,gen_random_uuid(),'r'||g,e.scope_id,e.env,e.revision_id
 FROM cronhub.job_executions e, generate_series(1,$2::int) g WHERE e.id=$1`, id, n)
	var lease *time.Time
	if finished == nil {
		l := time.Now().Add(time.Hour)
		lease = &l
	}
	h.exec(`INSERT INTO cronhub.execution_attempts (id,target_id,runner_id,attempt_no,status,lease_until,started_at,finished_at)
 SELECT gen_random_uuid(),t.id,t.runner_id,1,$2,$3::timestamptz,$4::timestamptz,$5::timestamptz FROM cronhub.execution_targets t WHERE t.execution_id=$1`,
		id, status, lease, created, finished)
	if finished != nil {
		// Every child table, as a real run leaves it: three events, a claim, a result, four log chunks, two renewals.
		for v := 2; v <= 4; v++ {
			h.exec(`INSERT INTO cronhub.execution_events (attempt_id,source_id,version,status,occurred_at,received_at)
 SELECT a.id,gen_random_uuid(),$3,'running',$2,$2 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.execution_id=$1`, id, created, v)
		}
		h.exec(`INSERT INTO cronhub.online_claims (attempt_id,generation) SELECT a.id,1 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.execution_id=$1`, id)
		for i := 0; i < 4; i++ {
			h.exec(`INSERT INTO cronhub.attempt_log_chunks (attempt_id,event_id,seq,output)
 SELECT a.id,gen_random_uuid(),$2,'x' FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.execution_id=$1`, id, i)
		}
		for i := 1; i <= 2; i++ {
			h.exec(`INSERT INTO cronhub.attempt_lease_renewals (attempt_id,source_id,renewal_no,lease_until,renewed_at)
 SELECT a.id,gen_random_uuid(),$2,$3,$3 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.execution_id=$1`, id, i, created)
		}
		h.exec(`INSERT INTO cronhub.attempt_results (attempt_id,source_id,status,fingerprint,output,truncated)
 SELECT a.id,gen_random_uuid(),'succeeded','\x00','',false FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.execution_id=$1`, id)
	}
	return id
}

func (h *longRunHarness) syntheticBase() (uuid.UUID, uuid.UUID) {
	return h.job("synthetic", ptr(7200), h.bind("synthetic-runner", longRunCapability).id)
}

func (h *longRunHarness) targetsWithoutAttempt(exec uuid.UUID) (n int) {
	h.scalar(`SELECT count(*) FROM cronhub.execution_targets t WHERE t.execution_id=$1
 AND NOT EXISTS (SELECT 1 FROM cronhub.execution_attempts a WHERE a.target_id=t.id)`, &n, exec)
	return n
}

func (h *longRunHarness) attemptsOf(exec uuid.UUID) (n int) {
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.execution_id=$1`, &n, exec)
	return n
}

// The batch is capped by attempts, not by executions: a large execution does not ride along with others past the cap, it
// is taken alone, and one larger than the cap alone is cut into slices of whole targets that never leave a target
// without its attempts.
func TestLedgerRetentionBatchIsCappedByAttempts(t *testing.T) {
	h := newLongRunHarness(t)
	job, rev := h.syntheticBase()
	old := time.Now().Add(-retentionAge)
	fin := old.Add(time.Minute)
	a := h.synthetic(job, rev, 5, "succeeded", old, &fin)
	big := h.synthetic(job, rev, 60, "succeeded", old.Add(time.Second), &fin)
	c := h.synthetic(job, rev, 5, "succeeded", old.Add(2*time.Second), &fin)
	cutoff := time.Now().Add(-ledgerRetention)
	run := func(cur ledgerCursor) ledgerBatch {
		t.Helper()
		var b ledgerBatch
		err := h.p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) (err error) {
			b, err = pruneLedgerBatch(context.Background(), tx, cutoff, cur, 100, 50)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	// Batch 1: a (5) fits, big (60 > 50 remaining) does not ride along.
	b := run(ledgerCursor{})
	if b.executions != 1 || b.attempts != 5 || !b.more || h.executionRows(a) != 0 || h.executionRows(big) != 1 || h.attemptsOf(big) != 60 {
		t.Fatalf("batch 1: %+v", b)
	}
	// Batch 2: big is first and alone above the cap: a slice of targets, the execution stays, the cursor does not move.
	b2 := run(b.cursor)
	if b2.executions != 0 || b2.attempts < 50 || b2.attempts > 60 || !b2.more || b2.cursor != b.cursor || h.executionRows(big) != 1 {
		t.Fatalf("batch 2: %+v", b2)
	}
	if h.targetsWithoutAttempt(big) != 0 {
		t.Fatal("a slice left a target without its attempt: the execution would look unfinished")
	}
	// Batch 3: what is left of big is below the cap, so big goes with c.
	left := h.attemptsOf(big)
	b3 := run(b2.cursor)
	if b3.executions != 2 || b3.attempts != int64(left)+5 || b3.more || h.executionRows(big) != 0 || h.executionRows(c) != 0 {
		t.Fatalf("batch 3: %+v (left %d)", b3, left)
	}
	h.noOrphans()
	for _, c := range retentionAttemptTables {
		tbl := c.table
		var n int
		h.scalar(`SELECT count(*) FROM cronhub.`+tbl, &n)
		if n != 0 {
			t.Fatalf("%d rows left in %s", n, tbl)
		}
	}
}

// A pass deletes an oversize execution completely, over several transactions, and a failure in the middle leaves a state
// the next pass completes (the execution is still eligible).
func TestLedgerRetentionOversizeExecutionOverSeveralTransactions(t *testing.T) {
	h := newLongRunHarness(t)
	job, rev := h.syntheticBase()
	old := time.Now().Add(-retentionAge)
	fin := old.Add(time.Minute)
	big := h.synthetic(job, rev, 130, "succeeded", old, &fin)
	// One slice only (zero budget): partly deleted, still eligible.
	n, more := h.prune(100, 40, 0)
	if n != 0 || !more || h.executionRows(big) != 1 || h.attemptsOf(big) >= 130 || h.targetsWithoutAttempt(big) != 0 {
		t.Fatalf("first slice: n=%d more=%v attempts=%d", n, more, h.attemptsOf(big))
	}
	n, more = h.prune(100, 40, time.Hour)
	if n != 1 || more || h.executionRows(big) != 0 || h.childRows(big) != 0 {
		t.Fatalf("rest: n=%d more=%v", n, more)
	}
	h.noOrphans()
}

// Old executions that must stay: an unknown or cancel_requested attempt, an old execution with a recent finish, and,
// next to them, one that goes. The keyset keeps them out of later batches of the pass.
func TestLedgerRetentionKeepsUnfinishedAndRecentlyFinished(t *testing.T) {
	h := newLongRunHarness(t)
	job, rev := h.syntheticBase()
	old := time.Now().Add(-retentionAge)
	fin := old.Add(time.Minute)
	recent := time.Now().Add(-24 * time.Hour)
	unknown := h.synthetic(job, rev, 3, "unknown", old, nil)
	cancel := h.synthetic(job, rev, 3, "cancel_requested", old.Add(time.Second), nil)
	recentFinish := h.synthetic(job, rev, 3, "succeeded", old.Add(2*time.Second), &recent)
	gone := h.synthetic(job, rev, 3, "succeeded", old.Add(3*time.Second), &fin)
	gone2 := h.synthetic(job, rev, 3, "succeeded", old.Add(4*time.Second), &fin)
	kept := []uuid.UUID{unknown, cancel, recentFinish}
	before := map[uuid.UUID]int{}
	for _, e := range kept {
		before[e] = h.childRows(e)
	}
	// Batches of one execution: the pass walks past the three that stay once and deletes the two that go.
	n, more := h.prune(1, 1500, time.Hour)
	if n != 2 || more || h.executionRows(gone) != 0 || h.executionRows(gone2) != 0 {
		t.Fatalf("n=%d more=%v", n, more)
	}
	for _, e := range kept {
		if h.executionRows(e) != 1 || h.childRows(e) != before[e] {
			t.Fatalf("execution %s changed", e)
		}
	}
	h.noOrphans()
}

// The tables that reference the ledger are exactly the ones the sweep deletes from. A new foreign key to an attempt, a
// target or an execution that is not in the list would make every batch fail on its delete.
func TestLedgerRetentionKnowsEveryReferencingTable(t *testing.T) {
	h := newLongRunHarness(t)
	rows, err := h.db.Query(context.Background(), `SELECT c.conrelid::regclass::text, c.confrelid::regclass::text FROM pg_constraint c
 WHERE c.contype='f' AND c.confrelid IN ('cronhub.execution_attempts'::regclass,'cronhub.execution_targets'::regclass,'cronhub.job_executions'::regclass)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	want := map[string]bool{
		"cronhub.attempt_lease_renewals>cronhub.execution_attempts": true, "cronhub.online_claims>cronhub.execution_attempts": true,
		"cronhub.attempt_results>cronhub.execution_attempts": true, "cronhub.attempt_log_chunks>cronhub.execution_attempts": true,
		"cronhub.execution_events>cronhub.execution_attempts": true, "cronhub.execution_attempts>cronhub.execution_targets": true,
		"cronhub.execution_targets>cronhub.job_executions": true, "cronhub.job_executions>cronhub.job_executions": true,
	}
	for rows.Next() {
		var from, to string
		if err := rows.Scan(&from, &to); err != nil {
			t.Fatal(err)
		}
		if !want[from+">"+to] {
			t.Errorf("table %s references %s and is not handled by ledger_retention.go", from, to)
		}
		delete(want, from+">"+to)
	}
	for k := range want {
		t.Errorf("expected reference %s is gone: update ledger_retention.go", k)
	}
}

// A rerun request holds its parent FOR SHARE (ledger.Record), so the sweep skips it; a parent that is already gone is
// not found.
func TestLedgerRetentionSkipsAParentAnInFlightRerunHolds(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	parent, _ := h.finishedRun(r, "parent-held")
	h.ageExecution(parent, retentionAge)
	tx, err := h.db.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), `SELECT 1 FROM cronhub.job_executions WHERE id=$1 FOR SHARE`, parent); err != nil {
		t.Fatal(err)
	}
	if n, _ := h.prune(100, 1500, time.Hour); n != 0 || h.executionRows(parent) != 1 {
		t.Fatalf("the sweep took a parent a rerun holds: %d", n)
	}
	if err := tx.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n, _ := h.prune(100, 1500, time.Hour); n != 1 {
		t.Fatalf("after the rerun request ended: %d", n)
	}
}

// Measured, not asserted: CRONHUB_RETENTION_BENCH=1 prints the time of a batch at several fan-out sizes.
func TestLedgerRetentionBatchTimingReport(t *testing.T) {
	if os.Getenv("CRONHUB_RETENTION_BENCH") == "" {
		t.Skip("set CRONHUB_RETENTION_BENCH=1 to print timings")
	}
	for _, shape := range []struct{ execs, targets int }{{200, 1}, {200, 10}, {50, 30}, {10, 150}, {3, 500}, {1, 3000}} {
		h := newLongRunHarness(t)
		job, rev := h.syntheticBase()
		old := time.Now().Add(-retentionAge)
		for i := 0; i < shape.execs; i++ {
			created := old.Add(time.Duration(i) * time.Second)
			done := created.Add(time.Minute)
			h.synthetic(job, rev, shape.targets, "succeeded", created, &done)
		}
		var passes, total int64
		start := time.Now()
		for {
			var b ledgerBatch
			t0 := time.Now()
			if err := h.p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) (err error) {
				b, err = pruneLedgerBatch(context.Background(), tx, time.Now().Add(-ledgerRetention), ledgerCursor{}, ledgerPruneBatch, ledgerPruneAttempts)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if b.attempts == 0 && b.executions == 0 {
				break
			}
			passes++
			total += b.attempts
			t.Logf("shape %dx%d batch %d: %d executions, %d attempts, %v", shape.execs, shape.targets, passes, b.executions, b.attempts, time.Since(t0))
		}
		t.Logf("shape %dx%d: %d attempts in %v over %d batches", shape.execs, shape.targets, total, time.Since(start), passes)
	}
}
