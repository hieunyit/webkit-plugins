package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// asMachine puts on r the service account of the runner's binding, as the host does for a verified machine credential
// on a MachineOnly route (auth.MachineRoute promotes the credential to its service account). A runner without a
// binding gets a fresh account, which the handler refuses like a foreign credential.
func asMachine(t testing.TB, p *Plugin, r *http.Request, runner uuid.UUID) *http.Request {
	t.Helper()
	var sa uuid.UUID
	if err := p.deps.DB.QueryRow(r.Context(), `SELECT service_account_id FROM cronhub.runner_bindings WHERE runner_id=$1`, runner).Scan(&sa); err != nil {
		sa = uuid.New()
	}
	return r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "service_account", ID: sa}))
}

// gateMachines counts the machine gate and lets a test look, inside the transaction, at what the handler wrote before
// it.
type gateMachines struct {
	inner module.Machines
	mu    sync.Mutex
	calls int
	deny  bool
	seen  func(pgx.Tx)
}

func (g *gateMachines) RequireInTx(ctx context.Context, tx pgx.Tx, i module.MachineIntent) (module.MachineRef, error) {
	g.mu.Lock()
	g.calls++
	deny, seen := g.deny, g.seen
	g.mu.Unlock()
	if seen != nil {
		seen(tx)
	}
	if deny {
		return module.MachineRef{}, module.ErrPermissionDenied
	}
	return g.inner.RequireInTx(ctx, tx, i)
}
func (g *gateMachines) CreateEnrollmentInTx(ctx context.Context, tx pgx.Tx, i module.EnrollmentIntent) (module.EnrollmentRef, error) {
	return g.inner.CreateEnrollmentInTx(ctx, tx, i)
}
func (g *gateMachines) RevokeInTx(ctx context.Context, tx pgx.Tx, i module.EnrollmentIntent) error {
	return g.inner.RevokeInTx(ctx, tx, i)
}

// take returns the number of gate calls since the last take.
func (g *gateMachines) take() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := g.calls
	g.calls = 0
	return n
}

// gatePost posts op for body. actor is the caller's service account; nil means the account of the binding of runner.
func gatePost(t *testing.T, p *Plugin, op string, body map[string]any, runner uuid.UUID, actor *uuid.UUID, path map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("runner_id", body["runner_id"].(uuid.UUID).String())
	for k, v := range path {
		r.SetPathValue(k, v)
	}
	if actor != nil {
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "service_account", ID: *actor}))
	} else {
		r = asMachine(t, p, r, runner)
	}
	w := httptest.NewRecorder()
	p.machine(op)(w, r)
	return w
}

// The machine gate runs once per request, after the domain writes (it sees them in its transaction), and a refusal
// there rolls every write back.
func TestMachineGateIsSingleAndFinal(t *testing.T) {
	h := newLocalHarnessFor(t, false)
	g := &gateMachines{inner: h.p.deps.Machines}
	h.p.deps.Machines = g
	ctx := context.Background()
	var before time.Time
	if err := h.db.QueryRow(ctx, `UPDATE cronhub.runners SET last_seen_at=now()-interval '1 hour' WHERE id=$1 RETURNING last_seen_at`, h.runner).Scan(&before); err != nil {
		t.Fatal(err)
	}
	body := func() map[string]any {
		return map[string]any{"protocol_version": 1, "runner_id": h.runner, "scope_id": h.scope, "environment": "test", "tasks": []taskRef{}, "capabilities": baselineCapabilities, "profile": map[string]any{}}
	}
	var sawWrite bool
	g.seen = func(tx pgx.Tx) {
		var at time.Time
		if err := tx.QueryRow(ctx, `SELECT last_seen_at FROM cronhub.runners WHERE id=$1`, h.runner).Scan(&at); err != nil {
			t.Error(err)
		}
		sawWrite = at.After(before)
	}
	if w := gatePost(t, h.p, "heartbeat", body(), h.runner, nil, nil); w.Code != 204 {
		t.Fatalf("heartbeat %d %s", w.Code, w.Body.String())
	}
	if n := g.take(); n != 1 || !sawWrite {
		t.Fatalf("gate calls %d (want 1), saw the heartbeat write before the gate: %v", n, sawWrite)
	}
	g.seen = nil
	for _, op := range []string{"claim", "local_sync"} {
		if w := gatePost(t, h.p, op, body(), h.runner, nil, nil); w.Code >= 400 {
			t.Fatalf("%s %d %s", op, w.Code, w.Body.String())
		}
		if n := g.take(); n != 1 {
			t.Fatalf("%s: gate calls %d, want 1", op, n)
		}
	}
	// Revoked between the host's authentication and the gate: 403, nothing of the transaction stays.
	if _, err := h.db.Exec(ctx, `UPDATE cronhub.runners SET last_seen_at=$2 WHERE id=$1`, h.runner, before); err != nil {
		t.Fatal(err)
	}
	g.deny = true
	if w := gatePost(t, h.p, "heartbeat", body(), h.runner, nil, nil); w.Code != 403 {
		t.Fatalf("revoked heartbeat %d %s", w.Code, w.Body.String())
	}
	var after time.Time
	if err := h.db.QueryRow(ctx, `SELECT last_seen_at FROM cronhub.runners WHERE id=$1`, h.runner).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(before) || g.take() != 1 {
		t.Fatal("a refused gate left the heartbeat write in place")
	}
	// A request without a machine actor (or with a user) never reaches the database.
	data, _ := json.Marshal(body())
	for _, actx := range []context.Context{ctx, module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New()})} {
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data)).WithContext(actx)
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("runner_id", h.runner.String())
		w := httptest.NewRecorder()
		h.p.machine("heartbeat")(w, req)
		if w.Code != 403 || g.take() != 0 {
			t.Fatalf("no machine actor: %d %s", w.Code, w.Body.String())
		}
	}
}

// A credential reaches only its own runner: another runner's ids, an unknown runner and a wrong scope or environment
// all answer the same 404 of the binding lookup, before the gate and without locking or touching the other runner's
// rows (on every machine path, script fetch and batched check included).
func TestMachineForeignRunnerRefusedBeforeAnyWork(t *testing.T) {
	h := newLocalHarnessFor(t, true)
	g := &gateMachines{inner: h.p.deps.Machines}
	h.p.deps.Machines = g
	var logged bytes.Buffer
	h.p.deps.Log = slog.New(slog.NewJSONHandler(&logged, nil))
	ctx := context.Background()
	var own uuid.UUID // runner 1's account, presenting runner 2's (or nobody's) ids
	if err := h.db.QueryRow(ctx, `SELECT service_account_id FROM cronhub.runner_bindings WHERE runner_id=$1`, h.runner).Scan(&own); err != nil {
		t.Fatal(err)
	}
	// Runner 2's binding row stays locked by another transaction for the whole test: a request that tried to lock it
	// would wait (and miss the deadline below) instead of answering at once.
	hold, err := h.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err = hold.Exec(ctx, `SELECT 1 FROM cronhub.runner_bindings WHERE runner_id=$1 FOR UPDATE`, h.runner2); err != nil {
		t.Fatal(err)
	}
	attempt := uuid.New()
	cases := map[string]map[string]any{
		"other runner": {"runner_id": h.runner2, "scope_id": h.scope, "environment": "test"},
		"unknown":      {"runner_id": uuid.New(), "scope_id": h.scope, "environment": "test"},
		"other scope":  {"runner_id": h.runner, "scope_id": uuid.New(), "environment": "test"},
		"other env":    {"runner_id": h.runner, "scope_id": h.scope, "environment": "prod"},
	}
	ops := map[string]map[string]any{
		"heartbeat":      {"tasks": []taskRef{}, "capabilities": baselineCapabilities, "profile": map[string]any{}},
		"claim":          {},
		"local_sync":     {},
		"attempts_check": {"attempts": []attemptTarget{{Attempt: attempt, Execution: uuid.New(), Target: uuid.New(), Revision: uuid.New()}}},
		"check":          {"attempt_id": attempt, "execution_id": uuid.New(), "target_id": uuid.New(), "revision_id": uuid.New()},
		"script_fetch":   {},
	}
	for name, ids := range cases {
		for op, extra := range ops {
			body := map[string]any{"protocol_version": 1}
			for k, v := range ids {
				body[k] = v
			}
			for k, v := range extra {
				body[k] = v
			}
			path := map[string]string{"attempt_id": attempt.String(), "script_version_id": uuid.New().String()}
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { done <- gatePost(t, h.p, op, body, h.runner, &own, path) }()
			select {
			case w := <-done:
				if w.Code != 404 {
					t.Fatalf("%s %s: %d %s", name, op, w.Code, w.Body.String())
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s %s waited on another runner's binding lock", name, op)
			}
		}
	}
	if n := g.take(); n != 0 {
		t.Fatalf("the gate ran %d times for foreign requests, want 0", n)
	}
	if logged.Len() != 0 {
		t.Fatalf("a foreign request was logged in another runner's name: %s", logged.String())
	}
}

// Script fetch, the batched check and the attempt paths pass the gate once; a renewed credential is seen at the gate,
// and the request runs once more with the attempts moved to the new generation (two gate calls, then one again).
func TestMachineGateScriptFetchBatchedCheckAndRenewal(t *testing.T) {
	h := newScriptHarness(t)
	g := &gateMachines{inner: h.machines}
	h.p.deps.Machines = g
	s := h.script("gate", "bash", "echo gate\n", nil)
	r := h.scriptRunner("gate", scriptCaps, scriptProfile(false, "backup"))
	job, _ := h.scriptJob("gate", governance.Manual, s.version, "backup", nil, r.id)
	fetch := func() int {
		t.Helper()
		w := gatePost(t, h.p, "script_fetch", map[string]any{"protocol_version": 1, "runner_id": r.id, "scope_id": h.scope, "environment": "test"},
			r.id, nil, map[string]string{"script_version_id": s.version.String()})
		return w.Code
	}
	g.take()
	if code := fetch(); code != 200 {
		t.Fatalf("fetch %d", code)
	}
	if n := g.take(); n != 1 {
		t.Fatalf("fetch: gate calls %d, want 1", n)
	}
	h.run(job)
	a, _ := r.claim()
	if a == nil {
		t.Fatal("not offered")
	}
	r.start(*a)
	g.take()
	if code, items, body := r.checkBatch(*a); code != 200 || len(items) != 1 {
		t.Fatalf("batched check: %d %v", code, body)
	}
	if n := g.take(); n != 1 {
		t.Fatalf("batched check: gate calls %d, want 1", n)
	}
	// Renewal: the first request with the renewed credential is gated twice (the second pass moves the attempt).
	gen := h.machines.renewCredential(r.id)
	if code, c := r.renew(*a); code != 200 {
		t.Fatalf("renew with a renewed credential: %d %s", code, c)
	}
	if n := g.take(); n != 2 {
		t.Fatalf("renewal request: gate calls %d, want 2", n)
	}
	var claimGen, bindingGen int64
	h.scalar(`SELECT generation FROM cronhub.online_claims WHERE attempt_id=$1`, &claimGen, a.Attempt)
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &bindingGen, r.id)
	if claimGen != gen || bindingGen != gen {
		t.Fatalf("claim generation %d, binding %d, want %d", claimGen, bindingGen, gen)
	}
	if canceled, _ := r.check(*a); canceled {
		t.Fatal("check cancelled the run after a credential renewal")
	}
	if n := g.take(); n != 1 {
		t.Fatalf("check after the renewal: gate calls %d, want 1", n)
	}
	if code := fetch(); code != 200 {
		t.Fatalf("fetch after the renewal: %d", code)
	}
}

// afterTx runs after each transaction of the plugin ends (between the two passes of a renewal retry), so a test can
// change the binding where a concurrent admin write would, without sleeping.
type afterTx struct {
	inner module.TxRunner
	after func(n int)
	n     int
}

func (a *afterTx) WithTx(ctx context.Context, fn func(pgx.Tx) error) error {
	err := a.inner.WithTx(ctx, fn)
	a.n++
	if a.after != nil {
		a.after(a.n)
	}
	return err
}

// renewalRace sets up a long-run harness with a started attempt, the gate wrapped and counted.
func renewalRace(t *testing.T) (*longRunHarness, *longRunner, machineMessage, *gateMachines, int64) {
	t.Helper()
	h := newLongRunHarness(t)
	r := h.bind("race")
	job, _ := h.job("race", ptr(10800), r.id)
	h.run(job)
	a, _ := r.claim()
	if a == nil {
		t.Fatal("not offered")
	}
	r.start(*a)
	g := &gateMachines{inner: h.machines}
	h.p.deps.Machines = g
	var gen int64
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &gen, r.id)
	return h, r, *a, g, gen
}

// A re-enrollment that commits between the two passes of a renewal retry (the binding generation then exceeds the
// renewed one) is refused with 403 and the second pass writes nothing.
func TestMachineRenewalRetryRefusedAfterReenrollBetweenPasses(t *testing.T) {
	h, r, a, g, gen := renewalRace(t)
	renewed := h.machines.renewCredential(r.id)
	tx := &afterTx{inner: h.p.deps.Tx}
	tx.after = func(n int) {
		if n == 1 { // after the first pass: an admin re-enrolls the runner
			h.exec(`UPDATE cronhub.runner_bindings SET generation=$2 WHERE runner_id=$1`, r.id, renewed+10)
		}
	}
	h.p.deps.Tx = tx
	if code, c := r.renew(a); code != 403 {
		t.Fatalf("renew across a re-enrollment: %d %s", code, c)
	}
	if n := g.take(); n != 1 || tx.n != 2 {
		t.Fatalf("gate calls %d (want 1), transactions %d (want 2)", n, tx.n)
	}
	var claimGen, bindingGen, renewals int64
	h.scalar(`SELECT generation FROM cronhub.online_claims WHERE attempt_id=$1`, &claimGen, a.Attempt)
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &bindingGen, r.id)
	h.scalar(`SELECT count(*) FROM cronhub.attempt_lease_renewals WHERE attempt_id=$1`, &renewals, a.Attempt)
	if claimGen != gen || bindingGen != renewed+10 || renewals != 0 {
		t.Fatalf("written after the refusal: claim generation %d (want %d), binding %d (want %d), renewals %d", claimGen, gen, bindingGen, renewed+10, renewals)
	}
}

// A second renewal seen by the gate of the second pass is refused with 403; both passes roll back.
func TestMachineRenewalRetryRefusedOnSecondRenewal(t *testing.T) {
	h, r, a, g, gen := renewalRace(t)
	g.seen = func(pgx.Tx) { h.machines.renewCredential(r.id) } // every gate sees a newer credential than the last
	if code, c := r.renew(a); code != 403 {
		t.Fatalf("renew with the generation moving twice: %d %s", code, c)
	}
	if n := g.take(); n != 2 {
		t.Fatalf("gate calls %d, want 2", n)
	}
	var claimGen, bindingGen, renewals int64
	h.scalar(`SELECT generation FROM cronhub.online_claims WHERE attempt_id=$1`, &claimGen, a.Attempt)
	h.scalar(`SELECT generation FROM cronhub.runner_bindings WHERE runner_id=$1`, &bindingGen, r.id)
	h.scalar(`SELECT count(*) FROM cronhub.attempt_lease_renewals WHERE attempt_id=$1`, &renewals, a.Attempt)
	if claimGen != gen || bindingGen != gen || renewals != 0 {
		t.Fatalf("written after the refusal: claim generation %d, binding %d (want %d), renewals %d", claimGen, bindingGen, gen, renewals)
	}
}
