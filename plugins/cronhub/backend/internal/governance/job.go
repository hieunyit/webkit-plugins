// Package governance contains CronHub's job and revision lifecycle.
package governance

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/platform/etag"
)

var (
	ErrNotFound             = errors.New("job, revision, or target not found in scope")
	ErrPreconditionRequired = errors.New("job version required")
	ErrStaleVersion         = errors.New("job version no longer current")
	ErrConflict             = errors.New("job or revision state conflict")
	ErrInvalid              = errors.New("invalid governance input")
	ErrSelfApproval         = errors.New("the revision author cannot decide its approval")
	ErrAssuranceUnavailable = errors.New("production assurance unavailable")
	ErrAssuranceDenied      = errors.New("production assurance denied")
)

type Version int64

// ETag formats the strong ETag the Webkit standard uses (`"v3"`, platform/etag.Format).
func (v Version) ETag() string { return etag.Format(int64(v)) }

// ParseIfMatch accepts exactly one strong ETag in the standard `"v<n>"` form
// (platform/etag.Parse). Missing is ErrPreconditionRequired (428); wildcards,
// lists, weak and the old bare-number form are ErrStaleVersion (412), as
// platform/etag.ParseIfMatch does. Version 0 is parsed (settings bootstrap);
// callers decide whether it is allowed.
func ParseIfMatch(header string) (Version, error) {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0, ErrPreconditionRequired
	}
	version, ok := etag.Parse(header, false)
	if !ok || Version(version).ETag() != header {
		return 0, ErrStaleVersion
	}
	return Version(version), nil
}

// User represents a human principal and scope verified by the caller.
type User struct {
	ID      uuid.UUID
	ScopeID uuid.UUID
}

// Mutation carries the caller identity and the expected aggregate version.
// At is supplied by the trusted caller's clock.
type Mutation struct {
	User    User
	Version Version
	At      time.Time
	Reason  string
}

type Change struct {
	ActorID uuid.UUID
	At      time.Time
	Reason  string
}

func (m Mutation) change() (Change, error) {
	if m.User.ID == uuid.Nil || m.At.IsZero() || strings.TrimSpace(m.Reason) == "" {
		return Change{}, ErrInvalid
	}
	return Change{ActorID: m.User.ID, At: m.At.UTC(), Reason: m.Reason}, nil
}

type Job struct {
	ID               uuid.UUID
	ScopeID          uuid.UUID
	Slug             string
	Environment      string
	Version          Version
	ActiveRevisionID uuid.UUID
	Created          Change
	PauseRequested   Change
	Archived         Change
}

type Revision struct {
	ID           uuid.UUID
	JobID        uuid.UUID
	Number       int64
	Content      Content
	Created      Change
	RollbackOfID uuid.UUID
}

type Decision string

const (
	Approve Decision = "approve"
	Reject  Decision = "reject"
)

type Review struct {
	Decision Decision
	Change   Change
}

type RevisionState struct {
	Submitted Change
	Review    Review
	Published Change
}

type revisionRecord struct {
	revision Revision
	state    RevisionState
}

// Aggregate serializes mutations for one loaded job. A persistent adapter
// must use a version-conditional transaction and include the audit write
// in that transaction.
type Aggregate struct {
	mu           sync.Mutex
	job          Job
	revisions    map[uuid.UUID]revisionRecord
	lastRevision int64
	assurance    AssuranceGate
}

func NewJob(id uuid.UUID, slug, environment string, m Mutation, gate AssuranceGate) (*Aggregate, error) {
	if id == uuid.Nil || m.User.ScopeID == uuid.Nil || !identifier.MatchString(slug) || !identifier.MatchString(environment) {
		return nil, ErrInvalid
	}
	change, err := m.change()
	if err != nil {
		return nil, err
	}
	return &Aggregate{
		job: Job{
			ID: id, ScopeID: m.User.ScopeID, Slug: slug, Environment: strings.ToLower(environment),
			Version: 1, Created: change,
		},
		revisions: make(map[uuid.UUID]revisionRecord),
		assurance: gate,
	}, nil
}

func (a *Aggregate) Job(user User) (Job, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.inScope(user) {
		return Job{}, ErrNotFound
	}
	return a.job, nil
}

func (a *Aggregate) Revision(user User, id uuid.UUID) (Revision, RevisionState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	record, exists := a.revisions[id]
	if !a.inScope(user) || !exists {
		return Revision{}, RevisionState{}, ErrNotFound
	}
	revision := record.revision
	revision.Content = revision.Content.clone()
	return revision, record.state, nil
}

func (a *Aggregate) inScope(user User) bool {
	return user.ScopeID == a.job.ScopeID && user.ID != uuid.Nil
}

func (a *Aggregate) checkMutation(m Mutation) (Change, error) {
	switch {
	case !a.inScope(m.User):
		return Change{}, ErrNotFound
	case m.Version == 0:
		return Change{}, ErrPreconditionRequired
	case m.Version != a.job.Version:
		return Change{}, ErrStaleVersion
	case !a.job.Archived.At.IsZero():
		return Change{}, ErrConflict
	}
	return m.change()
}

func (a *Aggregate) Draft(m Mutation, id uuid.UUID, content Content, targets []Target) (Revision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	change, err := a.checkMutation(m)
	if err != nil {
		return Revision{}, err
	}
	return a.addDraft(id, uuid.Nil, change, content, targets)
}

// Rollback copies a published revision into a fresh draft under the current
// policy. The caller resolves the historical target IDs again before drafting.
func (a *Aggregate) Rollback(m Mutation, id, sourceID uuid.UUID, currentPolicy Reference, targets []Target) (Revision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	change, err := a.checkMutation(m)
	if err != nil {
		return Revision{}, err
	}
	source, exists := a.revisions[sourceID]
	if !exists {
		return Revision{}, ErrNotFound
	}
	if source.state.Published.At.IsZero() {
		return Revision{}, ErrConflict
	}
	content := source.revision.Content
	content.Policy = currentPolicy
	return a.addDraft(id, sourceID, change, content, targets)
}

func (a *Aggregate) addDraft(id, sourceID uuid.UUID, change Change, content Content, targets []Target) (Revision, error) {
	if id == uuid.Nil {
		return Revision{}, ErrInvalid
	}
	if _, exists := a.revisions[id]; exists {
		return Revision{}, fmt.Errorf("%w: duplicate revision ID", ErrConflict)
	}
	if err := content.validate(a.job, targets); err != nil {
		return Revision{}, err
	}
	a.lastRevision++
	revision := Revision{
		ID: id, JobID: a.job.ID, Number: a.lastRevision,
		Content: content.clone(), Created: change, RollbackOfID: sourceID,
	}
	a.revisions[id] = revisionRecord{revision: revision}
	a.job.Version++
	revision.Content = revision.Content.clone()
	return revision, nil
}
