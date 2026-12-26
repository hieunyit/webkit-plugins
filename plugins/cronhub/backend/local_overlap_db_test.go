package backend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/calendar"
	"github.com/jackc/pgx/v5"
)

// Local overlap policy, server side (docs/architecture/managed-scripts.md 3.3, PR R2): grant fields and snapshot
// formats, the capability gate, reports of queued and missed ticks, and the sibling horizon.

const (
	overlapVectorQueue    = "33864191d55013f9ac03cecd8ac182be799a614998e5ee67464dbf37fa13cf01"
	overlapVectorParallel = "9cf88189dfedfb117ced7198203abed476563f72771871a6806a96199046f9a1"
)

// The runner pins the same two values (cmd/webkit-runner/local_overlap_linux_test.go): the digest must agree byte for byte.
func TestLocalOverlapDigestVectors(t *testing.T) {
	job, rev := uuid.MustParse("11111111-1111-1111-1111-111111111111"), uuid.MustParse("22222222-2222-2222-2222-222222222222")
	ref := taskRef{TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "2"}
	if got := localOverlapDigest(job, rev, "*/5 * * * *", "Asia/Ho_Chi_Minh", ref, 600, 7200, "queue", 1); got != overlapVectorQueue {
		t.Fatalf("queue vector: %s", got)
	}
	if got := localOverlapDigest(job, rev, "*/5 * * * *", "Asia/Ho_Chi_Minh", ref, 600, 3600, "parallel", 3); got != overlapVectorParallel {
		t.Fatalf("parallel vector: %s", got)
	}
	// Every field of the pair and the maximum changes the digest, and format 3 never equals format 1.
	base := localOverlapDigest(job, rev, "* * * * *", "UTC", ref, 600, 3600, "skip", 1)
	for name, other := range map[string]string{
		"policy":   localOverlapDigest(job, rev, "* * * * *", "UTC", ref, 600, 3600, "queue", 1),
		"parallel": localOverlapDigest(job, rev, "* * * * *", "UTC", ref, 600, 3600, "skip", 2),
		"max run":  localOverlapDigest(job, rev, "* * * * *", "UTC", ref, 600, 3601, "skip", 1),
		"format 1": localDigest(job, rev, "* * * * *", "UTC", ref, 600),
	} {
		if other == base {
			t.Errorf("%s does not change the digest", name)
		}
	}
}

// A script snapshot with the skip policy keeps format 2 and its digest (the R3 contract); another policy is format 4.
func TestLocalScriptDigestFormats(t *testing.T) {
	job, rev, ver := uuid.MustParse("11111111-1111-1111-1111-111111111111"), uuid.MustParse("22222222-2222-2222-2222-222222222222"), uuid.MustParse("33333333-3333-3333-3333-333333333333")
	d := scriptDelivery{VersionID: ver, SHA256: "ab", Interpreter: "bash", RunAs: "backup", Arguments: map[string]any{}}
	literal := func(version, tail string) string {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=* * * * *\ntimezone=UTC\nscript=%s@sha256:ab\ninterpreter=bash\nrun_as=backup\narguments={}\npolicy=p@1\nttl=600\nmax_run=7200\n%s",
			version, job, rev, calendar.Dialect, calendar.RulesVersion, ver, tail)))
		return hex.EncodeToString(sum[:])
	}
	if got, want := localScriptDigest(job, rev, "* * * * *", "UTC", d, "p", "1", 600, 7200, "skip", 1), literal("cronhub-local-snapshot/2", ""); got != want {
		t.Fatalf("format 2 changed: %s", got)
	}
	if got, want := localScriptDigest(job, rev, "* * * * *", "UTC", d, "p", "1", 600, 7200, "parallel", 4), literal("cronhub-local-snapshot/4", "concurrency=parallel\nmax_parallel=4\n"); got != want {
		t.Fatalf("format 4: %s", got)
	}
}

var legacyGrantMembers = []string{"job_id", "revision_id", "state", "digest", "schedule", "timezone", "dialect", "rules_version", "tz_data_version",
	"task_id", "task_version", "policy_id", "policy_version", "offline_ttl_seconds", "effective_from", "valid_for_seconds"}

func (h *localHarness) setOverlap(policy string, parallel, maxRun int, caps string) {
	h.t.Helper()
	h.exec(`UPDATE cronhub.job_revisions SET concurrency_policy=$2,max_parallel=$3,max_run_seconds=$4 WHERE id=$1`, h.local, policy, parallel, maxRun)
	h.exec(`UPDATE cronhub.runner_bindings SET capabilities=$1::text[]`, caps)
}

// overlapSnapshot is the digest the center computes: format 1 for plain skip with 3600 s, format 3 otherwise.
func (h *localHarness) overlapSnapshot(policy string, parallel, maxRun int) string {
	if policy == "skip" && maxRun == 3600 {
		return h.snapshot
	}
	return localOverlapDigest(h.job, h.local, "* * * * *", "UTC", taskRef{TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "1"}, 600, maxRun, policy, parallel)
}

// The grant carries the policy pair and the maximum, with the digest of format 3, only when the revision needs them and
// the runner advertises local_overlap/1; every other grant is the format 1 grant of before, byte for byte.
func TestLocalGrantFormatsAndCapabilityGate(t *testing.T) {
	h := newLocalHarness(t)
	jobKey := h.job.String()
	const old, current = "{local_schedule/1,long_run/1}", "{local_schedule/1,long_run/1,local_overlap/1}"
	fields := []string{"concurrency_policy", "max_parallel", "max_run_seconds"}

	// skip with 3600 s: format 1 for both kinds of runner, the digest of before, no new member.
	for _, caps := range []string{old, current} {
		h.setOverlap("skip", 1, 3600, caps)
		g := h.sync()[jobKey]
		if g["state"] != "offer" || g["digest"] != h.snapshot {
			t.Fatalf("caps %s: %v", caps, g)
		}
		for _, f := range fields {
			if _, ok := g[f]; ok {
				t.Fatalf("caps %s: a format 1 grant must not carry %s: %v", caps, f, g)
			}
		}
		// An older runner decodes grants strictly into exactly these members (cmd/webkit-runner localGrant before R2).
		for k := range g {
			if !slices.Contains(legacyGrantMembers, k) {
				t.Fatalf("caps %s: member %q is unknown to an older runner: %v", caps, k, g)
			}
		}
	}

	for _, c := range []struct {
		name            string
		policy          string
		parallel, maxRu int
	}{{"queue", "queue", 1, 3600}, {"parallel", "parallel", 3, 1800}, {"skip with a long run", "skip", 1, 7200}, {"skip with a short run", "skip", 1, 1800}} {
		h.setOverlap(c.policy, c.parallel, c.maxRu, old)
		if g, ok := h.sync()[jobKey]; ok {
			t.Fatalf("%s: a runner without local_overlap/1 must never get the grant: %v", c.name, g)
		}
		h.setOverlap(c.policy, c.parallel, c.maxRu, current)
		g := h.sync()[jobKey]
		if g["state"] != "offer" || g["concurrency_policy"] != c.policy || g["max_parallel"].(float64) != float64(c.parallel) || g["max_run_seconds"].(float64) != float64(c.maxRu) {
			t.Fatalf("%s: %v", c.name, g)
		}
		if want := h.overlapSnapshot(c.policy, c.parallel, c.maxRu); g["digest"] != want {
			t.Fatalf("%s: digest %v, want %s", c.name, g["digest"], want)
		}
	}

	// A runner that holds a format 1 snapshot is not disturbed by the upgrade: the same revision keeps its digest, so the
	// holding still matches and the run grant follows.
	h.setOverlap("skip", 1, 3600, current)
	h.sync()
	if g := h.sync(h.holding(h.local, h.snapshot, "active"))[jobKey]; g["state"] != "run" {
		t.Fatalf("a held format 1 snapshot after the runner upgraded: %v", g)
	}
}

// A runner that holds a snapshot whose revision is later found not to qualify any more (its capability is gone) is
// stopped, never left owning a schedule the center cannot describe to it.
func TestLocalOwnerLosingTheOverlapCapabilityIsStopped(t *testing.T) {
	h := newLocalHarness(t)
	jobKey := h.job.String()
	h.setOverlap("queue", 1, 3600, "{local_schedule/1,long_run/1,local_overlap/1}")
	snapshot := h.overlapSnapshot("queue", 1, 3600)
	h.sync()
	if g := h.sync(h.holding(h.local, snapshot, "active"))[jobKey]; g["state"] != "run" {
		t.Fatalf("owned: %v", g)
	}
	h.exec(`UPDATE cronhub.runner_bindings SET capabilities='{local_schedule/1,long_run/1}'`)
	if g := h.sync(h.holding(h.local, snapshot, "active"))[jobKey]; g["state"] != "stop" {
		t.Fatalf("an ineligible owner is told to stop: %v", g)
	}
}

func (h *localHarness) ownQueue(policy string, parallel int) string {
	h.t.Helper()
	h.setOverlap(policy, parallel, 3600, "{local_schedule/1,long_run/1,local_overlap/1}")
	snapshot := h.overlapSnapshot(policy, parallel, 3600)
	h.sync()
	if g := h.sync(h.holding(h.local, snapshot, "active"))[h.job.String()]; g["state"] != "run" {
		h.t.Fatalf("owned: %v", g)
	}
	h.backdate(3*time.Hour, -10*time.Minute)
	return snapshot
}

// Reports of a pending (queue) tick: it runs later than its tick, or it is missed; the event id dedupes both, and a
// missed tick is never revived by a late start under another event id.
func TestLocalReportsOfQueuedTicks(t *testing.T) {
	h := newLocalHarness(t)
	h.ownQueue("queue", 1)
	statusOf := func(tick time.Time) string {
		t.Helper()
		var s string
		if err := h.db.QueryRow(context.Background(), `SELECT a.status FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id WHERE e.job_id=$1 AND e.scheduled_for_utc=$2`, h.job, tick).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	// A pending tick that started 40 minutes after its tick (the predecessor was long): scheduled_for stays the tick.
	tick := minuteAgo(50)
	event := uuid.New()
	late := map[string]any{"started_at": tick.Add(40 * time.Minute), "finished_at": tick.Add(41 * time.Minute), "exit_code": 0}
	if code, out := h.report(event, tick, "succeeded", late); code != 200 || out["status"] != "recorded" {
		t.Fatalf("a pending run that started late: %d %v", code, out)
	}
	var startedAt time.Time
	if err := h.db.QueryRow(context.Background(), `SELECT a.started_at FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id WHERE e.job_id=$1 AND e.scheduled_for_utc=$2`, h.job, tick).Scan(&startedAt); err != nil || !startedAt.Equal(tick.Add(40*time.Minute)) {
		t.Fatalf("the real start is kept: %v %v", startedAt, err)
	}
	events := h.count(`SELECT count(*) FROM cronhub.execution_events`)
	if code, out := h.report(event, tick, "succeeded", late); code != 200 || out["status"] != "duplicate" || h.count(`SELECT count(*) FROM cronhub.execution_events`) != events {
		t.Fatalf("a replay of the same event id changes nothing: %d %v", code, out)
	}

	// A pending tick dropped at stop, expiry or its deadline is reported missed; a replay is a duplicate.
	missedTick, missedEvent := minuteAgo(30), uuid.New()
	if code, out := h.report(missedEvent, missedTick, "missed", nil); code != 200 || out["status"] != "recorded" || statusOf(missedTick) != "missed" {
		t.Fatalf("missed: %d %v %s", code, out, statusOf(missedTick))
	}
	if code, out := h.report(missedEvent, missedTick, "missed", nil); code != 200 || out["status"] != "duplicate" {
		t.Fatalf("missed replay: %d %v", code, out)
	}
	// A start for the same tick under another event id does not resolve a missed tick (an unknown one it would).
	if code, out := h.report(uuid.New(), missedTick, "succeeded", late); code != 409 || h.code(out) != "local_report_refused" {
		t.Fatalf("a missed tick stays missed: %d %v", code, out)
	}
	// The same event id with another body is a conflict.
	if code, out := h.report(missedEvent, missedTick, "skipped_overlap", nil); code != 409 || h.code(out) != "local_report_refused" {
		t.Fatalf("event id reused with another outcome: %d %v", code, out)
	}
	// A tick skipped because the pending place was taken is reported skipped_overlap, once.
	skipTick, skipEvent := minuteAgo(20), uuid.New()
	for i := 0; i < 2; i++ {
		want := map[int]string{0: "recorded", 1: "duplicate"}[i]
		if code, out := h.report(skipEvent, skipTick, "skipped_overlap", nil); code != 200 || out["status"] != want {
			t.Fatalf("skipped_overlap %d: %d %v", i, code, out)
		}
	}
	if statusOf(skipTick) != "skipped_overlap" {
		t.Fatal(statusOf(skipTick))
	}
	// Late unknown resolved by a terminal result under a new event id (unchanged rule, also for a queued run).
	unkTick := minuteAgo(10)
	if code, out := h.report(uuid.New(), unkTick, "unknown", map[string]any{"started_at": unkTick.Add(time.Minute)}); code != 200 {
		t.Fatalf("unknown: %d %v", code, out)
	}
	if code, out := h.report(uuid.New(), unkTick, "failed", map[string]any{"started_at": unkTick.Add(time.Minute), "finished_at": unkTick.Add(2 * time.Minute), "exit_code": 1}); code != 200 || out["status"] != "recorded" || statusOf(unkTick) != "failed" {
		t.Fatalf("late result: %d %v %s", code, out, statusOf(unkTick))
	}
}

// The fan-out sibling horizon (managed-scripts.md 2.2): tick + offline validity + queue wait (a full run under queue) +
// the run + 300 s. Under skip the same sibling is missed 3600 s earlier.
func TestLocalSiblingHorizonFollowsThePolicy(t *testing.T) {
	for _, c := range []struct {
		policy      string
		parallel    int
		missedAfter time.Duration // minutes: horizon = 600 + [3600] + 3600 + 300 s
	}{{"skip", 1, 75 * time.Minute}, {"parallel", 3, 75 * time.Minute}, {"queue", 1, 135 * time.Minute}} {
		t.Run(c.policy, func(t *testing.T) {
			h := newLocalHarnessFor(t, true)
			b := h.as(h.runner2)
			caps := "{local_schedule/1,long_run/1,local_overlap/1}"
			h.setOverlap(c.policy, c.parallel, 3600, caps)
			snapshot := h.overlapSnapshot(c.policy, c.parallel, 3600)
			h.sync()
			b.sync()
			h.sync(h.holding(h.local, snapshot, "active"))
			b.sync(b.holding(b.local, snapshot, "active"))
			h.backdate(170*time.Minute, -10*time.Minute)
			reconcile := func() {
				t.Helper()
				if err := h.p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) error { return reconcileAttempts(context.Background(), tx) }); err != nil {
					t.Fatal(err)
				}
			}
			sibling := func(tick time.Time) string {
				t.Helper()
				var s string
				if err := h.db.QueryRow(context.Background(), `SELECT a.status FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id WHERE e.job_id=$1 AND e.scheduled_for_utc=$2 AND t.runner_id=$3`, h.job, tick, h.runner2).Scan(&s); err != nil {
					t.Fatal(err)
				}
				return s
			}
			run := func(tick time.Time) map[string]any {
				return map[string]any{"started_at": tick.Add(time.Second), "finished_at": tick.Add(2 * time.Second), "exit_code": 0}
			}
			inside, outside := minuteAgo(int(c.missedAfter/time.Minute)-5), minuteAgo(int(c.missedAfter/time.Minute)+5)
			for _, tick := range []time.Time{inside, outside} {
				if code, out := h.report(uuid.New(), tick, "succeeded", run(tick)); code != 200 {
					t.Fatalf("report: %d %v", code, out)
				}
			}
			reconcile()
			if got := sibling(inside); got != "queued" {
				t.Fatalf("inside the horizon the sibling waits for its own report: %s", got)
			}
			if got := sibling(outside); got != "missed" {
				t.Fatalf("past the horizon the sibling is missed: %s", got)
			}
		})
	}
}

// Heartbeat accepts local_overlap/1 and stores it next to the other capabilities.
func TestHeartbeatStoresTheOverlapCapability(t *testing.T) {
	h := newLocalHarness(t)
	caps := []string{"slots/1", "long_run/1", "local_schedule/1", "local_overlap/1"}
	if code, out := h.post("heartbeat", map[string]any{"tasks": []taskRef{{"demo", "1", "policy", "1"}}, "capabilities": caps}); code != 204 {
		t.Fatalf("heartbeat: %d %v", code, out)
	}
	if n := h.count(`SELECT count(*) FROM cronhub.runner_bindings WHERE runner_id=$1 AND capabilities @> ARRAY['local_overlap/1']`, h.runner); n != 1 {
		t.Fatal("the capability is stored")
	}
}

// A revision already owned in format 1 whose digest changes format (a long-run revision written before R2: its maximum
// is not 3600 s, so the R2 server computes format 3) is handed over like a new revision: stop, release on the stopped
// holding, then a fresh offer of the new digest. It must not loop on offer while the old assignment stays open.
func TestLocalOwnedSnapshotChangingFormatIsHandedOver(t *testing.T) {
	h := newLocalHarness(t)
	jobKey := h.job.String()
	const caps = "{local_schedule/1,long_run/1,local_overlap/1}"
	h.setOverlap("skip", 1, 3600, caps)
	h.sync()
	if g := h.sync(h.holding(h.local, h.snapshot, "active"))[jobKey]; g["state"] != "run" {
		t.Fatalf("owned in format 1: %v", g)
	}
	// The same revision, as the R2 server now sees it: a maximum of 7200 s.
	h.exec(`UPDATE cronhub.job_revisions SET max_run_seconds=7200 WHERE id=$1`, h.local)
	newDigest := h.overlapSnapshot("skip", 1, 7200)
	if newDigest == h.snapshot {
		t.Fatal("the format changed")
	}
	g := h.sync(h.holding(h.local, h.snapshot, "active"))[jobKey]
	if g["state"] != "stop" {
		t.Fatalf("an owner whose snapshot changed is stopped, not offered the new one: %v", g)
	}
	open := func() int {
		return h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE job_id=$1 AND stopped_at IS NULL`, h.job)
	}
	if open() != 1 {
		t.Fatal("still owned until the runner acknowledges the stop")
	}
	// The runner stops and acknowledges; the assignment is released, then the new snapshot is offered.
	if g := h.sync(h.holding(h.local, h.snapshot, "stopped"))[jobKey]; g["state"] != "stop" || open() != 0 {
		t.Fatalf("release on the stopped holding: %v open=%d", g, open())
	}
	g = h.sync()[jobKey]
	if g["state"] != "offer" || g["digest"] != newDigest || g["max_run_seconds"].(float64) != 7200 {
		t.Fatalf("a fresh offer of the new snapshot: %v", g)
	}
	if g := h.sync(h.holding(h.local, newDigest, "active"))[jobKey]; g["state"] != "run" || open() != 1 {
		t.Fatalf("owned again in format 3: %v open=%d", g, open())
	}
	// An R1 runner (no local_overlap/1) holding format 1 is stopped and never re-offered the revision.
	h.exec(`UPDATE cronhub.runner_bindings SET capabilities='{local_schedule/1,long_run/1}'`)
	if g := h.sync(h.holding(h.local, h.snapshot, "active"))[jobKey]; g["state"] != "stop" {
		t.Fatalf("R1 holder: %v", g)
	}
}

// A report of a tick older than the ledger retention is a duplicate and writes nothing: the execution of that tick may
// have been deleted, and the dedupe would no longer find it.
func TestLocalReportOlderThanRetentionIsADuplicate(t *testing.T) {
	h := newLocalHarness(t)
	h.ownQueue("queue", 1)
	tick := time.Now().UTC().Add(-ledgerRetention - time.Hour).Truncate(time.Minute)
	before := h.count(`SELECT count(*) FROM cronhub.job_executions`)
	if code, out := h.report(uuid.New(), tick, "missed", nil); code != 200 || out["status"] != "duplicate" {
		t.Fatalf("old tick: %d %v", code, out)
	}
	if h.count(`SELECT count(*) FROM cronhub.job_executions`) != before {
		t.Fatal("an execution was created for a tick older than the retention")
	}
	if h.count(`SELECT count(*) FROM cronhub.root_first_starts`) != 0 {
		t.Fatal("a dropped report wrote a root first start")
	}
	// The trace: one audit entry with the identifiers, no report body.
	var got map[string]any
	for _, e := range h.audit.entries {
		if e.Action == "cronhub.machine_local_report_expired" {
			got = e.Changes
		}
	}
	if got == nil {
		t.Fatal("the dropped report left no audit entry")
	}
	ch := got
	if ch["job_id"] != h.job.String() || ch["scheduled_for"] != tick.Format(time.RFC3339) || ch["status"] != "missed" || ch["event_id"] == nil || ch["runner_id"] == nil {
		t.Fatalf("audit changes: %v", ch)
	}
	if _, ok := ch["log"]; ok {
		t.Fatalf("the report body is in the audit entry: %v", ch)
	}
}

// The expired-report branch trusts nothing the runner names: a job of another workspace, a revision of another job and
// ids that do not exist are refused exactly like a live report, and nothing of the other job (digest, root mark) is audited.
func TestExpiredLocalReportChecksJobAndRevisionOwnership(t *testing.T) {
	h := newLocalHarness(t)
	h.ownQueue("queue", 1)
	past := time.Now().UTC().Add(-3 * time.Hour)
	otherWorkspace, otherWorkspaceRev := uuid.New(), uuid.New()
	h.exec(`INSERT INTO cronhub.jobs(id,scope_id,env,slug,created_by,created_at,create_reason) VALUES($1,$2,'test','foreign-job',$3,$4,'t')`, otherWorkspace, uuid.New(), uuid.New(), past)
	sameScope, sameScopeRev := uuid.New(), uuid.New()
	h.exec(`INSERT INTO cronhub.jobs(id,scope_id,env,slug,created_by,created_at,create_reason) VALUES($1,$2,'test','sibling-job',$3,$4,'t')`, sameScope, h.scope, uuid.New(), past)
	for _, c := range []struct{ job, rev uuid.UUID }{{otherWorkspace, otherWorkspaceRev}, {sameScope, sameScopeRev}} {
		j := *h
		j.job = c.job
		j.publish(c.rev, 1, "local", ptr(600), past)
	}
	tick := time.Now().UTC().Add(-ledgerRetention - time.Hour).Truncate(time.Minute)
	for name, ids := range map[string][2]uuid.UUID{
		"job of another workspace":    {otherWorkspace, otherWorkspaceRev},
		"revision of another job":     {h.job, sameScopeRev},
		"revision of a foreign job":   {h.job, otherWorkspaceRev},
		"job of the scope, other rev": {sameScope, h.local},
		"unknown ids":                 {uuid.New(), uuid.New()},
	} {
		code, out := h.report(uuid.New(), tick, "missed", map[string]any{"job_id": ids[0], "revision_id": ids[1]})
		if code != 409 || h.code(out) != "local_report_refused" {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	for _, e := range h.audit.entries {
		if e.Action == "cronhub.machine_local_report_expired" {
			t.Fatalf("a refused report was audited: %v", e.Changes)
		}
	}
}
