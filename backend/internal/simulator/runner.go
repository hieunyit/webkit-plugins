package simulator

import (
	"fmt"
	"slices"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
)

// Advance moves simulation time forward without implicitly producing a tick.
func (s *Simulator) Advance(to time.Time) error {
	to = simTime(to)
	if to.Before(s.now) {
		return fmt.Errorf("simulation clock cannot move backwards")
	}
	s.settle(to)
	s.now = to
	return nil
}

func (s *Simulator) SetOnline(id string, online bool) error {
	r := s.runners[id]
	if r == nil {
		return fmt.Errorf("unknown runner %q", id)
	}
	r.Online = online
	s.settle(s.now)
	return nil
}

// ApplyRevision lets a fixture exercise a runner that received stale state.
func (s *Simulator) ApplyRevision(id, revisionID string) error {
	r := s.runners[id]
	if r == nil || !r.Online {
		return fmt.Errorf("runner %q cannot apply a revision while unavailable", id)
	}
	if _, exists := s.revisions[revisionID]; !exists {
		return fmt.Errorf("unknown revision %q", revisionID)
	}
	r.appliedRevision = revisionID
	return nil
}

func (s *Simulator) RequestPause(id string) error {
	r := s.runners[id]
	if r == nil {
		return fmt.Errorf("unknown runner %q", id)
	}
	r.pauseRequested = true
	return nil
}

func (s *Simulator) ConfirmPause(id string) error {
	r := s.runners[id]
	if r == nil || !r.Online || !r.pauseRequested {
		return fmt.Errorf("runner %q cannot confirm pause", id)
	}
	r.pauseConfirmed = true
	return nil
}

// Handoff installs a new owner at the current instant. The old owner's stop
// confirmation and quiescence are both required, even when its grant expired.
func (s *Simulator) Handoff(a Assignment, oldOwnerStopped bool) error {
	r, err := s.assignedRunner(a)
	if err != nil {
		return err
	}
	if !a.EffectiveFrom.Equal(s.now) || !r.Online || s.busy(r.ID, true) ||
		(r.assignment.RevisionID != "" && (!oldOwnerStopped || !s.now.After(r.assignment.EffectiveFrom))) {
		return fmt.Errorf("runner %q cannot change owner", r.ID)
	}
	r.assignment = a
	r.appliedRevision = a.RevisionID
	return nil
}

func (s *Simulator) settle(to time.Time) {
	remaining := s.pending[:0]
	for _, pending := range s.pending {
		t := s.target(pending.key)
		deliver := s.runners[t.RunnerID].Online && !pending.result.Lost && !pending.due.After(to)
		if t.State == Running && !pending.deadline.After(to) && (!deliver || pending.due.After(pending.deadline)) {
			s.setAttemptState(t, Unknown, pending.deadline, time.Time{}, to)
		}
		if !deliver {
			remaining = append(remaining, pending)
			continue
		}
		s.recordResult(pending.key, pending.result.Failed, pending.result.Transient, pending.due, to)
	}
	s.pending = remaining
}

// Report delivers fake reconciliation evidence for a particular attempt. A
// revision mismatch or an older attempt leaves the execution unchanged.
func (s *Simulator) Report(executionID int, runnerID, revisionID string, number int, failed, transient bool) error {
	if executionID < 1 || executionID > len(s.executions) || (transient && !failed) {
		return fmt.Errorf("invalid result report")
	}
	i, found := findTarget(s.executions[executionID-1], runnerID)
	if !found {
		return fmt.Errorf("result report target %q was not expected", runnerID)
	}
	key := targetKey{execution: executionID, target: i}
	t := s.target(key)
	if t.RevisionID != revisionID || len(t.Attempts) == 0 || int(t.Attempts[len(t.Attempts)-1].Number) != number {
		return fmt.Errorf("result report has a stale revision or attempt")
	}
	if (t.State == Succeeded && !failed) || (t.State == Failed && failed && s.transient[key] == transient) {
		return nil
	}
	if t.State != Running && t.State != Unknown {
		return fmt.Errorf("result report conflicts with %s", t.State)
	}
	s.recordResult(key, failed, transient, s.now, s.now)
	s.pending = slices.DeleteFunc(s.pending, func(p pendingReply) bool { return p.key == key })
	return nil
}

func (s *Simulator) recordResult(key targetKey, failed, transient bool, at, observed time.Time) {
	t := s.target(key)
	if failed {
		s.setAttemptState(t, Failed, at, time.Time{}, observed)
		s.transient[key] = transient
	} else {
		s.setAttemptState(t, Succeeded, at, time.Time{}, observed)
	}
}

func (s *Simulator) setAttemptState(t *Target, state State, at, leaseUntil, observed time.Time) {
	a := &t.Attempts[len(t.Attempts)-1]
	updated, err := a.Apply(ledger.Event{SourceID: s.fixtureID(), Status: state, At: at, LeaseUntil: leaseUntil}, observed)
	if err != nil {
		// Only fixture-generated, prevalidated transitions reach this boundary.
		panic(fmt.Sprintf("simulator transition %s to %s: %v", a.Status, state, err))
	}
	a.Attempt = updated
	a.States = append(a.States, state)
	t.State = updated.Status
}
