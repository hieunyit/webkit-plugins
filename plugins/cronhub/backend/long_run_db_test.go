package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Long runs (docs/architecture/managed-scripts.md section 2, PR B2): ceiling per revision, credential lineage, drain
// semantics, the long_run/1 gate and the renewal sweep. The server clock is the database clock; a run of hours is
// simulated by moving the claim instant back, never by sleeping.

// lineageMachines is a machine adapter whose credential generation the test controls: a renewal raises gen, an
// enrollment (bind, re-enroll) issues the next generation and the runner then presents it.
type lineageMachines struct {
	mu   sync.Mutex
	sa   map[uuid.UUID]uuid.UUID
	gen  map[uuid.UUID]int64
	next int64
}

func (m *lineageMachines) RequireInTx(_ context.Context, _ pgx.Tx, i module.MachineIntent) (module.MachineRef, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return module.MachineRef{Scope: i.Scope, RunnerID: i.RunnerID, Env: i.Env, ServiceAccountID: m.sa[i.RunnerID], Generation: m.gen[i.RunnerID]}, nil
}

func (m *lineageMachines) CreateEnrollmentInTx(_ context.Context, _ pgx.Tx, i module.EnrollmentIntent) (module.EnrollmentRef, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	m.sa[i.RunnerID], m.gen[i.RunnerID] = i.ServiceAccountID, m.next
	return module.EnrollmentRef{Token: "test-enrollment", Generation: m.next, ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func (m *lineageMachines) RevokeInTx(context.Context, pgx.Tx, module.EnrollmentIntent) error {
	return nil
}

// renewCredential stands in for the core credential renewal: the runner presents a newer generation.
func (m *lineageMachines) renewCredential(runner uuid.UUID) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	m.gen[runner] = m.next
	return m.next
}

type longRunHarness struct {
	t        *testing.T
	db       *pgxpool.Pool
	p        *Plugin
	scope    uuid.UUID
	actor    module.Actor
	machines *lineageMachines
	settings changeRequest
}

func newLongRunHarness(t *testing.T) *longRunHarness {
	t.Helper()
	dsn := testdb.Reset(t)
	db, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	h := &longRunHarness{t: t, db: db, scope: uuid.New(), actor: module.Actor{SubjectType: "user", ID: uuid.New(), SessionID: uuid.New()},
		machines: &lineageMachines{sa: map[uuid.UUID]uuid.UUID{}, gen: map[uuid.UUID]int64{}}}
	h.p = &Plugin{deps: module.Deps{Tx: testControlTx{db}, DB: db, Audit: &testControlAudit{}, Machines: h.machines,
		Human: module.HumanFunc(func(ctx context.Context, _ pgx.Tx, i module.HumanIntent) (module.HumanRef, error) {
			if i.Scope == nil || i.Scope.ID != h.scope || !i.RequireElevated {
				return module.HumanRef{}, module.ErrPermissionDenied
			}
			a, _ := module.ActorFrom(ctx)
			return module.HumanRef{UserID: a.ID, SessionID: a.SessionID}, nil
		})}}
	h.settings = changeRequest{CatalogID: "system-check", CatalogVersion: "1", PolicyID: "standard", PolicyVersion: "1", Reason: "long runs"}
	h.call("settings", uuid.Nil, uuid.Nil, `"v0"`, h.settings, 200)
	return h
}

func (h *longRunHarness) exec(q string, args ...any) {
	h.t.Helper()
	if _, err := h.db.Exec(context.Background(), q, args...); err != nil {
		h.t.Fatal(err)
	}
}

func (h *longRunHarness) scalar(q string, dest any, args ...any) {
	h.t.Helper()
	if err := h.db.QueryRow(context.Background(), q, args...).Scan(dest); err != nil {
		h.t.Fatal(err)
	}
}

// call runs one admin write and checks the status; a 422 answer returns the field pointers.
func (h *longRunHarness) call(op string, id, rev uuid.UUID, ifMatch string, body any, expect int) (changed, []string) {
	h.t.Helper()
	var o operation
	for _, candidate := range operations {
		if candidate.op == op {
			o = candidate
		}
	}
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "/?scope_id="+h.scope.String(), bytes.NewReader(data)).WithContext(module.WithActor(context.Background(), h.actor))
	r.Header.Set("If-Match", ifMatch)
	r.Header.Set("Idempotency-Key", uuid.NewString())
	r.Header.Set("Content-Type", "application/json")
	if op == "settings" {
		r.Method = http.MethodPatch
		r.Header.Set("Content-Type", "application/merge-patch+json")
	}
	r.SetPathValue("id", id.String())
	r.SetPathValue("revision", rev.String())
	r = r.WithContext(context.WithValue(r.Context(), testReplayKey, true))
	w := httptest.NewRecorder()
	h.p.humanChange(o)(w, r)
	if w.Code != expect {
		h.t.Fatalf("%s: %d %s", op, w.Code, w.Body.String())
	}
	var result changed
	if expect == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			h.t.Fatal(err)
		}
		return result, nil
	}
	if expect == 422 {
		return result, problemPointers(decodeProblem(h.t, w, 422, "validation_failed"))
	}
	return result, nil
}

func (h *longRunHarness) version(table string, id uuid.UUID) string {
	h.t.Helper()
	var v int64
	h.scalar(`SELECT version FROM cronhub.`+table+` WHERE `+map[string]string{"jobs": "id", "runner_bindings": "runner_id", "scope_settings": "scope_id"}[table]+`=$1`, &v, id)
	return `"v` + strconv.FormatInt(v, 10) + `"`
}

func (h *longRunHarness) updateSettings(change func(*changeRequest), expect int) []string {
	h.t.Helper()
	body := h.settings
	change(&body)
	_, pointers := h.call("settings", uuid.Nil, uuid.Nil, h.version("scope_settings", h.scope), body, expect)
	if expect == 200 {
		h.settings.CatalogID, h.settings.CatalogVersion, h.settings.PolicyID, h.settings.PolicyVersion = body.CatalogID, body.CatalogVersion, body.PolicyID, body.PolicyVersion
	}
	return pointers
}

// longRunner is one bound runner and the protocol messages it sends.
type longRunner struct {
	h   *longRunHarness
	id  uuid.UUID
	m   machineMessage
	cap []string
}

func (h *longRunHarness) bind(name string, capabilities ...string) *longRunner {
	h.t.Helper()
	sa := uuid.New()
	res, _ := h.call("bind", uuid.Nil, uuid.Nil, "", changeRequest{Env: "test", Name: name, ServiceAccountID: &sa, Reason: "bind"}, 200)
	r := &longRunner{h: h, id: res.ID, cap: capabilities}
	r.heartbeat()
	return r
}

func (r *longRunner) base() machineMessage {
	return machineMessage{Runner: r.id, Scope: r.h.scope, Protocol: 1, Env: "test"}
}

// send posts op with the runner's current attempt addressing and returns the status and the decoded body.
func (r *longRunner) send(op string, m machineMessage) (int, map[string]json.RawMessage) {
	r.h.t.Helper()
	data, _ := json.Marshal(m)
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("runner_id", m.Runner.String())
	req.SetPathValue("attempt_id", m.Attempt.String())
	w := httptest.NewRecorder()
	r.h.p.machine(op)(w, asMachine(r.h.t, r.h.p, req, m.Runner))
	var body map[string]json.RawMessage
	if w.Code == 200 || w.Code >= 400 {
		_ = json.Unmarshal(w.Body.Bytes(), &body)
	}
	return w.Code, body
}

func (r *longRunner) heartbeat() {
	r.h.t.Helper()
	m := r.base()
	m.Tasks = tasksOf(taskRef{"system-check", "1", "standard", "1"}, taskRef{"system-check", "1", "standard", "2"})
	m.Capabilities = r.cap
	if code, _ := r.send("heartbeat", m); code != 204 {
		r.h.t.Fatalf("heartbeat: %d", code)
	}
}

// claim asks for work; it returns the offered attempt (nil when nothing is offered) and the raw reply.
func (r *longRunner) claim() (*machineMessage, map[string]json.RawMessage) {
	r.h.t.Helper()
	code, body := r.send("claim", r.base())
	if code == 204 {
		return nil, nil
	}
	if code != 200 {
		r.h.t.Fatalf("claim: %d %v", code, body)
	}
	m := r.base()
	for name, dest := range map[string]*uuid.UUID{"execution_id": &m.Execution, "target_id": &m.Target, "attempt_id": &m.Attempt, "revision_id": &m.Revision} {
		if err := json.Unmarshal(body[name], dest); err != nil {
			r.h.t.Fatal(err)
		}
	}
	return &m, body
}

func (r *longRunner) start(m machineMessage) map[string]json.RawMessage {
	r.h.t.Helper()
	m.Event = uuid.New()
	code, body := r.send("start", m)
	if code != 200 || string(body["canceled"]) != "false" {
		r.h.t.Fatalf("start: %d %v", code, body)
	}
	return body
}

func (r *longRunner) check(m machineMessage) (canceled bool, ceiling int) {
	r.h.t.Helper()
	code, body := r.send("check", m)
	if code != 200 {
		r.h.t.Fatalf("check: %d %v", code, body)
	}
	if err := json.Unmarshal(body["ceiling_remaining_seconds"], &ceiling); err != nil {
		r.h.t.Fatal(err)
	}
	return string(body["canceled"]) == "true", ceiling
}

// renew sends the next renewal number of the attempt and returns the status and the problem code (if any).
func (r *longRunner) renew(m machineMessage) (int, string) {
	r.h.t.Helper()
	var n int
	r.h.scalar(`SELECT lease_renewals+1 FROM cronhub.execution_attempts WHERE id=$1`, &n, m.Attempt)
	m.Event, m.RenewalNo = uuid.New(), &n
	code, body := r.send("renew", m)
	var c string
	_ = json.Unmarshal(body["code"], &c)
	return code, c
}

func intField(t *testing.T, body map[string]json.RawMessage, name string) int {
	t.Helper()
	var v int
	if err := json.Unmarshal(body[name], &v); err != nil {
		t.Fatalf("%s: %v (%v)", name, err, body)
	}
	return v
}

// job creates, approves (as another user) and publishes a manual job and returns its id and revision.
func (h *longRunHarness) job(slug string, maxRun *int, targets ...uuid.UUID) (uuid.UUID, uuid.UUID) {
	h.t.Helper()
	draft := h.settings
	draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.MaxRunSeconds, draft.Reason = "test", slug, "manual", targets, maxRun, "long run job"
	res, _ := h.call("create_job", uuid.Nil, uuid.Nil, "", draft, 200)
	h.approveAndPublish(res.ID, *res.Revision)
	return res.ID, *res.Revision
}

func (h *longRunHarness) approveAndPublish(job, rev uuid.UUID) {
	h.t.Helper()
	author := h.actor
	h.actor.ID = uuid.New()
	h.call("approve", job, rev, h.version("jobs", job), changeRequest{Reason: "approve"}, 200)
	h.call("publish", job, rev, h.version("jobs", job), changeRequest{Reason: "publish"}, 200)
	h.actor = author
}

func (h *longRunHarness) run(job uuid.UUID) {
	h.t.Helper()
	h.call("run", job, uuid.Nil, h.version("jobs", job), changeRequest{Reason: "run"}, 200)
}

func (h *longRunHarness) revisionMaxRun(rev uuid.UUID) int {
	h.t.Helper()
	var v int
	h.scalar(`SELECT max_run_seconds FROM cronhub.job_revisions WHERE id=$1`, &v, rev)
	return v
}

// age moves the claim (and the start) of an attempt back by d: the run has been going for d on the server clock.
func (h *longRunHarness) age(attempt uuid.UUID, d time.Duration) {
	h.t.Helper()
	h.exec(`UPDATE cronhub.execution_events SET occurred_at=occurred_at-$2::interval,received_at=received_at-$2::interval WHERE attempt_id=$1 AND status IN ('claimed','running')`, attempt, d.String())
	h.exec(`UPDATE cronhub.execution_attempts SET started_at=started_at-$2::interval WHERE id=$1`, attempt, d.String())
}

func (h *longRunHarness) status(attempt uuid.UUID) string {
	h.t.Helper()
	var s string
	h.scalar(`SELECT status FROM cronhub.execution_attempts WHERE id=$1`, &s, attempt)
	return s
}

func (h *longRunHarness) expireLease(attempt uuid.UUID) {
	h.t.Helper()
	h.exec(`UPDATE cronhub.execution_attempts SET lease_until=clock_timestamp() WHERE id=$1`, attempt)
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		h.t.Fatal(err)
	}
}

// noDuplicates checks the ledger invariants after a scenario: one attempt per target, one claim per attempt.
func (h *longRunHarness) noDuplicates() {
	h.t.Helper()
	var dup int
	h.scalar(`SELECT (SELECT count(*) FROM (SELECT target_id FROM cronhub.execution_attempts GROUP BY target_id HAVING count(*)>1) x)
 +(SELECT count(*) FROM (SELECT attempt_id FROM cronhub.execution_events WHERE status='claimed' GROUP BY attempt_id HAVING count(*)>1) y)
 +(SELECT count(*) FROM (SELECT attempt_id FROM cronhub.execution_events WHERE status='running' GROUP BY attempt_id HAVING count(*)>1) z)`, &dup)
	if dup != 0 {
		h.t.Fatalf("%d duplicated attempts, claims or starts", dup)
	}
}

// max_run_seconds: range, default (D9, lowered to what every target accepts), workspace cap, machine cap, long_run/1.
func TestMaxRunSecondsRules(t *testing.T) {
	h := newLongRunHarness(t)
	old := h.bind("old-runner")
	long := h.bind("long-runner", longRunCapability)
	create := func(slug string, maxRun *int, expect int, targets ...uuid.UUID) (uuid.UUID, []string) {
		t.Helper()
		draft := h.settings
		draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.MaxRunSeconds, draft.Reason = "test", slug, "manual", targets, maxRun, "max run"
		res, pointers := h.call("create_job", uuid.Nil, uuid.Nil, "", draft, expect)
		if res.Revision != nil {
			return *res.Revision, nil
		}
		return uuid.Nil, pointers
	}
	// Out of range: 422 on /max_run_seconds, nothing written.
	for _, v := range []int{0, 59, 21601} {
		if _, p := create("range-"+strconv.Itoa(v), ptr(v), 422, long.id); !slices.Equal(p, []string{"/max_run_seconds"}) {
			t.Fatalf("%d: pointers %v", v, p)
		}
	}
	// Default: 6 h for long_run/1 targets, 1 h as soon as one target is an older runner (so a 0.5 fleet and a client
	// that does not send the field keep working), and an explicit long value for an older runner is refused.
	if rev, _ := create("default-long", nil, 200, long.id); h.revisionMaxRun(rev) != 21600 {
		t.Fatalf("default for a long_run/1 target = %d", h.revisionMaxRun(rev))
	}
	if rev, _ := create("default-mixed", nil, 200, old.id, long.id); h.revisionMaxRun(rev) != 3600 {
		t.Fatalf("default with an older target = %d", h.revisionMaxRun(rev))
	}
	if rev, _ := create("old-1h", ptr(3600), 200, old.id); h.revisionMaxRun(rev) != 3600 {
		t.Fatal("1 h for an older runner")
	}
	_, p := create("old-long", ptr(3601), 422, long.id, old.id)
	if !slices.Equal(p, []string{"/target_ids/1"}) {
		t.Fatalf("long run for an older runner: %v", p)
	}
	// Shorter is refused too: an older runner's own 1 h timeout would outlive the lease ceiling (claim + 300 s +
	// grace), so the lease would end (lease_limit_reached, SIGKILL, unknown) before the runner's timer.
	if _, p := create("old-short", ptr(300), 422, old.id); !slices.Equal(p, []string{"/target_ids/0"}) {
		t.Fatalf("short run for an older runner: %v", p)
	}
	// Workspace cap: settings validate it, the default follows it, an explicit value above it is refused.
	if p := h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(59) }, 422); !slices.Equal(p, []string{"/max_run_cap_seconds"}) {
		t.Fatalf("cap pointers %v", p)
	}
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(7200) }, 200)
	var capSeconds int
	h.scalar(`SELECT max_run_cap_seconds FROM cronhub.scope_settings WHERE scope_id=$1`, &capSeconds, h.scope)
	if capSeconds != 7200 {
		t.Fatalf("cap = %d", capSeconds)
	}
	if rev, _ := create("default-capped", nil, 200, long.id); h.revisionMaxRun(rev) != 7200 {
		t.Fatalf("default under a 7200 cap = %d", h.revisionMaxRun(rev))
	}
	if _, p := create("above-cap", ptr(7201), 422, long.id); !slices.Equal(p, []string{"/max_run_seconds"}) {
		t.Fatalf("above the cap: %v", p)
	}
	// A cap below 3600 is refused honestly for an older target (its default stays 3600), never lowered for it.
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(1800) }, 200)
	if _, p := create("old-under-cap", nil, 422, old.id); !slices.Equal(p, []string{"/max_run_seconds"}) {
		t.Fatalf("older target under a 1800 cap: %v", p)
	}
	if rev, _ := create("long-under-cap", nil, 200, long.id); h.revisionMaxRun(rev) != 1800 {
		t.Fatalf("default for a long_run/1 target under a 1800 cap = %d", h.revisionMaxRun(rev))
	}
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(7200) }, 200)
	// A settings write that does not name the cap keeps it.
	h.updateSettings(func(*changeRequest) {}, 200)
	h.scalar(`SELECT max_run_cap_seconds FROM cronhub.scope_settings WHERE scope_id=$1`, &capSeconds, h.scope)
	if capSeconds != 7200 {
		t.Fatalf("cap changed to %d by a write that did not name it", capSeconds)
	}
	// A stored revision above a lowered cap can no longer be approved or published (409), like offline_max_seconds.
	stored, _ := create("stored", ptr(7200), 200, long.id)
	var job uuid.UUID
	h.scalar(`SELECT job_id FROM cronhub.job_revisions WHERE id=$1`, &job, stored)
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(3600) }, 200)
	h.actor.ID = uuid.New()
	h.call("approve", job, stored, h.version("jobs", job), changeRequest{Reason: "approve"}, 409)
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(21600) }, 200)
	h.call("approve", job, stored, h.version("jobs", job), changeRequest{Reason: "approve"}, 200)
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(3600) }, 200)
	h.call("publish", job, stored, h.version("jobs", job), changeRequest{Reason: "publish"}, 409)
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(21600) }, 200)
	// An approve body cannot smuggle another value: the stored one is checked.
	h.call("publish", job, stored, h.version("jobs", job), changeRequest{Reason: "publish", MaxRunSeconds: ptr(60)}, 200)
	if h.revisionMaxRun(stored) != 7200 {
		t.Fatal("publish changed the stored max_run_seconds")
	}
	// Machine cap (heartbeat profile max_run_seconds, when the runner advertises one): the default follows it and an
	// explicit value above it is refused on /max_run_seconds.
	h.exec(`UPDATE cronhub.runner_bindings SET profile='{"max_run_seconds":5400}' WHERE runner_id=$1`, long.id)
	if rev, _ := create("machine-default", nil, 200, long.id); h.revisionMaxRun(rev) != 5400 {
		t.Fatalf("default under a 5400 machine cap = %d", h.revisionMaxRun(rev))
	}
	if _, p := create("machine-above", ptr(5401), 422, long.id); !slices.Equal(p, []string{"/max_run_seconds"}) {
		t.Fatalf("above the machine cap: %v", p)
	}
	// A revise that does not name the field keeps the latest revision's value (an older client never resets it).
	h.exec(`UPDATE cronhub.runner_bindings SET profile='{}' WHERE runner_id=$1`, long.id)
	same := h.settings
	same.Env, same.Mode, same.TargetIDs, same.Reason = "test", "manual", []uuid.UUID{long.id}, "keep"
	kept, _ := h.call("revise", job, uuid.Nil, h.version("jobs", job), same, 200)
	if h.revisionMaxRun(*kept.Revision) != 7200 {
		t.Fatalf("revise without the field = %d, want the inherited 7200", h.revisionMaxRun(*kept.Revision))
	}
	// A rollback keeps the source revision's value.
	second := h.settings
	second.Env, second.Mode, second.TargetIDs, second.MaxRunSeconds, second.Reason = "test", "manual", []uuid.UUID{long.id}, ptr(600), "short"
	res, _ := h.call("revise", job, uuid.Nil, h.version("jobs", job), second, 200)
	if h.revisionMaxRun(*res.Revision) != 600 {
		t.Fatal("revise kept the old value")
	}
	h.approveAndPublish(job, *res.Revision)
	h.actor.ID = uuid.New()
	back, _ := h.call("rollback", job, stored, h.version("jobs", job), changeRequest{Reason: "back"}, 200)
	if h.revisionMaxRun(*back.Revision) != 7200 {
		t.Fatalf("rollback max_run_seconds = %d", h.revisionMaxRun(*back.Revision))
	}
}

// A 3 h run (fake clock): the claim and start replies carry max_run_seconds and ceiling_remaining_seconds, the lease
// renews through hour 2 and never passes claim + max_run_seconds + 120 s.
func TestLongRunCeiling(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	job, _ := h.job("three-hours", ptr(10800), r.id)
	h.run(job)
	a, claim := r.claim()
	if intField(t, claim, "max_run_seconds") != 10800 {
		t.Fatalf("claim max_run_seconds %s", claim["max_run_seconds"])
	}
	if c := intField(t, claim, "ceiling_remaining_seconds"); c < 10800+120-5 || c > 10800+120 {
		t.Fatalf("claim ceiling_remaining_seconds %d", c)
	}
	// A replayed claim answers from the original claim instant.
	h.age(a.Attempt, 10*time.Minute)
	if _, replay := r.claim(); intField(t, replay, "ceiling_remaining_seconds") > 10800+120-600 {
		t.Fatalf("replay ceiling %s", replay["ceiling_remaining_seconds"])
	}
	// A slow start does not move the ceiling: it counts from the claim.
	start := r.start(*a)
	if c := intField(t, start, "ceiling_remaining_seconds"); c < 10800+120-600-5 || c > 10800+120-600 {
		t.Fatalf("start ceiling_remaining_seconds %d", c)
	}
	// Hour 2: renewal works, check reports about 1 h 2 min left.
	h.age(a.Attempt, 2*time.Hour-10*time.Minute)
	if code, c := r.renew(*a); code != 200 {
		t.Fatalf("renewal at hour 2: %d %s", code, c)
	}
	if canceled, c := r.check(*a); canceled || c < 3720-5 || c > 3720 {
		t.Fatalf("check at hour 2: canceled=%v ceiling=%d", canceled, c)
	}
	// 90 s before the ceiling (claim + 3 h + 120 s), with 30 s of lease left: the renewal is capped at the ceiling,
	// and the next one is refused.
	h.exec(`UPDATE cronhub.execution_attempts SET lease_until=clock_timestamp()+interval '30 seconds' WHERE id=$1`, a.Attempt)
	h.age(a.Attempt, time.Hour+30*time.Second)
	if code, c := r.renew(*a); code != 200 {
		t.Fatalf("renewal inside the grace: %d %s", code, c)
	}
	var lease, ceiling time.Time
	h.scalar(`SELECT lease_until FROM cronhub.execution_attempts WHERE id=$1`, &lease, a.Attempt)
	h.scalar(`SELECT occurred_at+interval '3 hours 2 minutes' FROM cronhub.execution_events WHERE attempt_id=$1 AND status='claimed'`, &ceiling, a.Attempt)
	if !lease.Equal(ceiling) {
		t.Fatalf("lease %s, want the ceiling %s", lease, ceiling)
	}
	if code, c := r.renew(*a); code != 409 || c != "lease_limit_reached" {
		t.Fatalf("renewal at the ceiling: %d %s", code, c)
	}
	h.noDuplicates()
}

// Credential renewal at hour 2 keeps the run (lineage, section 2.3); a re-enrollment at the same moment kills it, and
// so do revoke and disable (the attempt becomes unknown once its lease runs out).
func TestLongRunCredentialLineage(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	other := h.bind("other", longRunCapability)
	job, _ := h.job("lineage", ptr(10800), r.id)
	h.run(job)
	a, _ := r.claim()
	r.start(*a)
	h.age(a.Attempt, 2*time.Hour)
	// The renewed credential is first used by a heartbeat: the attempt moves with the binding in that transaction.
	gen := h.machines.renewCredential(r.id)
	r.heartbeat()
	var claimGen, bindingGen int64
	h.scalar(`SELECT generation FROM cronhub.online_claims WHERE attempt_id=$1`, &claimGen, a.Attempt)
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &bindingGen, r.id)
	if claimGen != gen || bindingGen != gen {
		t.Fatalf("claim generation %d, binding %d, want %d", claimGen, bindingGen, gen)
	}
	if code, c := r.renew(*a); code != 200 {
		t.Fatalf("renewal after the credential renewal: %d %s", code, c)
	}
	// A renewal seen first by the renew request itself works the same way.
	gen = h.machines.renewCredential(r.id)
	if code, c := r.renew(*a); code != 200 {
		t.Fatalf("renewal with a renewed credential: %d %s", code, c)
	}
	if canceled, _ := r.check(*a); canceled {
		t.Fatal("check cancelled the run after a credential renewal")
	}
	// Another runner's renewal never touches this runner's attempts.
	h.machines.renewCredential(other.id)
	other.heartbeat()
	h.scalar(`SELECT generation FROM cronhub.online_claims WHERE attempt_id=$1`, &claimGen, a.Attempt)
	if claimGen != gen {
		t.Fatalf("claim generation %d after another runner's renewal, want %d", claimGen, gen)
	}
	// Re-enrollment at the same moment: the new identity cannot carry the attempt.
	h.call("reenroll", r.id, uuid.Nil, h.version("runner_bindings", r.id), changeRequest{Reason: "reenroll"}, 200)
	r.heartbeat()
	if code, c := r.renew(*a); code != 409 || c != "lease_revoked" {
		t.Fatalf("renewal after re-enroll: %d %s", code, c)
	}
	if canceled, _ := r.check(*a); !canceled {
		t.Fatal("check kept the run after re-enroll")
	}
	// A credential renewal after the re-enrollment does not bring the old attempt back either.
	h.machines.renewCredential(r.id)
	r.heartbeat()
	if code, c := r.renew(*a); code != 409 || c != "lease_revoked" {
		t.Fatalf("renewal after re-enroll and renewal: %d %s", code, c)
	}
	h.expireLease(a.Attempt)
	if s := h.status(a.Attempt); s != "unknown" {
		t.Fatalf("status after re-enroll = %s", s)
	}
	// Revoke and disable: the runner can no longer reach the server, the lease runs out, the attempt is unknown.
	for _, op := range []string{"revoke", "disable"} {
		victim := h.bind(op+"-runner", longRunCapability)
		vjob, _ := h.job(op+"-job", ptr(7200), victim.id)
		h.run(vjob)
		va, _ := victim.claim()
		victim.start(*va)
		h.call(op, victim.id, uuid.Nil, h.version("runner_bindings", victim.id), changeRequest{Reason: op}, 200)
		if code, _ := victim.renew(*va); code != 404 {
			t.Fatalf("%s: renewal answered %d", op, code)
		}
		h.expireLease(va.Attempt)
		if s := h.status(va.Attempt); s != "unknown" {
			t.Fatalf("%s: status %s", op, s)
		}
	}
	h.noDuplicates()
}

// Drain (section 2.4): pause and publish never kill a started Central attempt, but new claims stay strict; publish
// clears a pause; cancel, archive and a change of the workspace catalog or policy still kill.
func TestLongRunDrainSemantics(t *testing.T) {
	h := newLongRunHarness(t)
	a1 := h.bind("runner-a", longRunCapability)
	b1 := h.bind("runner-b", longRunCapability)
	job, rev1 := h.job("drain", ptr(10800), a1.id, b1.id)
	h.run(job)
	a, _ := a1.claim()
	a1.start(*a)
	h.age(a.Attempt, time.Hour)
	// Runner B has not claimed yet: its attempt is still queued.
	h.call("pause", job, uuid.Nil, h.version("jobs", job), changeRequest{Reason: "pause"}, 200)
	if code, c := a1.renew(*a); code != 200 {
		t.Fatalf("renewal while paused: %d %s", code, c)
	}
	if canceled, _ := a1.check(*a); canceled {
		t.Fatal("a pause cancelled a running attempt")
	}
	if offered, _ := b1.claim(); offered != nil {
		t.Fatal("a paused job's queued attempt was claimed")
	}
	// A claimed but not started attempt is not started under a pause.
	h.call("resume", job, uuid.Nil, h.version("jobs", job), changeRequest{Reason: "resume"}, 200)
	b, _ := b1.claim()
	if b == nil {
		t.Fatal("the resumed job's attempt is not offered")
	}
	h.call("pause", job, uuid.Nil, h.version("jobs", job), changeRequest{Reason: "pause again"}, 200)
	b.Event = uuid.New()
	if code, body := b1.send("start", *b); code != 200 || string(body["canceled"]) != "true" {
		t.Fatalf("start under a pause: %d %v", code, body)
	}
	// Publish another revision while paused: the pause is cleared, the running attempt of the old revision drains.
	second := h.settings
	second.Env, second.Mode, second.TargetIDs, second.MaxRunSeconds, second.Reason = "test", "manual", []uuid.UUID{a1.id, b1.id}, ptr(10800), "fix"
	res, _ := h.call("revise", job, uuid.Nil, h.version("jobs", job), second, 200)
	h.approveAndPublish(job, *res.Revision)
	var paused bool
	h.scalar(`SELECT pause_requested_at IS NOT NULL FROM cronhub.jobs WHERE id=$1`, &paused, job)
	if paused {
		t.Fatal("publish left the pause in place")
	}
	if code, c := a1.renew(*a); code != 200 {
		t.Fatalf("renewal after publish: %d %s", code, c)
	}
	if canceled, _ := a1.check(*a); canceled {
		t.Fatal("publish cancelled the running attempt of the previous revision")
	}
	// The runner's advertised catalog changes: a started attempt keeps going (its task was trusted at claim).
	a1.send("heartbeat", machineMessage{Runner: a1.id, Scope: h.scope, Protocol: 1, Env: "test", Tasks: tasksOf(taskRef{"other", "1", "standard", "1"}), Capabilities: []string{longRunCapability}})
	if code, c := a1.renew(*a); code != 200 {
		t.Fatalf("renewal after a catalog advertisement change: %d %s", code, c)
	}
	a1.heartbeat()
	// New work of the superseded revision is never claimed: a queued attempt of rev1 (created before the publish)
	// becomes cancelled at the next reconciliation; the new revision's run is offered.
	b.Event, b.Status = uuid.New(), "cancelled"
	if code, _ := b1.send("result", *b); code != 204 {
		t.Fatalf("result of the refused start: %d", code)
	}
	h.exec(`UPDATE cronhub.jobs SET active_revision_id=$2 WHERE id=$1`, job, rev1)
	h.run(job)
	h.exec(`UPDATE cronhub.jobs SET active_revision_id=$2 WHERE id=$1`, job, *res.Revision)
	if offered, _ := b1.claim(); offered != nil {
		t.Fatal("a queued attempt of the superseded revision was claimed")
	}
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	var cancelled int
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 WHERE t.revision_id=$1 AND t.runner_id=$2 AND a.status='cancelled'`, &cancelled, rev1, b1.id)
	if cancelled != 2 {
		t.Fatalf("%d cancelled attempts of the superseded revision on runner B, want 2", cancelled)
	}
	h.run(job)
	if offered, _ := b1.claim(); offered == nil || offered.Revision != *res.Revision {
		t.Fatal("the new revision's run is not offered")
	}
	// Cancel kills: the runner learns it at the next check and renewal.
	var version int64
	h.scalar(`SELECT version FROM cronhub.execution_attempts WHERE id=$1`, &version, a.Attempt)
	h.call("cancel", a.Attempt, uuid.Nil, `"v`+strconv.FormatInt(version, 10)+`"`, changeRequest{Reason: "stop"}, 200)
	if canceled, _ := a1.check(*a); !canceled {
		t.Fatal("cancel did not reach the runner")
	}
	if code, c := a1.renew(*a); code != 409 || c != "lease_lost" {
		t.Fatalf("renewal after cancel: %d %s", code, c)
	}
	h.noDuplicates()
}

// A change of the workspace catalog or policy reference revokes a running attempt (deliberate), and so does archiving.
func TestLongRunSettingsChangeAndArchiveKill(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	job, _ := h.job("policy", ptr(10800), r.id)
	h.run(job)
	a, _ := r.claim()
	r.start(*a)
	// A settings write that keeps catalog and policy (only the cap changes) does not revoke.
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(3600) }, 200)
	if code, c := r.renew(*a); code != 200 {
		t.Fatalf("renewal after a cap change: %d %s", code, c)
	}
	h.updateSettings(func(c *changeRequest) { c.PolicyVersion = "2" }, 200)
	if code, c := r.renew(*a); code != 409 || c != "lease_revoked" {
		t.Fatalf("renewal after the policy change: %d %s", code, c)
	}
	if canceled, _ := r.check(*a); !canceled {
		t.Fatal("check kept the run after the policy change")
	}
	// Archive.
	h.updateSettings(func(c *changeRequest) { c.PolicyVersion, c.MaxRunCapSeconds = "1", ptr(21600) }, 200)
	if code, c := r.renew(*a); code != 200 {
		t.Fatalf("renewal after the policy came back: %d %s", code, c)
	}
	h.exec(`UPDATE cronhub.jobs SET archived_by=$2,archived_at=now(),archive_reason='retired' WHERE id=$1`, job, uuid.New())
	if code, c := r.renew(*a); code != 409 || c != "lease_revoked" {
		t.Fatalf("renewal after archive: %d %s", code, c)
	}
}

// long_run/1 gate at claim and dispatch: a runner that stops advertising long_run/1 (a downgrade) is never given a
// revision above 1 h, and a queued attempt for it ends policy_denied instead of waiting.
func TestLongRunCapabilityGate(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	job, _ := h.job("gate", ptr(7200), r.id)
	h.run(job)
	r.cap = nil
	r.heartbeat()
	if offered, _ := r.claim(); offered != nil {
		t.Fatal("a long revision was offered to a runner without long_run/1")
	}
	// A new run cannot even be requested for it now (the stored revision's target no longer qualifies).
	h.call("run", job, uuid.Nil, h.version("jobs", job), changeRequest{Reason: "run"}, 409)
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	var denied int
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND a.status='policy_denied'`, &denied, job)
	if denied != 1 {
		t.Fatalf("%d policy_denied attempts, want 1", denied)
	}
	// A 1 h revision still goes to the same runner.
	short, _ := h.job("short", ptr(3600), r.id)
	h.run(short)
	offered, claim := r.claim()
	if offered == nil {
		t.Fatal("a 1 h revision was not offered to an older runner")
	}
	// An older runner decodes replies strictly (DisallowUnknownFields): it gets exactly the 0.5 fields.
	keys := func(body map[string]json.RawMessage) []string {
		var out []string
		for k := range body {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	if got := keys(claim); !slices.Equal(got, []string{"attempt_id", "environment", "execution_id", "expires_at", "policy_id", "policy_version", "protocol_version", "revision_id", "runner_id", "scope_id", "target_id", "task_id", "task_version"}) {
		t.Fatalf("claim reply for an older runner: %v", got)
	}
	if got := keys(r.start(*offered)); !slices.Equal(got, []string{"canceled", "expires_at"}) {
		t.Fatalf("start reply for an older runner: %v", got)
	}
	if _, body := r.send("check", *offered); !slices.Equal(keys(body), []string{"canceled", "expires_at"}) {
		t.Fatalf("check reply for an older runner: %v", keys(body))
	}
	// Central dispatch: a scheduled long revision ticks policy_denied for a runner without long_run/1.
	r2 := h.bind("runner-2", longRunCapability)
	draft := h.settings
	draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.MaxRunSeconds, draft.Schedule, draft.Timezone, draft.Reason =
		"test", "scheduled", "central", []uuid.UUID{r2.id}, ptr(7200), "* * * * *", "UTC", "scheduled"
	res, _ := h.call("create_job", uuid.Nil, uuid.Nil, "", draft, 200)
	h.approveAndPublish(res.ID, *res.Revision)
	r2.cap = nil
	r2.heartbeat()
	var before time.Time
	h.scalar(`SELECT date_trunc('minute',clock_timestamp())`, &before)
	h.exec(`UPDATE cronhub.job_publications SET published_at=date_trunc('minute',now())-interval '1 minute' WHERE job_id=$1`, res.ID)
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=date_trunc('minute',now())-interval '1 minute' WHERE job_id=$1`, res.ID)
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	var after time.Time
	h.scalar(`SELECT date_trunc('minute',clock_timestamp())`, &after)
	var queued, policyDenied int
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND a.status='queued'`, &queued, res.ID)
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND a.status='policy_denied'`, &policyDenied, res.ID)
	if queued != 0 || (before.Equal(after) && policyDenied != 1) {
		t.Fatalf("scheduled long tick for a runner without long_run/1: queued=%d policy_denied=%d", queued, policyDenied)
	}
	h.noDuplicates()
}

// The renewal sweep deletes the renewal rows of attempts finished more than 24 h ago, in batches, until its time
// budget is used up; rows of recent and running attempts stay.
func TestRenewalSweepTimeBudget(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	runOne := func(slug string, renewals int, finish bool) uuid.UUID {
		t.Helper()
		job, _ := h.job(slug, ptr(7200), r.id)
		h.run(job)
		a, _ := r.claim()
		r.start(*a)
		for range renewals {
			if code, c := r.renew(*a); code != 200 {
				t.Fatalf("renew: %d %s", code, c)
			}
		}
		if finish {
			a.Event, a.Status = uuid.New(), ledger.Succeeded
			if code, _ := r.send("result", *a); code != 204 {
				t.Fatalf("result %d", code)
			}
		}
		return a.Attempt
	}
	old := runOne("old", 5, true)
	recent := runOne("recent", 2, true)
	running := runOne("running", 3, false)
	// The old attempt finished 25 h ago; the running one has renewals as old, but it has not finished.
	h.exec(`UPDATE cronhub.execution_attempts SET started_at=started_at-interval '25 hours',finished_at=finished_at-interval '25 hours' WHERE id=$1`, old)
	h.exec(`UPDATE cronhub.attempt_lease_renewals SET renewed_at=renewed_at-interval '25 hours' WHERE attempt_id=ANY($1::uuid[])`, []uuid.UUID{old, running})
	rows := func(id uuid.UUID) (n int) {
		h.scalar(`SELECT count(*) FROM cronhub.attempt_lease_renewals WHERE attempt_id=$1`, &n, id)
		return n
	}
	// A clock that advances one second per reading: batches of 2 against a 2 s budget stop after two batches.
	base := time.Now().UTC()
	var reads int
	clock := func() time.Time { reads++; return base.Add(time.Duration(reads-1) * time.Second) }
	deleted, more, err := sweepRenewals(context.Background(), h.p.deps.Tx, clock, 2, 2*time.Second)
	if err != nil || deleted != 4 || !more {
		t.Fatalf("first pass: deleted=%d more=%v err=%v", deleted, more, err)
	}
	if rows(old) != 1 || rows(recent) != 2 || rows(running) != 3 {
		t.Fatalf("after the first pass: old=%d recent=%d running=%d", rows(old), rows(recent), rows(running))
	}
	reads = 0
	deleted, more, err = sweepRenewals(context.Background(), h.p.deps.Tx, clock, 2, 2*time.Second)
	if err != nil || deleted != 1 || more {
		t.Fatalf("second pass: deleted=%d more=%v err=%v", deleted, more, err)
	}
	// The obligation job runs the sweep even without archive storage, on the injected clock.
	h.exec(`UPDATE cronhub.execution_attempts SET started_at=started_at-interval '25 hours',finished_at=finished_at-interval '25 hours' WHERE id=$1`, recent)
	h.exec(`UPDATE cronhub.attempt_lease_renewals SET renewed_at=renewed_at-interval '25 hours' WHERE attempt_id=$1`, recent)
	h.p.deps.Clock = module.ClockFunc(func() time.Time { return base })
	if err := h.p.archiveReconcile(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	if rows(old) != 0 || rows(recent) != 0 || rows(running) != 3 {
		t.Fatalf("after the job: old=%d recent=%d running=%d", rows(old), rows(recent), rows(running))
	}
	// A late replay of a swept renewal is refused like any renewal of a finished attempt.
	m := r.base()
	h.scalar(`SELECT t.execution_id FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE a.id=$1`, &m.Execution, old)
	h.scalar(`SELECT target_id FROM cronhub.execution_attempts WHERE id=$1`, &m.Target, old)
	h.scalar(`SELECT t.revision_id FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE a.id=$1`, &m.Revision, old)
	m.Attempt = old
	if code, c := r.renew(m); code != 409 || c != "lease_lost" {
		t.Fatalf("renewal of a swept attempt: %d %s", code, c)
	}
}

// A lowered workspace cap stops new runs of a revision above it (claim, dispatch and the queued-attempt reconciliation
// answer policy_denied, a manual run is 409), like offline_max_seconds; it never kills the run in flight.
func TestLoweredCapStopsNewRunsOnly(t *testing.T) {
	h := newLongRunHarness(t)
	a1 := h.bind("runner-a", longRunCapability)
	b1 := h.bind("runner-b", longRunCapability)
	job, _ := h.job("capped", ptr(7200), a1.id, b1.id)
	h.run(job)
	a, _ := a1.claim()
	a1.start(*a)
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(3600) }, 200)
	if code, c := a1.renew(*a); code != 200 {
		t.Fatalf("renewal after the cap was lowered: %d %s", code, c)
	}
	if canceled, _ := a1.check(*a); canceled {
		t.Fatal("a lowered cap cancelled the run in flight")
	}
	if offered, _ := b1.claim(); offered != nil {
		t.Fatal("an attempt above the lowered cap was claimed")
	}
	h.call("run", job, uuid.Nil, h.version("jobs", job), changeRequest{Reason: "run"}, 409)
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	if s := h.scalarStatus(job, b1.id); s != "policy_denied" {
		t.Fatalf("queued attempt above the cap ended %s", s)
	}
	// Central dispatch: a tick of a revision above the cap is policy_denied.
	draft := h.settings
	draft.Env, draft.Slug, draft.Mode, draft.TargetIDs, draft.MaxRunSeconds, draft.Schedule, draft.Timezone, draft.Reason =
		"test", "scheduled", "central", []uuid.UUID{b1.id}, ptr(3600), "* * * * *", "UTC", "scheduled"
	res, _ := h.call("create_job", uuid.Nil, uuid.Nil, "", draft, 200)
	h.approveAndPublish(res.ID, *res.Revision)
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(1800) }, 200)
	var before, after time.Time
	h.scalar(`SELECT date_trunc('minute',clock_timestamp())`, &before)
	h.exec(`UPDATE cronhub.job_publications SET published_at=date_trunc('minute',now())-interval '1 minute' WHERE job_id=$1`, res.ID)
	h.exec(`UPDATE cronhub.schedule_cursors SET checked_at=date_trunc('minute',now())-interval '1 minute' WHERE job_id=$1`, res.ID)
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	h.scalar(`SELECT date_trunc('minute',clock_timestamp())`, &after)
	var queued int
	h.scalar(`SELECT count(*) FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1 AND a.status='queued'`, &queued, res.ID)
	if queued != 0 || (before.Equal(after) && h.scalarStatus(res.ID, b1.id) != "policy_denied") {
		t.Fatalf("scheduled tick above the cap: queued=%d status=%s", queued, h.scalarStatus(res.ID, b1.id))
	}
	h.noDuplicates()
}

// scalarStatus is the status of the latest attempt of a job on a runner.
func (h *longRunHarness) scalarStatus(job, runner uuid.UUID) string {
	h.t.Helper()
	var s string
	h.scalar(`SELECT a.status FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id WHERE t.job_id=$1 AND t.runner_id=$2 ORDER BY e.created_at DESC LIMIT 1`, &s, job, runner)
	return s
}

// A runner that stops advertising long_run/1 after publication is not given a 600 s revision either: without the
// capability only exactly 3600 is accepted (its 1 h timeout would outlive the ceiling claim + 600 s + grace).
func TestShortRevisionNotClaimedAfterLongRunDropped(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	job, _ := h.job("short", ptr(600), r.id)
	h.run(job)
	r.cap = nil
	r.heartbeat()
	if offered, _ := r.claim(); offered != nil {
		t.Fatal("a 600 s revision was claimed by a runner without long_run/1")
	}
	if err := h.p.dispatch(context.Background(), module.Job{}); err != nil {
		t.Fatal(err)
	}
	if s := h.scalarStatus(job, r.id); s != "policy_denied" {
		t.Fatalf("queued 600 s attempt for a runner without long_run/1 ended %s", s)
	}
}

// A claimed attempt that has not started is not started once the workspace cap drops below its revision's value.
func TestStartRefusedAfterCapLowered(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("runner", longRunCapability)
	job, _ := h.job("capped-start", ptr(7200), r.id)
	h.run(job)
	a, _ := r.claim()
	if a == nil {
		t.Fatal("nothing offered")
	}
	h.updateSettings(func(c *changeRequest) { c.MaxRunCapSeconds = ptr(3600) }, 200)
	a.Event = uuid.New()
	if code, body := r.send("start", *a); code != 200 || string(body["canceled"]) != "true" {
		t.Fatalf("start under a lowered cap: %d %v", code, body)
	}
}
