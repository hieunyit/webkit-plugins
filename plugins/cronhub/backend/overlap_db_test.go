package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/webkit/go/module"
)

// Overlap policy of Central and Manual runs (docs/architecture/managed-scripts.md section 3, PR B3). The decision
// is read from the database, so the clock is the database clock: a tick is made due by moving the schedule cursor back
// to the previous minute, and an older tick is made by shifting the recorded executions one minute earlier. No test
// sleeps. A run of hours is simulated by moving timestamps, never by waiting.

// overlapJob creates, approves and publishes a job with the given policy. mode is "manual" or "central" (every minute).
func (h *longRunHarness) overlapJob(slug, mode, policy string, maxParallel *int, targets ...uuid.UUID) uuid.UUID {
	h.t.Helper()
	draft := h.settings
	draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.MaxRunSeconds, draft.Reason = "test", slug, governance.Mode(mode), targets, ptr(3600), "overlap"
	draft.ConcurrencyPolicy, draft.MaxParallel = policy, maxParallel
	if mode == "central" {
		draft.Schedule, draft.Timezone = "* * * * *", "UTC"
		if schedulerNow == "clock_timestamp()" {
			h.pinClock()
		}
	}
	res, _ := h.call("create_job", uuid.Nil, uuid.Nil, "", draft, 200)
	h.approveAndPublish(res.ID, *res.Revision)
	if mode == "central" {
		h.exec(`UPDATE cronhub.job_publications SET published_at=date_trunc('minute',now())-interval '1 hour' WHERE job_id=$1`, res.ID)
	}
	return res.ID
}

// pinClock fixes the instant the scheduler reads to the database minute at the time of the call, once for the test. The
// tick is then always that minute whatever the wall clock does later, so no test depends on a minute rollover.
func (h *longRunHarness) pinClock() {
	h.t.Helper()
	var minute string
	h.scalar(`SELECT to_char(date_trunc('minute',clock_timestamp()) AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')`, &minute)
	schedulerNow = "timestamptz '" + minute + "'"
	h.t.Cleanup(func() { schedulerNow = "clock_timestamp()" })
}

// tick makes the pinned minute's tick of a Central job due and runs the scheduler once. A queued attempt without a
// not_after (skip, parallel) would expire by the one-minute rule if the wall clock moved on before the test claims it,
// so it gets an explicit deadline; the minute rule itself is covered by the long-run tests.
func (h *longRunHarness) tick(job uuid.UUID) {
	h.t.Helper()
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=$2::timestamptz-interval '1 minute' WHERE job_id=$1`, job, strings.TrimSuffix(strings.TrimPrefix(schedulerNow, "timestamptz '"), "'"))
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		h.t.Fatal(err)
	}
	h.exec(`UPDATE cronhub.execution_attempts a SET not_after=clock_timestamp()+interval '1 hour' FROM cronhub.execution_targets t
 WHERE t.id=a.target_id AND t.job_id=$1 AND a.status='queued' AND a.not_after IS NULL`, job)
}

// older shifts every recorded schedule execution of the job one minute into the past, so the next tick is a new minute.
// The unique key (job, tick) is not deferrable, so the rows first move far away together and then back one minute earlier.
func (h *longRunHarness) older(job uuid.UUID) {
	h.t.Helper()
	h.exec(`UPDATE cronhub.job_executions SET scheduled_for_utc=scheduled_for_utc+interval '100 years' WHERE job_id=$1 AND trigger_kind='schedule'`, job)
	h.exec(`UPDATE cronhub.job_executions SET scheduled_for_utc=scheduled_for_utc-interval '100 years 1 minute',created_at=created_at-interval '1 minute' WHERE job_id=$1 AND trigger_kind='schedule'`, job)
}

// statuses lists the attempt statuses of a job on a runner, oldest execution first.
func (h *longRunHarness) statuses(job, runner uuid.UUID) []string {
	h.t.Helper()
	rows, err := h.db.Query(context.Background(), `SELECT a.status FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id WHERE t.job_id=$1 AND t.runner_id=$2 ORDER BY e.created_at,a.id`, job, runner)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			h.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func (h *longRunHarness) wantStatuses(job, runner uuid.UUID, want ...string) {
	h.t.Helper()
	if got := h.statuses(job, runner); !slices.Equal(got, want) {
		h.t.Fatalf("attempt statuses = %v, want %v", got, want)
	}
}

// startNext claims the next offered attempt (holding the ones already held) and starts it.
func (r *longRunner) startNext(held ...*machineMessage) *machineMessage {
	r.h.t.Helper()
	var ids []uuid.UUID
	for _, m := range held {
		ids = append(ids, m.Attempt)
	}
	m, code, body := r.claimHeld(ids...)
	if m == nil {
		r.h.t.Fatalf("nothing offered: %d %v", code, body)
	}
	r.start(*m)
	return m
}

// offered reports whether a claim (holding the given attempts) is offered anything.
func (r *longRunner) offered(held ...*machineMessage) *machineMessage {
	r.h.t.Helper()
	var ids []uuid.UUID
	for _, m := range held {
		ids = append(ids, m.Attempt)
	}
	m, code, _ := r.claimHeld(ids...)
	if m == nil && code != 204 {
		r.h.t.Fatalf("claim answered %d", code)
	}
	return m
}

func (r *longRunner) finish(m *machineMessage, status string) {
	r.h.t.Helper()
	x := *m
	x.Event, x.Status = uuid.New(), ledger.Status(status)
	if code, body := r.send("result", x); code != 204 {
		r.h.t.Fatalf("result: %d %v", code, body)
	}
}

func (h *longRunHarness) notAfter(attempt uuid.UUID) *time.Time {
	h.t.Helper()
	var v *time.Time
	h.scalar(`SELECT not_after FROM cronhub.execution_attempts WHERE id=$1`, &v, attempt)
	return v
}

func (h *longRunHarness) attemptOf(job, runner uuid.UUID, n int) uuid.UUID {
	h.t.Helper()
	var id uuid.UUID
	h.scalar(`SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id WHERE t.job_id=$1 AND t.runner_id=$2 ORDER BY e.created_at,a.id OFFSET $3 LIMIT 1`, &id, job, runner, n)
	return id
}

func (h *longRunHarness) reconcile() {
	h.t.Helper()
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		h.t.Fatal(err)
	}
}

// skip (the default): a busy machine records skipped_overlap, a free one starts the tick.
func TestOverlapSkipCentral(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("skip", "central", "skip", nil, r.id)
	h.tick(job)
	h.wantStatuses(job, r.id, "queued")
	a := r.startNext()
	h.older(job)
	h.tick(job)
	h.wantStatuses(job, r.id, "running", "skipped_overlap")
	if r.offered(a) != nil {
		t.Fatal("a skipped tick was offered")
	}
	r.finish(a, "succeeded")
	h.older(job)
	h.tick(job)
	h.wantStatuses(job, r.id, "succeeded", "skipped_overlap", "queued")
	h.noDuplicates()
}

// queue: one pending run is kept behind the running one, later ticks are skipped, and the pending run starts when the
// predecessor ends, even though the runner has free slots (the claim, not the slot count, holds it back).
func TestOverlapQueueCentral(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("queue", "central", "queue", nil, r.id)
	h.tick(job)
	a := r.startNext()
	h.older(job)
	h.tick(job)
	h.wantStatuses(job, r.id, "running", "queued")
	pending := h.attemptOf(job, r.id, 1)
	var tick time.Time
	h.scalar(`SELECT e.scheduled_for_utc FROM cronhub.job_executions e JOIN cronhub.execution_targets t ON t.execution_id=e.id JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE a.id=$1`, &tick, pending)
	if got := h.notAfter(pending); got == nil || !got.Equal(tick.Add((3600+300)*time.Second)) {
		t.Fatalf("not_after = %v, want tick %v + 3900 s", got, tick)
	}
	if h.notAfter(a.Attempt) == nil {
		t.Fatal("the first attempt of a queue job has no not_after either")
	}
	if r.offered(a) != nil {
		t.Fatal("the pending run was offered while its predecessor runs")
	}
	h.older(job)
	h.tick(job)
	h.wantStatuses(job, r.id, "running", "queued", "skipped_overlap")
	// The oldest pending run is the one kept.
	if h.attemptOf(job, r.id, 1) != pending || h.status(pending) != "queued" {
		t.Fatal("the pending run was replaced")
	}
	r.finish(a, "succeeded")
	// Its tick is several minutes old by the minute rule; not_after is what keeps it claimable.
	h.older(job)
	h.older(job)
	got := r.offered()
	if got == nil || got.Attempt != pending {
		t.Fatalf("after the predecessor ended the offer was %v, want %s", got, pending)
	}
	r.start(*got)
	h.wantStatuses(job, r.id, "succeeded", "running", "skipped_overlap")
	h.noDuplicates()
}

// queue: a pending run whose not_after passed is missed (it feeds tick_missed), not started and not skipped.
func TestOverlapQueueDeadlineExpires(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("queue-expiry", "central", "queue", nil, r.id)
	h.tick(job)
	a := r.startNext()
	h.older(job)
	h.tick(job)
	pending := h.attemptOf(job, r.id, 1)
	h.reconcile()
	if h.status(pending) != "queued" {
		t.Fatalf("a pending run inside its deadline ended %s", h.status(pending))
	}
	// The deadline passes while the predecessor still runs.
	h.exec(`UPDATE cronhub.execution_attempts SET not_after=clock_timestamp()-interval '1 second' WHERE id=$1`, pending)
	r.finish(a, "succeeded")
	if r.offered() != nil {
		t.Fatal("an expired pending run was offered")
	}
	h.reconcile()
	h.wantStatuses(job, r.id, "succeeded", "missed")
	var n int
	h.scalar(`SELECT count(*) FROM cronhub.execution_events WHERE attempt_id=$1 AND status='missed'`, &n, pending)
	if n != 1 {
		t.Fatalf("%d missed events", n)
	}
}

// An unknown attempt blocks every policy: new ticks are skipped, and a pending run is missed instead of being started
// behind it. (The claim predicate itself is covered by TestOverlapClaimPredicatesAreLoadBearing.)
func TestOverlapUnknownBlocksEveryPolicy(t *testing.T) {
	for _, policy := range []string{"skip", "queue", "parallel"} {
		t.Run(policy, func(t *testing.T) {
			h := newLongRunHarness(t)
			r := h.slotRunnerWith("r", 4, slotsCapability, longRunCapability)
			var parallel *int
			if policy == "parallel" {
				parallel = ptr(3)
			}
			job := h.overlapJob("unknown-"+policy, "central", policy, parallel, r.id)
			h.tick(job)
			a := r.startNext()
			held := []*machineMessage{a}
			if policy != "skip" {
				// A second run waits behind the first (queue) or runs beside it (parallel) when the first goes unknown.
				h.older(job)
				h.tick(job)
				if policy == "parallel" {
					held = append(held, r.startNext(a))
				}
			}
			h.expireLease(a.Attempt)
			if got := h.status(a.Attempt); got != "unknown" {
				t.Fatalf("first attempt = %s", got)
			}
			// A new tick on the machine is skipped whatever the policy.
			h.older(job)
			h.tick(job)
			statuses := h.statuses(job, r.id)
			if last := statuses[len(statuses)-1]; last != "skipped_overlap" {
				t.Fatalf("tick after an unknown attempt = %s (%v)", last, statuses)
			}
			switch policy {
			case "queue":
				if statuses[1] != "missed" {
					t.Fatalf("pending run behind an unknown attempt = %s", statuses[1])
				}
			case "parallel":
				if statuses[1] != "running" {
					t.Fatalf("the sibling run = %s", statuses[1])
				}
			}
			if r.offered(held...) != nil {
				t.Fatal("work was offered behind an unknown attempt")
			}
			h.noDuplicates()
		})
	}
}

// parallel: up to max_parallel runs at once, the next tick is skipped, and a finished run makes room again.
func TestOverlapParallelCentral(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 8, slotsCapability, longRunCapability)
	job := h.overlapJob("parallel", "central", "parallel", ptr(3), r.id)
	var held []*machineMessage
	for range 3 {
		h.tick(job)
		held = append(held, r.startNext(held...))
		h.older(job)
	}
	h.tick(job)
	h.wantStatuses(job, r.id, "running", "running", "running", "skipped_overlap")
	if r.offered(held...) != nil {
		t.Fatal("a skipped tick was offered")
	}
	r.finish(held[0], "succeeded")
	h.older(job)
	h.tick(job)
	h.wantStatuses(job, r.id, "succeeded", "running", "running", "skipped_overlap", "queued")
	h.noDuplicates()
}

// Manual requests follow the same table per target: skip.
func TestOverlapManualSkip(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("m-skip", "manual", "skip", nil, r.id)
	h.run(job)
	a := r.startNext()
	h.run(job)
	h.wantStatuses(job, r.id, "running", "skipped_overlap")
	r.finish(a, "succeeded")
	h.run(job)
	h.wantStatuses(job, r.id, "succeeded", "skipped_overlap", "queued")
	h.noDuplicates()
}

// Manual requests follow the same table per target: queue (the request time plus max_run_seconds plus 300 s is the
// deadline, a second request is skipped, and a Manual run left unstarted after its deadline is missed).
func TestOverlapManualQueue(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("m-queue", "manual", "queue", nil, r.id)
	h.run(job)
	a := r.startNext()
	h.run(job)
	h.run(job)
	h.wantStatuses(job, r.id, "running", "queued", "skipped_overlap")
	pending := h.attemptOf(job, r.id, 1)
	var created time.Time
	h.scalar(`SELECT e.created_at FROM cronhub.job_executions e JOIN cronhub.execution_targets t ON t.execution_id=e.id JOIN cronhub.execution_attempts x ON x.target_id=t.id WHERE x.id=$1`, &created, pending)
	if got := h.notAfter(pending); got == nil || !got.Equal(created.Add(3900*time.Second)) {
		t.Fatalf("manual not_after = %v, want %v + 3900 s", got, created)
	}
	if r.offered(a) != nil {
		t.Fatal("the pending manual run was offered behind a running one")
	}
	r.finish(a, "succeeded")
	if got := r.offered(); got == nil || got.Attempt != pending {
		t.Fatalf("offer after the predecessor ended = %v", got)
	}
}

// A pending Manual run left unclaimed after its deadline is missed, never started late.
func TestOverlapManualQueueExpires(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("m-queue-expiry", "manual", "queue", nil, r.id)
	h.run(job)
	a := r.startNext()
	h.run(job)
	pending := h.attemptOf(job, r.id, 1)
	h.exec(`UPDATE cronhub.execution_attempts SET not_after=clock_timestamp()-interval '1 second' WHERE id=$1`, pending)
	r.finish(a, "succeeded")
	if r.offered() != nil {
		t.Fatal("an expired manual run was offered")
	}
	h.reconcile()
	h.wantStatuses(job, r.id, "succeeded", "missed")
}

// Manual requests follow the same table per target: parallel(2).
func TestOverlapManualParallel(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 4, slotsCapability, longRunCapability)
	job := h.overlapJob("m-par", "manual", "parallel", ptr(2), r.id)
	h.run(job)
	a := r.startNext()
	h.run(job)
	b := r.startNext(a)
	h.run(job)
	h.wantStatuses(job, r.id, "running", "running", "skipped_overlap")
	r.finish(b, "failed")
	h.run(job)
	h.wantStatuses(job, r.id, "running", "failed", "skipped_overlap", "queued")
	h.noDuplicates()
}

// Fan-out: each runner is evaluated for itself. A busy machine skips only its own target.
func TestOverlapFanOutPerRunner(t *testing.T) {
	h := newLongRunHarness(t)
	slow := h.slotRunnerWith("slow", 2, slotsCapability, longRunCapability)
	fast := h.slotRunnerWith("fast", 2, slotsCapability, longRunCapability)
	job := h.overlapJob("fan", "manual", "skip", nil, slow.id, fast.id)
	h.run(job)
	s := slow.startNext()
	f := fast.startNext()
	fast.finish(f, "succeeded")
	h.run(job)
	h.wantStatuses(job, slow.id, "running", "skipped_overlap")
	h.wantStatuses(job, fast.id, "succeeded", "queued")
	if got := fast.offered(); got == nil {
		t.Fatal("the free machine was not offered its target")
	}
	if slow.offered(s) != nil {
		t.Fatal("the busy machine was offered a skipped target")
	}
	h.noDuplicates()
}

// Fan-out with queue: the pending place is per (job, runner), so each machine keeps its own.
func TestOverlapFanOutQueuePerRunner(t *testing.T) {
	h := newLongRunHarness(t)
	a := h.slotRunnerWith("a", 2, slotsCapability, longRunCapability)
	b := h.slotRunnerWith("b", 2, slotsCapability, longRunCapability)
	job := h.overlapJob("fanq", "manual", "queue", nil, a.id, b.id)
	h.run(job)
	am, bm := a.startNext(), b.startNext()
	h.run(job)
	h.run(job)
	h.wantStatuses(job, a.id, "running", "queued", "skipped_overlap")
	h.wantStatuses(job, b.id, "running", "queued", "skipped_overlap")
	b.finish(bm, "succeeded")
	if b.offered() == nil {
		t.Fatal("machine b was not offered its pending target")
	}
	if a.offered(am) != nil {
		t.Fatal("machine a was offered its pending target while its own run goes on")
	}
}

// Replicas dispatching the same tick concurrently create exactly one execution and one pending attempt.
func TestOverlapConcurrentDispatchNoDuplicates(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("race", "central", "queue", nil, r.id)
	h.tick(job)
	r.startNext()
	h.older(job)
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=$2::timestamptz-interval '1 minute' WHERE job_id=$1`, job, strings.TrimSuffix(strings.TrimPrefix(schedulerNow, "timestamptz '"), "'"))
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = h.p.dispatch(context.Background(), module.Job{})
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var executions int
	h.scalar(`SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1`, &executions, job)
	if executions != 2 {
		t.Fatalf("%d executions after concurrent dispatch, want 2", executions)
	}
	h.wantStatuses(job, r.id, "running", "queued")
	h.noDuplicates()
}

// Requests racing for the single pending place: exactly one is kept and the others are skipped (the job row lock
// serializes them; a run does not change the job version, so every request passes If-Match). A failure inside a
// goroutine is reported with Fatalf, which is acceptable here because it only ends a test that has already failed.
func TestOverlapConcurrentManualRequests(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 3, slotsCapability, longRunCapability)
	job := h.overlapJob("m-race", "manual", "queue", nil, r.id)
	h.run(job)
	r.startNext()
	version := h.version("jobs", job)
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.call("run", job, uuid.Nil, version, changeRequest{Reason: "race"}, 200)
		}()
	}
	wg.Wait()
	h.wantStatuses(job, r.id, "running", "queued", "skipped_overlap", "skipped_overlap", "skipped_overlap", "skipped_overlap", "skipped_overlap")
	h.noDuplicates()
}

// The claim predicates, exercised by running the same scenario against the statement with one predicate removed: the
// original refuses, the mutant offers. A predicate nothing depends on would fail here.
func TestOverlapClaimPredicatesAreLoadBearing(t *testing.T) {
	type scenario struct {
		name    string
		mutate  func(string) string
		prepare func(h *longRunHarness, r *longRunner) (held []*machineMessage)
	}
	pendingBehindRunning := func(h *longRunHarness, r *longRunner) []*machineMessage {
		job := h.overlapJob("q", "manual", "queue", nil, r.id)
		h.run(job)
		a := r.startNext()
		h.run(job)
		return []*machineMessage{a}
	}
	scenarios := []scenario{
		{"queue: no earlier unfinished attempt", func(q string) string {
			return strings.Replace(q, "(unf.lease_until IS NOT NULL OR (unf.created_at,unf.id)<(c.created_at,a.id)))<r.max_parallel", "false)<r.max_parallel", 1)
		}, pendingBehindRunning},
		{"parallel: fewer than max_parallel", func(q string) string {
			return strings.Replace(q, ")<r.max_parallel))", ")<r.max_parallel+100))", 1)
		}, func(h *longRunHarness, r *longRunner) []*machineMessage {
			job := h.overlapJob("p", "manual", "parallel", ptr(2), r.id)
			h.run(job)
			a := r.startNext()
			h.run(job)
			b := r.startNext(a)
			h.run(job) // skipped by the dispatch; put it back to queued to meet the claim predicate on its own
			h.exec(`UPDATE cronhub.execution_attempts SET status='queued',finished_at=NULL WHERE id=$1`, h.attemptOf(job, r.id, 2))
			return []*machineMessage{a, b}
		}},
		{"unknown blocks the claim", func(q string) string {
			return strings.Replace(q, "NOT EXISTS (SELECT FROM unf WHERE unf.job_id=c.job_id AND unf.id<>a.id\n                  AND (unf.status='unknown' OR (unf.status<>'claimed' AND unf.lease_until IS NOT NULL AND unf.lease_until<=clock_timestamp())))", "true", 1)
		}, func(h *longRunHarness, r *longRunner) []*machineMessage {
			job := h.overlapJob("u", "manual", "parallel", ptr(4), r.id)
			h.run(job)
			a := r.startNext()
			h.run(job)
			h.exec(`UPDATE cronhub.execution_attempts SET status='unknown' WHERE id=$1`, a.Attempt)
			return nil
		}},
		{"not_after deadline", func(q string) string {
			return strings.ReplaceAll(q, "a.not_after>clock_timestamp()", "true")
		}, func(h *longRunHarness, r *longRunner) []*machineMessage {
			job := h.overlapJob("d", "manual", "queue", nil, r.id)
			h.run(job)
			a := r.startNext()
			h.run(job)
			h.exec(`UPDATE cronhub.execution_attempts SET status='succeeded',lease_until=NULL,finished_at=clock_timestamp() WHERE id=$1`, a.Attempt)
			h.exec(`UPDATE cronhub.execution_attempts SET not_after=clock_timestamp()-interval '1 second' WHERE id=$1`, h.attemptOf(job, r.id, 1))
			return nil
		}},
	}
	original := claimQuery
	t.Cleanup(func() { claimQuery = original })
	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			mutated := s.mutate(original)
			if mutated == original {
				t.Fatal("the predicate to remove is not in the claim statement")
			}
			// The scenario with the real statement: nothing may be offered.
			h := newLongRunHarness(t)
			r := h.slotRunnerWith("r", 8, slotsCapability, longRunCapability)
			held := s.prepare(h, r)
			claimQuery = original
			if m := r.offered(held...); m != nil {
				t.Fatalf("the real claim offered %s", m.Attempt)
			}
			// The same database state with the predicate removed: the attempt is offered, so the predicate is what refused it.
			claimQuery = mutated
			defer func() { claimQuery = original }()
			// The ledger refuses a claim beyond max_parallel leases with 409 as a second line of defence; the mutant being
			// refused there, or offered the attempt, both show the statement itself no longer held it back.
			var ids []uuid.UUID
			for _, m := range held {
				ids = append(ids, m.Attempt)
			}
			if m, code, _ := r.claimHeld(ids...); m == nil && code != 409 {
				t.Fatalf("removing the predicate changed nothing (claim answered %d): the predicate is not tested", code)
			}
		})
	}
}

// resolvePolicy: inheritance, derivation and the 422 pointers.
func TestResolvePolicy(t *testing.T) {
	cases := []struct {
		name         string
		policy       string
		parallel     *int
		inhP         string
		inhN         int
		wantP        string
		wantN        int
		wantPointers []string
	}{
		{"new job default", "", nil, "skip", 1, "skip", 1, nil},
		{"inherits", "", nil, "parallel", 4, "parallel", 4, nil},
		{"policy only, derived", "queue", nil, "skip", 1, "queue", 1, nil},
		{"parallel from parallel keeps the count", "parallel", nil, "parallel", 5, "parallel", 5, nil},
		{"parallel needs a count", "parallel", nil, "skip", 1, "", 0, []string{"/max_parallel"}},
		{"parallel range low", "parallel", ptr(1), "skip", 1, "parallel", 1, []string{"/max_parallel"}},
		{"parallel range high", "parallel", ptr(9), "skip", 1, "parallel", 9, []string{"/max_parallel"}},
		{"parallel ok", "parallel", ptr(8), "skip", 1, "parallel", 8, nil},
		{"count without parallel", "queue", ptr(2), "skip", 1, "queue", 2, []string{"/max_parallel"}},
		{"count alone against an inherited skip", "", ptr(3), "skip", 1, "skip", 3, []string{"/max_parallel"}},
		{"count alone against an inherited parallel", "", ptr(3), "parallel", 2, "parallel", 3, nil},
		{"unknown policy", "burst", nil, "skip", 1, "", 0, []string{"/concurrency_policy"}},
		{"skip back from parallel", "skip", nil, "parallel", 4, "skip", 1, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := change{changeRequest: changeRequest{ConcurrencyPolicy: tc.policy, MaxParallel: tc.parallel}}
			errs := resolvePolicy(&c, tc.inhP, tc.inhN)
			var got []string
			for _, e := range errs {
				got = append(got, e.Pointer)
			}
			if !slices.Equal(got, tc.wantPointers) {
				t.Fatalf("pointers %v, want %v", got, tc.wantPointers)
			}
			if tc.wantP != "" && (c.ConcurrencyPolicy != tc.wantP || *c.MaxParallel != tc.wantN) {
				t.Fatalf("resolved %s/%d, want %s/%d", c.ConcurrencyPolicy, *c.MaxParallel, tc.wantP, tc.wantN)
			}
		})
	}
}

// The API: the pair is stored, inherited by a revision that does not name it, kept by a rollback, and refused when
// inconsistent (422, nothing written).
func TestPolicyRevisionWrite(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 2, slotsCapability, longRunCapability)
	draft := h.settings
	draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.MaxRunSeconds, draft.Reason = "test", "api", "manual", []uuid.UUID{r.id}, ptr(3600), "policy"
	for _, bad := range []struct {
		policy   string
		parallel *int
		pointer  string
	}{
		{"parallel", nil, "/max_parallel"}, {"parallel", ptr(1), "/max_parallel"}, {"parallel", ptr(9), "/max_parallel"},
		{"queue", ptr(2), "/max_parallel"}, {"burst", nil, "/concurrency_policy"},
	} {
		d := draft
		d.ConcurrencyPolicy, d.MaxParallel = bad.policy, bad.parallel
		if _, p := h.call("create_job", uuid.Nil, uuid.Nil, "", d, 422); !slices.Equal(p, []string{bad.pointer}) {
			t.Fatalf("%s/%v: pointers %v", bad.policy, bad.parallel, p)
		}
	}
	d := draft
	d.ConcurrencyPolicy, d.MaxParallel = "parallel", ptr(3)
	res, _ := h.call("create_job", uuid.Nil, uuid.Nil, "", d, 200)
	pair := func(rev uuid.UUID) string {
		var out string
		h.scalar(`SELECT concurrency_policy||'/'||max_parallel FROM cronhub.job_revisions WHERE id=$1`, &out, rev)
		return out
	}
	if got := pair(*res.Revision); got != "parallel/3" {
		t.Fatalf("stored %s", got)
	}
	h.approveAndPublish(res.ID, *res.Revision)
	// A revision that names neither keeps the pair.
	rev := h.settings
	rev.Mode, rev.TargetIDs, rev.Reason = "manual", []uuid.UUID{r.id}, "inherit"
	next, _ := h.call("revise", res.ID, uuid.Nil, h.version("jobs", res.ID), rev, 200)
	if got := pair(*next.Revision); got != "parallel/3" {
		t.Fatalf("inherited %s", got)
	}
	// An explicit policy change is stored, and a rollback keeps the source revision's pair.
	rev.ConcurrencyPolicy = "queue"
	changed, _ := h.call("revise", res.ID, uuid.Nil, h.version("jobs", res.ID), rev, 200)
	if got := pair(*changed.Revision); got != "queue/1" {
		t.Fatalf("changed %s", got)
	}
	h.approveAndPublish(res.ID, *changed.Revision)
	back, _ := h.call("rollback", res.ID, *res.Revision, h.version("jobs", res.ID), changeRequest{Reason: "back"}, 200)
	if got := pair(*back.Revision); got != "parallel/3" {
		t.Fatalf("rollback %s", got)
	}
}

// A lease that has expired but is not yet reconciled to unknown (the lease observer runs once a minute) already blocks:
// parallel must not start beside it, in the dispatch and in the claim.
func TestOverlapExpiredLeaseBlocksBeforeReconcile(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 4, slotsCapability, longRunCapability)
	job := h.overlapJob("lease", "manual", "parallel", ptr(4), r.id)
	h.run(job)
	a := r.startNext()
	h.run(job)
	h.wantStatuses(job, r.id, "running", "queued")
	h.exec(`UPDATE cronhub.execution_attempts SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, a.Attempt)
	if h.status(a.Attempt) != "running" {
		t.Fatal("the lease observer must not have run")
	}
	if r.offered(a) != nil {
		t.Fatal("the claim offered work beside an attempt whose lease expired")
	}
	h.run(job)
	h.wantStatuses(job, r.id, "running", "queued", "skipped_overlap")
}

// Local jobs take the same policy fields as Central ones (PR R2): the pair is validated alike and an inherited pair stays.
func TestResolvePolicyLocal(t *testing.T) {
	c := change{changeRequest: changeRequest{Mode: governance.Local, ConcurrencyPolicy: "queue"}}
	if errs := resolvePolicy(&c, "skip", 1); len(errs) != 0 || c.ConcurrencyPolicy != "queue" || *c.MaxParallel != 1 {
		t.Fatalf("explicit queue for local: %v", errs)
	}
	c = change{changeRequest: changeRequest{Mode: governance.Local, ConcurrencyPolicy: "parallel", MaxParallel: ptr(3)}}
	if errs := resolvePolicy(&c, "skip", 1); len(errs) != 0 || c.ConcurrencyPolicy != "parallel" || *c.MaxParallel != 3 {
		t.Fatalf("explicit parallel for local: %v", errs)
	}
	c = change{changeRequest: changeRequest{Mode: governance.Local}}
	if errs := resolvePolicy(&c, "parallel", 4); len(errs) != 0 || c.ConcurrencyPolicy != "parallel" || *c.MaxParallel != 4 {
		t.Fatalf("inherited pair for local: %v %s %v", errs, c.ConcurrencyPolicy, c.MaxParallel)
	}
	c = change{changeRequest: changeRequest{Mode: governance.Local, ConcurrencyPolicy: "parallel", MaxParallel: ptr(9)}}
	if errs := resolvePolicy(&c, "skip", 1); len(errs) != 1 || errs[0].Pointer != "/max_parallel" {
		t.Fatalf("max_parallel is 2-8 for local too: %v", errs)
	}
	c = change{changeRequest: changeRequest{Mode: governance.Local, ConcurrencyPolicy: "queue", MaxParallel: ptr(2)}}
	if errs := resolvePolicy(&c, "skip", 1); len(errs) != 1 || errs[0].Pointer != "/max_parallel" {
		t.Fatalf("only parallel has more than one: %v", errs)
	}
	c = change{changeRequest: changeRequest{Mode: governance.Local, ConcurrencyPolicy: "allow"}}
	if errs := resolvePolicy(&c, "skip", 1); len(errs) != 1 || errs[0].Pointer != "/concurrency_policy" {
		t.Fatalf("unknown policy: %v", errs)
	}
}

// A Local revision may use queue and parallel, but only on runners that advertise local_overlap/1; so may a maximum
// run time other than 3600 s (the catalog grant of format 1 cannot carry it). The refusal names the target.
func TestLocalRevisionPolicyNeedsTheOverlapCapability(t *testing.T) {
	h := newLongRunHarness(t)
	old := h.bind("old", longRunCapability, localCapability)
	cur := h.bind("cur", longRunCapability, localCapability, localOverlapCapability)
	h.updateSettings(func(c *changeRequest) { c.OfflineMaxSeconds = ptr(3600) }, 200)
	create := func(slug string, policy string, parallel, maxRun *int, targets ...uuid.UUID) (changed, []string, int) {
		draft := h.settings
		draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.Reason = "test", slug, "local", targets, "local"
		draft.Schedule, draft.Timezone, draft.OfflineTTLSeconds, draft.ConcurrencyPolicy, draft.MaxParallel, draft.MaxRunSeconds = "* * * * *", "UTC", ptr(600), policy, parallel, maxRun
		return h.callAny("create_job", draft)
	}
	for name, c := range map[string]struct {
		policy           string
		parallel, maxRun *int
	}{"queue": {"queue", nil, nil}, "parallel": {"parallel", ptr(3), nil}, "long": {"", nil, ptr(7200)}, "short": {"", nil, ptr(1800)}} {
		_, pointers, code := create("old-"+name, c.policy, c.parallel, c.maxRun, old.id)
		if code != 422 || !slices.Equal(pointers, []string{"/target_ids/0"}) {
			t.Fatalf("%s on a runner without local_overlap/1: %d %v", name, code, pointers)
		}
		res, _, code := create("cur-"+name, c.policy, c.parallel, c.maxRun, cur.id)
		if code != 200 {
			t.Fatalf("%s on a runner with local_overlap/1: %d", name, code)
		}
		var policy string
		var par int
		h.scalar(`SELECT concurrency_policy FROM cronhub.job_revisions WHERE id=$1`, &policy, *res.Revision)
		h.scalar(`SELECT max_parallel FROM cronhub.job_revisions WHERE id=$1`, &par, *res.Revision)
		if name == "parallel" && par != 3 {
			t.Fatalf("parallel stored max_parallel %d", par)
		}
		if want := map[string]string{"queue": "queue", "parallel": "parallel", "long": "skip", "short": "skip"}[name]; policy != want {
			t.Fatalf("%s stored %s", name, policy)
		}
	}
	// Skip with the old 3600 s needs nothing new: an older runner keeps taking it (nothing about Local changed for it).
	if _, _, code := create("old-plain", "", nil, nil, old.id); code != 200 {
		t.Fatalf("a plain Local revision for an older runner: %d", code)
	}
	var def int
	res, _, _ := create("old-default", "", nil, nil, old.id, cur.id)
	h.scalar(`SELECT max_run_seconds FROM cronhub.job_revisions WHERE id=$1`, &def, *res.Revision)
	if def != 3600 {
		t.Fatalf("the default maximum for a Local revision with an older target is 3600, got %d", def)
	}
	res, _, _ = create("cur-default", "", nil, nil, cur.id)
	h.scalar(`SELECT max_run_seconds FROM cronhub.job_revisions WHERE id=$1`, &def, *res.Revision)
	if def != 21600 {
		t.Fatalf("the default maximum for a local_overlap/1 target is the workspace cap, got %d", def)
	}
}

// A predecessor that was only claimed (the runner crashed before the start) is cancelled by reconcile when its lease ends,
// never made unknown: it must not block, so a pending queue run survives, nothing is skipped meanwhile, and it is claimable
// once the cancel is recorded.
func TestOverlapClaimedPredecessorLeaseExpiryDoesNotDropPending(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 4, slotsCapability, longRunCapability)
	job := h.overlapJob("claimed-crash", "manual", "queue", nil, r.id)
	h.run(job)
	a1, _, _ := r.claimHeld() // claimed, never started
	if a1 == nil {
		t.Fatal("first attempt not offered")
	}
	h.run(job)
	h.wantStatuses(job, r.id, "claimed", "queued")
	pending := h.attemptOf(job, r.id, 1)
	h.exec(`UPDATE cronhub.execution_attempts SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, a1.Attempt)
	// Before reconcile: the claimed predecessor still holds its place (not offered), but it is not unknown, so a new request
	// is skipped by the pending place, not by an unknown block, and the pending run is not missed.
	h.run(job)
	h.wantStatuses(job, r.id, "claimed", "queued", "skipped_overlap")
	h.reconcile()
	h.wantStatuses(job, r.id, "cancelled", "queued", "skipped_overlap")
	if h.status(pending) != "queued" {
		t.Fatalf("pending run = %s", h.status(pending))
	}
	got := r.offered()
	if got == nil || got.Attempt != pending {
		t.Fatalf("pending run not claimable after the cancel: %v", got)
	}
}

// The same for parallel: a claimed predecessor with an expired lease does not count as unknown, so the dispatch queues the
// new run (it is not skipped) and the claim offers it.
func TestOverlapClaimedExpiredLeaseIsNotUnknownForParallel(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.slotRunnerWith("r", 4, slotsCapability, longRunCapability)
	job := h.overlapJob("claimed-par", "manual", "parallel", ptr(3), r.id)
	h.run(job)
	a1, _, _ := r.claimHeld()
	if a1 == nil {
		t.Fatal("first attempt not offered")
	}
	h.exec(`UPDATE cronhub.execution_attempts SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, a1.Attempt)
	h.run(job)
	h.wantStatuses(job, r.id, "claimed", "queued")
	if got := r.offered(a1); got == nil || got.Attempt != h.attemptOf(job, r.id, 1) {
		t.Fatalf("the new run was not offered beside the claimed predecessor: %v", got)
	}
}

// callAny runs one admin write like call, but returns the status instead of expecting one.
func (h *longRunHarness) callAny(op string, body any) (changed, []string, int) {
	h.t.Helper()
	var o operation
	for _, candidate := range operations {
		if candidate.op == op {
			o = candidate
		}
	}
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "/?scope_id="+h.scope.String(), bytes.NewReader(data)).WithContext(module.WithActor(context.Background(), h.actor))
	r.Header.Set("Idempotency-Key", uuid.NewString())
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("id", uuid.Nil.String())
	r.SetPathValue("revision", uuid.Nil.String())
	r = r.WithContext(context.WithValue(r.Context(), testReplayKey, true))
	w := httptest.NewRecorder()
	h.p.humanChange(o)(w, r)
	var result changed
	switch w.Code {
	case 200:
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			h.t.Fatal(err)
		}
	case 422:
		return result, problemPointers(decodeProblem(h.t, w, 422, "validation_failed")), w.Code
	}
	return result, nil, w.Code
}
