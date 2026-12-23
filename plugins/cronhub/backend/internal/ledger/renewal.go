package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	// LeaseTerm is the lease a claim grants and the length a renewal restores.
	LeaseTerm = 2 * time.Minute
	// MaxAttemptCeiling is the platform cap on a revision's max_run_seconds
	// (docs/architecture/managed-scripts.md section 2.1, D1: 6 h). The schema
	// CHECK on job_revisions.max_run_seconds enforces the same bound.
	MaxAttemptCeiling = 6 * time.Hour
	// CeilingGrace is added to the run maximum to form the lease ceiling. It
	// covers the runner's own timeout kill (SIGKILL to the group plus its wait)
	// and the delivery of the timed_out result, so a run that hits its own
	// maximum ends timed_out, never unknown.
	CeilingGrace = 2 * time.Minute
	// LongRunThreshold is the largest max_run_seconds a runner without the
	// long_run/1 capability may be given (the old 1 h runner limit).
	LongRunThreshold = time.Hour
)

// ceilingSQL is the lease ceiling of one attempt: the claim instant plus the
// revision's max_run_seconds (capped at MaxAttemptCeiling) plus CeilingGrace.
const ceilingSQL = `SELECT c.occurred_at+make_interval(secs=>least(r.max_run_seconds,$2::int)+$3::int)
        FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
        JOIN cronhub.job_revisions r ON r.id=t.revision_id
        JOIN cronhub.execution_events c ON c.attempt_id=a.id AND c.status='claimed'
        WHERE a.id=$1`

// Ceiling returns the instant after which the lease of a claimed attempt can
// never be renewed: claim + min(max_run_seconds, MaxAttemptCeiling) +
// CeilingGrace (section 2.1). The server counts from the claim; the runner's
// own timer counts from the start, so the claim and start replies carry the
// remaining time to this instant (ceiling_remaining_seconds). ErrNotFound when
// the attempt has no claim.
func Ceiling(ctx context.Context, tx pgx.Tx, attempt uuid.UUID) (time.Time, error) {
	var ceiling time.Time
	err := tx.QueryRow(ctx, ceilingSQL, attempt, int(MaxAttemptCeiling/time.Second), int(CeilingGrace/time.Second)).Scan(&ceiling)
	if err != nil {
		return time.Time{}, scopedError(err)
	}
	return instant(ceiling), nil
}

var (
	// ErrLeaseLost: the attempt is not running under this lease any more
	// (unknown after expiry, finished, cancelled, or not yet started). The
	// holder must treat the attempt as lost and never revive it.
	ErrLeaseLost = errors.New("attempt lease is no longer held")
	// ErrLeaseExpired: the lease ran out before the renewal arrived. The
	// next reconciliation turns the attempt unknown; renewal cannot undo it.
	ErrLeaseExpired = errors.New("attempt lease expired before renewal")
	// ErrLeaseLimit: the attempt already holds the maximum lease.
	ErrLeaseLimit = errors.New("attempt reached its maximum duration")
	// ErrLeaseRevoked: the platform no longer allows the attempt (job paused or
	// archived, another revision published, catalog or credential changed).
	ErrLeaseRevoked = errors.New("attempt is no longer authorized to run")
	// ErrRenewalOrder: the renewal number is not the next one (a stale or
	// duplicated renewer, or a different request for a recorded number).
	ErrRenewalOrder = errors.New("renewal is out of order")
)

// Renew extends the lease of a running attempt for its owner and returns the
// lease end. The caller supplies the trusted clock and has bound the address
// to the verified caller. number is the fence: it must be one more than the
// attempt's last accepted renewal. A repeat of an accepted (source, number)
// returns the original answer without a new write, even after the attempt
// finished. Renewing too early never shortens the lease. Renewals are not
// ledger events: status and attempt version do not change.
func Renew(ctx context.Context, tx pgx.Tx, key Address, source uuid.UUID, number int, now time.Time) (time.Time, error) {
	if source == uuid.Nil || number < 1 {
		return time.Time{}, ErrInvalid
	}
	now = instant(now)
	var id uuid.UUID
	var status Status
	var lease *time.Time
	var renewals int
	err := tx.QueryRow(ctx, `SELECT a.id,a.status,a.lease_until,a.lease_renewals
        FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
        WHERE t.scope_id=$1 AND t.execution_id=$2 AND t.revision_id=$3
            AND t.runner_id=$4 AND t.id=$5 AND a.id=$6 AND t.env=$7
        FOR UPDATE OF a`, key.ScopeID, key.ExecutionID, key.RevisionID, key.RunnerID, key.TargetID, key.AttemptID, key.Environment).
		Scan(&id, &status, &lease, &renewals)
	if err != nil {
		return time.Time{}, scopedError(err)
	}
	var recorded int
	var until time.Time
	err = tx.QueryRow(ctx, `SELECT renewal_no,lease_until FROM cronhub.attempt_lease_renewals WHERE attempt_id=$1 AND source_id=$2`, id, source).
		Scan(&recorded, &until)
	if err == nil {
		if recorded != number {
			return time.Time{}, ErrRenewalOrder
		}
		return until.UTC(), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, err
	}
	if status != Running || lease == nil {
		return time.Time{}, ErrLeaseLost
	}
	current := lease.UTC()
	if !now.Before(current) {
		return time.Time{}, ErrLeaseExpired
	}
	if number != renewals+1 {
		return time.Time{}, ErrRenewalOrder
	}
	ceiling, err := Ceiling(ctx, tx, id)
	if err != nil {
		return time.Time{}, err
	}
	if !current.Before(ceiling) {
		return time.Time{}, ErrLeaseLimit
	}
	next := instant(now.Add(LeaseTerm))
	if next.After(ceiling) {
		next = ceiling
	}
	if next.Before(current) {
		next = current
	}
	if _, err = tx.Exec(ctx, `UPDATE cronhub.execution_attempts SET lease_until=$2,lease_renewals=$3 WHERE id=$1`, id, next, number); err != nil {
		return time.Time{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO cronhub.attempt_lease_renewals(attempt_id,source_id,renewal_no,lease_until,renewed_at) VALUES($1,$2,$3,$4,$5)`, id, source, number, next, now); err != nil {
		return time.Time{}, err
	}
	return next, nil
}
