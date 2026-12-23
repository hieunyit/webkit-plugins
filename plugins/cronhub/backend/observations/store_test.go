package observations

import (
	"context"
	"errors"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"testing"

	"github.com/jackc/pgx/v5"
)

const (
	testScopeID  = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1"
	testRunnerID = "11111111-1111-1111-1111-111111111101"
	otherScopeID = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb2"
)

func openTestTx(t *testing.T) (context.Context, pgx.Tx) {
	t.Helper()
	dsn := testdb.Reset(t)
	testdb.Seed(t, dsn)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("conn.Begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	return ctx, tx
}

func TestStoreIntegration(t *testing.T) {
	ctx, tx := openTestTx(t)
	s := NewStore()

	entryA := Entry{Source: SourceUser, Ref: "a", Calendar: "* * * * *", TZ: "UTC"}
	entryB := Entry{Source: SourceUser, Ref: "b", Calendar: "0 * * * *", TZ: "UTC"}

	snap1 := Snapshot{
		ScopeID:  testScopeID,
		RunnerID: testRunnerID,
		Version:  1,
		Entries:  []Entry{entryA, entryB},
	}
	if _, err := s.Apply(ctx, tx, testScopeID, testRunnerID, snap1); err != nil {
		t.Fatalf("Apply snap1: %v", err)
	}

	loaded, err := s.Load(ctx, tx, testScopeID, testRunnerID)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded == nil || loaded.Version != 1 || len(loaded.Entries) != 2 {
		t.Fatalf("unexpected loaded snapshot: %+v", loaded)
	}

	reordered := Snapshot{
		ScopeID:  testScopeID,
		RunnerID: testRunnerID,
		Version:  1,
		Entries:  []Entry{entryB, entryA},
	}
	if _, err := s.Apply(ctx, tx, testScopeID, testRunnerID, reordered); err != nil {
		t.Fatalf("Apply reordered same version: %v", err)
	}

	wrongRunner := Snapshot{
		ScopeID:  testScopeID,
		RunnerID: "22222222-2222-2222-2222-222222222202",
		Version:  1,
		Entries:  []Entry{entryA, entryB},
	}
	if _, err := s.Apply(ctx, tx, testScopeID, testRunnerID, wrongRunner); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("wrong runner same version: got %v, want ErrInvalidScope", err)
	}

	if _, err := s.Load(ctx, tx, otherScopeID, testRunnerID); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("Load other scope: got %v, want ErrInvalidScope", err)
	}

	snap2 := Snapshot{
		ScopeID:  testScopeID,
		RunnerID: testRunnerID,
		Version:  2,
		Entries:  []Entry{entryA},
	}
	if _, err := s.Apply(ctx, tx, testScopeID, testRunnerID, snap2); err != nil {
		t.Fatalf("Apply snap2: %v", err)
	}

	if _, err := s.Apply(ctx, tx, testScopeID, testRunnerID, snap1); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("Apply stale version: got %v, want ErrVersionConflict", err)
	}
}
