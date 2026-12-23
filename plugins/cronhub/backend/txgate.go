package backend

import (
	"context"
	"sync"

	"github.com/jackc/pgx/v5"
)

// hostTx runs fn in a plugin transaction that calls into the host (Human.RequireInTx, Machines.RequireInTx). Those
// calls resolve the scope through this plugin's scope provider (scope.go Get), which reads through the plugin pool, so
// the call needs a second connection while the transaction holds the first. With as many concurrent transactions as
// the pool has connections, every connection is held by a transaction that waits for another one: nothing moves until
// the request deadline (found by the CH14 load run: eight concurrent runner registrations on the default pool of four
// answered 503 after 30 s, and the same shape applies to the machine routes). The gate keeps one connection free, so a
// lookup always finds one and the transactions drain. It waits for the context, never forever.
func (p *Plugin) hostTx(ctx context.Context, fn func(pgx.Tx) error) error {
	gate := p.txGate()
	if gate != nil {
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return p.deps.Tx.WithTx(ctx, fn)
}

type gateState struct {
	once sync.Once
	ch   chan struct{}
}

// txGate is sized from the plugin pool the host gave this plugin (the tier default is 4, so 3 transactions at a time).
func (p *Plugin) txGate() chan struct{} {
	p.gate.once.Do(func() {
		if p.deps.DB == nil {
			return
		}
		if n := int(p.deps.DB.Config().MaxConns) - 1; n >= 1 {
			p.gate.ch = make(chan struct{}, n)
		}
	})
	return p.gate.ch
}
