package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type testControlTx struct{ db *pgxpool.Pool }

func (t testControlTx) WithTx(ctx context.Context, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, t.db, fn)
}

type testControlAudit struct {
	fail    bool
	entries []module.AuditEntry
}

func (a *testControlAudit) InTx(ctx context.Context, tx pgx.Tx, entry module.AuditEntry) error {
	if a.fail {
		return errUnavailable
	}
	a.entries = append(a.entries, entry)
	return nil
}

type testControlMachines struct {
	allow bool
}

func (m *testControlMachines) RequireInTx(ctx context.Context, tx pgx.Tx, i module.MachineIntent) (module.MachineRef, error) {
	if !m.allow {
		return module.MachineRef{}, module.ErrPermissionDenied
	}
	return module.MachineRef{Scope: i.Scope, RunnerID: i.RunnerID, Env: i.Env, Generation: 1}, nil
}

// testReplayKey stands in for the host's private actorctx flag, set only by the test dispatcher
// for routes registered with module.TransactionalReplay().
type testReplayKeyT struct{}

var testReplayKey testReplayKeyT

type specRouter struct {
	module.Router
	specs map[string]module.RouteSpec
}

func (s *specRouter) capture(path string, opts []module.RouteOption) {
	var spec module.RouteSpec
	for _, o := range opts {
		o(&spec)
	}
	s.specs[path] = spec
}
func (s *specRouter) POST(path string, _ http.HandlerFunc, opts ...module.RouteOption) {
	s.capture(path, opts)
}
func (s *specRouter) PATCH(path string, _ http.HandlerFunc, opts ...module.RouteOption) {
	s.capture(path, opts)
}

func controlSpecs(p *Plugin) map[string]module.RouteSpec {
	r := &specRouter{specs: map[string]module.RouteSpec{}}
	p.controlWrites(r)
	return r.specs
}

var (
	lastProblem     problem
	wantProblemCode func(status int) string
)

func problemPointers(p problem) []string {
	var out []string
	for _, e := range p.Errors {
		out = append(out, e.Pointer)
	}
	return out
}

func TestControlWritesAreTransactionalReplay(t *testing.T) {
	specs := controlSpecs(&Plugin{})
	if len(specs) != len(operations) {
		t.Fatalf("registered %d routes, want %d", len(specs), len(operations))
	}
	for _, o := range operations {
		spec, ok := specs["/cronhub"+o.path]
		if !ok || !spec.TransactionalReplay {
			t.Errorf("%s (%s) must be registered with module.TransactionalReplay()", o.op, o.path)
		}
	}
}

func (m *testControlMachines) CreateEnrollmentInTx(ctx context.Context, _ pgx.Tx, _ module.EnrollmentIntent) (module.EnrollmentRef, error) {
	// Same precondition as core auth machineAdapter.manage (non-revoke).
	if ctx.Value(testReplayKey) != true {
		return module.EnrollmentRef{}, module.ErrPermissionDenied
	}
	return module.EnrollmentRef{Token: "test-enrollment", Generation: 1, ExpiresAt: time.Now().Add(time.Minute)}, nil
}
func (m *testControlMachines) RevokeInTx(context.Context, pgx.Tx, module.EnrollmentIntent) error {
	return nil
}

func TestControlPlaneHTTPWithPostgres(t *testing.T) {
	dsn := testdb.Reset(t)
	ctx := t.Context()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scope := uuid.New()
	otherScope := uuid.New()
	ensureGroup(t, db, scope)
	ensureGroup(t, db, otherScope)
	deniedPermission := "-"
	actor := module.Actor{SubjectType: "user", ID: uuid.New(), SessionID: uuid.New()}
	audit := &testControlAudit{}
	machines := &testControlMachines{allow: true}
	p := &Plugin{deps: module.Deps{Tx: testControlTx{db}, DB: db, Audit: audit, Machines: machines, Human: module.HumanFunc(func(ctx context.Context, _ pgx.Tx, i module.HumanIntent) (module.HumanRef, error) {
		if i.Permission == deniedPermission || i.Scope == nil || !i.RequireElevated || (i.Scope.ID != scope && i.Scope.ID != otherScope) {
			return module.HumanRef{}, module.ErrPermissionDenied
		}
		a, _ := module.ActorFrom(ctx)
		return module.HumanRef{UserID: a.ID, SessionID: a.SessionID}, nil
	})}}
	defer func() {
		for _, q := range []string{
			`DELETE FROM cronhub.attempt_lease_renewals WHERE attempt_id IN(SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1)`,
			`DELETE FROM cronhub.attempt_results WHERE attempt_id IN(SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1)`,
			`DELETE FROM cronhub.attempt_log_chunks WHERE attempt_id IN(SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1)`,
			`DELETE FROM cronhub.online_claims WHERE attempt_id IN(SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1)`,
			`DELETE FROM cronhub.execution_events WHERE attempt_id IN(SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.scope_id=$1)`,
			`DELETE FROM cronhub.execution_attempts WHERE target_id IN(SELECT id FROM cronhub.execution_targets WHERE scope_id=$1)`,
			`DELETE FROM cronhub.execution_targets WHERE scope_id=$1`, `DELETE FROM cronhub.job_executions WHERE scope_id=$1`,
			`DELETE FROM cronhub.schedule_cursors WHERE job_id IN(SELECT id FROM cronhub.jobs WHERE scope_id=$1)`, `UPDATE cronhub.jobs SET active_revision_id=NULL WHERE scope_id=$1`,
			`UPDATE cronhub.job_revisions SET rollback_of_id=NULL WHERE job_id IN(SELECT id FROM cronhub.jobs WHERE scope_id=$1)`,
			`DELETE FROM cronhub.job_publications WHERE job_id IN(SELECT id FROM cronhub.jobs WHERE scope_id=$1)`, `DELETE FROM cronhub.job_approvals WHERE job_id IN(SELECT id FROM cronhub.jobs WHERE scope_id=$1)`,
			`DELETE FROM cronhub.job_submissions WHERE job_id IN(SELECT id FROM cronhub.jobs WHERE scope_id=$1)`, `DELETE FROM cronhub.job_revisions WHERE job_id IN(SELECT id FROM cronhub.jobs WHERE scope_id=$1)`,
			`DELETE FROM cronhub.jobs WHERE scope_id=$1`, `DELETE FROM cronhub.runner_bindings WHERE runner_id IN(SELECT id FROM cronhub.runners WHERE scope_id=$1)`, `DELETE FROM cronhub.runners WHERE scope_id=$1`,
			`DELETE FROM cronhub.scope_settings WHERE scope_id=$1`, `DELETE FROM cronhub.mutation_receipts WHERE scope_id=$1`,
		} {
			if _, e := db.Exec(context.Background(), q, scope); e != nil {
				t.Errorf("cleanup %v", e)
				return
			}
		}
	}()
	requestScope := scope
	specs := controlSpecs(p)
	call := func(op string, id, rev, key uuid.UUID, version string, body any, expect int) changed {
		t.Helper()
		var operation operation
		for _, o := range operations {
			if o.op == op {
				operation = o
				break
			}
		}
		data, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/?scope_id="+requestScope.String(), bytes.NewReader(data)).WithContext(module.WithActor(ctx, actor))
		r.Header.Set("If-Match", version)
		r.Header.Set("Idempotency-Key", key.String())
		r.Header.Set("Content-Type", "application/json")
		if op == "settings" {
			r.Method = http.MethodPatch
			r.Header.Set("Content-Type", "application/merge-patch+json")
		}
		r.SetPathValue("id", id.String())
		r.SetPathValue("revision", rev.String())
		if specs["/cronhub"+operation.path].TransactionalReplay {
			r = r.WithContext(context.WithValue(r.Context(), testReplayKey, true))
		}
		w := httptest.NewRecorder()
		p.humanChange(operation)(w, r)
		if w.Code != expect {
			t.Fatalf("%s: %d %s", op, w.Code, w.Body.String())
		}
		var result changed
		if expect >= 400 {
			code := wantProblemCode(expect)
			if strings.Contains(w.Body.String(), "idempotency_key_reused") {
				code = "idempotency_key_reused"
			}
			lastProblem = decodeProblem(t, w, expect, code)
		}
		if expect == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if w.Header().Get("ETag") != result.Version.ETag() {
				t.Fatalf("%s: ETag does not match version %d", op, result.Version)
			}
		}
		return result
	}
	// Every failure is application/problem+json with a stable code (rule #16).
	wantProblemCode = func(status int) string {
		return map[int]string{403: "permission_denied", 404: "not_found", 409: "invalid_state_transition", 412: "etag_mismatch", 422: "validation_failed", 428: "if_match_required", 503: "unavailable"}[status]
	}
	settings := changeRequest{CatalogID: "system-check", CatalogVersion: "1", PolicyID: "standard", PolicyVersion: "1", Reason: "control test"}
	requestScope = uuid.New()
	call("settings", uuid.Nil, uuid.Nil, uuid.New(), `"v0"`, settings, 403)
	requestScope = scope
	audit.fail = true
	call("settings", uuid.Nil, uuid.Nil, uuid.New(), `"v0"`, settings, 503)
	audit.fail = false
	call("settings", uuid.Nil, uuid.Nil, uuid.New(), `"v0"`, settings, 200)
	binding := changeRequest{Env: "test", Name: "runner-" + scope.String(), Reason: "test"}
	key := uuid.New()
	runner := call("bind", uuid.Nil, uuid.Nil, key, "", binding, 200)
	if runner.Token == "" {
		t.Fatal("missing one-time enrollment token")
	}
	if retry := call("bind", uuid.Nil, uuid.Nil, key, "", binding, 200); retry.ID != runner.ID || retry.Token != "" {
		t.Fatal("unsafe replay")
	}
	// The registering user is kept in the plugin's own row (display only); the runner needs no service account, and a
	// request that still names one is refused as an unknown field.
	var enrolledBy uuid.UUID
	if err := db.QueryRow(ctx, `SELECT enrolled_by FROM cronhub.runner_bindings WHERE runner_id=$1`, runner.ID).Scan(&enrolledBy); err != nil || enrolledBy != actor.ID {
		t.Fatalf("enrolled_by = %v, %v; want %v", enrolledBy, err, actor.ID)
	}
	call("bind", uuid.Nil, uuid.Nil, uuid.New(), "", map[string]any{"env": "test", "name": "with-sa", "reason": "test", "service_account_id": uuid.New()}, 422)
	m := machineMessage{Runner: runner.ID, Scope: scope, Protocol: 1, Env: "test", Tasks: tasksOf(taskRef{"system-check", "1", "standard", "1"})}
	send := func(op string, expected int) map[string]json.RawMessage {
		t.Helper()
		if op == "heartbeat" {
			m = atFloor(m)
		}
		data, _ := json.Marshal(m)
		r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.SetPathValue("runner_id", m.Runner.String())
		r.SetPathValue("attempt_id", m.Attempt.String())
		w := httptest.NewRecorder()
		p.machine(op)(w, asMachine(t, p, r, m.Runner))
		if w.Code != expected {
			t.Fatalf("%s %d %s", op, w.Code, w.Body.String())
		}
		var body map[string]json.RawMessage
		if expected == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		}
		return body
	}
	machines.allow = false
	send("heartbeat", 403)
	machines.allow = true
	send("heartbeat", 204)
	m.Tasks = nil
	draft := settings
	draft.TargetIDs = []uuid.UUID{runner.ID}
	draft.Mode = "manual"
	draft.Env = "test"
	draft.Slug = "system-check"
	// Field errors carry JSON pointers so the form can place them.
	invalid := draft
	invalid.Slug, invalid.Mode, invalid.Reason, invalid.TargetIDs = "bad slug!", "central", "", nil
	invalid.Schedule, invalid.Timezone = "not a schedule", "Mars/Base"
	call("create_job", uuid.Nil, uuid.Nil, uuid.New(), "", invalid, 422)
	if got := problemPointers(lastProblem); !slices.Equal(got, []string{"/reason"}) {
		t.Fatalf("body validation pointers = %v, want [/reason]", got)
	}
	invalid.Reason = "test"
	call("create_job", uuid.Nil, uuid.Nil, uuid.New(), "", invalid, 422)
	if got := problemPointers(lastProblem); !slices.Equal(got, []string{"/target_ids", "/schedule", "/slug"}) {
		t.Fatalf("revision validation pointers = %v", got)
	}
	// A target that is not an enabled runner of this scope is a field error, not a missing resource.
	unknownTarget := draft
	unknownTarget.TargetIDs = []uuid.UUID{runner.ID, uuid.New()}
	call("create_job", uuid.Nil, uuid.Nil, uuid.New(), "", unknownTarget, 422)
	if got := problemPointers(lastProblem); !slices.Equal(got, []string{"/target_ids/1"}) {
		t.Fatalf("unknown target pointers = %v, want [/target_ids/1]", got)
	}
	job := call("create_job", uuid.Nil, uuid.Nil, uuid.New(), "", draft, 200)
	reason := changeRequest{Reason: "test"}
	actor.ID = uuid.New()
	call("approve", job.ID, *job.Revision, uuid.New(), `"v1"`, reason, 200)
	call("publish", job.ID, *job.Revision, uuid.New(), `"v2"`, reason, 200)
	requestScope = otherScope
	call("run", job.ID, uuid.Nil, uuid.New(), `"v3"`, reason, 404)
	requestScope = scope
	key = uuid.New()
	run := call("run", job.ID, uuid.Nil, key, `"v3"`, reason, 200)
	call("run", job.ID, uuid.Nil, uuid.New(), `"3"`, reason, 412) // old bare form is no longer the contract
	call("run", job.ID, uuid.Nil, uuid.New(), `W/"v3"`, reason, 412)
	call("run", job.ID, uuid.Nil, uuid.New(), ``, reason, 428)
	if replay := call("run", job.ID, uuid.Nil, key, `"v3"`, reason, 200); replay.ID != run.ID {
		t.Fatal("duplicate run")
	}
	call("run", job.ID, uuid.Nil, key, `"v3"`, changeRequest{Reason: "changed"}, 422)
	m.Scope = uuid.New()
	send("claim", 404)
	m.Scope = scope
	send("heartbeat", 204)
	send("claim", 204)
	m.Tasks = tasksOf(taskRef{"system-check", "1", "standard", "1"})
	send("heartbeat", 204)
	m.Tasks = nil
	accept := func(claim map[string]json.RawMessage) {
		t.Helper()
		for name, dest := range map[string]*uuid.UUID{"execution_id": &m.Execution, "target_id": &m.Target, "attempt_id": &m.Attempt, "revision_id": &m.Revision} {
			if err := json.Unmarshal(claim[name], dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	claim := send("claim", 200)
	if replay := send("claim", 200); string(replay["attempt_id"]) != string(claim["attempt_id"]) || string(replay["expires_at"]) != string(claim["expires_at"]) {
		t.Fatal("claim replay changed the offer")
	}
	accept(claim)
	if m.Execution != run.ID {
		t.Fatal("wrong execution offered")
	}
	m.Event = uuid.New()
	audit.fail = true
	send("start", 503)
	audit.fail = false
	send("start", 200)
	send("start", 200)
	m.Event = uuid.New()
	send("start", 409)
	m.Event = uuid.New()
	seq := 0
	m.Sequence = &seq
	m.Log = "log chunk"
	send("log", 204)
	send("log", 204)
	m.Log = "changed chunk"
	send("log", 409)
	m.Sequence = nil
	m.Event = uuid.New()
	m.Status = "succeeded"
	m.Log = "execution output"
	send("result", 204)
	send("result", 204)
	m.Log = "changed"
	send("result", 409)
	var count int
	err = db.QueryRow(ctx, `SELECT count(*) FROM cronhub.attempt_results WHERE attempt_id=$1`, m.Attempt).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("result count %d %v", count, err)
	}
	m = machineMessage{Runner: runner.ID, Scope: scope, Protocol: 1, Env: "test"}
	call("run", job.ID, uuid.Nil, uuid.New(), `"v3"`, reason, 200)
	accept(send("claim", 200))
	call("cancel", m.Attempt, uuid.Nil, uuid.New(), `"v2"`, reason, 200)
	m.Event = uuid.New()
	if start := send("start", 200); string(start["canceled"]) != "true" {
		t.Fatal("cancelled offer still granted start")
	}
	m.Event = uuid.New()
	m.Status = "cancelled"
	send("result", 204)
	m = machineMessage{Runner: runner.ID, Scope: scope, Protocol: 1, Env: "test"}
	call("run", job.ID, uuid.Nil, uuid.New(), `"v3"`, reason, 200)
	accept(send("claim", 200))
	m.Event = uuid.New()
	send("start", 200)
	// Lease renewal: fenced by the renewal number, idempotent per event, refused with stable 409 codes.
	renew := func(event uuid.UUID, number int, expected int, code string) map[string]json.RawMessage {
		t.Helper()
		saved := m
		defer func() { m = saved }()
		m.Event = event
		m.RenewalNo = &number
		data, _ := json.Marshal(m)
		r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.SetPathValue("runner_id", m.Runner.String())
		r.SetPathValue("attempt_id", m.Attempt.String())
		w := httptest.NewRecorder()
		p.machine("renew")(w, asMachine(t, p, r, m.Runner))
		if w.Code != expected {
			t.Fatalf("renew %d: %d %s", number, w.Code, w.Body.String())
		}
		var body map[string]json.RawMessage
		if expected == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		} else {
			decodeProblem(t, w, expected, code)
		}
		return body
	}
	leaseEnd := func() time.Time {
		var until time.Time
		if err := db.QueryRow(ctx, `SELECT lease_until FROM cronhub.execution_attempts WHERE id=$1`, m.Attempt).Scan(&until); err != nil {
			t.Fatal(err)
		}
		return until
	}
	if _, err := db.Exec(ctx, `UPDATE cronhub.execution_attempts SET lease_until=clock_timestamp()+interval '20 seconds' WHERE id=$1`, m.Attempt); err != nil {
		t.Fatal(err)
	}
	auditBeforeRenew := len(audit.entries)
	first := uuid.New()
	grant := renew(first, 1, 200, "")
	var remaining int
	if err := json.Unmarshal(grant["remaining_seconds"], &remaining); err != nil || remaining < 100 || remaining > 120 {
		t.Fatalf("renewal granted %d seconds (%v)", remaining, err)
	}
	if got := leaseEnd(); got.Before(time.Now().Add(100 * time.Second)) {
		t.Fatalf("lease not extended: %s", got)
	}
	if again := renew(first, 1, 200, ""); string(again["expires_at"]) != string(grant["expires_at"]) {
		t.Fatal("a repeated renewal changed the answer")
	}
	renew(uuid.New(), 1, 409, "renewal_out_of_order") // a stale or duplicated renewer
	renew(uuid.New(), 3, 409, "renewal_out_of_order") // skipped number
	renew(first, 2, 409, "renewal_out_of_order")      // the event is bound to its number
	data, _ := json.Marshal(machineMessage{Runner: m.Runner, Scope: scope, Protocol: 1, Env: "test", Execution: m.Execution, Target: m.Target, Attempt: m.Attempt, Revision: m.Revision, Event: uuid.New()})
	missing := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
	missing.Header.Set("Content-Type", "application/json")
	missing.SetPathValue("runner_id", m.Runner.String())
	missing.SetPathValue("attempt_id", m.Attempt.String())
	if w := httptest.NewRecorder(); func() int { p.machine("renew")(w, asMachine(t, p, missing, m.Runner)); return w.Code }() != 400 {
		t.Fatalf("renewal without a number: %d", w.Code)
	}
	if len(audit.entries) != auditBeforeRenew {
		t.Fatal("lease renewals must not write audit records")
	}
	// A pause drains, it does not kill (managed-scripts.md 2.4): the started attempt keeps renewing and check does not
	// cancel it. The resume changes nothing for it either.
	var jobVersion int64
	if err := db.QueryRow(ctx, `SELECT version FROM cronhub.jobs WHERE id=$1`, job.ID).Scan(&jobVersion); err != nil {
		t.Fatal(err)
	}
	call("pause", job.ID, uuid.Nil, uuid.New(), `"v`+strconv.FormatInt(jobVersion, 10)+`"`, reason, 200)
	renew(uuid.New(), 2, 200, "")
	if lease := send("check", 200); string(lease["canceled"]) != "false" {
		t.Fatal("a pause cancelled a running attempt")
	}
	call("resume", job.ID, uuid.Nil, uuid.New(), `"v`+strconv.FormatInt(jobVersion+1, 10)+`"`, reason, 200)
	// The rest of this flow addresses the job at its original version; pause and resume advanced it twice.
	if _, err := db.Exec(ctx, `UPDATE cronhub.jobs SET version=$2 WHERE id=$1`, job.ID, jobVersion); err != nil {
		t.Fatal(err)
	}
	// Once the lease ran out the renewal is refused, and so it is after the observer made the attempt unknown.
	if _, err := db.Exec(ctx, `UPDATE cronhub.execution_attempts SET lease_until=clock_timestamp() WHERE id=$1`, m.Attempt); err != nil {
		t.Fatal(err)
	}
	renew(uuid.New(), 3, 409, "lease_expired")
	if err := p.dispatch(ctx, module.Job{}); err != nil {
		t.Fatal(err)
	}
	renew(uuid.New(), 3, 409, "lease_lost")
	// Simulate loss of the lease while the task is running.
	if _, err := db.Exec(ctx, `UPDATE cronhub.execution_attempts SET lease_until=clock_timestamp() WHERE id=$1`, m.Attempt); err != nil {
		t.Fatal(err)
	}
	if err := p.dispatch(ctx, module.Job{}); err != nil {
		t.Fatal(err)
	}
	if lease := send("check", 200); string(lease["canceled"]) != "true" {
		t.Fatal("expired lease still active")
	}
	// The lease observer marked the attempt unknown. The real runner reports unknown
	// as its final word (cmd/webkit-runner: lost evidence) and never follows it with a result.
	attemptState := func(id uuid.UUID) (state string, version int64) {
		t.Helper()
		if err := db.QueryRow(ctx, `SELECT status,version FROM cronhub.execution_attempts WHERE id=$1`, id).Scan(&state, &version); err != nil {
			t.Fatal(err)
		}
		return state, version
	}
	m.Event = uuid.New()
	m.Status = "unknown"
	send("result", 204)
	unknownAttempt, unknownMessage := m.Attempt, m
	if state, _ := attemptState(unknownAttempt); state != "unknown" {
		t.Fatalf("unknown report left status %q", state)
	}
	// An unknown attempt keeps its runner: nothing else is offered until a decision is recorded
	// (docs/plans/cronhub-acceptance.md line 13).
	// A Manual run follows the job's overlap policy (skip here): an unknown attempt blocks every policy, so the run is
	// recorded skipped_overlap, never queued behind it (managed-scripts.md 3.2).
	skippedRun := call("run", job.ID, uuid.Nil, uuid.New(), `"v3"`, reason, 200)
	var skippedStatus string
	if err := db.QueryRow(ctx, `SELECT a.status FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.execution_id=$1`, skippedRun.ID).Scan(&skippedStatus); err != nil || skippedStatus != "skipped_overlap" {
		t.Fatalf("manual run behind an unknown attempt = %q, %v", skippedStatus, err)
	}
	m = machineMessage{Runner: runner.ID, Scope: scope, Protocol: 1, Env: "test"}
	send("claim", 204)
	// Reconcile: required outcome and reason, If-Match, permission, scope.
	_, unknownVersion := attemptState(unknownAttempt)
	etag := func(v int64) string { return `"v` + strconv.FormatInt(v, 10) + `"` }
	reconcile := changeRequest{Outcome: "failed", Reason: "operator checked the host: the process was not running"}
	call("reconcile", unknownAttempt, uuid.Nil, uuid.New(), etag(unknownVersion), changeRequest{Reason: "no outcome"}, 422)
	if got := problemPointers(lastProblem); !slices.Equal(got, []string{"/outcome"}) {
		t.Fatalf("missing outcome pointers = %v", got)
	}
	call("reconcile", unknownAttempt, uuid.Nil, uuid.New(), etag(unknownVersion), changeRequest{Outcome: "abandoned", Reason: "x"}, 422)
	if got := problemPointers(lastProblem); !slices.Equal(got, []string{"/outcome"}) {
		t.Fatalf("invalid outcome pointers = %v", got)
	}
	call("reconcile", unknownAttempt, uuid.Nil, uuid.New(), etag(unknownVersion), changeRequest{Outcome: "failed"}, 422)
	call("reconcile", unknownAttempt, uuid.Nil, uuid.New(), "", reconcile, 428)
	call("reconcile", unknownAttempt, uuid.Nil, uuid.New(), etag(unknownVersion+1), reconcile, 412)
	deniedPermission = "cronhub:manage"
	call("reconcile", unknownAttempt, uuid.Nil, uuid.New(), etag(unknownVersion), reconcile, 403)
	deniedPermission = ""
	requestScope = otherScope
	call("reconcile", unknownAttempt, uuid.Nil, uuid.New(), etag(unknownVersion), reconcile, 404)
	requestScope = scope
	if state, _ := attemptState(unknownAttempt); state != "unknown" {
		t.Fatalf("rejected reconcile changed the attempt to %q", state)
	}
	beforeReconcile := len(audit.entries)
	key = uuid.New()
	reconciled := call("reconcile", unknownAttempt, uuid.Nil, key, etag(unknownVersion), reconcile, 200)
	if reconciled.ID != unknownAttempt || reconciled.Outcome != "failed" || reconciled.Version != governance.Version(unknownVersion+1) {
		t.Fatalf("unexpected reconcile result %+v", reconciled)
	}
	if replay := call("reconcile", unknownAttempt, uuid.Nil, key, etag(unknownVersion), reconcile, 200); replay.Version != reconciled.Version || len(audit.entries) != beforeReconcile+1 {
		t.Fatal("reconcile replay repeated its audit entry or changed the response")
	}
	if e := audit.entries[beforeReconcile]; e.Action != "cronhub.reconcile" || e.Reason != reconcile.Reason || e.Changes["outcome"] != "failed" || e.TargetID != unknownAttempt {
		t.Fatalf("unexpected reconcile audit %+v", e)
	}
	if state, version := attemptState(unknownAttempt); state != "failed" || version != unknownVersion+1 {
		t.Fatalf("reconciled attempt = %q v%d", state, version)
	}
	call("reconcile", unknownAttempt, uuid.Nil, uuid.New(), etag(unknownVersion+1), reconcile, 409) // already terminal
	// A late runner result must not overwrite the recorded decision, whether it repeats unknown or claims success.
	m = unknownMessage
	m.Event = uuid.New()
	m.Status = "succeeded"
	send("result", 409)
	m.Event = uuid.New()
	m.Status = "unknown"
	send("result", 409)
	if state, version := attemptState(unknownAttempt); state != "failed" || version != unknownVersion+1 {
		t.Fatalf("late result changed the reconciled attempt to %q v%d", state, version)
	}
	// The runner is free again: the queued run is offered and can finish.
	queuedRun := call("run", job.ID, uuid.Nil, uuid.New(), `"v3"`, reason, 200)
	m = machineMessage{Runner: runner.ID, Scope: scope, Protocol: 1, Env: "test"}
	accept(send("claim", 200))
	if m.Execution != queuedRun.ID || m.Attempt == unknownAttempt {
		t.Fatal("the run requested after the reconcile was not offered")
	}
	m.Event = uuid.New()
	send("start", 200)
	// A later unknown observed by the lease observer is resolved by the runner's own late result
	// (docs/plans/plugin-cronhub.md line 62: a late result for the same attempt may resolve unknown).
	if _, err := db.Exec(ctx, `UPDATE cronhub.execution_attempts SET lease_until=clock_timestamp() WHERE id=$1`, m.Attempt); err != nil {
		t.Fatal(err)
	}
	if err := p.dispatch(ctx, module.Job{}); err != nil {
		t.Fatal(err)
	}
	if state, _ := attemptState(m.Attempt); state != "unknown" {
		t.Fatalf("expired lease left status %q", state)
	}
	m.Event = uuid.New()
	m.Status = "succeeded"
	send("result", 204)
	if state, _ := attemptState(m.Attempt); state != "succeeded" {
		t.Fatalf("late result left status %q", state)
	}
	// Backdate a scheduled publication in this test only so the host worker
	// observes three due UTC minutes without sleeping for real clock ticks.
	draft.Mode = "central"
	draft.Schedule = "* * * * *"
	draft.Timezone = "UTC"
	draft.Slug = "scheduled-check"
	scheduled := call("create_job", uuid.Nil, uuid.Nil, uuid.New(), "", draft, 200)
	actor.ID = uuid.New()
	call("approve", scheduled.ID, *scheduled.Revision, uuid.New(), `"v1"`, reason, 200)
	call("publish", scheduled.ID, *scheduled.Revision, uuid.New(), `"v2"`, reason, 200)
	if _, err := db.Exec(ctx, `UPDATE cronhub.job_publications SET published_at=date_trunc('minute',now())-interval '3 minutes' WHERE job_id=$1`, scheduled.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE cronhub.schedule_cursors SET checked_at=date_trunc('minute',now())-interval '3 minutes' WHERE job_id=$1`, scheduled.ID); err != nil {
		t.Fatal(err)
	}
	dispatchErrors := make(chan error, 2)
	for range 2 {
		go func() { dispatchErrors <- p.dispatch(ctx, module.Job{}) }()
	}
	for range 2 {
		if err := <-dispatchErrors; err != nil {
			t.Fatal(err)
		}
	}
	var queued, missed int
	if err := db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE a.status='queued'),count(*) FILTER(WHERE a.status='missed')
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON a.target_id=t.id WHERE t.job_id=$1`, scheduled.ID).Scan(&queued, &missed); err != nil {
		t.Fatal(err)
	}
	if queued != 1 || missed != 2 {
		t.Fatalf("scheduler queued=%d missed=%d", queued, missed)
	}
	// Pause and resume of the scheduled job (plugin-cronhub.md lines 39, 41, 47). The job is at version 3.
	execCount := func() (n int) {
		t.Helper()
		if err := db.QueryRow(ctx, `SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1`, scheduled.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	attemptSnapshot := func() (out string) {
		t.Helper()
		if err := db.QueryRow(ctx, `SELECT coalesce(string_agg(a.id||':'||a.status||':'||a.version,',' ORDER BY a.id),'')
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE t.job_id=$1`, scheduled.ID).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	pauseReason := changeRequest{Reason: "maintenance window"}
	var firstTick time.Time
	if err := db.QueryRow(ctx, `SELECT min(scheduled_for_utc) FROM cronhub.job_executions WHERE job_id=$1`, scheduled.ID).Scan(&firstTick); err != nil {
		t.Fatal(err)
	}
	call("resume", scheduled.ID, uuid.Nil, uuid.New(), `"v3"`, pauseReason, 409) // not paused yet
	call("pause", scheduled.ID, uuid.Nil, uuid.New(), `"v3"`, pauseReason, 200)
	// Pretend the schedule had been due for several minutes while it was paused: nothing may be created meanwhile.
	if _, err := db.Exec(ctx, `UPDATE cronhub.job_publications SET published_at=date_trunc('minute',now())-interval '9 minutes' WHERE job_id=$1`, scheduled.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE cronhub.schedule_cursors SET checked_at=date_trunc('minute',now())-interval '9 minutes' WHERE job_id=$1`, scheduled.ID); err != nil {
		t.Fatal(err)
	}
	beforeDispatch := execCount()
	if err := p.dispatch(ctx, module.Job{}); err != nil {
		t.Fatal(err)
	}
	if got := execCount(); got != beforeDispatch {
		t.Fatalf("a paused job created %d executions", got-beforeDispatch)
	}
	call("resume", scheduled.ID, uuid.Nil, uuid.New(), `"v3"`, pauseReason, 412)     // stale version
	call("resume", scheduled.ID, uuid.Nil, uuid.New(), ``, pauseReason, 428)         // If-Match required
	call("resume", scheduled.ID, uuid.Nil, uuid.New(), `"v4"`, changeRequest{}, 422) // reason required
	deniedPermission = "cronhub:manage"
	call("resume", scheduled.ID, uuid.Nil, uuid.New(), `"v4"`, pauseReason, 403)
	deniedPermission = "-"
	requestScope = otherScope
	call("resume", scheduled.ID, uuid.Nil, uuid.New(), `"v4"`, pauseReason, 404) // another workspace never sees the job
	requestScope = scope
	// A machine (or any non-user actor) cannot resume: humanChange requires a user session.
	machineActor := actor
	actor = module.Actor{SubjectType: "machine", ID: uuid.New()}
	call("resume", scheduled.ID, uuid.Nil, uuid.New(), `"v4"`, pauseReason, 403)
	actor = machineActor
	attemptsBefore, auditBefore := attemptSnapshot(), len(audit.entries)
	var cursorBefore time.Time
	if err := db.QueryRow(ctx, `SELECT checked_at FROM cronhub.schedule_cursors WHERE job_id=$1`, scheduled.ID).Scan(&cursorBefore); err != nil {
		t.Fatal(err)
	}
	var resumeFloor time.Time
	if err := db.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&resumeFloor); err != nil {
		t.Fatal(err)
	}
	resumeKey := uuid.New()
	resumed := call("resume", scheduled.ID, uuid.Nil, resumeKey, `"v4"`, pauseReason, 200)
	if resumed.ID != scheduled.ID || resumed.Version != 5 {
		t.Fatalf("resume = %+v, want job at version 5", resumed)
	}
	if replay := call("resume", scheduled.ID, uuid.Nil, resumeKey, `"v4"`, pauseReason, 200); replay.Version != 5 || len(audit.entries) != auditBefore+1 {
		t.Fatal("resume replay repeated its audit entry or changed the response")
	}
	if e := audit.entries[auditBefore]; e.Action != "cronhub.resume" || e.TargetID != scheduled.ID || e.Reason != pauseReason.Reason {
		t.Fatalf("unexpected resume audit %+v", e)
	}
	var pausedAt *time.Time
	var cursorAfter time.Time
	if err := db.QueryRow(ctx, `SELECT j.pause_requested_at,c.checked_at FROM cronhub.jobs j JOIN cronhub.schedule_cursors c ON c.job_id=j.id WHERE j.id=$1`, scheduled.ID).Scan(&pausedAt, &cursorAfter); err != nil {
		t.Fatal(err)
	}
	if pausedAt != nil {
		t.Fatal("resume left the pause in place")
	}
	// Missed ticks are skipped: the cursor moved from the paused-since mark to the resume instant, and no execution,
	// missed or otherwise, exists for the minutes of the pause.
	if !cursorBefore.Before(resumeFloor.Add(-5*time.Minute)) || cursorAfter.Before(resumeFloor) {
		t.Fatalf("cursor %v -> %v, want it moved to the resume instant (>= %v)", cursorBefore, cursorAfter, resumeFloor)
	}
	if attemptSnapshot() != attemptsBefore {
		t.Fatal("resume changed attempts: it must not touch queued, running or unknown ones")
	}
	call("resume", scheduled.ID, uuid.Nil, uuid.New(), `"v5"`, pauseReason, 409) // no longer paused
	if err := p.dispatch(ctx, module.Job{}); err != nil {
		t.Fatal(err)
	}
	var olderThanFirstTick int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM cronhub.job_executions WHERE job_id=$1 AND scheduled_for_utc<$2`, scheduled.ID, firstTick).Scan(&olderThanFirstTick); err != nil {
		t.Fatal(err)
	}
	if olderThanFirstTick != 0 {
		t.Fatalf("%d executions were created for the minutes of the pause: they must be skipped, not replayed", olderThanFirstTick)
	}
	// Concurrent resume and pause on the same version: the job row lock serializes them, exactly one resume wins and the
	// job is never left half paused.
	call("pause", scheduled.ID, uuid.Nil, uuid.New(), `"v5"`, pauseReason, 200)
	statuses := make(chan int, 6)
	race := func(op string) {
		data, _ := json.Marshal(pauseReason)
		r := httptest.NewRequest("POST", "/?scope_id="+scope.String(), bytes.NewReader(data)).WithContext(module.WithActor(ctx, actor))
		r.Header.Set("If-Match", `"v6"`)
		r.Header.Set("Idempotency-Key", uuid.NewString())
		r.Header.Set("Content-Type", "application/json")
		r.SetPathValue("id", scheduled.ID.String())
		w := httptest.NewRecorder()
		for _, o := range operations {
			if o.op == op {
				p.humanChange(o)(w, r)
			}
		}
		statuses <- w.Code
	}
	for _, op := range []string{"resume", "resume", "resume", "pause", "pause", "resume"} {
		go race(op)
	}
	wins := map[int]int{}
	for range 6 {
		wins[<-statuses]++
	}
	if wins[200] != 1 {
		t.Fatalf("concurrent resume/pause at one version: statuses %v, want exactly one 200", wins)
	}
	var half int
	if err := db.QueryRow(ctx, `SELECT num_nonnulls(pause_requested_by,pause_requested_at,pause_reason) FROM cronhub.jobs WHERE id=$1`, scheduled.ID).Scan(&half); err != nil || half%3 != 0 {
		t.Fatalf("half-paused job: %d %v", half, err)
	}
	deniedPermission = "-"
	p.deps.Authz = scopedTestAuthz{allowed: map[uuid.UUID]bool{scope: true, otherScope: true}}
	p.deps.Pages = pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))
	history := func(readScope, jobID, revisionID uuid.UUID, query string, expected int, result any) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/?scope_id="+readScope.String()+query, nil)
		r.SetPathValue("id", jobID.String())
		r.SetPathValue("revision", revisionID.String())
		w := httptest.NewRecorder()
		p.readJobRevisions(revisionID != uuid.Nil)(w, r)
		if w.Code != expected {
			t.Fatalf("history: %d %s", w.Code, w.Body.String())
		}
		if result != nil {
			if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	history(otherScope, job.ID, uuid.Nil, "", 404, nil)
	history(otherScope, job.ID, *job.Revision, "", 404, nil)
	history(scope, job.ID, *scheduled.Revision, "", 404, nil)
	history(uuid.New(), job.ID, uuid.Nil, "", 403, nil)
	history(scope, job.ID, uuid.Nil, "&limit=2", 400, nil) // the old cursor parameters are unknown now
	history(scope, job.ID, uuid.Nil, "&before=2", 400, nil)
	type revision struct {
		ID            uuid.UUID  `json:"id"`
		Number        int        `json:"revision_number"`
		State         string     `json:"state"`
		Active        bool       `json:"active"`
		RollbackOf    *uuid.UUID `json:"rollback_of_id"`
		Mode          string     `json:"mode"`
		PolicyVersion string     `json:"policy_version"`
	}
	type revisionPage struct {
		Items         []revision `json:"items"`
		NextPageToken string     `json:"next_page_token"`
		TotalSize     *int64     `json:"total_size"`
	}
	settings.PolicyVersion = "2"
	call("settings", uuid.Nil, uuid.Nil, uuid.New(), `"v1"`, settings, 200)
	m.Tasks = tasksOf(taskRef{"system-check", "1", "standard", "2"})
	send("heartbeat", 204)
	draft.PolicyVersion = "2"
	second := call("revise", job.ID, uuid.Nil, uuid.New(), `"v3"`, draft, 200)
	call("rollback", job.ID, *second.Revision, uuid.New(), `"v4"`, reason, 409)
	call("rollback", job.ID, *scheduled.Revision, uuid.New(), `"v4"`, reason, 404)
	actor.ID = uuid.New()
	call("approve", job.ID, *second.Revision, uuid.New(), `"v4"`, reason, 200)
	call("publish", job.ID, *second.Revision, uuid.New(), `"v5"`, reason, 200)
	requestScope = otherScope
	call("rollback", job.ID, *job.Revision, uuid.New(), `"v6"`, reason, 404)
	requestScope = scope
	call("rollback", job.ID, *job.Revision, uuid.New(), "", reason, 428)
	call("rollback", job.ID, *job.Revision, uuid.New(), `"v5"`, reason, 412)
	call("rollback", job.ID, *job.Revision, uuid.New(), `"v6"`, draft, 422)
	key = uuid.New()
	audit.fail = true
	call("rollback", job.ID, *job.Revision, key, `"v6"`, reason, 503)
	audit.fail = false
	beforeAudit := len(audit.entries)
	restored := call("rollback", job.ID, *job.Revision, key, `"v6"`, reason, 200)
	replayed := call("rollback", job.ID, *job.Revision, key, `"v6"`, reason, 200)
	if len(audit.entries) != beforeAudit+1 || replayed.Revision == nil || restored.Revision == nil || *replayed.Revision != *restored.Revision {
		t.Fatal("rollback replay did not return the initial revision and one audit entry")
	}
	entry := audit.entries[beforeAudit]
	if entry.Action != "cronhub.rollback" || entry.Changes["rollback_of_id"] != job.Revision.String() || entry.Changes["revision_id"] != restored.Revision.String() {
		t.Fatalf("unexpected rollback audit %+v", entry)
	}
	call("rollback", job.ID, *job.Revision, key, `"v6"`, changeRequest{Reason: "different"}, 422)
	var page revisionPage
	history(scope, job.ID, uuid.Nil, "&page_size=2&include_total=true", 200, &page)
	if len(page.Items) != 2 || page.NextPageToken == "" || page.TotalSize == nil || *page.TotalSize != 3 || page.Items[0].ID != *restored.Revision || page.Items[0].Number != 3 || !page.Items[1].Active {
		t.Fatalf("unexpected first page %+v", page)
	}
	token := page.NextPageToken
	page = revisionPage{}
	history(scope, job.ID, uuid.Nil, "&page_size=2&page_token="+url.QueryEscape(token), 200, &page)
	if len(page.Items) != 1 || page.NextPageToken != "" || page.Items[0].ID != *job.Revision || page.Items[0].PolicyVersion != "1" || page.Items[0].Active {
		t.Fatalf("unexpected source revision in last page %+v", page)
	}
	history(scope, job.ID, uuid.Nil, "&page_size=2&page_token="+url.QueryEscape(token[:len(token)-2]+"xx"), 400, nil) // tampered
	history(scope, scheduled.ID, uuid.Nil, "&page_size=2&page_token="+url.QueryEscape(token), 400, nil)               // bound to the job
	history(scope, uuid.New(), uuid.Nil, "&page_size=2", 404, nil)
	var detail revision
	history(scope, job.ID, *restored.Revision, "", 200, &detail)
	if detail.State != "submitted" || detail.Active || detail.RollbackOf == nil || *detail.RollbackOf != *job.Revision || detail.PolicyVersion != "2" || detail.Mode != "manual" {
		t.Fatalf("unexpected rollback revision %+v", detail)
	}
	call("publish", job.ID, *restored.Revision, uuid.New(), `"v7"`, reason, 409)
	actor.ID = uuid.New()
	call("approve", job.ID, *restored.Revision, uuid.New(), `"v7"`, reason, 200)
	call("publish", job.ID, *restored.Revision, uuid.New(), `"v8"`, reason, 200)
	history(scope, job.ID, *restored.Revision, "", 200, &detail)
	if detail.State != "published" || !detail.Active {
		t.Fatalf("rollback revision did not become active after publication %+v", detail)
	}
	call("revoke", runner.ID, uuid.Nil, uuid.New(), `"v1"`, reason, 200)
	send("heartbeat", 404)

	var receipt string
	err = db.QueryRow(ctx, `SELECT response::text FROM cronhub.mutation_receipts WHERE scope_id=$1 AND operation='bind'`, scope).Scan(&receipt)
	if err != nil || strings.Contains(receipt, runner.Token) {
		t.Fatalf("persisted enrollment secret or missing receipt: %v", err)
	}
}
