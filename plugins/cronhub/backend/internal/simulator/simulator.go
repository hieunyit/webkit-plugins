// Package simulator exercises one job against a deterministic clock and fake
// runners. A test drives the clock, connectivity and owner ticks explicitly.
package simulator

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/calendar"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/ledger"
)

type State = ledger.Status

const (
	Expected      State = "expected"
	Offline       State = "offline"
	Expired       State = "expired"
	Paused        State = "paused"
	StaleRevision State = "stale_revision"
	Overlap             = ledger.SkippedOverlap
	PolicyDenied        = ledger.PolicyDenied
	Running             = ledger.Running
	Unknown             = ledger.Unknown
	Succeeded           = ledger.Succeeded
	Failed              = ledger.Failed
)

// Reply is the simulated outcome of a single start. The zero value succeeds
// immediately. Transient applies only to a confirmed Failed result.
type Reply struct {
	Delay     time.Duration
	Lost      bool
	Denied    bool
	Failed    bool
	Transient bool
}

type Runner struct {
	ID      string
	Online  bool
	Replies []Reply
}

// Revision and Assignment represent an approved snapshot and the per-runner
// authority derived from it. All times are interpreted as instants.
type Revision struct {
	ID         string
	Mode       governance.Mode
	Expression string
	Timezone   string
	Targets    []string
	SafeRepeat bool
	MaxRetries int
}

type Assignment struct {
	RunnerID      string
	RevisionID    string
	EffectiveFrom time.Time
	ValidUntil    time.Time
	StoppedAt     time.Time
	OfflineUntil  time.Time
}

// activeAt applies the half-open grant and any earlier confirmed stop.
func (a Assignment) activeAt(at time.Time) bool {
	return a.RevisionID != "" && !at.Before(a.EffectiveFrom) && at.Before(a.ValidUntil) && (a.StoppedAt.IsZero() || at.Before(a.StoppedAt))
}

type Attempt struct {
	ledger.Attempt
	States []State
}

type Target struct {
	RunnerID   string
	RevisionID string
	State      State
	Attempts   []Attempt
}

type Execution struct {
	ID           int
	ScheduledFor time.Time
	Targets      []Target
}

type revision struct {
	Revision
	schedule calendar.Schedule
}

type runner struct {
	Runner
	assignment      Assignment
	appliedRevision string
	pauseRequested  bool
	pauseConfirmed  bool
	starts          int
}

type targetKey struct {
	execution int
	target    int
}

type pendingReply struct {
	key      targetKey
	deadline time.Time
	due      time.Time
	result   Reply
}

type requestKey struct {
	actor string
	key   string
}

type request struct {
	revision string
	id       int
}

// Simulator is driven by one fixture at a time. Repeated TickCentral calls at
// the same instant represent independent replicas sharing one set of records.
type Simulator struct {
	nextID     uint64
	now        time.Time
	ackTimeout time.Duration
	runners    map[string]*runner
	revisions  map[string]revision
	order      []string
	executions []Execution
	scheduled  map[time.Time]int
	manual     map[requestKey]request
	pending    []pendingReply
	transient  map[targetKey]bool
}

func New(now time.Time, ackTimeout time.Duration, runners []Runner, revisions []Revision, assignments []Assignment) (*Simulator, error) {
	now = simTime(now)
	if now.IsZero() || ackTimeout < time.Microsecond {
		return nil, fmt.Errorf("simulation requires a start time and acknowledgement timeout of at least one microsecond")
	}
	s := &Simulator{
		now: now, ackTimeout: ackTimeout,
		runners: make(map[string]*runner), revisions: make(map[string]revision),
		scheduled: make(map[time.Time]int), manual: make(map[requestKey]request),
		transient: make(map[targetKey]bool),
	}
	for _, fixture := range runners {
		if fixture.ID == "" || s.runners[fixture.ID] != nil {
			return nil, fmt.Errorf("invalid or duplicate runner %q", fixture.ID)
		}
		fixture.Replies = slices.Clone(fixture.Replies)
		for _, reply := range fixture.Replies {
			if reply.Delay < 0 || (reply.Transient && !reply.Failed) {
				return nil, fmt.Errorf("invalid reply for runner %q", fixture.ID)
			}
		}
		s.runners[fixture.ID] = &runner{Runner: fixture}
		s.order = append(s.order, fixture.ID)
	}
	slices.Sort(s.order)
	for _, fixture := range revisions {
		if err := s.addRevision(fixture); err != nil {
			return nil, err
		}
	}
	for _, assignment := range assignments {
		r, err := s.assignedRunner(assignment)
		if err != nil {
			return nil, err
		}
		if r.assignment.RevisionID != "" {
			return nil, fmt.Errorf("duplicate initial assignment for %q", r.ID)
		}
		r.assignment = assignment
		r.appliedRevision = assignment.RevisionID
	}
	return s, nil
}

func (s *Simulator) addRevision(fixture Revision) error {
	if _, exists := s.revisions[fixture.ID]; exists || fixture.ID == "" || len(fixture.Targets) == 0 || fixture.MaxRetries < 0 {
		return fmt.Errorf("invalid or duplicate revision %q", fixture.ID)
	}
	fixture.Targets = slices.Clone(fixture.Targets)
	slices.Sort(fixture.Targets)
	for i, id := range fixture.Targets {
		if s.runners[id] == nil || (i > 0 && fixture.Targets[i-1] == id) {
			return fmt.Errorf("invalid or duplicate target %q in revision %q", id, fixture.ID)
		}
	}
	rev := revision{Revision: fixture}
	switch fixture.Mode {
	case governance.Local, governance.Central:
		schedule, err := calendar.Parse(fixture.Expression, fixture.Timezone)
		if err != nil {
			return fmt.Errorf("revision %q: %w", fixture.ID, err)
		}
		rev.schedule = schedule
	case governance.Manual:
		if fixture.Expression != "" || fixture.Timezone != "" {
			return fmt.Errorf("manual revision %q has a schedule", fixture.ID)
		}
	default:
		return fmt.Errorf("invalid owner for revision %q", fixture.ID)
	}
	s.revisions[fixture.ID] = rev
	return nil
}

func (s *Simulator) assignedRunner(a Assignment) (*runner, error) {
	rev, exists := s.revisions[a.RevisionID]
	if !exists || !slices.Contains(rev.Targets, a.RunnerID) || a.EffectiveFrom.IsZero() || !a.EffectiveFrom.Before(a.ValidUntil) {
		return nil, fmt.Errorf("invalid assignment for %q", a.RunnerID)
	}
	if !a.StoppedAt.IsZero() && !a.EffectiveFrom.Before(a.StoppedAt) {
		return nil, fmt.Errorf("invalid stop time for %q", a.RunnerID)
	}
	if !a.OfflineUntil.IsZero() && (rev.Mode != governance.Local || a.OfflineUntil.After(a.ValidUntil) || !a.EffectiveFrom.Before(a.OfflineUntil)) {
		return nil, fmt.Errorf("invalid offline allowance for %q", a.RunnerID)
	}
	return s.runners[a.RunnerID], nil
}

// Snapshot returns a detached copy of the execution, with targets ordered by ID.
func (s *Simulator) Snapshot(id int) (Execution, bool) {
	if id < 1 || id > len(s.executions) {
		return Execution{}, false
	}
	execution := s.executions[id-1]
	execution.Targets = slices.Clone(execution.Targets)
	for i := range execution.Targets {
		t := &execution.Targets[i]
		t.Attempts = slices.Clone(t.Attempts)
		for j := range t.Attempts {
			t.Attempts[j].States = slices.Clone(t.Attempts[j].States)
		}
	}
	return execution, true
}

// Starts counts calls to the simulated task. Denials do not start a task.
func (s *Simulator) Starts(runnerID string) int {
	if r := s.runners[runnerID]; r != nil {
		return r.starts
	}
	return 0
}

func (s *Simulator) execution(at time.Time, targets []Target) int {
	id := len(s.executions) + 1
	s.executions = append(s.executions, Execution{ID: id, ScheduledFor: at, Targets: targets})
	return id
}

func (s *Simulator) target(key targetKey) *Target {
	return &s.executions[key.execution-1].Targets[key.target]
}

// Handoff requires all expectations to be settled. Dispatch only blocks
// on active or uncertain attempts, never its own unclaimed expectation.
func (s *Simulator) busy(runnerID string, handoff bool) bool {
	for _, execution := range s.executions {
		i, found := findTarget(execution, runnerID)
		if !found {
			continue
		}
		switch execution.Targets[i].State {
		case ledger.Claimed, Running, ledger.CancelRequested, Unknown:
			return true
		case Expected, ledger.Queued:
			if handoff {
				return true
			}
		}
	}
	return false
}

func findTarget(execution Execution, runnerID string) (int, bool) {
	return slices.BinarySearchFunc(execution.Targets, runnerID, func(t Target, id string) int {
		return cmp.Compare(t.RunnerID, id)
	})
}

func simTime(t time.Time) time.Time {
	return t.UTC().Truncate(time.Microsecond)
}

func (s *Simulator) fixtureID() uuid.UUID {
	s.nextID++
	var id uuid.UUID
	id[6] = 0x40
	binary.BigEndian.PutUint64(id[8:], s.nextID)
	id[8] = id[8]&0x3f | 0x80
	return id
}
