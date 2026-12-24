package backend

import (
	"context"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"
)

// hostTx runs fn in a plugin transaction that calls into the host (Human.RequireInTx, Machines.RequireInTx). Those
// calls resolve the scope through this plugin's scope provider (scope.go Get), which reads through the plugin pool, so
// the call needs a second connection while the transaction holds the first. With as many concurrent transactions as
// the pool has connections, every connection is held by a transaction that waits for another one: nothing moves until
// the request deadline (found by the CH14 load run: eight concurrent runner registrations on the default pool of four
// answered 503 after 30 s, and the same shape applies to the machine routes). The gate admits at most pool-1 such
// transactions, so one connection stays free for the lookups of the admitted ones and they drain. It waits for the
// context, never forever; a wait ended by the context is a 503 (errUnavailable wrapping the context error).
//
// Residual (not closed by this gate): other plugin transactions are not routed through it and hold or wait for
// connections too (the dispatch and reconcile jobs, the incident jobs, the read routes, the log download, the log
// archive store). Together with gated transactions they can take the last connection, so a lookup can wait. The wait
// is bounded by lock_timeout and the request deadline, not by a deadlock: a stall of that length, never a hang. The
// real fix is a transaction-aware ScopeProvider in the Webkit core (the host would hand the open transaction to Get),
// which removes the second connection altogether; until then the gate is a mitigation.
//
// hostTx must not be nested: an inner call would hold a second slot (and a second connection) for one request, and
// with all slots taken by outer calls the inner ones would wait for each other.
func (p *Plugin) hostTx(ctx context.Context, fn func(pgx.Tx) error) error {
	gate := p.txGate()
	if gate != nil {
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return fmt.Errorf("%w: waiting for a transaction slot: %w", errUnavailable, ctx.Err())
		}
	}
	return withAutoPlan(p.deps.Tx).WithTx(ctx, fn)
}

type gateState struct {
	mu sync.Mutex
	ch chan struct{}
}

// sizeGate (re)builds the gate from the plugin pool the host gave this plugin: pool-1 slots (the tier default pool is
// 4, so 3 transactions at a time). Called from Init, so a re-Init with a different pool re-sizes it; transactions
// already admitted release into the gate they took. A pool below 2 cannot be gated (it cannot serve a transaction
// plus a lookup at all), so that is logged and the transactions run ungated.
func (p *Plugin) sizeGate() {
	p.gate.mu.Lock()
	defer p.gate.mu.Unlock()
	p.buildGate()
}

// buildGate requires p.gate.mu.
func (p *Plugin) buildGate() {
	p.gate.ch = nil
	if p.deps.DB == nil {
		return
	}
	max := int(p.deps.DB.Config().MaxConns)
	if max < 2 {
		if p.deps.Log != nil {
			p.deps.Log.Warn("cronhub: plugin pool too small for the host transaction gate, transactions are not gated",
				"reason", "pool_too_small", "count", max)
		}
		return
	}
	p.gate.ch = make(chan struct{}, max-1)
}

func (p *Plugin) txGate() chan struct{} {
	p.gate.mu.Lock()
	defer p.gate.mu.Unlock()
	if p.gate.ch == nil && p.deps.DB != nil && p.deps.DB.Config().MaxConns >= 2 {
		p.buildGate() // not initialized through Init (a Plugin built directly): size on first use
	}
	return p.gate.ch
}
