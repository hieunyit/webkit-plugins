package governance

import (
	"context"

	"github.com/google/uuid"
)

type Operation string

const (
	OpApprove Operation = "approve"
	OpReject  Operation = "reject"
	OpPublish Operation = "publish"
	OpPause   Operation = "pause"
	OpArchive Operation = "archive"
	opSubmit  Operation = "submit"
)

// AssuranceRequest binds the check to a human, operation and job version.
// The adapter checks the caller's verified session from the context.
type AssuranceRequest struct {
	User        User
	Operation   Operation
	JobID       uuid.UUID
	RevisionID  uuid.UUID
	Version     Version
	Environment string
}

type AssuranceGate func(context.Context, AssuranceRequest) (bool, error)

func (a *Aggregate) Submit(m Mutation, revisionID uuid.UUID) error {
	return a.transition(context.Background(), m, opSubmit, revisionID)
}

func (a *Aggregate) Decide(ctx context.Context, m Mutation, revisionID uuid.UUID, decision Decision) error {
	switch decision {
	case Approve:
		return a.transition(ctx, m, OpApprove, revisionID)
	case Reject:
		return a.transition(ctx, m, OpReject, revisionID)
	default:
		return ErrInvalid
	}
}

func (a *Aggregate) Publish(ctx context.Context, m Mutation, revisionID uuid.UUID) error {
	return a.transition(ctx, m, OpPublish, revisionID)
}

func (a *Aggregate) Pause(ctx context.Context, m Mutation) error {
	return a.transition(ctx, m, OpPause, uuid.Nil)
}

func (a *Aggregate) Archive(ctx context.Context, m Mutation) error {
	return a.transition(ctx, m, OpArchive, uuid.Nil)
}

func (a *Aggregate) transition(ctx context.Context, m Mutation, op Operation, revisionID uuid.UUID) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	change, err := a.checkMutation(m)
	if err != nil {
		return err
	}
	job := a.job
	record := a.revisions[revisionID]
	switch op {
	case OpPause:
		if !job.PauseRequested.At.IsZero() {
			return ErrConflict
		}
		job.PauseRequested = change
	case OpArchive:
		job.Archived = change
	default:
		if record.revision.ID == uuid.Nil {
			return ErrNotFound
		}
		active := a.revisions[job.ActiveRevisionID]
		if err := record.transition(op, change, active.revision.Number); err != nil {
			return err
		}
		if op == OpPublish {
			job.ActiveRevisionID = revisionID
		}
	}
	if op != opSubmit && isProduction(job.Environment) {
		request := AssuranceRequest{
			User: m.User, Operation: op, JobID: job.ID, RevisionID: revisionID,
			Version: job.Version, Environment: job.Environment,
		}
		if err := a.checkAssurance(ctx, request); err != nil {
			return err
		}
		// The assurance check runs outside the lock. A concurrent change
		// invalidates both the prepared transition and its checked version.
		if a.job.Version != m.Version {
			return ErrStaleVersion
		}
	}
	if revisionID != uuid.Nil {
		a.revisions[revisionID] = record
	}
	job.Version++
	a.job = job
	return nil
}

func (a *Aggregate) checkAssurance(ctx context.Context, request AssuranceRequest) error {
	a.mu.Unlock()
	defer a.mu.Lock()
	if a.assurance == nil {
		return ErrAssuranceUnavailable
	}
	allowed, err := a.assurance(ctx, request)
	if err != nil {
		return ErrAssuranceUnavailable
	}
	if !allowed {
		return ErrAssuranceDenied
	}
	return nil
}

func (r *revisionRecord) transition(op Operation, change Change, activeNumber int64) error {
	switch op {
	case opSubmit:
		if !r.state.Submitted.At.IsZero() {
			return ErrConflict
		}
		r.state.Submitted = change
	case OpApprove, OpReject:
		// D4 (revised): the author may decide their own revision. Who may decide is the caller's permission check.
		if r.state.Submitted.At.IsZero() || r.state.Review.Decision != "" {
			return ErrConflict
		}
		r.state.Review = Review{Decision: Decision(op), Change: change}
	case OpPublish:
		if r.state.Review.Decision != Approve || !r.state.Published.At.IsZero() || r.revision.Number <= activeNumber {
			return ErrConflict
		}
		r.state.Published = change
	}
	return nil
}
