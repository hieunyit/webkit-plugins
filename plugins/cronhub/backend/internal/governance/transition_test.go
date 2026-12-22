package governance

import (
	"context"
	"errors"
	"testing"
)

func TestProductionPublishAssurance(t *testing.T) {
	for _, tc := range []struct {
		name    string
		publish AssuranceGate
		want    error
	}{
		{name: "absent", want: ErrAssuranceUnavailable},
		{name: "denied", publish: func(context.Context, AssuranceRequest) (bool, error) {
			return false, nil
		}, want: ErrAssuranceDenied},
		{name: "failure", publish: func(context.Context, AssuranceRequest) (bool, error) {
			return true, errors.New("provider unavailable")
		}, want: ErrAssuranceUnavailable},
		{name: "verified", publish: func(context.Context, AssuranceRequest) (bool, error) {
			return true, nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "production", func(context.Context, AssuranceRequest) (bool, error) {
				return true, nil
			})
			revision := f.reviewed(t, 1)
			f.job.assurance = tc.publish
			if tc.publish != nil {
				f.job.assurance = func(ctx context.Context, request AssuranceRequest) (bool, error) {
					if request.Operation != OpPublish || request.RevisionID != revision.ID ||
						request.JobID != revision.JobID || request.User != f.author ||
						request.Version != 4 || request.Environment != "production" {
						t.Fatalf("unexpected assurance request: %+v", request)
					}
					return tc.publish(ctx, request)
				}
			}
			err := f.job.Publish(context.Background(), mutation(f.author, 4), revision.ID)
			wantError(t, err, tc.want)
			job, err := f.job.Job(f.author)
			mustSucceed(t, err)
			if tc.want != nil {
				if job.Version != 4 || job.ActiveRevisionID == revision.ID {
					t.Fatalf("denied publication changed job: %+v", job)
				}
				return
			}
			if job.Version != 5 || job.ActiveRevisionID != revision.ID {
				t.Fatalf("verified revision was not published: %+v", job)
			}
		})
	}
}

func TestProductionPublishRechecksVersionAfterAssurance(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	gate := func(_ context.Context, request AssuranceRequest) (bool, error) {
		if request.Operation == OpPublish {
			close(entered)
			<-release
		}
		return true, nil
	}
	f := newFixture(t, "prod", gate)
	revision := f.reviewed(t, 1)
	result := make(chan error, 1)
	go func() {
		result <- f.job.Publish(context.Background(), mutation(f.author, 4), revision.ID)
	}()
	<-entered
	f.draft(t, 4)
	close(release)
	wantError(t, <-result, ErrStaleVersion)
	job, err := f.job.Job(f.author)
	mustSucceed(t, err)
	if job.Version != 5 || job.ActiveRevisionID == revision.ID {
		t.Fatalf("stale publication changed job: %+v", job)
	}
}
