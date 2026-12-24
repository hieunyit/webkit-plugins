package backend

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

// The scheduler reads the instant from schedulerNow (the database clock). These tests move that instant to just before a
// minute boundary B two minutes ahead of the real database clock, which models an application clock ahead of the database
// (the dispatch job fires at B+250 ms by the app clock while the database still reads B-1 s). B is always in the real
// future, so the claim gate (which reads the real clock_timestamp()) is exercised without sleeping and without depending
// on the wall-clock minute. No test sleeps.

// skewBoundary pins the scheduler clock to B+offset and returns B. The cursor is set to B-1 minute, where the previous
// run left it.
func (h *longRunHarness) skewBoundary(job uuid.UUID) time.Time {
	h.t.Helper()
	var b time.Time
	h.scalar(`SELECT date_trunc('minute',clock_timestamp())+interval '2 minutes'`, &b)
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=$2 WHERE job_id=$1`, job, b.Add(-time.Minute))
	return b
}

func (h *longRunHarness) pinAt(t time.Time) {
	h.t.Helper()
	prev := dispatchSkewTolerance
	dispatchSkewTolerance = 3 * time.Second
	h.t.Cleanup(func() { schedulerNow, dispatchSkewTolerance = "clock_timestamp()", prev })
	schedulerNow = "timestamptz '" + t.UTC().Format(time.RFC3339Nano) + "'"
}

func (h *longRunHarness) dispatchNow() {
	h.t.Helper()
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *longRunHarness) ticks(job uuid.UUID) (n int, last time.Time) {
	h.t.Helper()
	if err := h.db.QueryRow(context.Background(), `SELECT count(*),coalesce(max(scheduled_for_utc),'epoch') FROM cronhub.job_executions WHERE job_id=$1 AND trigger_kind='schedule'`, job).Scan(&n, &last); err != nil {
		h.t.Fatal(err)
	}
	return
}

// A DB clock inside the tolerance window before B records B at once: it is queued, not missed, not offered before B, and
// repeated runs (also after B) record nothing more.
func TestDispatchSkewRecordsUpcomingMinute(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("skew", "central", "parallel", ptr(8), r.id)
	b := h.skewBoundary(job)

	// Outside the window (10 s before B): nothing is recorded.
	h.pinAt(b.Add(-10 * time.Second))
	h.dispatchNow()
	if n, _ := h.ticks(job); n != 0 {
		t.Fatalf("%d ticks recorded 10 s before the boundary, want 0", n)
	}

	// 1 s before B: tick B is recorded, queued, and not offered: B is in the future of the real clock.
	h.pinAt(b.Add(-time.Second))
	h.dispatchNow()
	n, last := h.ticks(job)
	if n != 1 || !last.Equal(b) {
		t.Fatalf("ticks = %d, last %v, want 1 at %v", n, last, b)
	}
	h.wantStatuses(job, r.id, "queued")
	var createdAt time.Time
	h.scalar(`SELECT created_at FROM cronhub.job_executions WHERE job_id=$1 AND trigger_kind='schedule'`, &createdAt, job)
	if !createdAt.Equal(b) {
		t.Fatalf("created_at = %v, want the tick %v (never after it)", createdAt, b)
	}
	var checked time.Time
	h.scalar(`SELECT checked_at FROM cronhub.schedule_cursors WHERE job_id=$1`, &checked, job)
	if checked.Before(b) {
		t.Fatalf("cursor checked_at = %v, want >= %v so the job is not selected again in this window", checked, b)
	}
	if m := r.offered(); m != nil {
		t.Fatalf("a tick %v ahead of the clock was offered", b)
	}
	h.exec(`UPDATE cronhub.execution_attempts a SET not_after=clock_timestamp()+interval '1 hour' FROM cronhub.execution_targets t WHERE t.id=a.target_id AND t.job_id=$1`, job)
	if m := r.offered(); m != nil {
		t.Fatal("a tick ahead of the clock with a not_after was offered")
	}

	// Repeats: the same window, B+250 ms (the run Webkit makes), a replica running concurrently. One execution, still queued.
	h.pinAt(b.Add(-500 * time.Millisecond))
	h.dispatchNow()
	h.pinAt(b.Add(250 * time.Millisecond))
	h.dispatchNow()
	h.dispatchNow()
	if n, last = h.ticks(job); n != 1 || !last.Equal(b) {
		t.Fatalf("after repeats ticks = %d, last %v, want 1 at %v", n, last, b)
	}
	h.wantStatuses(job, r.id, "queued")

	// The cursor moved past B: the next window records B+1 min exactly once.
	h.pinAt(b.Add(time.Minute - time.Second))
	h.dispatchNow()
	h.dispatchNow()
	if n, last = h.ticks(job); n != 2 || !last.Equal(b.Add(time.Minute)) {
		t.Fatalf("ticks = %d, last %v, want 2 ending at %v", n, last, b.Add(time.Minute))
	}
	h.wantStatuses(job, r.id, "queued", "queued")
	h.noDuplicates()

	// Once due, the earliest tick is claimable: move B into the past, as the clock reaching it would.
	h.exec(`UPDATE cronhub.job_executions SET scheduled_for_utc=clock_timestamp()-interval '1 second' WHERE job_id=$1 AND scheduled_for_utc=$2`, job, b)
	if m := r.offered(); m == nil {
		t.Fatal("a due tick was not offered")
	}
}

// With the database clock a full tolerance window plus before B nothing is early; with it exactly at the edge it is. The
// window is dispatchSkewTolerance, not larger.
func TestDispatchSkewWindowEdge(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("edge", "central", "parallel", ptr(8), r.id)
	b := h.skewBoundary(job)
	h.pinAt(b.Add(-3*time.Second - time.Millisecond)) // the documented 3 s, not the constant
	h.dispatchNow()
	if n, _ := h.ticks(job); n != 0 {
		t.Fatalf("recorded %d ticks just outside the window", n)
	}
	h.pinAt(b.Add(-3 * time.Second))
	h.dispatchNow()
	if n, _ := h.ticks(job); n != 1 {
		t.Fatalf("recorded %d ticks at the window edge, want 1", n)
	}
}

// The reported failure: the app is ahead of the database, so the run for minute B reads B-1 s. Before the fix B was
// recorded a run later (cutoff B+1, tick before cutoff) and ended missed. Here B is recorded in the first run and the
// later run that sees the database in B+1 does not touch it. A tick recorded late for real (a gap of several minutes)
// is still missed.
func TestDispatchSkewNotMissed(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("notmissed", "central", "parallel", ptr(8), r.id)
	b := h.skewBoundary(job)
	h.pinAt(b.Add(-time.Second))
	h.dispatchNow()
	h.pinAt(b.Add(time.Minute - time.Second)) // the next run, also early
	h.dispatchNow()
	h.wantStatuses(job, r.id, "queued", "queued")

	// A stalled scheduler (restart): the run at B+5 min catches up B+2..B+5, with the older ones missed and only the
	// newest (the minute being dispatched) left queued, as before this change.
	h.pinAt(b.Add(5*time.Minute + 100*time.Millisecond))
	h.dispatchNow()
	var missed, queued int
	for _, s := range h.statuses(job, r.id) {
		switch s {
		case "missed":
			missed++
		case "queued":
			queued++
		}
	}
	// B and B+1 min stay queued; B+2..B+4 are older than the cutoff B+5 and missed; B+5 is the current minute, queued.
	if missed != 3 || queued != 3 {
		t.Fatalf("catch-up: %d missed, %d queued, want 3 and 3", missed, queued)
	}
}

// Reconcile must not resolve a tick before its minute: an outcome stamped before scheduled_for is refused by Ingest and
// used to abort the whole dispatch run. Here the job is paused after the tick was recorded early; the run must succeed
// and leave the attempt queued, and once the tick is due it is cancelled as disallowed.
func TestDispatchSkewReconcileBeforeDue(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("reconcile", "central", "parallel", ptr(8), r.id)
	b := h.skewBoundary(job)
	h.pinAt(b.Add(-time.Second))
	h.dispatchNow()
	h.wantStatuses(job, r.id, "queued")
	h.exec(`UPDATE cronhub.jobs SET pause_requested_by=$2,pause_requested_at=clock_timestamp(),pause_reason='t' WHERE id=$1`, job, uuid.New())
	h.dispatchNow() // reconcile first: must not fail
	h.wantStatuses(job, r.id, "queued")
	h.exec(`UPDATE cronhub.job_executions SET scheduled_for_utc=clock_timestamp()-interval '1 second' WHERE job_id=$1`, job)
	h.exec(`UPDATE cronhub.execution_attempts a SET not_after=clock_timestamp()+interval '1 hour' FROM cronhub.execution_targets t WHERE t.id=a.target_id AND t.job_id=$1`, job)
	h.dispatchNow()
	h.wantStatuses(job, r.id, "cancelled")
}

// Without skew nothing is dated after its own tick: the execution and its events carry the pinned minute, not the
// shifted selection instant.
func TestDispatchNoSkewTimestampsNotInFuture(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("nofuture", "central", "skip", nil, r.id)
	h.tick(job)
	h.older(job)
	h.tick(job) // the second tick is skipped_overlap behind the queued first one
	var minute time.Time
	h.scalar(`SELECT `+schedulerNow, &minute)
	var late int
	h.scalar(`SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1 AND created_at>$2`, &late, job, minute)
	if late != 0 {
		t.Fatalf("%d executions created after the database instant", late)
	}
	h.scalar(`SELECT count(*) FROM cronhub.execution_events ev JOIN cronhub.execution_attempts a ON a.id=ev.attempt_id JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND ev.occurred_at>$2`, &late, job, minute)
	if late != 0 {
		t.Fatalf("%d events dated after the database instant", late)
	}
	h.wantStatuses(job, r.id, "queued", "skipped_overlap")
}

// An operator may cancel an early tick at once: the event is stamped at the tick, not before it.
func TestDispatchSkewCancelEarlyTick(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("cancelearly", "central", "parallel", ptr(8), r.id)
	b := h.skewBoundary(job)
	h.pinAt(b.Add(-time.Second))
	h.dispatchNow()
	a := h.attemptOf(job, r.id, 0)
	var version int64
	h.scalar(`SELECT version FROM cronhub.execution_attempts WHERE id=$1`, &version, a)
	h.call("cancel", a, uuid.Nil, `"v`+strconv.FormatInt(version, 10)+`"`, changeRequest{Reason: "early"}, 200)
	h.wantStatuses(job, r.id, "cancelled")
}

// A tick first recorded in its last dispatchSkewTolerance (a late run, a Webkit retry, a replica catch-up) is missed: the
// cutoff is the next minute, so the current minute is "before the cutoff", as the rule that a Central tick must be claimed
// within its minute requires. The early tick of the next minute is still recorded and runs.
func TestDispatchSkewLateRunMissesCurrentMinute(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("current", "central", "parallel", ptr(8), r.id)
	b := h.skewBoundary(job)
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=$2 WHERE job_id=$1`, job, b.Add(-2*time.Minute))
	h.pinAt(b.Add(-time.Second))
	h.dispatchNow()
	got := h.statuses(job, r.id)
	slices.Sort(got)
	if !slices.Equal(got, []string{"missed", "queued"}) { // B-1 min missed, B (early) queued
		t.Fatalf("statuses = %v, want [missed queued]", got)
	}
}

// The same under skip, the default: the missed current minute must not make the early tick skipped_overlap.
func TestDispatchSkewLateRunSkipPolicy(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("lateskip", "central", "skip", nil, r.id)
	b := h.skewBoundary(job)
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=$2 WHERE job_id=$1`, job, b.Add(-2*time.Minute))
	h.pinAt(b.Add(-time.Second))
	h.dispatchNow()
	got := h.statuses(job, r.id)
	slices.Sort(got)
	if !slices.Equal(got, []string{"missed", "queued"}) {
		t.Fatalf("statuses = %v, want [missed queued] (no skipped_overlap)", got)
	}
}

// The production tolerance on a path that is not about skew: the overlap skip decision with the clock pinned a second
// before the boundary. The tick is early, queued, and a later tick is skipped_overlap behind it as without the tolerance.
func TestDispatchSkewOverlapSkipAtProductionTolerance(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("skipprod", "central", "skip", nil, r.id)
	b := h.skewBoundary(job)
	h.pinAt(b.Add(-time.Second))
	h.dispatchNow()
	h.wantStatuses(job, r.id, "queued")
	h.pinAt(b.Add(time.Minute - time.Second))
	h.dispatchNow()
	h.wantStatuses(job, r.id, "queued", "skipped_overlap")
	h.noDuplicates()
}
