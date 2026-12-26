package backend

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

// Execution ledger retention (README, Data retention). Finished executions older than ledgerRetention are deleted with
// everything that hangs off them, by the cronhub.archive_reconcile obligation job (every 5 minutes, one run at a time
// across replicas by the job lease). The period is fixed (owner decision 2026-12-26) and is the one the log archives
// already use (Plugin.Init, logstore Retention), so a run and its output expire together.
//
// What is deleted, per batch of executions and in one short transaction, child before parent (the foreign keys are not
// ON DELETE CASCADE): attempt_lease_renewals, online_claims, attempt_results, attempt_log_chunks, execution_events,
// execution_attempts, execution_targets, job_executions. Not touched: audit records (Webkit policy), log_archives (the
// logstore expires its own rows and objects; it has no foreign key to the attempt), incident_events (25 h), incidents
// (they keep their detail; an execution link in it can resolve to 404 once the execution is gone), root_first_starts
// (documented to outlive attempts, read through inner joins), mutation_receipts.
const (
	ledgerRetention = 30 * 24 * time.Hour
	// ledgerPruneBatch executions per transaction: about 200 x (targets x attempts x events) rows, a few thousand
	// deletes, tens of milliseconds, so row locks are short and the claim path (which touches unfinished attempts only)
	// never meets them.
	ledgerPruneBatch = 200
	// ledgerPruneBudget bounds one pass; the next pass is the job's next 5 minute tick, not a retry. Batches stop at a
	// short batch, at the budget or at ledgerPruneMaxBatches.
	ledgerPruneBudget     = 2 * time.Second
	ledgerPruneMaxBatches = 25
)

// ledgerPruneCandidatesSQL picks one batch, oldest first. An execution is finished when every one of its targets has
// an attempt and every attempt has finished_at set (the schema ties finished_at to a terminal status: execution_attempts
// CHECK), and the newest finish is before the cutoff. One target without an attempt, or one running, queued, claimed,
// cancel_requested or unknown attempt, keeps the whole execution however old it is. An execution that is the parent of
// a rerun stays until the rerun is gone (the self reference has no cascade), so a chain is deleted child first over
// successive batches. FOR UPDATE SKIP LOCKED: a concurrent sweeper takes other executions, and an insert that would add
// a target or a rerun to a locked execution waits for the commit (and then fails its foreign key, which cannot happen
// for a finished execution).
const ledgerPruneCandidatesSQL = `SELECT e.id FROM cronhub.job_executions e
 WHERE e.created_at < $1
   AND NOT EXISTS (SELECT 1 FROM cronhub.execution_targets t LEFT JOIN cronhub.execution_attempts a ON a.target_id=t.id
                   WHERE t.execution_id=e.id AND (a.id IS NULL OR a.finished_at IS NULL OR a.finished_at >= $1))
   AND NOT EXISTS (SELECT 1 FROM cronhub.job_executions c WHERE c.job_id=e.job_id AND c.parent_id=e.id)
 ORDER BY e.created_at, e.id LIMIT $2 FOR UPDATE OF e SKIP LOCKED`

const ledgerPruneAttemptsSQL = `SELECT a.id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 WHERE t.execution_id = ANY($1)`

// ledgerPruneChildSQL are the tables keyed on an attempt, deleted before the attempts. Fixed text, table names are
// not user input.
var ledgerPruneChildSQL = []string{
	`DELETE FROM cronhub.attempt_lease_renewals WHERE attempt_id = ANY($1)`,
	`DELETE FROM cronhub.online_claims WHERE attempt_id = ANY($1)`,
	`DELETE FROM cronhub.attempt_results WHERE attempt_id = ANY($1)`,
	`DELETE FROM cronhub.attempt_log_chunks WHERE attempt_id = ANY($1)`,
	`DELETE FROM cronhub.execution_events WHERE attempt_id = ANY($1)`,
	`DELETE FROM cronhub.execution_attempts WHERE id = ANY($1)`,
}

// pruneLedgerBatch deletes one batch in the given transaction and returns the executions removed.
func pruneLedgerBatch(ctx context.Context, tx pgx.Tx, cutoff time.Time, batch int) (int64, error) {
	rows, err := tx.Query(ctx, ledgerPruneCandidatesSQL, cutoff, batch)
	if err != nil {
		return 0, err
	}
	execs, err := collectUUIDs(rows)
	if err != nil || len(execs) == 0 {
		return 0, err
	}
	rows, err = tx.Query(ctx, ledgerPruneAttemptsSQL, execs)
	if err != nil {
		return 0, err
	}
	attempts, err := collectUUIDs(rows)
	if err != nil {
		return 0, err
	}
	if len(attempts) > 0 {
		for _, q := range ledgerPruneChildSQL {
			if _, err := tx.Exec(ctx, q, attempts); err != nil {
				return 0, err
			}
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM cronhub.execution_targets WHERE execution_id = ANY($1)`, execs); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM cronhub.job_executions WHERE id = ANY($1)`, execs)
	return tag.RowsAffected(), err
}

func collectUUIDs(rows pgx.Rows) ([]uuid.UUID, error) {
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// pruneLedger deletes batches of expired executions, each in its own short transaction, until a batch comes back short,
// the time budget is used or the batch cap is reached (the rest waits for the next scheduled pass). At least one batch
// runs. clock is the injected clock in tests. It returns the executions deleted and whether work may be left.
func pruneLedger(ctx context.Context, txs module.TxRunner, clock func() time.Time, batch int, budget time.Duration, maxBatches int) (int64, bool, error) {
	start := clock()
	cutoff := start.Add(-ledgerRetention)
	var total int64
	for i := 1; ; i++ {
		var n int64
		err := txs.WithTx(ctx, func(tx pgx.Tx) (err error) {
			n, err = pruneLedgerBatch(ctx, tx, cutoff, batch)
			return err
		})
		if err != nil {
			return total, false, err
		}
		total += n
		if n < int64(batch) {
			return total, false, nil
		}
		if i >= maxBatches || clock().Sub(start) >= budget {
			return total, true, nil
		}
		if err := ctx.Err(); err != nil {
			return total, false, err
		}
	}
}
