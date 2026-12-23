package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// mirrorFinishedSQL copies one finished attempt into the incident state tables (CH14 F7). A success moves the last
// success of its (job, runner) forward (never back) and removes the events it ends: a failure older than the last
// success can never count again, because the last success only moves forward. A failing attempt becomes an
// incident_events row unless a success at or after it already exists. So incident_events holds exactly the failures
// that can still open or feed an incident, which is what keeps the pass small however many attempts finished. The
// statement is idempotent: a replay, or the reconciliation of the incident pass, lands on the same rows.
const mirrorFinishedSQL = `
WITH a AS (
  SELECT a.id, a.status, a.finished_at, t.scope_id, t.env, t.job_id, t.runner_id, t.execution_id, t.runner_name
  FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
  WHERE a.id=$1 AND a.finished_at IS NOT NULL
), won AS (
  INSERT INTO cronhub.incident_pair_state AS p (job_id, runner_id, last_success_at)
  SELECT job_id, runner_id, finished_at FROM a WHERE status='succeeded'
  ON CONFLICT (job_id, runner_id) DO UPDATE SET last_success_at=greatest(p.last_success_at, excluded.last_success_at)
  RETURNING job_id, runner_id, last_success_at
), ended AS (
  DELETE FROM cronhub.incident_events e USING won
  WHERE e.job_id=won.job_id AND e.runner_id=won.runner_id AND e.finished_at <= won.last_success_at
  RETURNING 1
)
INSERT INTO cronhub.incident_events AS e (attempt_id, scope_id, env, job_id, runner_id, kind, execution_id, runner_name, finished_at)
SELECT id, scope_id, env, job_id, runner_id, CASE WHEN status='missed' THEN 'tick_missed' ELSE 'attempt_failed' END,
       execution_id, runner_name, finished_at
FROM a WHERE status IN ('failed','timed_out','missed')
  AND NOT EXISTS (SELECT FROM cronhub.incident_pair_state p WHERE p.job_id=a.job_id AND p.runner_id=a.runner_id AND p.last_success_at >= a.finished_at)
ON CONFLICT (attempt_id) DO UPDATE SET kind=excluded.kind, finished_at=excluded.finished_at`

// MirrorFinished records a finished attempt for the incident derivation. Call it in the transaction that set
// finished_at, after the attempt row is updated: the state then commits with the attempt, so the derivation never sees
// one without the other. An attempt that is not finished, or whose status is neither a failure nor a success, writes
// nothing.
func MirrorFinished(ctx context.Context, tx pgx.Tx, attempt uuid.UUID) error {
	_, err := tx.Exec(ctx, mirrorFinishedSQL, attempt)
	return err
}
