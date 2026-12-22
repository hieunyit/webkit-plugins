package governance

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fixture struct {
	job      *Aggregate
	author   User
	reviewer User
	target   Target
	content  Content
}

func newFixture(t *testing.T, environment string, gate AssuranceGate) fixture {
	t.Helper()
	scope := uuid.New()
	author := User{ID: uuid.New(), ScopeID: scope}
	reviewer := User{ID: uuid.New(), ScopeID: scope}
	target := Target{ID: uuid.New(), ScopeID: scope, Environment: environment}
	job, err := NewJob(uuid.New(), "report.nightly", environment, mutation(author, 0), gate)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{job, author, reviewer, target, Content{
		Catalog: Reference{ID: "report.nightly", Version: "v1"},
		Policy:  Reference{ID: "standard", Version: "v1"},
		Mode:    Central, Schedule: "0 2 * * *", Timezone: "Asia/Ho_Chi_Minh",
		TargetMode: Pinned, Targets: []uuid.UUID{target.ID},
	}}
}

func mutation(user User, version Version) Mutation {
	return Mutation{User: user, Version: version, At: time.Unix(1800000000, 0), Reason: "reviewed configuration"}
}

func mustSucceed(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func (f fixture) draft(t *testing.T, version Version) Revision {
	t.Helper()
	revision, err := f.job.Draft(mutation(f.author, version), uuid.New(), f.content, []Target{f.target})
	mustSucceed(t, err)
	return revision
}

func (f fixture) reviewed(t *testing.T, version Version) Revision {
	t.Helper()
	revision := f.draft(t, version)
	mustSucceed(t, f.job.Submit(mutation(f.author, version+1), revision.ID))
	mustSucceed(t, f.job.Decide(context.Background(), mutation(f.reviewer, version+2), revision.ID, Approve))
	return revision
}

func TestRevisionContentIsImmutable(t *testing.T) {
	f := newFixture(t, "staging", nil)
	revision := f.draft(t, 1)
	f.content.Targets[0] = uuid.New()
	revision.Content.Targets[0] = uuid.New()
	draft, _, err := f.job.Revision(f.author, revision.ID)
	mustSucceed(t, err)
	if draft.Content.Targets[0] != f.target.ID {
		t.Fatalf("draft snapshot changed: %v", draft.Content.Targets)
	}
	draft.Content.Targets[0] = uuid.New()
	mustSucceed(t, f.job.Submit(mutation(f.author, 2), revision.ID))
	mustSucceed(t, f.job.Decide(context.Background(), mutation(f.reviewer, 3), revision.ID, Approve))
	mustSucceed(t, f.job.Publish(context.Background(), mutation(f.author, 4), revision.ID))
	final, state, err := f.job.Revision(f.author, revision.ID)
	mustSucceed(t, err)
	if final.Content.Targets[0] != f.target.ID || !reflect.DeepEqual(final.Created, revision.Created) {
		t.Fatalf("published snapshot changed: %+v", final)
	}
	if state.Published.At.IsZero() || state.Review.Change.ActorID != f.reviewer.ID {
		t.Fatalf("publication state missing: %+v", state)
	}
}

func TestGovernanceScope(t *testing.T) {
	f := newFixture(t, "staging", nil)
	outsider := User{ID: f.author.ID, ScopeID: uuid.New()}
	foreignTarget := f.target
	foreignTarget.ScopeID = outsider.ScopeID
	_, err := f.job.Draft(mutation(f.author, 1), uuid.New(), f.content, []Target{foreignTarget})
	wantError(t, err, ErrNotFound)
	foreignTarget = f.target
	foreignTarget.Environment = "prod"
	_, err = f.job.Draft(mutation(f.author, 1), uuid.New(), f.content, []Target{foreignTarget})
	wantError(t, err, ErrNotFound)

	revision := f.draft(t, 1)
	_, err = f.job.Job(outsider)
	wantError(t, err, ErrNotFound)
	_, _, err = f.job.Revision(outsider, revision.ID)
	wantError(t, err, ErrNotFound)
	wantError(t, f.job.Submit(mutation(outsider, 1), revision.ID), ErrNotFound)
}

func TestIfMatchAndConcurrentDrafts(t *testing.T) {
	f := newFixture(t, "staging", nil)
	_, err := ParseIfMatch("")
	wantError(t, err, ErrPreconditionRequired)
	for _, header := range []string{`"`, `W/"v1"`, `*`, `"v1", "v2"`, `"v01"`, `"1"`, `1`, `v1`} {
		_, err = ParseIfMatch(header)
		wantError(t, err, ErrStaleVersion)
	}
	expected, err := ParseIfMatch(Version(1).ETag())
	mustSucceed(t, err)
	_, err = f.job.Draft(mutation(f.author, 0), uuid.New(), f.content, []Target{f.target})
	wantError(t, err, ErrPreconditionRequired)

	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := f.job.Draft(mutation(f.author, expected), uuid.New(), f.content, []Target{f.target})
			results <- err
		}()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	mustSucceed(t, first)
	wantError(t, second, ErrStaleVersion)
	job, err := f.job.Job(f.author)
	mustSucceed(t, err)
	if job.Version != 2 {
		t.Fatalf("version = %v, want 2", job.Version)
	}
}

func TestDecisionAndRollback(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "staging", nil)
	first := f.draft(t, 1)
	wantError(t, f.job.Publish(ctx, mutation(f.author, 2), first.ID), ErrConflict)
	mustSucceed(t, f.job.Submit(mutation(f.author, 2), first.ID))
	wantError(t, f.job.Decide(ctx, mutation(f.author, 3), first.ID, Approve), ErrSelfApproval)
	mustSucceed(t, f.job.Decide(ctx, mutation(f.reviewer, 3), first.ID, Approve))
	mustSucceed(t, f.job.Publish(ctx, mutation(f.author, 4), first.ID))

	f.content.Catalog.Version = "v2"
	f.content.Schedule = "0 4 * * *"
	second := f.reviewed(t, 5)
	mustSucceed(t, f.job.Publish(ctx, mutation(f.author, 8), second.ID))

	policy := Reference{ID: "standard", Version: "v2"}
	rollbackID := uuid.New()
	_, err := f.job.Rollback(mutation(f.author, 9), rollbackID, first.ID, policy, nil)
	wantError(t, err, ErrNotFound)
	rollback, err := f.job.Rollback(mutation(f.author, 9), rollbackID, first.ID, policy, []Target{f.target})
	mustSucceed(t, err)
	expected := first.Content
	expected.Policy = policy
	if rollback.ID != rollbackID || rollback.Number != second.Number+1 || rollback.RollbackOfID != first.ID ||
		!reflect.DeepEqual(rollback.Content, expected) {
		t.Fatalf("unexpected rollback draft: %+v", rollback)
	}
	job, err := f.job.Job(f.author)
	mustSucceed(t, err)
	if job.ActiveRevisionID != second.ID {
		t.Fatalf("drafting rollback changed active revision: %+v", job)
	}
	wantError(t, f.job.Publish(ctx, mutation(f.author, 10), rollbackID), ErrConflict)
	mustSucceed(t, f.job.Submit(mutation(f.author, 10), rollbackID))
	mustSucceed(t, f.job.Decide(ctx, mutation(f.reviewer, 11), rollbackID, Reject))
	wantError(t, f.job.Publish(ctx, mutation(f.author, 12), rollbackID), ErrConflict)
	wantError(t, f.job.Decide(ctx, mutation(f.reviewer, 12), rollbackID, Approve), ErrConflict)

	approvedRollback, err := f.job.Rollback(mutation(f.author, 12), uuid.New(), first.ID, policy, []Target{f.target})
	mustSucceed(t, err)
	mustSucceed(t, f.job.Submit(mutation(f.author, 13), approvedRollback.ID))
	mustSucceed(t, f.job.Decide(ctx, mutation(f.reviewer, 14), approvedRollback.ID, Approve))
	mustSucceed(t, f.job.Publish(ctx, mutation(f.author, 15), approvedRollback.ID))
	job, err = f.job.Job(f.author)
	mustSucceed(t, err)
	if job.ActiveRevisionID != approvedRollback.ID {
		t.Fatalf("approved rollback was not published: %+v", job)
	}
}

func TestPauseAndArchive(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "staging", nil)
	revision := f.reviewed(t, 1)
	mustSucceed(t, f.job.Publish(ctx, mutation(f.author, 4), revision.ID))
	mustSucceed(t, f.job.Pause(ctx, mutation(f.author, 5)))
	wantError(t, f.job.Pause(ctx, mutation(f.author, 6)), ErrConflict)
	mustSucceed(t, f.job.Archive(ctx, mutation(f.reviewer, 6)))
	_, err := f.job.Draft(mutation(f.author, 7), uuid.New(), f.content, []Target{f.target})
	wantError(t, err, ErrConflict)
	job, err := f.job.Job(f.author)
	mustSucceed(t, err)
	if job.ActiveRevisionID != revision.ID || job.PauseRequested.ActorID != f.author.ID || job.Archived.ActorID != f.reviewer.ID {
		t.Fatalf("unexpected archived job: %+v", job)
	}
}
