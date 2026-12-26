package backend

import (
	"context"
	"errors"
	"time"

	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// Lease renewal ledger retention (docs/architecture/managed-scripts.md 2.5). One attempt_lease_renewals row is written
// per renewal, about every 40 s, so a 6 h run leaves about 540 rows. The replay of a renewal only matters while the
// attempt runs: once it finished, a stale renewer gets lease_lost whatever the ledger holds. So the rows of attempts
// that finished more than renewalRetention ago are deleted by the cronhub.archive_reconcile obligation job.
const (
	renewalRetention   = 24 * time.Hour
	renewalSweepBatch  = 1000
	renewalSweepBudget = 2 * time.Second
)

// renewalSweepSQL deletes one batch. It walks attempt_lease_renewals by renewed_at (index 00020): a renewal is always
// earlier than the finish of its attempt, so every row of an attempt finished before the cutoff is older than the
// cutoff too, and the scan never reaches the rows of the runs in flight. An unknown attempt has no finished_at and
// keeps its rows until it is resolved. SKIP LOCKED leaves rows a renewal is writing (or a concurrent sweep holds).
const renewalSweepSQL = `WITH doomed AS (
 SELECT r.attempt_id,r.source_id FROM cronhub.attempt_lease_renewals r JOIN cronhub.execution_attempts a ON a.id=r.attempt_id
 WHERE r.renewed_at<$1 AND a.finished_at<$1
 ORDER BY r.renewed_at LIMIT $2 FOR UPDATE OF r SKIP LOCKED)
DELETE FROM cronhub.attempt_lease_renewals r USING doomed d WHERE r.attempt_id=d.attempt_id AND r.source_id=d.source_id`

// sweepRenewals deletes batches of expired renewal rows, each in its own short transaction, until a batch comes back
// short or the time budget is used up (not a fixed row count, which could fall behind under long-run load: section
// 11.3). At least one batch runs per pass. clock is the injected clock in tests. It returns the rows deleted and
// whether the pass stopped at its budget with work possibly left.
func sweepRenewals(ctx context.Context, txs module.TxRunner, clock func() time.Time, batch int, budget time.Duration) (int64, bool, error) {
	start := clock()
	cutoff := start.Add(-renewalRetention)
	var total int64
	for {
		var n int64
		err := txs.WithTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, renewalSweepSQL, cutoff, batch)
			n = tag.RowsAffected()
			return err
		})
		if err != nil {
			return total, false, err
		}
		total += n
		if n < int64(batch) {
			return total, false, nil
		}
		if clock().Sub(start) >= budget {
			return total, true, nil
		}
		if err := ctx.Err(); err != nil {
			return total, false, err
		}
	}
}

// archiveReconcile is the cronhub.archive_reconcile obligation job: the renewal sweep (control plane, always) and the
// ledger retention (finished executions older than 30 days, ledger_retention.go) and the log archive reconciliation (only with archive storage).
func (p *Plugin) archiveReconcile(ctx context.Context, _ module.Job) error {
	// The two halves are independent: a failure of one never skips the other, and both errors are returned.
	var sweepErr, pruneErr, archiveErr error
	if p.deps.Tx != nil {
		var deleted int64
		var more bool
		deleted, more, sweepErr = sweepRenewals(ctx, p.deps.Tx, p.now, renewalSweepBatch, renewalSweepBudget)
		if sweepErr == nil && more && p.deps.Log != nil {
			p.deps.Log.Info("cronhub: lease renewal sweep stopped at its time budget, it continues next pass", "count", deleted)
		}
	}
	if p.deps.Tx != nil {
		var deleted int64
		var more bool
		deleted, more, pruneErr = pruneLedger(ctx, p.deps.Tx, p.now, ledgerPruneBatch, ledgerPruneBudget, ledgerPruneMaxBatches)
		if deleted > 0 && p.deps.Log != nil {
			p.deps.Log.Info("cronhub: ledger retention removed finished executions older than 30 days", "count", deleted)
		}
		if pruneErr == nil && more && p.deps.Log != nil {
			p.deps.Log.Info("cronhub: ledger retention stopped at its batch limit, it continues next pass", "reason", "batch_limit")
		}
	}
	if p.archive != nil {
		archiveErr = p.archive.Reconcile(ctx, 100)
	}
	return errors.Join(sweepErr, pruneErr, archiveErr)
}
