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
	// MaxAttemptDuration bounds claim-to-finish for one attempt (an operating
	// limit, plugin-cronhub.md section 5 pilot stop criteria: no unbounded
	// work). A renewal never extends a lease beyond claim time plus this value.
	MaxAttemptDuration = time.Hour
)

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
	var claimed time.Time
	if err = tx.QueryRow(ctx, `SELECT occurred_at FROM cronhub.execution_events WHERE attempt_id=$1 AND status='claimed'`, id).Scan(&claimed); err != nil {
		return time.Time{}, err
	}
	ceiling := instant(claimed).Add(MaxAttemptDuration)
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
