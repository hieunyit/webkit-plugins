package backend

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The host resolves the scope through the plugin's own pool while the plugin's transaction holds a connection (see
// txgate.go). hostTx must let any number of concurrent callers finish on a small pool; a plain WithTx must not (that
// is the precondition the gate exists for, proven here so the test cannot pass vacuously).
func TestHostTxDoesNotDeadlockOnASmallPool(t *testing.T) {
	dsn := testdb.Reset(t)
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 3
	db, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p := &Plugin{}
	p.deps.DB = db
	p.deps.Tx = testControlTx{db}

	// What the host does inside RequireInTx: one more read through the same pool.
	nested := func(ctx context.Context) func(pgx.Tx) error {
		return func(pgx.Tx) error {
			var one int
			return db.QueryRow(ctx, `SELECT 1`).Scan(&one)
		}
	}
	run := func(call func(ctx context.Context, fn func(pgx.Tx) error) error, workers int, limit time.Duration) (failed int) {
		var wg sync.WaitGroup
		var mu sync.Mutex
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(context.Background(), limit)
				defer cancel()
				if err := call(ctx, nested(ctx)); err != nil {
					mu.Lock()
					failed++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		return failed
	}

	if got := run(p.deps.Tx.WithTx, 12, time.Second); got == 0 {
		t.Fatal("a plain transaction with a nested pool read did not stall: the precondition of the gate is gone, re-check txgate.go")
	}
	if got := run(p.hostTx, 12, 20*time.Second); got != 0 {
		t.Fatalf("%d of 12 gated transactions failed on a pool of 3", got)
	}
	if n := cap(p.txGate()); n != 2 {
		t.Fatalf("gate capacity = %d, want pool size - 1 = 2", n)
	}
}

func TestHostTxWaitsForTheContextNotForever(t *testing.T) {
	dsn := testdb.Reset(t)
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 2
	db, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p := &Plugin{}
	p.deps.DB = db
	p.deps.Tx = testControlTx{db}
	hold := make(chan struct{})
	started := make(chan struct{})
	go func() {
		_ = p.hostTx(context.Background(), func(pgx.Tx) error { close(started); <-hold; return nil })
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := p.hostTx(ctx, func(pgx.Tx) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("gated caller returned %v, want the context deadline", err)
	}
	close(hold)
}
