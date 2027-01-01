package backend

import (
	"context"
	"strings"
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// forcedPlanPool mimics a Webkit pool: plan_cache_mode=force_custom_plan is a startup parameter of every connection.
func forcedPlanPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(testdb.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["plan_cache_mode"] = "force_custom_plan"
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func showPlanMode(t *testing.T, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) string {
	t.Helper()
	var v string
	if err := q.QueryRow(context.Background(), "SHOW plan_cache_mode").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPlanCacheModeAutoInPluginTransactions(t *testing.T) {
	pool := forcedPlanPool(t)
	if got := showPlanMode(t, pool); got != "force_custom_plan" {
		t.Fatalf("precondition: the pool default is %q", got)
	}
	// hostTx (the machine and human request path) runs in auto.
	p := &Plugin{deps: module.Deps{DB: pool, Tx: testControlTx{pool}}}
	err := p.hostTx(context.Background(), func(tx pgx.Tx) error {
		if got := showPlanMode(t, tx); got != "auto" {
			t.Errorf("hostTx: plan_cache_mode = %q, want auto", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Init wraps the runner, so every other plugin transaction (dispatch, incidents, reads, sweeps) runs in auto too,
	// and an already wrapped runner is not wrapped (and the SET not issued) twice.
	wrapped := withAutoPlan(testControlTx{pool})
	if withAutoPlan(wrapped) != wrapped {
		t.Error("withAutoPlan wrapped twice")
	}
	if err := wrapped.WithTx(context.Background(), func(tx pgx.Tx) error {
		if got := showPlanMode(t, tx); got != "auto" {
			t.Errorf("WithTx: plan_cache_mode = %q, want auto", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// SET LOCAL ends with the transaction: the pooled connection keeps the Webkit default.
	for i := 0; i < 3; i++ {
		if got := showPlanMode(t, pool); got != "force_custom_plan" {
			t.Fatalf("plan_cache_mode leaked into the pool: %q", got)
		}
	}
	// Rolled back and failed transactions do not leak it either.
	_ = wrapped.WithTx(context.Background(), func(tx pgx.Tx) error { return errUnavailable })
	if got := showPlanMode(t, pool); got != "force_custom_plan" {
		t.Fatalf("plan_cache_mode leaked after a rollback: %q", got)
	}
}

// modeProbeTx records `SHOW plan_cache_mode` on the first statement the handler runs after the wrapper's SET LOCAL.
type modeProbeTx struct {
	inner module.TxRunner
	mode  *string
}

func (m modeProbeTx) WithTx(ctx context.Context, fn func(pgx.Tx) error) error {
	return m.inner.WithTx(ctx, func(tx pgx.Tx) error { return fn(&probedTx{Tx: tx, mode: m.mode}) })
}

type probedTx struct {
	pgx.Tx
	mode *string
	n    int
}

func (p *probedTx) note(ctx context.Context) {
	p.n++
	if p.n == 2 { // 1 is SET LOCAL, 2 the first statement of the request
		_ = p.Tx.QueryRow(ctx, "SHOW plan_cache_mode").Scan(p.mode)
	}
}

func (p *probedTx) Exec(ctx context.Context, q string, a ...any) (pgconn.CommandTag, error) {
	p.note(ctx)
	return p.Tx.Exec(ctx, q, a...)
}

func (p *probedTx) QueryRow(ctx context.Context, q string, a ...any) pgx.Row {
	p.note(ctx)
	return p.Tx.QueryRow(ctx, q, a...)
}

func (p *probedTx) Query(ctx context.Context, q string, a ...any) (pgx.Rows, error) {
	p.note(ctx)
	return p.Tx.Query(ctx, q, a...)
}

func TestPlanCacheModeAutoOnMachineRequest(t *testing.T) {
	h := newLocalHarness(t)
	cfg := h.db.Config().Copy()
	cfg.ConnConfig.RuntimeParams["plan_cache_mode"] = "force_custom_plan"
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var mode string
	h.db, h.p.deps.DB, h.p.deps.Tx = pool, pool, modeProbeTx{inner: testControlTx{pool}, mode: &mode}
	for _, op := range []string{"heartbeat", "claim"} {
		mode = ""
		body := map[string]any{"tasks": []taskRef{}}
		if code, out := h.post(op, body); code != 204 {
			t.Fatalf("%s: %d %v", op, code, out)
		}
		if mode != "auto" {
			t.Fatalf("%s: the request transaction ran with plan_cache_mode=%q, want auto", op, mode)
		}
	}
	if got := showPlanMode(t, pool); got != "force_custom_plan" {
		t.Fatalf("pool default changed: %q", got)
	}
}

// Init wraps deps.Tx, so the transactions that do not go through hostTx (dispatch, incidents, reads, sweeps) run in auto.
func TestPlanCacheModeAutoThroughInit(t *testing.T) {
	pool := forcedPlanPool(t)
	p := &Plugin{}
	if err := p.Init(context.Background(), module.Deps{DB: pool, Tx: testControlTx{pool}}); err != nil {
		t.Fatal(err)
	}
	if err := p.deps.Tx.WithTx(context.Background(), func(tx pgx.Tx) error {
		if got := showPlanMode(t, tx); got != "auto" {
			t.Errorf("Init-wrapped Tx: plan_cache_mode = %q, want auto", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The heartbeat folds the catalog, capabilities and profile updates into one statement that only writes on a change.
func TestHeartbeatBindingUpdateSemantics(t *testing.T) {
	h := newLocalHarness(t)
	state := func() (cat, caps, profile, xmin string) {
		t.Helper()
		if err := h.db.QueryRow(context.Background(), `SELECT catalog::text, capabilities::text, profile::text, xmin::text FROM cronhub.runner_bindings WHERE runner_id=$1`, h.runner).Scan(&cat, &caps, &profile, &xmin); err != nil {
			t.Fatal(err)
		}
		return
	}
	beat := func(tasks []taskRef, caps []string, profile map[string]any) {
		t.Helper()
		body := map[string]any{"tasks": tasks, "capabilities": caps}
		if profile != nil {
			body["profile"] = profile
		}
		if code, out := h.post("heartbeat", body); code != 204 {
			t.Fatalf("heartbeat: %d %v", code, out)
		}
	}
	task := []taskRef{{"demo", "1", "policy", "1"}}
	beat(task, []string{"local_schedule/1"}, map[string]any{"slots": 2})
	cat, caps, profile, x1 := state()
	if caps != pgList(floorList([]string{"local_schedule/1"})) || profile != `{"slots": 2}` || cat == "" {
		t.Fatalf("first heartbeat: %s %s %s", cat, caps, profile)
	}
	// An identical heartbeat matches no row: the binding row is not rewritten.
	beat(task, []string{"local_schedule/1"}, map[string]any{"slots": 2})
	if _, _, _, x2 := state(); x2 != x1 {
		t.Fatalf("an unchanged heartbeat rewrote the binding (xmin %s -> %s)", x1, x2)
	}
	// Each column changes on its own, the others keep what the heartbeat sent.
	beat(task, []string{"local_schedule/1"}, map[string]any{"slots": 3})
	if _, c, p, x3 := state(); c != caps || p != `{"slots": 3}` || x3 == x1 {
		t.Fatalf("profile change: %s %s %s", c, p, x3)
	}
	beat(task, nil, map[string]any{"slots": 3})
	if _, c, _, _ := state(); c != pgList(floorList(nil)) {
		t.Fatalf("capabilities reset to the floor: %s", c)
	}
	beat(nil, nil, map[string]any{"slots": 3})
	if c, _, _, _ := state(); c != "[]" {
		t.Fatalf("catalog cleared: %s", c)
	}
	// A heartbeat without a profile (lifted to an empty one by the helper) stores an empty profile.
	beat(task, []string{"local_schedule/1"}, nil)
	if c, k, p, _ := state(); p != "{}" || k != pgList(floorList([]string{"local_schedule/1"})) || c == "[]" {
		t.Fatalf("downgrade: %s %s %s", c, k, p)
	}
	// A refused heartbeat writes nothing.
	_, _, _, before := state()
	if code, _ := h.post("heartbeat", map[string]any{"tasks": task, "capabilities": []string{"BAD"}}); code != 422 {
		t.Fatalf("bad capability: %d", code)
	}
	if code, _ := h.post("heartbeat", map[string]any{"tasks": task, "profile": map[string]any{"slots": 0}}); code != 422 {
		t.Fatalf("bad profile: %d", code)
	}
	if _, _, _, after := state(); after != before {
		t.Fatal("a refused heartbeat wrote the binding")
	}
}

// pgList is the text form of a text[] of plain names.
func pgList(items []string) string { return "{" + strings.Join(items, ",") + "}" }
