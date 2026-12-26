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
// already use (Plugin.Init, logstore Retention). The two are not the same instant (the logstore counts from its own
// archive timestamps, the ledger from the execution), so a log archive and its run can expire a little apart.
//
// What is deleted, child before parent (the foreign keys are not ON DELETE CASCADE): attempt_lease_renewals,
// online_claims, attempt_results, attempt_log_chunks, execution_events, execution_attempts, execution_targets,
// job_executions. Not touched: audit records (Webkit policy), log_archives (the logstore expires its own rows and
// objects; it has no foreign key to the attempt), incident_events (25 h), incidents (they keep their detail; an
// execution link in it can resolve to 404 once the execution is gone), root_first_starts (documented to outlive
// attempts, read through inner joins), mutation_receipts.
//
// Cost of a batch is the number of attempts it deletes, not the number of executions: every deleted attempt is checked
// against five child tables and every target against its attempts (measured by review: about 0.8 ms per attempt with all
// child tables filled, so 60 000 attempts of 200 fan-out executions took 40-50 s, past the 10 s statement_timeout of the plugin pool, and the same
// oldest executions would then be picked on every pass). A batch therefore stops at ledgerPruneAttempts attempts. One
// execution that alone is larger is deleted in slices of targets over several transactions: a slice removes whole
// targets with their attempts and children, so every remaining target keeps its finished attempts, the execution stays
// eligible and is never half-visible as unfinished; the execution row goes last, in an ordinary batch, once it has no
// target left.
const (
	ledgerRetention = 30 * 24 * time.Hour
	// ledgerPruneBatch is the most executions looked at per transaction; ledgerPruneAttempts the most attempts one
	// transaction deletes (about 1.7 s at the measured rate for fully filled rows; a single target with more attempts than that is not split).
	ledgerPruneBatch    = 200
	ledgerPruneAttempts = 1500
	// ledgerPruneBudget is the time one pass keeps taking batches (the same shape as the renewal sweep, not a fixed
	// count, which could fall behind: managed-scripts.md 11.3), so the drain follows the database speed. Measured on a
	// 2 CPU PostgreSQL 16 container with every child table filled per attempt (three events, a claim, a result, four log
	// chunks, two renewals; 450 000 attempts of history): about 0.9 ms per attempt, a 1 500 attempt batch takes about
	// 1.7 s (attempts 1.4 s, targets 0.25 s). A 10 s pass therefore moves about 9 000 attempts, 2.6 million a day at one
	// pass every 5 minutes, about 1.8 times the ledger growth of 1 000 runners ticking every minute (1.4 million
	// attempts a day): enough with a margin of under 2, not an order of magnitude. Leaner rows delete about three times
	// faster. The next pass is the job's next 5 minute tick, never a retry.
	ledgerPruneBudget = 10 * time.Second
)

// ledgerCursor is the position of a pass: executions at or before it were examined this pass, so executions that stay
// (an old attempt still unknown, say) are not read again by every batch of the pass. The next pass starts over.
type ledgerCursor struct {
	at time.Time
	id uuid.UUID
}

// ledgerPruneCandidatesSQL picks up to $2 executions after the cursor, oldest first, with the attempts each one holds. An
// execution is finished when every one of its targets has an attempt and every attempt has finished_at set (the schema
// ties finished_at to a terminal status: execution_attempts CHECK), and the newest finish is before the cutoff. One
// target without an attempt, or one running, queued, claimed, cancel_requested or unknown attempt, keeps the whole
// execution however old it is. An execution that is the parent of a rerun stays until the rerun is gone (the self
// reference has no cascade), so a chain is deleted child first over successive batches. FOR UPDATE SKIP LOCKED: a
// concurrent sweeper takes other executions, a rerun request that holds its parent FOR SHARE (ledger.Record) is
// skipped, and an insert that would add a target or a rerun to a locked execution waits for the commit.
const ledgerPruneCandidatesSQL = `SELECT c.id, c.created_at, (SELECT count(*) FROM cronhub.execution_targets t
   JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE t.execution_id=c.id) AS attempts
 FROM (SELECT e.id, e.created_at FROM cronhub.job_executions e
 WHERE e.created_at < $1 AND (e.created_at, e.id) > ($3::timestamptz, $4::uuid)
   AND NOT EXISTS (SELECT 1 FROM cronhub.execution_targets t LEFT JOIN cronhub.execution_attempts a ON a.target_id=t.id
                   WHERE t.execution_id=e.id AND (a.id IS NULL OR a.finished_at IS NULL OR a.finished_at >= $1))
   AND NOT EXISTS (SELECT 1 FROM cronhub.job_executions r WHERE r.job_id=e.job_id AND r.parent_id=e.id)
 ORDER BY e.created_at, e.id LIMIT $2 FOR UPDATE OF e SKIP LOCKED) c
 ORDER BY c.created_at, c.id`

// ledgerPruneSliceSQL lists the targets of one execution with their attempts, to cut a slice.
const ledgerPruneSliceSQL = `SELECT t.id, count(a.id) FROM cronhub.execution_targets t
 LEFT JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE t.execution_id=$1 GROUP BY t.id ORDER BY t.id LIMIT $2`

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

type ledgerBatch struct {
	executions int64 // executions deleted whole
	attempts   int64 // attempts deleted (whole executions and slices)
	more       bool  // the batch stopped at a limit with eligible work possibly left
	cursor     ledgerCursor
}

// deleteTargets deletes the targets with their attempts and everything under the attempts, child first.
func deleteTargets(ctx context.Context, tx pgx.Tx, targets []uuid.UUID) (int64, error) {
	if len(targets) == 0 {
		return 0, nil
	}
	rows, err := tx.Query(ctx, `SELECT id FROM cronhub.execution_attempts WHERE target_id = ANY($1)`, targets)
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
	_, err = tx.Exec(ctx, `DELETE FROM cronhub.execution_targets WHERE id = ANY($1)`, targets)
	return int64(len(attempts)), err
}

// pruneLedgerBatch runs one batch in the given transaction: whole executions up to maxAttempts attempts in total (the
// first one is always taken, even when it is larger), or, when the first one alone is larger, one slice of its targets.
func pruneLedgerBatch(ctx context.Context, tx pgx.Tx, cutoff time.Time, cur ledgerCursor, batch, maxAttempts int) (ledgerBatch, error) {
	out := ledgerBatch{cursor: cur}
	rows, err := tx.Query(ctx, ledgerPruneCandidatesSQL, cutoff, batch, cur.at, cur.id)
	if err != nil {
		return out, err
	}
	type candidate struct {
		id       uuid.UUID
		at       time.Time
		attempts int
	}
	var cands []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.at, &c.attempts); err != nil {
			rows.Close()
			return out, err
		}
		cands = append(cands, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(cands) == 0 {
		return out, err
	}
	out.more = len(cands) == batch
	if cands[0].attempts > maxAttempts {
		// Oversize: cut a slice of targets, leave the execution (and the cursor) where they are.
		rows, err := tx.Query(ctx, ledgerPruneSliceSQL, cands[0].id, maxAttempts)
		if err != nil {
			return out, err
		}
		var targets []uuid.UUID
		for sum := 0; rows.Next() && (sum < maxAttempts || len(targets) == 0); {
			var id uuid.UUID
			var n int
			if err := rows.Scan(&id, &n); err != nil {
				rows.Close()
				return out, err
			}
			targets = append(targets, id)
			sum += n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return out, err
		}
		out.attempts, err = deleteTargets(ctx, tx, targets)
		out.more = true
		return out, err
	}
	var take []uuid.UUID
	sum := 0
	for _, c := range cands {
		if sum+c.attempts > maxAttempts {
			out.more = true
			break
		}
		sum += c.attempts
		take = append(take, c.id)
		out.cursor = ledgerCursor{at: c.at, id: c.id}
	}
	rows, err = tx.Query(ctx, `SELECT id FROM cronhub.execution_targets WHERE execution_id = ANY($1)`, take)
	if err != nil {
		return out, err
	}
	targets, err := collectUUIDs(rows)
	if err != nil {
		return out, err
	}
	if out.attempts, err = deleteTargets(ctx, tx, targets); err != nil {
		return out, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM cronhub.job_executions WHERE id = ANY($1)`, take)
	out.executions = tag.RowsAffected()
	return out, err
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

// pruneLedger deletes batches of expired executions, each in its own short transaction, until a batch finds nothing more
// to do or the time budget is used (the rest waits for the next scheduled pass). At least one batch runs. clock is the
// injected clock in tests. It returns the executions deleted and whether work may be left.
func pruneLedger(ctx context.Context, txs module.TxRunner, clock func() time.Time, batch, maxAttempts int, budget time.Duration) (int64, bool, error) {
	start := clock()
	cutoff := start.Add(-ledgerRetention)
	var total int64
	var cur ledgerCursor
	for {
		var b ledgerBatch
		err := txs.WithTx(ctx, func(tx pgx.Tx) (err error) {
			b, err = pruneLedgerBatch(ctx, tx, cutoff, cur, batch, maxAttempts)
			return err
		})
		if err != nil {
			return total, false, err
		}
		total += b.executions
		cur = b.cursor
		if !b.more {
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
