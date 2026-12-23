package backend

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/internal/logstore"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
)

type failingTx struct{ err error }

func (f failingTx) WithTx(context.Context, func(pgx.Tx) error) error { return f.err }

type dueRepo struct {
	logstore.Repository
	calls int
	err   error
}

func (r *dueRepo) Due(context.Context, time.Time, int) ([]logstore.Metadata, error) {
	r.calls++
	return nil, r.err
}

type noObjects struct{ logstore.Objects }

// A failing renewal sweep never skips the archive reconciliation, and both errors reach the job runner.
func TestArchiveReconcileRunsBothHalves(t *testing.T) {
	sweepErr, archiveErr := errors.New("sweep failed"), errors.New("archive failed")
	repo := &dueRepo{err: archiveErr}
	archive, err := logstore.New(repo, noObjects{}, logstore.Limits{MaxRawBytes: 1 << 20, MaxObjectBytes: 1 << 20, QuotaBytes: 1 << 20,
		QuotaObjects: 10, PendingTTL: time.Minute, Retention: time.Hour}, func() time.Time { return time.Now() })
	if err != nil {
		t.Fatal(err)
	}
	p := &Plugin{deps: module.Deps{Tx: failingTx{sweepErr}}, archive: archive}
	err = p.archiveReconcile(context.Background(), module.Job{})
	if !errors.Is(err, sweepErr) || !errors.Is(err, archiveErr) || repo.calls != 1 {
		t.Fatalf("err=%v archive calls=%d, want both errors and one archive pass", err, repo.calls)
	}
	repo.err = nil
	if err := p.archiveReconcile(context.Background(), module.Job{}); !errors.Is(err, sweepErr) || errors.Is(err, archiveErr) || repo.calls != 2 {
		t.Fatalf("err=%v archive calls=%d", err, repo.calls)
	}
}
