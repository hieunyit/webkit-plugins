package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The handover state machine is pure, so a fake clock walks it through a whole life without a database.
func TestDecideLocalHandoverLifecycle(t *testing.T) {
	t0 := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	rev, digest := uuid.New(), "d1"
	ttl := 10 * time.Minute
	job := uuid.New()
	in := func(now time.Time) localInput {
		return localInput{Now: now, Active: rev, Eligible: true, Digest: digest, TTL: ttl}
	}
	hold := func(status string) *localHolding {
		return &localHolding{Job: job, Revision: rev, Digest: digest, Status: status}
	}

	// 1. Nothing is held: the snapshot is offered, no ownership yet (two-phase handover).
	d := decideLocal(in(t0))
	if d.State != "offer" || d.Assign {
		t.Fatalf("offer expected, got %+v", d)
	}
	// 2. A runner holding another digest is offered the new snapshot again.
	i := in(t0)
	i.Held = &localHolding{Job: job, Revision: rev, Digest: "other", Status: "active"}
	if d = decideLocal(i); d.State != "offer" || d.Assign {
		t.Fatalf("stale digest: %+v", d)
	}
	// 3. The exact snapshot is held: ownership starts, and only now.
	i = in(t0)
	i.Held = hold("active")
	if d = decideLocal(i); d.State != "run" || !d.Assign || d.CloseAt != nil {
		t.Fatalf("assign expected, got %+v", d)
	}
	owned := &localOwnership{Revision: rev, From: t0, Until: t0.Add(ttl), Digest: digest}
	// 4. Each confirmation moves the end forward from the confirmation, never backwards.
	i = in(t0.Add(4 * time.Minute))
	i.Held, i.Owned = hold("active"), owned
	if d = decideLocal(i); d.State != "run" || d.ExtendTo == nil || !d.ExtendTo.Equal(t0.Add(14*time.Minute)) {
		t.Fatalf("extend expected, got %+v", d)
	}
	i = in(t0.Add(-time.Minute)) // an earlier instant can never shorten the window
	i.Held, i.Owned = hold("active"), owned
	if d = decideLocal(i); d.ExtendTo != nil {
		t.Fatalf("a window must never shrink: %+v", d)
	}
	// 5. A suspended runner (clock anomaly) is not a confirmation.
	i = in(t0.Add(4 * time.Minute))
	i.Held, i.Owned = hold("suspended"), owned
	if d = decideLocal(i); d.ExtendTo != nil {
		t.Fatalf("suspended must not extend: %+v", d)
	}
	// 6. Expired during an outage: the old window closes where it ended, a new one opens now, no retroactive extension.
	i = in(t0.Add(3 * time.Hour))
	i.Held, i.Owned = hold("expired"), owned
	if d = decideLocal(i); d.State != "hold" || d.Assign || d.ExtendTo != nil {
		t.Fatalf("an expired runner that is not alive stays on hold: %+v", d)
	}
	i.Held = hold("active")
	if d = decideLocal(i); d.State != "run" || !d.Assign || d.CloseAt == nil || !d.CloseAt.Equal(owned.Until) || d.ExtendTo != nil {
		t.Fatalf("reopen expected, got %+v", d)
	}
	i.Unresolved = true
	if d = decideLocal(i); d.State != "hold" || d.Assign {
		t.Fatalf("an unresolved attempt blocks reopening: %+v", d)
	}
	// 7. The runner lost its state while owning: offered again, validity not extended.
	i = in(t0.Add(time.Minute))
	i.Owned = owned
	if d = decideLocal(i); d.State != "offer" || d.ExtendTo != nil || d.Assign {
		t.Fatalf("lost state: %+v", d)
	}
	// 8. Pause: requested first, confirmed per machine by the runner's own status; resume clears it.
	i = in(t0.Add(time.Minute))
	i.Held, i.Owned, i.Paused = hold("active"), owned, true
	if d = decideLocal(i); d.State != "pause" || d.AckPause {
		t.Fatalf("pause requested, not yet confirmed: %+v", d)
	}
	i.Held = hold("paused")
	if d = decideLocal(i); d.State != "pause" || !d.AckPause {
		t.Fatalf("pause confirmed: %+v", d)
	}
	confirmed := *owned
	confirmed.PauseConfirmed = true
	i.Owned, i.Paused, i.Held = &confirmed, false, hold("paused")
	if d = decideLocal(i); d.State != "run" || !d.ClearPause {
		t.Fatalf("resume: %+v", d)
	}
	// 9. Release happens only after the runner stopped and nothing is unresolved.
	i = in(t0.Add(time.Minute))
	i.Owned, i.Active = owned, uuid.New() // superseded revision
	i.Held = hold("active")
	if d = decideLocal(i); d.State != "stop" || d.Release {
		t.Fatalf("still holding: %+v", d)
	}
	i.Held = hold("stopped")
	if d = decideLocal(i); d.State != "stop" || !d.Release {
		t.Fatalf("stop acknowledged: %+v", d)
	}
	i.Unresolved = true
	if d = decideLocal(i); d.Release {
		t.Fatalf("an unknown attempt blocks the release: %+v", d)
	}
	i.Unresolved, i.Held = false, nil
	if d = decideLocal(i); d.State != "stop" || !d.Release {
		t.Fatalf("no longer held: %+v", d)
	}
	// 10. Not eligible any more (offline switched off, runner removed): stop, and nothing is offered.
	i = in(t0)
	i.Eligible, i.Held = false, hold("active")
	if d = decideLocal(i); d.State != "stop" {
		t.Fatalf("ineligible holder: %+v", d)
	}
	i.Held = nil
	if d = decideLocal(i); d.State != "" {
		t.Fatalf("nothing to say: %+v", d)
	}
	// 11. An unresolved attempt (central leftover or unknown) blocks the offer; pause blocks it too.
	i = in(t0)
	i.Unresolved = true
	if d = decideLocal(i); d.State != "" || d.Assign {
		t.Fatalf("blocked offer: %+v", d)
	}
	i = in(t0)
	i.Held, i.Paused = hold("active"), true
	if d = decideLocal(i); d.State != "hold" || d.Assign {
		t.Fatalf("paused job is not assigned: %+v", d)
	}
}

func TestLocalDigestIsStable(t *testing.T) {
	job, rev := uuid.MustParse("11111111-1111-1111-1111-111111111111"), uuid.MustParse("22222222-2222-2222-2222-222222222222")
	got := localDigest(job, rev, "*/5 * * * *", "Asia/Ho_Chi_Minh", taskRef{TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "2"}, 600)
	// The runner implements the same function; this vector is pinned in cmd/webkit-runner/local_linux_test.go too.
	if got != localDigestVector {
		t.Fatalf("digest vector changed: %s", got)
	}
}

const localDigestVector = "dd32cc1e3aa82bb1da28da646ff2ccde19c0252a35abb93eb5a0d0b6adc6d66d"

func TestLocalRequestValidation(t *testing.T) {
	ttl := func(v int) *int { return &v }
	req := func(mode governance.Mode, ttlSeconds *int) []string {
		c := change{op: "create_job", changeRequest: changeRequest{Env: "test", Slug: "job", Mode: mode, Schedule: "* * * * *", Timezone: "UTC", OfflineTTLSeconds: ttlSeconds,
			CatalogID: "demo", CatalogVersion: "1", PolicyID: "policy", PolicyVersion: "1", TargetIDs: []uuid.UUID{uuid.New()}, Reason: "x"}}
		var pointers []string
		for _, e := range requestErrors(c) {
			pointers = append(pointers, e.Pointer)
		}
		return pointers
	}
	if got := req(governance.Local, ttl(600)); len(got) != 0 {
		t.Fatalf("a Local job with a window is valid: %v", got)
	}
	for name, got := range map[string][]string{
		"missing":   req(governance.Local, nil),
		"too small": req(governance.Local, ttl(60)),
		"too large": req(governance.Local, ttl(14401)),
		"central":   req(governance.Central, ttl(600)),
	} {
		if len(got) != 1 || got[0] != "/offline_ttl_seconds" {
			t.Fatalf("%s: %v", name, got)
		}
	}
}

type localHarness struct {
	t        *testing.T
	p        *Plugin
	db       *pgxpool.Pool
	audit    *testControlAudit
	scope    uuid.UUID
	runner   uuid.UUID
	runner2  uuid.UUID // a second target of the Local revision (fan-out), zero unless asked for
	job      uuid.UUID
	central  uuid.UUID // revision 1
	local    uuid.UUID // revision 2
	snapshot string
}

func (h *localHarness) exec(q string, args ...any) {
	h.t.Helper()
	if _, err := h.db.Exec(context.Background(), q, args...); err != nil {
		h.t.Fatal(err)
	}
}

func (h *localHarness) post(op string, body map[string]any) (int, map[string]any) {
	h.t.Helper()
	body["protocol_version"], body["runner_id"], body["scope_id"], body["environment"] = 1, h.runner, h.scope, "test"
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("runner_id", h.runner.String())
	w := httptest.NewRecorder()
	h.p.machine(op)(w, asMachine(h.t, h.p, r, h.runner))
	var out map[string]any
	if w.Body.Len() > 0 {
		_ = json.Unmarshal(w.Body.Bytes(), &out)
	}
	return w.Code, out
}

func (h *localHarness) sync(holdings ...map[string]any) map[string]map[string]any {
	h.t.Helper()
	if holdings == nil {
		holdings = []map[string]any{}
	}
	code, out := h.post("local_sync", map[string]any{"holdings": holdings})
	if code != 200 {
		h.t.Fatalf("sync: %d %v", code, out)
	}
	grants := map[string]map[string]any{}
	for _, g := range out["grants"].([]any) {
		m := g.(map[string]any)
		grants[m["job_id"].(string)] = m
	}
	return grants
}

func (h *localHarness) holding(rev uuid.UUID, digest, status string) map[string]any {
	return map[string]any{"job_id": h.job, "revision_id": rev, "digest": digest, "status": status}
}

func (h *localHarness) report(event uuid.UUID, tick time.Time, status string, extra map[string]any) (int, map[string]any) {
	h.t.Helper()
	body := map[string]any{"job_id": h.job, "revision_id": h.local, "event_id": event, "scheduled_for": tick, "status": status}
	for k, v := range extra {
		body[k] = v
	}
	return h.post("local_report", body)
}

func (h *localHarness) count(q string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.db.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func (h *localHarness) code(out map[string]any) string {
	c, _ := out["code"].(string)
	return c
}

// newLocalHarness publishes a Central revision, then a Local one on the same job, for one capable runner.
func newLocalHarness(t *testing.T) *localHarness { return newLocalHarnessFor(t, false) }

// as returns the harness speaking for another runner of the same job.
func (h *localHarness) as(runner uuid.UUID) *localHarness {
	c := *h
	c.runner = runner
	return &c
}

func newLocalHarnessFor(t *testing.T, fanOut bool) *localHarness {
	t.Helper()
	dsn := testdb.Reset(t)
	db, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	audit := &testControlAudit{}
	sa := uuid.New()
	h := &localHarness{t: t, db: db, audit: audit, scope: uuid.New(), runner: uuid.New(), job: uuid.New(), central: uuid.New(), local: uuid.New()}
	machines := &testControlMachines{sa: sa, allow: true}
	var sa2 uuid.UUID
	h.p = &Plugin{deps: module.Deps{Tx: testControlTx{db}, DB: db, Audit: audit, Machines: machines}}
	past := time.Now().UTC().Add(-3 * time.Hour)
	h.exec(`INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES($1,$2,'local-runner','test')`, h.runner, h.scope)
	h.exec(`INSERT INTO cronhub.runner_bindings(runner_id,service_account_id,catalog,generation,capabilities) VALUES($1,$2,'[{"task_id":"demo","task_version":"1","policy_id":"policy","policy_version":"1"}]',1,'{local_schedule/1}')`, h.runner, sa)
	if fanOut {
		h.runner2, sa2 = uuid.New(), uuid.New()
		machines.accounts = map[uuid.UUID]uuid.UUID{h.runner2: sa2}
		h.exec(`INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES($1,$2,'local-runner-2','test')`, h.runner2, h.scope)
		h.exec(`INSERT INTO cronhub.runner_bindings(runner_id,service_account_id,catalog,generation,capabilities) VALUES($1,$2,'[{"task_id":"demo","task_version":"1","policy_id":"policy","policy_version":"1"}]',1,'{local_schedule/1}')`, h.runner2, sa2)
	}
	h.exec(`INSERT INTO cronhub.scope_settings(scope_id,version,catalog_id,catalog_version,policy_id,policy_version,offline_max_seconds) VALUES($1,1,'demo','1','policy','1',3600)`, h.scope)
	h.exec(`INSERT INTO cronhub.jobs(id,scope_id,env,slug,created_by,created_at,create_reason) VALUES($1,$2,'test','local-job',$3,$4,'t')`, h.job, h.scope, uuid.New(), past)
	h.publish(h.central, 1, "central", nil, past.Add(time.Minute))
	h.publish(h.local, 2, "local", ptr(600), past.Add(2*time.Minute))
	h.exec(`INSERT INTO cronhub.schedule_cursors(job_id,checked_at) VALUES($1,$2)`, h.job, past.Add(2*time.Minute))
	h.snapshot = localDigest(h.job, h.local, "* * * * *", "UTC", taskRef{TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "1"}, 600)
	return h
}

func (h *localHarness) targets() []uuid.UUID {
	if h.runner2 != uuid.Nil {
		ids := []uuid.UUID{h.runner, h.runner2}
		sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() }) // the revision keeps targets sorted
		return ids
	}
	return []uuid.UUID{h.runner}
}

func ptr[T any](v T) *T { return &v }

func (h *localHarness) publish(rev uuid.UUID, number int, mode string, ttl *int, at time.Time) {
	author, reviewer := uuid.New(), uuid.New()
	h.exec(`INSERT INTO cronhub.job_revisions(id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason,offline_ttl_seconds)
 VALUES($1,$2,$3,'demo','1','policy','1','* * * * *','UTC',$4,CASE WHEN cardinality($5::uuid[])>1 THEN 'fan_out' ELSE 'pinned' END,$5,$6,$7,'t',$8)`, rev, h.job, number, mode, h.targets(), author, at, ttl)
	h.exec(`INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,$4,'t')`, h.job, rev, author, at)
	h.exec(`INSERT INTO cronhub.job_approvals VALUES($1,$2,$3,'approve',$4,$5,'t')`, h.job, rev, author, reviewer, at)
	h.exec(`INSERT INTO cronhub.job_publications VALUES($1,$2,'approve',$3,$4,'t')`, h.job, rev, reviewer, at)
	h.exec(`UPDATE cronhub.jobs SET active_revision_id=$1 WHERE id=$2`, rev, h.job)
}

// backdate moves the unreleased assignment into the past so ticks lie inside it (the server clock is real).
func (h *localHarness) backdate(from, until time.Duration) {
	h.exec(`UPDATE cronhub.schedule_assignments SET effective_from=now()-$2::interval, valid_until=now()-$3::interval WHERE job_id=$1 AND stopped_at IS NULL`,
		h.job, from.String(), until.String())
}

func (h *localHarness) dispatch() {
	h.t.Helper()
	for i := 0; i < 20; i++ {
		err := h.p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) error { return dispatchOne(context.Background(), tx) })
		if err != nil {
			if err == pgx.ErrNoRows {
				return
			}
			h.t.Fatal(err)
		}
	}
}

func (h *localHarness) scheduleExecutions() int {
	return h.count(`SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1 AND trigger_kind='schedule'`, h.job)
}

func minuteAgo(n int) time.Time {
	return time.Now().UTC().Truncate(time.Minute).Add(-time.Duration(n) * time.Minute)
}

func TestLocalHandoverWithPostgres(t *testing.T) {
	h := newLocalHarness(t)
	jobKey := h.job.String()

	// Heartbeat advertises what the runner understands.
	if code, out := h.post("heartbeat", map[string]any{"tasks": []taskRef{}, "capabilities": []string{"local_schedule/1", "BAD"}}); code != 422 {
		t.Fatalf("a malformed capability is refused: %d %v", code, out)
	}
	if code, out := h.post("heartbeat", map[string]any{"tasks": []taskRef{{"demo", "1", "policy", "1"}}, "capabilities": []string{"local_schedule/1"}}); code != 204 {
		t.Fatalf("heartbeat: %d %v", code, out)
	}
	if n := h.count(`SELECT count(*) FROM cronhub.runner_bindings WHERE runner_id=$1 AND capabilities=ARRAY['local_schedule/1']`, h.runner); n != 1 {
		t.Fatal("capabilities are stored")
	}
	h.exec(`UPDATE cronhub.runner_bindings SET catalog='[{"task_id":"demo","task_version":"1","policy_id":"policy","policy_version":"1"}]'`)

	// Phase 1: offered, nothing owned, and the center does not tick a Local revision.
	g := h.sync()[jobKey]
	if g["state"] != "offer" || g["digest"] != h.snapshot || g["offline_ttl_seconds"].(float64) != 600 || g["schedule"] != "* * * * *" {
		t.Fatalf("offer: %v", g)
	}
	if n := h.count(`SELECT count(*) FROM cronhub.schedule_assignments`); n != 0 {
		t.Fatal("an offer is not ownership")
	}
	h.dispatch()
	if h.scheduleExecutions() != 0 {
		t.Fatal("the center must not tick a Local revision")
	}

	// Phase 2: the runner acknowledges the exact snapshot, the assignment starts now.
	g = h.sync(h.holding(h.local, h.snapshot, "active"))[jobKey]
	if g["state"] != "run" || g["valid_for_seconds"].(float64) < 590 || g["valid_for_seconds"].(float64) > 600 {
		t.Fatalf("run: %v", g)
	}
	if n := h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE job_id=$1 AND runner_id=$2 AND stopped_at IS NULL AND digest=decode($3,'hex')`, h.job, h.runner, h.snapshot); n != 1 {
		t.Fatal("one assignment with the digest")
	}
	// A second sync is a confirmation, not a second assignment.
	h.sync(h.holding(h.local, h.snapshot, "active"))
	if n := h.count(`SELECT count(*) FROM cronhub.schedule_assignments`); n != 1 {
		t.Fatal("still one assignment")
	}
	var assigned bool
	for _, e := range h.audit.entries {
		assigned = assigned || e.Action == "cronhub.machine_local_assign"
	}
	if !assigned {
		t.Fatal("the assignment is audited")
	}

	// Reports. Ticks must lie inside the assignment: move it an hour back so recent minutes are covered.
	h.backdate(time.Hour, -10*time.Minute)
	tick := minuteAgo(5)
	event := uuid.New()
	start := tick.Add(2 * time.Second)
	ok := map[string]any{"started_at": start, "finished_at": start.Add(time.Second), "exit_code": 0, "log": "hello\n"}
	if code, out := h.report(event, tick, "succeeded", ok); code != 200 || out["status"] != "recorded" {
		t.Fatalf("report: %d %v", code, out)
	}
	// Dedupe by event id: a replay changes nothing, a different body under the same id is refused.
	events := h.count(`SELECT count(*) FROM cronhub.execution_events`)
	if code, out := h.report(event, tick, "succeeded", ok); code != 200 || out["status"] != "duplicate" {
		t.Fatalf("duplicate: %d %v", code, out)
	}
	if h.count(`SELECT count(*) FROM cronhub.execution_events`) != events || h.count(`SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1`, h.job) != 1 {
		t.Fatal("a replay writes nothing")
	}
	changed := map[string]any{"started_at": start, "finished_at": start.Add(time.Second), "exit_code": 1}
	if code, out := h.report(event, tick, "failed", changed); code != 409 || h.code(out) != codeLocalRefused {
		t.Fatalf("conflicting replay: %d %v", code, out)
	}
	// Another event id for the same tick cannot overwrite a final outcome.
	if code, out := h.report(uuid.New(), tick, "failed", changed); code != 409 || h.code(out) != codeLocalRefused {
		t.Fatalf("second outcome: %d %v", code, out)
	}
	// A tick outside every window, a tick off the calendar and a future tick are refused.
	if code, out := h.report(uuid.New(), minuteAgo(200), "succeeded", map[string]any{"started_at": minuteAgo(200), "finished_at": minuteAgo(199)}); code != 409 || h.code(out) != codeLocalRefused {
		t.Fatalf("before the window: %d %v", code, out)
	}
	if code, out := h.report(uuid.New(), time.Now().UTC().Truncate(time.Minute).Add(time.Hour), "missed", nil); code != 422 {
		t.Fatalf("far future: %d %v", code, out)
	}
	if code, out := h.report(uuid.New(), tick.Add(time.Second), "missed", nil); code != 422 {
		t.Fatalf("not a minute: %d %v", code, out)
	}
	// Missed and skipped ticks are recorded without a start.
	if code, out := h.report(uuid.New(), minuteAgo(4), "missed", nil); code != 200 || out["status"] != "recorded" {
		t.Fatalf("missed: %d %v", code, out)
	}
	if code, out := h.report(uuid.New(), minuteAgo(3), "skipped_overlap", nil); code != 200 {
		t.Fatalf("skipped: %d %v", code, out)
	}
	if code, out := h.report(uuid.New(), minuteAgo(2), "missed", map[string]any{"started_at": minuteAgo(2)}); code != 422 {
		t.Fatalf("missed with a start: %d %v", code, out)
	}

	// Unknown then a late result resolves it (plan line 62). Unknown blocks new work (hold).
	unknownTick := minuteAgo(10)
	if code, out := h.report(uuid.New(), unknownTick, "unknown", map[string]any{"started_at": unknownTick.Add(time.Second)}); code != 200 {
		t.Fatalf("unknown: %d %v", code, out)
	}
	if g = h.sync(h.holding(h.local, h.snapshot, "active"))[jobKey]; g["state"] != "hold" {
		t.Fatalf("an unknown attempt holds the schedule: %v", g)
	}
	late := uuid.New()
	lateBody := map[string]any{"started_at": unknownTick.Add(time.Second), "finished_at": unknownTick.Add(30 * time.Second), "exit_code": 0}
	if code, out := h.report(late, unknownTick, "succeeded", lateBody); code != 200 || out["status"] != "recorded" {
		t.Fatalf("late result: %d %v", code, out)
	}
	if code, out := h.report(late, unknownTick, "succeeded", lateBody); code != 200 || out["status"] != "duplicate" {
		t.Fatalf("late duplicate: %d %v", code, out)
	}
	if n := h.count(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id JOIN cronhub.job_executions e ON e.id=t.execution_id
 WHERE e.job_id=$1 AND e.scheduled_for_utc=$2 AND a.status='succeeded'`, h.job, unknownTick); n != 1 {
		t.Fatal("the unknown attempt resolved to succeeded")
	}
	if g = h.sync(h.holding(h.local, h.snapshot, "active"))[jobKey]; g["state"] != "run" {
		t.Fatalf("resolved: %v", g)
	}
}

// Pause is a request, confirmed by the machine (plan line 39), and expiry never extends retroactively.
func TestLocalPauseExpiryAndRelease(t *testing.T) {
	h := newLocalHarness(t)
	jobKey := h.job.String()
	h.sync()
	h.sync(h.holding(h.local, h.snapshot, "active"))
	active := h.holding(h.local, h.snapshot, "active")

	h.exec(`UPDATE cronhub.jobs SET pause_requested_by=$2,pause_requested_at=now(),pause_reason='t' WHERE id=$1`, h.job, uuid.New())
	if g := h.sync(active)[jobKey]; g["state"] != "pause" {
		t.Fatal("pause is propagated")
	}
	if h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE pause_acked_at IS NOT NULL`) != 0 {
		t.Fatal("the request is not the confirmation")
	}
	h.sync(h.holding(h.local, h.snapshot, "paused"))
	if h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE pause_acked_at IS NOT NULL`) != 1 {
		t.Fatal("the machine confirmed the pause")
	}
	h.exec(`UPDATE cronhub.jobs SET pause_requested_by=NULL,pause_requested_at=NULL,pause_reason=NULL WHERE id=$1`, h.job)
	if g := h.sync(h.holding(h.local, h.snapshot, "paused"))[jobKey]; g["state"] != "run" {
		t.Fatal("resume")
	}
	if h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE pause_acked_at IS NOT NULL`) != 0 {
		t.Fatal("the confirmation is cleared on resume")
	}

	// Offline expiry. The window ended 20 minutes ago; ticks inside it are still valid evidence, ticks after are not.
	h.backdate(2*time.Hour, 20*time.Minute)
	inside, outside := minuteAgo(60), minuteAgo(10)
	run := map[string]any{"started_at": inside, "finished_at": inside.Add(time.Second), "exit_code": 0}
	if code, out := h.report(uuid.New(), inside, "succeeded", run); code != 200 {
		t.Fatalf("a result delivered after the expiry is valid for ticks inside the window: %d %v", code, out)
	}
	run = map[string]any{"started_at": outside, "finished_at": outside.Add(time.Second), "exit_code": 0}
	if code, out := h.report(uuid.New(), outside, "succeeded", run); code != 409 || h.code(out) != codeLocalRefused {
		t.Fatalf("a run after the expiry is refused: %d %v", code, out)
	}
	if g := h.sync(h.holding(h.local, h.snapshot, "expired"))[jobKey]; g["state"] != "hold" {
		t.Fatal("an expired runner is not re-granted until it is alive")
	}
	if h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE stopped_at IS NULL AND valid_until<now()`) != 1 {
		t.Fatal("expiry alone never releases ownership")
	}
	g := h.sync(active)[jobKey]
	if g["state"] != "run" {
		t.Fatalf("reopened: %v", g)
	}
	if h.count(`SELECT count(*) FROM cronhub.schedule_assignments`) != 2 {
		t.Fatal("a new window opened after the old one")
	}
	if code, out := h.report(uuid.New(), outside, "succeeded", run); code != 409 {
		t.Fatalf("the gap between the windows stays uncovered: %d %v", code, out)
	}
	if h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE stopped_at IS NULL`) != 1 {
		t.Fatal("exactly one owner")
	}

	// Release: central takes the job back only after the runner stopped, and never replays the Local interval.
	central := uuid.New()
	h.publish(central, 3, "central", nil, time.Now().UTC().Add(-30*time.Minute))
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=$2 WHERE job_id=$1`, h.job, minuteAgo(8))
	h.dispatch()
	if h.scheduleExecutions() != 1 {
		t.Fatalf("an unreleased owner blocks the central tick (only the earlier Local report exists): %d", h.scheduleExecutions())
	}
	if g := h.sync(active)[jobKey]; g["state"] != "stop" {
		t.Fatalf("superseded: %v", g)
	}
	if h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE stopped_at IS NULL`) != 1 {
		t.Fatal("still owned until the stop is acknowledged")
	}
	h.sync(h.holding(h.local, h.snapshot, "stopped"))
	if h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE stopped_at IS NULL`) != 0 {
		t.Fatal("released")
	}
	before := h.scheduleExecutions()
	h.dispatch()
	if got := h.scheduleExecutions(); got != before {
		t.Fatalf("the cursor moved to the release, no replay of the Local interval: %d -> %d", before, got)
	}
}

// A runner without the capability, outside the catalog, or beyond the workspace maximum is never given ownership.
func TestLocalEligibility(t *testing.T) {
	h := newLocalHarness(t)
	jobKey := h.job.String()
	for name, breakIt := range map[string]string{
		"capability":  `UPDATE cronhub.runner_bindings SET capabilities='{}'`,
		"catalog":     `UPDATE cronhub.runner_bindings SET catalog='[]'`,
		"offline off": `UPDATE cronhub.scope_settings SET offline_max_seconds=0`,
		"window":      `UPDATE cronhub.scope_settings SET offline_max_seconds=300`,
		// managed-scripts.md 2.1: a revision above 1 h goes only to a runner that advertises long_run/1.
		"long run": `UPDATE cronhub.job_revisions SET max_run_seconds=7200`,
		// A runner without long_run/1 takes exactly 3600 s, not less either.
		"short run": `UPDATE cronhub.job_revisions SET max_run_seconds=1800`,
		// A lowered workspace cap stops the schedule like offline_max_seconds.
		"run cap": `UPDATE cronhub.scope_settings SET max_run_cap_seconds=1800`,
		// PR R2: a policy other than skip goes only to a runner that advertises local_overlap/1.
		"queue":    `UPDATE cronhub.job_revisions SET concurrency_policy='queue'`,
		"parallel": `UPDATE cronhub.job_revisions SET concurrency_policy='parallel',max_parallel=3`,
	} {
		h.exec(breakIt)
		if g, ok := h.sync()[jobKey]; ok {
			t.Fatalf("%s: nothing may be offered: %v", name, g)
		}
		h.exec(`UPDATE cronhub.runner_bindings SET capabilities='{local_schedule/1}',catalog='[{"task_id":"demo","task_version":"1","policy_id":"policy","policy_version":"1"}]'`)
		h.exec(`UPDATE cronhub.scope_settings SET offline_max_seconds=3600`)
		h.exec(`UPDATE cronhub.job_revisions SET max_run_seconds=3600,concurrency_policy='skip',max_parallel=1`)
		h.exec(`UPDATE cronhub.scope_settings SET max_run_cap_seconds=21600`)
	}
	// The same long revision needs local_overlap/1: the catalog grant of format 1 has no field for the maximum, so
	// long_run/1 alone no longer qualifies a runner for a Local run longer (or shorter) than 3600 s.
	h.exec(`UPDATE cronhub.job_revisions SET max_run_seconds=7200`)
	h.exec(`UPDATE cronhub.runner_bindings SET capabilities='{local_schedule/1,long_run/1}'`)
	if g, ok := h.sync()[jobKey]; ok {
		t.Fatalf("a long revision for a runner without local_overlap/1: %v", g)
	}
	h.exec(`UPDATE cronhub.runner_bindings SET capabilities='{local_schedule/1,long_run/1,local_overlap/1}'`)
	if g, ok := h.sync()[jobKey]; !ok || g["state"] != "offer" || g["max_run_seconds"].(float64) != 7200 || g["concurrency_policy"] != "skip" {
		t.Fatalf("a long revision for a local_overlap/1 runner: %v", g)
	}
	h.exec(`UPDATE cronhub.job_revisions SET max_run_seconds=3600`)
	h.exec(`UPDATE cronhub.runner_bindings SET capabilities='{local_schedule/1}'`)
	h.sync(h.holding(h.local, h.snapshot, "active"))
	if g := h.sync(h.holding(h.local, h.snapshot, "active"))[jobKey]; g["state"] != "run" {
		t.Fatal("eligible")
	}
	// Switching offline off for the workspace stops every Local runner at its next sync.
	h.exec(`UPDATE cronhub.scope_settings SET offline_max_seconds=0`)
	if g := h.sync(h.holding(h.local, h.snapshot, "active"))[jobKey]; g["state"] != "stop" {
		t.Fatalf("the opt-out reaches the runner: %v", g)
	}
	// A holding for a job the center does not know is told to stop, not silently kept.
	other := uuid.New()
	grants := h.sync(map[string]any{"job_id": other, "revision_id": uuid.New(), "digest": h.snapshot, "status": "active"})
	if grants[other.String()]["state"] != "stop" {
		t.Fatal("unknown holdings are dropped")
	}
}

// Concurrent syncs and concurrent duplicate reports never produce two owners or two attempts.
func TestLocalConcurrency(t *testing.T) {
	h := newLocalHarness(t)
	h.sync()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := map[string]any{"holdings": []map[string]any{h.holding(h.local, h.snapshot, "active")}}
			h.post("local_sync", body)
		}()
	}
	wg.Wait()
	if n := h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE job_id=$1 AND stopped_at IS NULL`, h.job); n != 1 {
		t.Fatalf("one owner expected, got %d", n)
	}
	h.backdate(time.Hour, -10*time.Minute)
	tick, event := minuteAgo(3), uuid.New()
	body := map[string]any{"started_at": tick.Add(time.Second), "finished_at": tick.Add(2 * time.Second), "exit_code": 0}
	var recorded sync.Map
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code, out := h.report(event, tick, "succeeded", body)
			recorded.Store(i, [2]any{code, out["status"]})
		}(i)
	}
	wg.Wait()
	if h.count(`SELECT count(*) FROM cronhub.execution_attempts`) != 1 || h.count(`SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1`, h.job) != 1 {
		t.Fatal("one execution, one attempt")
	}
	// A central tick of the same minute races the local report: only one of them can ever own the tick.
	h.dispatch()
	if h.scheduleExecutions() != 1 {
		t.Fatal("the center never ticks while a Local owner exists")
	}
}

// Review finding (single owner on release): a runner whose clock is 59 s ahead fires the next minute's label before the
// center's clock reaches it, so the release must keep the center from ticking that label (and report it as owned).
func TestLocalReleaseNeverLetsTheCenterTickALabelTheRunnerFired(t *testing.T) {
	for name, reportsTick := range map[string]bool{"the runner reports its last tick": true, "a runner that lost its state": false} {
		t.Run(name, func(t *testing.T) {
			h := newLocalHarness(t)
			jobKey := h.job.String()
			h.sync()
			h.sync(h.holding(h.local, h.snapshot, "active"))
			// The next minute's label, fired by a runner up to 59 s fast before the server reached it.
			before := time.Now().UTC()
			label := before.Truncate(time.Minute).Add(time.Minute)
			h.publish(uuid.New(), 3, "central", nil, before.Add(-time.Second))
			stopping := h.holding(h.local, h.snapshot, "active")
			if reportsTick {
				stopping["last_fired_tick"] = label
			}
			if g := h.sync(stopping)[jobKey]; g["state"] != "stop" {
				t.Fatalf("superseded: %v", g)
			}
			stopped := h.holding(h.local, h.snapshot, "stopped")
			if reportsTick {
				stopped["last_fired_tick"] = label
			}
			var grants map[string]map[string]any
			if reportsTick {
				grants = h.sync(stopped)
			} else {
				grants = h.sync() // the holding is gone
			}
			_ = grants
			if h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE stopped_at IS NULL`) != 0 {
				t.Fatal("released")
			}
			var cursor, stoppedAt time.Time
			if err := h.db.QueryRow(context.Background(), `SELECT checked_at FROM cronhub.schedule_cursors WHERE job_id=$1`, h.job).Scan(&cursor); err != nil {
				t.Fatal(err)
			}
			if err := h.db.QueryRow(context.Background(), `SELECT stopped_at FROM cronhub.schedule_assignments WHERE job_id=$1`, h.job).Scan(&stoppedAt); err != nil {
				t.Fatal(err)
			}
			// dispatchOne ticks from the first minute after the cursor: it must lie beyond everything the runner could fire.
			if first := cursor.Truncate(time.Minute).Add(time.Minute); !first.After(before.Add(localRunnerSkew)) || (reportsTick && !first.After(label)) {
				t.Fatalf("the center would tick %s again (cursor %s, label %s, release at %s)", first, cursor, label, before)
			}
			if reportsTick && !stoppedAt.After(label) {
				t.Fatalf("the tick the runner fired must lie inside its interval to be accepted: stopped_at %s, label %s", stoppedAt, label)
			}
			h.dispatch()
			if h.scheduleExecutions() != 0 {
				t.Fatal("the center does not tick inside the runner's reach")
			}
		})
	}
}

// Review finding (fan-out ledger): runner A reports first and the execution holds a queued attempt for runner B. The
// online one-minute rule must not mark it missed: B's own late report resolves it, and only the offline validity
// ends the wait (ADR 2.5).
func TestLocalFanOutSiblingResolvesByItsOwnLateReport(t *testing.T) {
	h := newLocalHarnessFor(t, true)
	b := h.as(h.runner2)
	h.sync()
	b.sync()
	h.sync(h.holding(h.local, h.snapshot, "active"))
	b.sync(b.holding(b.local, b.snapshot, "active"))
	if h.count(`SELECT count(*) FROM cronhub.schedule_assignments WHERE stopped_at IS NULL`) != 2 {
		t.Fatal("both machines own the schedule")
	}
	h.backdate(2*time.Hour, -10*time.Minute)
	reconcile := func() {
		t.Helper()
		if err := h.p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) error { return reconcileAttempts(context.Background(), tx) }); err != nil {
			t.Fatal(err)
		}
	}
	statusOf := func(runner uuid.UUID, tick time.Time) string {
		t.Helper()
		var s string
		if err := h.db.QueryRow(context.Background(), `SELECT a.status FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id WHERE e.job_id=$1 AND e.scheduled_for_utc=$2 AND t.runner_id=$3`, h.job, tick, runner).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	run := func(tick time.Time) map[string]any {
		return map[string]any{"started_at": tick.Add(time.Second), "finished_at": tick.Add(2 * time.Second), "exit_code": 0}
	}

	tick := minuteAgo(3)
	if code, out := h.report(uuid.New(), tick, "succeeded", run(tick)); code != 200 {
		t.Fatalf("first report: %d %v", code, out)
	}
	if statusOf(h.runner2, tick) != "queued" {
		t.Fatal("the sibling waits for its own report")
	}
	reconcile() // the minute has passed
	if got := statusOf(h.runner2, tick); got != "queued" {
		t.Fatalf("the online rule must not mark a Local sibling missed: %s", got)
	}
	if code, out := b.report(uuid.New(), tick, "succeeded", run(tick)); code != 200 || out["status"] != "recorded" {
		t.Fatalf("the late report of the sibling: %d %v", code, out)
	}
	if statusOf(h.runner2, tick) != "succeeded" || statusOf(h.runner, tick) != "succeeded" {
		t.Fatal("both machines ran the tick")
	}

	// Inside the horizon of managed-scripts.md 2.2 (tick + 600 s validity + 3600 s run + 300 s) the sibling may still
	// report: 20 minutes is past the old horizon (the validity alone) and must not mark it missed.
	still := minuteAgo(20)
	if code, out := h.report(uuid.New(), still, "succeeded", run(still)); code != 200 {
		t.Fatalf("report inside the horizon: %d %v", code, out)
	}
	reconcile()
	if got := statusOf(h.runner2, still); got != "queued" {
		t.Fatalf("the sibling of a tick inside the horizon: %s", got)
	}
	// Past it the sibling never reported: now it is missed.
	old := minuteAgo(90)
	if code, out := h.report(uuid.New(), old, "succeeded", run(old)); code != 200 {
		t.Fatalf("old report: %d %v", code, out)
	}
	reconcile()
	if got := statusOf(h.runner2, old); got != "missed" {
		t.Fatalf("missed after the horizon: %s", got)
	}
}

// Review finding (cursor never moves backwards): a runner 59 s fast fired 12:01, the release at 12:00:35 set the cursor
// to 12:01:35, and a publish or resume at 12:00:50 must not pull it back to 12:00:50 (the center would re-fire 12:01).
func TestPublishAndResumeNeverMoveTheCursorBackwardsAfterRelease(t *testing.T) {
	base := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	future := base.Add(95 * time.Second) // 12:01:35, set by the release
	now := base.Add(50 * time.Second)    // 12:00:50, the fake clock of the change
	for _, op := range []string{"publish", "resume"} {
		t.Run(op, func(t *testing.T) {
			h := newLocalHarness(t)
			h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=$2 WHERE job_id=$1`, h.job, future)
			ctx := context.Background()
			c := change{scope: h.scope, actor: uuid.New(), key: uuid.New(), id: h.job, now: now, op: op}
			if op == "publish" {
				author := uuid.New()
				c.revision = uuid.New()
				h.exec(`INSERT INTO cronhub.job_revisions(id,job_id,revision_number,catalog_id,catalog_version,policy_id,policy_version,schedule,timezone,mode,target_mode,target_ids,created_by,created_at,create_reason)
 VALUES($1,$2,3,'demo','1','policy','1','* * * * *','UTC','central','pinned',$3,$4,$5,'t')`, c.revision, h.job, h.targets(), author, base)
				h.exec(`INSERT INTO cronhub.job_submissions VALUES($1,$2,$3,$3,$4,'t')`, h.job, c.revision, author, base)
				h.exec(`INSERT INTO cronhub.job_approvals VALUES($1,$2,$3,'approve',$4,$5,'t')`, h.job, c.revision, author, uuid.New(), base)
			} else {
				h.exec(`UPDATE cronhub.jobs SET pause_requested_at=$2,pause_requested_by=$3,pause_reason='t' WHERE id=$1`, h.job, base, uuid.New())
			}
			if err := h.db.QueryRow(ctx, `SELECT version FROM cronhub.jobs WHERE id=$1`, h.job).Scan(&c.version); err != nil {
				t.Fatal(err)
			}
			if err := h.p.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error { _, err := transitionJob(ctx, tx, c); return err }); err != nil {
				t.Fatal(err)
			}
			var cursor time.Time
			if err := h.db.QueryRow(ctx, `SELECT checked_at FROM cronhub.schedule_cursors WHERE job_id=$1`, h.job).Scan(&cursor); err != nil {
				t.Fatal(err)
			}
			if !cursor.Equal(future) {
				t.Fatalf("%s moved the cursor to %s, want it kept at %s", op, cursor, future)
			}
		})
	}
}
