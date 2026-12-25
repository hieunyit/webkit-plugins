package backend

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func gatePool(t *testing.T, dsn string, maxConns int32) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = maxConns
	db, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

// The host resolves the scope through the plugin's own pool while the plugin's transaction holds a connection (see
// txgate.go). hostTx must let any number of concurrent callers finish on a small pool; a plain WithTx must not (that
// is the precondition the gate exists for, proven here so the test cannot pass vacuously). No timing: the ungated half
// is held at a barrier until every connection is provably taken.
func TestHostTxDoesNotDeadlockOnASmallPool(t *testing.T) {
	const conns = 3
	db := gatePool(t, testdb.Reset(t), conns)
	p := &Plugin{}
	p.deps.DB = db
	p.deps.Tx = testControlTx{db}

	// Ungated: conns transactions each hold one connection and wait at the barrier, so the pool is exhausted and the
	// nested read (what the host does inside RequireInTx) has no connection to take.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var inTx, done sync.WaitGroup
	inTx.Add(conns)
	errs := make(chan error, conns)
	for i := 0; i < conns; i++ {
		done.Add(1)
		go func() {
			defer done.Done()
			errs <- p.deps.Tx.WithTx(ctx, func(pgx.Tx) error {
				inTx.Done()
				<-ctx.Done() // the nested read below would block here; the barrier is released by cancel
				var one int
				return db.QueryRow(ctx, `SELECT 1`).Scan(&one)
			})
		}()
	}
	inTx.Wait()
	if got := db.Stat().AcquiredConns(); got != conns {
		t.Fatalf("acquired connections = %d, want %d: the precondition of the gate is gone, re-check txgate.go", got, conns)
	}
	cancel()
	done.Wait()
	close(errs)
	for err := range errs {
		if err == nil {
			t.Fatal("an ungated transaction completed its nested read on an exhausted pool")
		}
	}

	// Gated: many more callers than connections all finish, and never more than pool-1 are inside at once.
	const workers = 12
	var inside, peak atomic.Int32
	var wg sync.WaitGroup
	gerrs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gerrs <- p.hostTx(t.Context(), func(pgx.Tx) error {
				n := inside.Add(1)
				defer inside.Add(-1)
				for {
					old := peak.Load()
					if n <= old || peak.CompareAndSwap(old, n) {
						break
					}
				}
				var one int
				return db.QueryRow(t.Context(), `SELECT 1`).Scan(&one)
			})
		}()
	}
	wg.Wait()
	close(gerrs)
	for err := range gerrs {
		if err != nil {
			t.Fatalf("a gated transaction failed on a pool of %d: %v", conns, err)
		}
	}
	if got := peak.Load(); got > conns-1 {
		t.Fatalf("%d gated transactions ran at once, want at most pool - 1 = %d", got, conns-1)
	}
	if n := cap(p.txGate()); n != conns-1 {
		t.Fatalf("gate capacity = %d, want pool size - 1 = %d", n, conns-1)
	}
}

// A caller whose context ends while it waits for a slot gets a 503 (errUnavailable wrapping the context error), not a 500.
func TestHostTxGateWaitEndedByContextIsUnavailable(t *testing.T) {
	db := gatePool(t, testdb.Reset(t), 2)
	p := &Plugin{}
	p.deps.DB = db
	p.deps.Tx = testControlTx{db}
	hold := make(chan struct{})
	started := make(chan struct{})
	finished := make(chan struct{})
	t.Cleanup(func() { close(hold); <-finished })
	go func() {
		defer close(finished)
		_ = p.hostTx(context.Background(), func(pgx.Tx) error { close(started); <-hold; return nil })
	}()
	<-started // the only slot is taken

	for name, mk := range map[string]func() (context.Context, context.CancelFunc){
		"canceled": func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx, func() {}
		},
		"deadline": func() (context.Context, context.CancelFunc) {
			return context.WithDeadline(context.Background(), time.Unix(1, 0))
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := mk()
			defer cancel()
			err := p.hostTx(ctx, func(pgx.Tx) error { return nil })
			if !errors.Is(err, errUnavailable) || !errors.Is(err, ctx.Err()) {
				t.Fatalf("gated caller returned %v, want errUnavailable wrapping %v", err, ctx.Err())
			}
			rec := httptest.NewRecorder()
			controlError(rec, httptest.NewRequest(http.MethodGet, "/", nil), err)
			decodeProblem(t, rec, http.StatusServiceUnavailable, "unavailable")
		})
	}
}

// The gate is sized in Init from the pool the host gives the plugin, and re-sized by a re-Init.
func TestInitSizesTheGateFromThePool(t *testing.T) {
	dsn := testdb.Reset(t)
	p := &Plugin{}
	for _, tc := range []struct {
		conns int32
		want  int
	}{{4, 3}, {6, 5}, {2, 1}} {
		db := gatePool(t, dsn, tc.conns)
		if err := p.Init(t.Context(), module.Deps{DB: db}); err != nil {
			t.Fatal(err)
		}
		if got := cap(p.txGate()); got != tc.want {
			t.Fatalf("pool %d: gate capacity = %d, want %d", tc.conns, got, tc.want)
		}
	}
}

// A pool below two connections cannot be gated: Init warns with allowlisted keys only and transactions run ungated.
func TestInitWarnsOnAPoolTooSmallToGate(t *testing.T) {
	db := gatePool(t, testdb.Reset(t), 1)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	p := &Plugin{}
	if err := p.Init(t.Context(), module.Deps{DB: db, Log: log}); err != nil {
		t.Fatal(err)
	}
	if p.txGate() != nil {
		t.Fatal("a pool of 1 must not get a gate")
	}
	out := buf.String()
	if !strings.Contains(out, "level=WARN") || !strings.Contains(out, "reason=pool_too_small") || !strings.Contains(out, "count=1") {
		t.Fatalf("no warning with the expected keys: %q", out)
	}
	for _, f := range strings.Fields(out) {
		if k, _, ok := strings.Cut(f, "="); ok && k != "time" && k != "level" && k != "msg" && k != "reason" && k != "count" {
			t.Fatalf("unexpected log key %q in %q", k, out)
		}
	}
}

// E1 (CH14): the manifest declares the plugin pool, and the gate admits pool-1 transactions of it. 8 is also the default
// ceiling plugins.max_db_pool of Webkit, so the declared value is the effective one without a core change. Changing it
// changes the approval hash (limits are part of it): the operator must approve again, see README.md.
func TestManifestDeclaresDBPool8(t *testing.T) {
	manifest, err := module.ParseManifest((&Plugin{}).Manifest())
	if err != nil {
		t.Fatal(err)
	}
	if got := manifest.Limits.DBPool; got != 8 {
		t.Fatalf("limits.db_pool = %d, want 8 (7 gate slots per replica, 16 connections for two replicas)", got)
	}
	if got := manifest.Limits.Concurrency; got != 0 {
		t.Logf("limits.concurrency = %d (E2 only after a measured need)", got)
	}
}

func TestGateAdmitsPoolMinusOneOfTheDeclaredPool(t *testing.T) {
	manifest, err := module.ParseManifest((&Plugin{}).Manifest())
	if err != nil {
		t.Fatal(err)
	}
	pool := int32(manifest.Limits.DBPool)
	db := gatePool(t, testdb.Reset(t), pool)
	p := &Plugin{}
	p.deps.DB = db
	p.deps.Tx = testControlTx{db}
	if got, want := cap(p.txGate()), int(pool)-1; got != want || got != 7 {
		t.Fatalf("gate capacity = %d, want pool-1 = %d (7)", got, want)
	}
}
