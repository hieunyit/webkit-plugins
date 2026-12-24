package backend

import (
	"context"

	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// autoPlanTx wraps a module.TxRunner so every transaction starts with `SET LOCAL plan_cache_mode = auto`.
//
// The Webkit pools set plan_cache_mode=force_custom_plan as a startup parameter on every connection (platform/db, G6,
// meant for the core's catch-all list filters), so every statement of this plugin, and every statement inside the
// plpgsql functions it calls (core_api.machine_require), is planned again on each execution. The DB profile of
// 2026-12-24 measured 74 % of statement time as planning; the claim query alone costs ~28 ms of planning per call
// against ~0.05 ms with a reused generic plan. The plugin's statements have fixed shapes (no unanchored catch-all filters: every one is keyed by an id), so
// the server default (auto) is right for them. SET LOCAL is transaction-scoped: it ends with the commit or rollback,
// never leaks into the pooled connection, and plan_cache_mode is an ordinary user-settable GUC (no privilege needed,
// not on the plugin SQL guard's deny list). Statements outside a transaction (pool.Query/Exec) keep the pool default.
type autoPlanTx struct{ inner module.TxRunner }

func (a autoPlanTx) WithTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return a.inner.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL plan_cache_mode = auto"); err != nil {
			return err
		}
		return fn(tx)
	})
}

// withAutoPlan wraps r once (an already wrapped runner is returned unchanged, so Init and hostTx do not double up).
func withAutoPlan(r module.TxRunner) module.TxRunner {
	if r == nil {
		return nil
	}
	if _, ok := r.(autoPlanTx); ok {
		return r
	}
	return autoPlanTx{r}
}
