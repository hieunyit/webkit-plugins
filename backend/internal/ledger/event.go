package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Address is matched against stored snapshots before looking up a replay.
// The trusted adapter must bind these fields to the verified caller.
type Address struct {
	ScopeID, ExecutionID, RevisionID, RunnerID, TargetID, AttemptID uuid.UUID
	Environment                                                     string
}

// Ingest returns true only for a newly recorded transition. Use that signal
// for transactional audit/notification writes. Unknown is reserved for the
// trusted lease observer. A replay never repeats side effects.
func Ingest(ctx context.Context, tx pgx.Tx, key Address, event Event, now time.Time) (bool, error) {
	var a Attempt
	var lease, started, finished *time.Time
	var job uuid.UUID
	err := tx.QueryRow(ctx, `SELECT e.job_id,a.id,a.attempt_no,a.version,a.status,a.lease_until,a.started_at,a.finished_at
        FROM cronhub.execution_attempts a
        JOIN cronhub.execution_targets t ON t.id=a.target_id
        JOIN cronhub.job_executions e ON e.id=t.execution_id
        WHERE t.scope_id=$1 AND t.execution_id=$2 AND t.revision_id=$3
            AND t.runner_id=$4 AND t.id=$5 AND a.id=$6 AND t.env=$7
        FOR UPDATE OF a`, key.ScopeID, key.ExecutionID, key.RevisionID, key.RunnerID, key.TargetID, key.AttemptID, key.Environment).
		Scan(&job, &a.ID, &a.Number, &a.Version, &a.Status, &lease, &started, &finished)
	if err != nil {
		return false, scopedError(err)
	}
	if lease != nil {
		a.LeaseUntil = lease.UTC()
	}
	if started != nil {
		a.StartedAt = started.UTC()
	}
	if finished != nil {
		a.FinishedAt = finished.UTC()
	}

	var same bool
	err = tx.QueryRow(ctx, `SELECT status=$3 AND occurred_at=$4 AND lease_until IS NOT DISTINCT FROM $5
        FROM cronhub.execution_events WHERE attempt_id=$1 AND source_id=$2`, a.ID, event.SourceID, event.Status,
		instant(event.At), nullableTime(event.LeaseUntil)).Scan(&same)
	if err == nil {
		if !same {
			return false, ErrConflict
		}
		return false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	next, err := a.Apply(event, now)
	if err != nil {
		return false, err
	}
	if event.Status == Claimed {
		// Serialize competing claims across executions for this job.
		if _, err = tx.Exec(ctx, `SELECT FROM cronhub.jobs WHERE id=$1 FOR UPDATE`, job); err != nil {
			return false, err
		}
		var busy bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (
            SELECT FROM cronhub.job_executions e JOIN cronhub.execution_targets t ON t.execution_id=e.id
            JOIN cronhub.execution_attempts a ON a.target_id=t.id
            WHERE e.job_id=$1 AND t.runner_id=$2 AND a.lease_until IS NOT NULL
        )`, job, key.RunnerID).Scan(&busy)
		if err != nil {
			return false, err
		}
		if busy {
			return false, ErrConflict
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO cronhub.execution_events
        (attempt_id,source_id,version,status,occurred_at,lease_until,received_at)
        VALUES($1,$2,$3,$4,$5,$6,$7)`, a.ID, event.SourceID, next.Version, event.Status,
		instant(event.At), nullableTime(event.LeaseUntil), now.UTC())
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE cronhub.execution_attempts SET status=$2,version=$3,
        lease_until=$4,started_at=$5,finished_at=$6 WHERE id=$1`, a.ID, next.Status, next.Version,
		nullableTime(next.LeaseUntil), nullableTime(next.StartedAt), nullableTime(next.FinishedAt))
	return err == nil, err
}

// SummaryFor ignores superseded attempts even if evidence for an older
// attempt arrives last.
func SummaryFor(ctx context.Context, tx pgx.Tx, scope, execution uuid.UUID) (Summary, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON(t.id) a.status
        FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id
        WHERE t.scope_id=$1 AND t.execution_id=$2 ORDER BY t.id,a.attempt_no DESC`, scope, execution)
	if err != nil {
		return Summary{}, err
	}
	latest, err := pgx.CollectRows(rows, pgx.RowTo[Status])
	if err != nil {
		return Summary{}, err
	}
	if len(latest) == 0 {
		return Summary{}, ErrNotFound
	}
	return Summarize(latest)
}
