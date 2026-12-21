// Package ledger records simulated executions. The caller supplies a trusted
// clock, authorized scope and a READ COMMITTED transaction. Roll back on error.
// No operation dispatches work or creates a retry automatically.
package ledger

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrInvalid    = errors.New("invalid execution ledger input")
	ErrNotFound   = errors.New("execution ledger record not found in scope")
	ErrConflict   = errors.New("conflicting execution evidence, reconciliation required")
	ErrTransition = errors.New("illegal attempt transition")
	ErrOwner      = errors.New("schedule owner not confirmed")
)

type Status string

const (
	Queued             Status = "queued"
	Claimed            Status = "claimed"
	Running            Status = "running"
	CancelRequested    Status = "cancel_requested"
	Unknown            Status = "unknown"
	Succeeded          Status = "succeeded"
	Failed             Status = "failed"
	TimedOut           Status = "timed_out"
	Cancelled          Status = "cancelled"
	PolicyDenied       Status = "policy_denied"
	Missed             Status = "missed"
	SkippedMaintenance Status = "skipped_maintenance"
	SkippedOverlap     Status = "skipped_overlap"
)

// Event is the entire replay payload. The lease is supplied only on claim.
type Event struct {
	SourceID   uuid.UUID
	Status     Status
	At         time.Time
	LeaseUntil time.Time
}

type Attempt struct {
	ID                                           uuid.UUID
	Number                                       int32
	Version                                      int64
	Status                                       Status
	ClaimedAt, LeaseUntil, StartedAt, FinishedAt time.Time
}

// Match PostgreSQL's timestamptz precision before comparisons, including
// replay after a process restart.
func instant(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

func (a Attempt) Apply(e Event, now time.Time) (Attempt, error) {
	e.At, e.LeaseUntil, now = instant(e.At), instant(e.LeaseUntil), instant(now)
	if e.SourceID == uuid.Nil || e.At.IsZero() || now.IsZero() || (e.Status == Claimed) != !e.LeaseUntil.IsZero() {
		return a, ErrInvalid
	}
	// Arrival order can differ from event order. In particular a final
	// result can predate an Unknown observation, but never the work itself.
	if e.At.After(now) || e.At.Before(a.ClaimedAt) || e.At.Before(a.StartedAt) {
		return a, ErrTransition
	}
	switch e.Status {
	case Claimed:
		if a.Status != Queued || !e.LeaseUntil.After(e.At) {
			return a, ErrTransition
		}
		a.ClaimedAt, a.LeaseUntil = e.At, e.LeaseUntil
	case Running:
		if a.Status != Claimed || a.ClaimedAt.IsZero() || !e.At.Before(a.LeaseUntil) {
			return a, ErrTransition
		}
		a.StartedAt = e.At
	case CancelRequested:
		if a.Status != Running || a.StartedAt.IsZero() {
			return a, ErrTransition
		}
	case Unknown:
		// Only the central observer can report lease expiry. No proof
		// that the process stopped, even when cancellation was requested.
		if (a.Status != Claimed && a.Status != Running && a.Status != CancelRequested) ||
			e.At.Before(a.LeaseUntil) {
			return a, ErrTransition
		}
	case SkippedMaintenance, SkippedOverlap, Missed:
		if a.Status != Queued {
			return a, ErrTransition
		}
	case PolicyDenied:
		if a.Status != Queued && a.Status != Claimed && !(a.Status == Unknown && a.StartedAt.IsZero()) {
			return a, ErrTransition
		}
	case Succeeded, Failed, TimedOut, Cancelled:
		if e.Status != Cancelled && a.StartedAt.IsZero() {
			return a, ErrTransition
		}
		if a.Status != Running && a.Status != CancelRequested && a.Status != Unknown &&
			!(e.Status == Cancelled && (a.Status == Claimed || a.Status == Queued)) {
			return a, ErrTransition
		}
	default:
		return a, ErrTransition
	}
	switch e.Status {
	case Claimed, Running, CancelRequested, Unknown:
	default:
		a.FinishedAt, a.LeaseUntil = e.At, time.Time{}
	}
	a.Status = e.Status
	a.Version++
	return a, nil
}

type Summary struct {
	Status                           string
	Total, Pending, Running, Unknown int
	Successful, Failed, Denied       int
	Cancelled, Skipped               int
}

// Summarize receives the latest attempt per target. Preserve the full
// breakdown even when an unresolved target dominates the overall status.
func Summarize(latest []Status) (Summary, error) {
	s := Summary{Total: len(latest)}
	if s.Total == 0 {
		return Summary{}, ErrInvalid
	}
	for _, status := range latest {
		switch status {
		case Queued, Claimed:
			s.Pending++
		case Running, CancelRequested:
			s.Running++
		case Unknown:
			s.Unknown++
		case Succeeded:
			s.Successful++
		case Failed, TimedOut, Missed:
			s.Failed++
		case PolicyDenied:
			s.Denied++
		case Cancelled:
			s.Cancelled++
		case SkippedMaintenance, SkippedOverlap:
			s.Skipped++
		default:
			return Summary{}, ErrInvalid
		}
	}
	switch {
	case s.Unknown > 0:
		s.Status = "unknown"
	case s.Running > 0:
		s.Status = "running"
	case s.Pending > 0:
		s.Status = "pending"
	case s.Successful == s.Total:
		s.Status = "succeeded"
	case s.Failed == s.Total:
		s.Status = "failed"
	case s.Denied == s.Total:
		s.Status = "policy_denied"
	case s.Cancelled == s.Total:
		s.Status = "cancelled"
	case s.Skipped == s.Total:
		s.Status = "skipped"
	default:
		s.Status = "partial"
	}
	return s, nil
}
