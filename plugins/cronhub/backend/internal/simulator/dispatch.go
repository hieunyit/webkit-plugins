package simulator

import (
	"fmt"
	"slices"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
)

// TickCentral records due Local expectations and starts eligible Central ones.
// Calling it again at the same instant returns the same execution identity.
func (s *Simulator) TickCentral() (int, error) {
	return s.tick(governance.Central, "")
}

// TickLocal drives a single runner's schedule, including when it is offline.
func (s *Simulator) TickLocal(runnerID string) (int, error) {
	if s.runners[runnerID] == nil {
		return 0, fmt.Errorf("unknown runner %q", runnerID)
	}
	return s.tick(governance.Local, runnerID)
}

func (s *Simulator) tick(mode governance.Mode, runnerID string) (int, error) {
	id := s.scheduled[s.now]
	var snapshot Execution
	if id != 0 {
		snapshot = s.executions[id-1]
	} else {
		var first revision
		for _, runnerID := range s.order {
			r := s.runners[runnerID]
			rev := s.revisions[r.assignment.RevisionID]
			if !r.assignment.activeAt(s.now) || rev.Mode == governance.Manual {
				continue
			}
			// Like ledger.scheduledSnapshot, validate all effective owners
			// before dispatching any target, including owners not due under
			// their own (possibly incompatible) calendar.
			if first.ID == "" {
				first = rev
			} else if first.ID != rev.ID && (first.Expression != rev.Expression ||
				first.Timezone != rev.Timezone || !slices.Equal(first.Targets, rev.Targets)) {
				return 0, ledger.ErrConflict
			}
			snapshot.Targets = append(snapshot.Targets, Target{RunnerID: runnerID, RevisionID: rev.ID, State: Expected})
		}
		if first.ID != "" {
			due, err := first.schedule.Preview(s.now, s.now.Add(time.Nanosecond), 1)
			if err != nil || len(due) == 0 {
				return 0, err
			}
		}
	}
	if len(snapshot.Targets) == 0 {
		return 0, nil
	}
	if mode == governance.Local {
		a := s.runners[runnerID].assignment
		if !a.activeAt(s.now) || s.revisions[a.RevisionID].Mode != mode {
			return 0, nil
		}
		i, found := findTarget(snapshot, runnerID)
		if !found || snapshot.Targets[i].RevisionID != a.RevisionID {
			return 0, nil
		}
	}
	if id == 0 {
		id = s.execution(s.now, snapshot.Targets)
		s.scheduled[s.now] = id
	}
	for i, t := range s.executions[id-1].Targets {
		if t.State != Expected || s.revisions[t.RevisionID].Mode != mode || (mode == governance.Local && t.RunnerID != runnerID) {
			continue
		}
		s.dispatch(targetKey{execution: id, target: i})
	}
	s.settle(s.now)
	return id, nil
}

// RunManual is scoped to this fixture's job. The actor and key identify one
// request, and an exact replay returns the original execution.
func (s *Simulator) RunManual(actor, key, revisionID string) (int, error) {
	if actor == "" || key == "" {
		return 0, fmt.Errorf("manual execution requires an actor and idempotency key")
	}
	lookup := requestKey{actor: actor, key: key}
	if previous, exists := s.manual[lookup]; exists {
		if previous.revision != revisionID {
			return 0, fmt.Errorf("manual idempotency conflict")
		}
		return previous.id, nil
	}
	rev, exists := s.revisions[revisionID]
	if !exists || rev.Mode != governance.Manual {
		return 0, fmt.Errorf("expected a manual revision")
	}
	targets := make([]Target, 0, len(rev.Targets))
	for _, id := range rev.Targets {
		if state := s.eligible(s.runners[id], rev); state != Expected {
			return 0, fmt.Errorf("manual target %q is %s", id, state)
		}
		targets = append(targets, Target{RunnerID: id, RevisionID: revisionID, State: Expected})
	}
	id := s.execution(time.Time{}, targets)
	s.manual[lookup] = request{revision: revisionID, id: id}
	for i := range targets {
		s.dispatch(targetKey{execution: id, target: i})
	}
	s.settle(s.now)
	return id, nil
}

func (s *Simulator) eligible(r *runner, rev revision) State {
	switch {
	case r.assignment.RevisionID != rev.ID || r.appliedRevision != rev.ID:
		return StaleRevision
	case !r.assignment.activeAt(s.now):
		return Expired
	case r.pauseConfirmed || (rev.Mode != governance.Local && r.pauseRequested):
		return Paused
	case !r.Online && (rev.Mode != governance.Local || !s.now.Before(r.assignment.OfflineUntil)):
		return Offline
	case s.busy(r.ID, false):
		return Overlap
	default:
		return Expected
	}
}

func (s *Simulator) dispatch(key targetKey) {
	t := s.target(key)
	r := s.runners[t.RunnerID]
	if state := s.eligible(r, s.revisions[t.RevisionID]); state != Expected {
		t.State = state
		return
	}
	var reply Reply
	if len(r.Replies) != 0 {
		reply = r.Replies[0]
		r.Replies = r.Replies[1:]
	}

	attempt := Attempt{
		Attempt: ledger.Attempt{ID: s.fixtureID(), Number: int32(len(t.Attempts) + 1), Version: 1, Status: ledger.Queued},
		States:  []State{ledger.Queued},
	}
	t.Attempts = append(t.Attempts, attempt)
	if reply.Denied {
		s.setAttemptState(t, PolicyDenied, s.now, time.Time{}, s.now)
		return
	}
	deadline := s.now.Add(s.ackTimeout)
	s.setAttemptState(t, ledger.Claimed, s.now, deadline, s.now)
	s.setAttemptState(t, Running, s.now, time.Time{}, s.now)
	r.starts++
	delete(s.transient, key)
	s.pending = append(s.pending, pendingReply{key: key, deadline: deadline, due: s.now.Add(reply.Delay), result: reply})
}

// Retry applies the configured automatic retry policy once to a target with a
// confirmed temporary failure. Its caller controls when eligibility is tested.
func (s *Simulator) Retry(executionID int, runnerID string) bool {
	if executionID < 1 || executionID > len(s.executions) {
		return false
	}
	i, found := findTarget(s.executions[executionID-1], runnerID)
	if !found {
		return false
	}
	key := targetKey{execution: executionID, target: i}
	t := s.target(key)
	rev := s.revisions[t.RevisionID]
	if t.State != Failed || !s.transient[key] || !rev.SafeRepeat || len(t.Attempts) > rev.MaxRetries || s.eligible(s.runners[runnerID], rev) != Expected {
		return false
	}
	s.dispatch(key)
	s.settle(s.now)
	return true
}
