package logstore

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func archivePools(t *testing.T) (*PostgresRepository, *PostgresRepository, *pgxpool.Pool, uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	open := func() (*PostgresRepository, *pgxpool.Pool) {
		t.Helper()
		pool, err := pgxpool.New(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		repo, err := NewPostgresRepository(pool)
		if err != nil {
			t.Fatal(err)
		}
		return repo, pool
	}
	one, pool := open()
	two, _ := open()
	scope := uuid.New()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second*10)
		defer cancel()
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, _, err := lockArchiveUsage(ctx, tx); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `WITH deleted AS (
					DELETE FROM cronhub.log_archives WHERE scope_id=$1 RETURNING state, object_size
				), active AS (
					SELECT coalesce(sum(object_size),0) AS bytes, count(*) AS objects FROM deleted WHERE state<>'removed'
				)
				UPDATE cronhub.log_archive_usage SET used_bytes=used_bytes-active.bytes,
					used_objects=used_objects-active.objects FROM active WHERE singleton`, scope)
			return err
		})
		if err != nil {
			t.Error(err)
		}
	})
	return one, two, pool, scope
}

func postgresLimits() Limits {
	return Limits{MaxRawBytes: 1024, MaxObjectBytes: 1024, QuotaBytes: 1024, QuotaObjects: 1, PendingTTL: time.Minute, Retention: time.Hour}
}

func TestPostgresArchiveReplicasAndCleanup(t *testing.T) {
	ctx := t.Context()
	one, two, _, scope := archivePools(t)
	objects := &memoryObjects{items: map[string]ObjectInfo{}, sealed: map[string]bool{}, failAfterPut: true}
	now := time.Now().UTC().Truncate(time.Microsecond)
	clock := func() time.Time { return now }
	uploader, err := New(one, objects, postgresLimits(), clock)
	if err != nil {
		t.Fatal(err)
	}
	collector, err := New(two, objects, postgresLimits(), clock)
	if err != nil {
		t.Fatal(err)
	}

	id := Identity{ScopeID: scope, AttemptID: uuid.New()}
	if _, err := uploader.Archive(ctx, id, sampleLog, true); !errors.Is(err, errInterrupted) {
		t.Fatalf("interrupted upload = %v", err)
	}
	pending, err := two.Find(ctx, id)
	if err != nil || pending.State != Pending {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	replacement := Identity{ScopeID: scope, AttemptID: uuid.New()}
	if _, err := collector.Archive(ctx, replacement, sampleLog, false); !errors.Is(err, ErrQuota) {
		t.Fatalf("quota during pending upload = %v", err)
	}

	now = pending.RecoverAfter
	if err := collector.Reconcile(ctx, 1); err != nil {
		t.Fatal(err)
	}
	ack, err := uploader.Archive(ctx, id, sampleLog, true)
	if err != nil || ack.State != Ready || ack.RetainUntil != pending.RetainUntil || objects.puts != 1 {
		t.Fatalf("replayed ack = %+v, %v, writes %d", ack, err, objects.puts)
	}
	now = ack.RetainUntil
	objects.failAfterSeal = true
	if err := collector.Reconcile(ctx, 1); !errors.Is(err, errInterrupted) {
		t.Fatalf("interrupted removal = %v", err)
	}
	if _, err := uploader.Archive(ctx, replacement, sampleLog, false); !errors.Is(err, ErrQuota) {
		t.Fatalf("quota during unconfirmed removal = %v", err)
	}

	var wg sync.WaitGroup
	for _, svc := range []*Service{collector, uploader} {
		wg.Go(func() {
			if err := svc.Reconcile(ctx, 1); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if _, err := two.Find(ctx, id); !errors.Is(err, ErrExpired) {
		t.Fatalf("tombstone = %v", err)
	}
	if err := two.Removed(ctx, id); err != nil {
		t.Fatalf("duplicate removal = %v", err)
	}
	if _, err := two.Reserve(ctx, pending, postgresLimits()); !errors.Is(err, ErrExpired) {
		t.Fatalf("retired reservation = %v", err)
	}
	if _, err := two.Publish(ctx, id, now); !errors.Is(err, ErrExpired) {
		t.Fatalf("retired publish = %v", err)
	}
	if _, err := collector.Archive(ctx, replacement, sampleLog, false); err != nil {
		t.Fatalf("quota after confirmed removal = %v", err)
	}
}

func TestPostgresArchiveQuotaAndSweep(t *testing.T) {
	ctx := t.Context()
	one, two, pool, scope := archivePools(t)
	limits := postgresLimits()
	limits.QuotaBytes, limits.QuotaObjects = 100, 5
	now := time.Now().UTC().Truncate(time.Microsecond)
	newRow := func() Metadata {
		return Metadata{
			Identity: Identity{ScopeID: scope, AttemptID: uuid.New()},
			Object:   ObjectInfo{Size: 60, SHA256: sha256.Sum256(sampleLog)},
			RawBytes: int64(len(sampleLog)), RawSHA256: sha256.Sum256(sampleLog),
			State: Pending, RecoverAfter: now.Add(time.Minute), RetainUntil: now.Add(time.Hour),
		}
	}
	first, second := newRow(), newRow()
	type result struct {
		row Metadata
		err error
	}
	completed := make(chan result, 2)
	start := make(chan struct{})
	go func() {
		<-start
		row, err := one.Reserve(ctx, first, limits)
		completed <- result{row, err}
	}()
	go func() {
		<-start
		row, err := two.Reserve(ctx, second, limits)
		completed <- result{row, err}
	}()
	close(start)
	ok, rejected := <-completed, <-completed
	if ok.err != nil {
		ok, rejected = rejected, ok
	}
	if ok.err != nil || !errors.Is(rejected.err, ErrQuota) {
		t.Fatalf("concurrent reservations = %+v, %+v", ok, rejected)
	}
	retry := ok.row
	retry.RecoverAfter, retry.RetainUntil = now.Add(time.Hour), now.Add(2*time.Hour)
	if got, err := two.Reserve(ctx, retry, limits); err != nil || got != ok.row {
		t.Fatalf("identical reservation = %+v, %v", got, err)
	}
	retry.Truncated = true
	if _, err := one.Reserve(ctx, retry, limits); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting reservation = %v", err)
	}
	limits.QuotaBytes = 300
	other, expired := newRow(), newRow()
	expired.RecoverAfter, expired.RetainUntil = now.Add(-2*time.Minute), now.Add(-time.Minute)
	for _, row := range []Metadata{other, expired} {
		if _, err := two.Reserve(ctx, row, limits); err != nil {
			t.Fatal(err)
		}
	}
	var otherOrder, expiredOrder int64
	if err := pool.QueryRow(ctx, `SELECT sweep_order FROM cronhub.log_archives WHERE scope_id=$1 AND attempt_id=$2`,
		other.ScopeID, other.AttemptID).Scan(&otherOrder); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT sweep_order FROM cronhub.log_archives WHERE scope_id=$1 AND attempt_id=$2`,
		expired.ScopeID, expired.AttemptID).Scan(&expiredOrder); err != nil {
		t.Fatal(err)
	}
	if otherOrder >= expiredOrder {
		t.Fatalf("new sweep order did not increase: first=%d second=%d", otherOrder, expiredOrder)
	}
	if _, err := one.Publish(ctx, expired.Identity, now); !errors.Is(err, ErrExpired) {
		t.Fatalf("publish past retention = %v", err)
	}
	sweep := func(repo *PostgresRepository, at time.Time) Identity {
		t.Helper()
		rows, err := repo.Due(ctx, at, 1)
		if err != nil || len(rows) != 1 {
			t.Fatalf("due = %+v, %v", rows, err)
		}
		return rows[0].Identity
	}
	if got := sweep(one, now.Add(time.Minute)); got != expired.Identity {
		t.Fatalf("first sweep = %+v, want expired %+v", got, expired.Identity)
	}
	if retired, err := two.Retire(ctx, expired.Identity, now); err != nil || !retired {
		t.Fatalf("retire = %t, %v", retired, err)
	}
	if err := one.Removed(ctx, expired.Identity); err != nil {
		t.Fatal(err)
	}
	at := now.Add(time.Minute)
	picked := sweep(one, at)
	next := sweep(two, at)
	if picked == next || (picked != ok.row.Identity && picked != other.Identity) ||
		(next != ok.row.Identity && next != other.Identity) {
		t.Fatalf("recoverable sweeps = %+v, %+v", picked, next)
	}
}
