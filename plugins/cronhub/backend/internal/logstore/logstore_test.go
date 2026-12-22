package logstore

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

var errInterrupted = errors.New("interrupted")
var sampleLog = []byte("redacted sample")

func TestRetryAfterPutAndReconcileAcrossReplicas(t *testing.T) {
	ctx := context.Background()
	one, two, repo, objects, advance := cluster(t)
	id := newID()
	objects.failAfterPut = true
	if ack, err := one.Archive(ctx, id, sampleLog, true); !errors.Is(err, errInterrupted) || ack.State != "" {
		t.Fatalf("interrupted put = %+v, %v", ack, err)
	}
	if row := repo.rows[id]; row.State != Pending {
		t.Fatalf("row = %+v", row)
	}
	advance(time.Minute)
	if err := two.Reconcile(ctx, 8); err != nil {
		t.Fatal(err)
	}
	ack, err := one.Archive(ctx, id, sampleLog, true)
	if err != nil || ack.State != Ready || !ack.Truncated || objects.puts != 1 {
		t.Fatalf("retry = %+v, %v, writes %d", ack, err, objects.puts)
	}
	if _, err := two.Archive(ctx, id, sampleLog, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting retry: %v", err)
	}
}

func TestConcurrentRetriesDoNotDoubleCharge(t *testing.T) {
	ctx := context.Background()
	one, two, _, objects, _ := cluster(t)
	id := newID()
	var wg sync.WaitGroup
	for _, svc := range []*Service{one, two} {
		wg.Go(func() {
			if ack, err := svc.Archive(ctx, id, sampleLog, false); err != nil || ack.State != Ready {
				t.Errorf("archive = %+v, %v", ack, err)
			}
		})
	}
	wg.Wait()
	if objects.puts != 1 {
		t.Fatalf("writes = %d", objects.puts)
	}
	if _, err := two.Archive(ctx, newID(), sampleLog, false); !errors.Is(err, ErrQuota) {
		t.Fatalf("second archive = %v", err)
	}
}

func TestReadRequiresReadyAndVerifiesBothChecksums(t *testing.T) {
	ctx := context.Background()
	svc, _, _, objects, _ := cluster(t)
	id := newID()
	if _, _, err := svc.Read(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing archive read = %v", err)
	}
	if _, err := svc.Archive(ctx, id, sampleLog, true); err != nil {
		t.Fatal(err)
	}
	raw, meta, err := svc.Read(ctx, id)
	if err != nil || !bytes.Equal(raw, sampleLog) || meta.State != Ready || !meta.Truncated {
		t.Fatalf("read = %q, %+v, %v", raw, meta, err)
	}
	objects.mu.Lock()
	objects.data[id.key()][0] ^= 0xff
	objects.mu.Unlock()
	if _, _, err := svc.Read(ctx, id); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("corrupted object read = %v", err)
	}

	pendingSvc, _, pendingRepo, pendingObjects, _ := cluster(t)
	pending := newID()
	pendingObjects.failAfterPut = true
	if _, err := pendingSvc.Archive(ctx, pending, sampleLog, false); !errors.Is(err, errInterrupted) {
		t.Fatalf("interrupted archive = %v", err)
	}
	if pendingRepo.rows[pending].State != Pending {
		t.Fatalf("row = %+v", pendingRepo.rows[pending])
	}
	if _, _, err := pendingSvc.Read(ctx, pending); !errors.Is(err, ErrNotReady) {
		t.Fatalf("pending archive read = %v", err)
	}
}

func TestRetentionRetriesDeletionBeforeReleasingQuota(t *testing.T) {
	ctx := context.Background()
	one, two, _, objects, advance := cluster(t)
	id := newID()
	ack, err := one.Archive(ctx, id, sampleLog, false)
	if err != nil {
		t.Fatal(err)
	}
	advance(time.Hour)
	objects.failAfterSeal = true
	if err := two.Reconcile(ctx, 8); !errors.Is(err, errInterrupted) {
		t.Fatalf("failed delete = %v", err)
	}
	if _, err := one.Archive(ctx, newID(), sampleLog, false); !errors.Is(err, ErrQuota) {
		t.Fatalf("quota after interrupted delete = %v", err)
	}
	if err := one.Reconcile(ctx, 8); err != nil {
		t.Fatal(err)
	}
	if err := objects.Put(ctx, ack.key(), nil, ack.Object); !errors.Is(err, ErrExpired) {
		t.Fatalf("delayed write = %v", err)
	}
	if _, err := two.Archive(ctx, id, sampleLog, false); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired retry = %v", err)
	}
	if _, err := two.Archive(ctx, newID(), sampleLog, false); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveLimitsAndMissingObjectRecovery(t *testing.T) {
	ctx := context.Background()
	one, two, _, objects, advance := cluster(t)
	if _, err := one.Archive(ctx, newID(), make([]byte, 1025), false); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize log = %v", err)
	}
	objects.failBeforePut = true
	if _, err := one.Archive(ctx, newID(), sampleLog, false); !errors.Is(err, errInterrupted) {
		t.Fatalf("object store failure = %v", err)
	}
	advance(time.Minute)
	if err := two.Reconcile(ctx, 8); err != nil {
		t.Fatal(err)
	}
	if _, err := one.Archive(ctx, newID(), sampleLog, false); !errors.Is(err, ErrQuota) {
		t.Fatalf("pending log released quota before retention: %v", err)
	}
	advance(time.Hour - time.Minute)
	if err := two.Reconcile(ctx, 8); err != nil {
		t.Fatal(err)
	}
	if _, err := one.Archive(ctx, newID(), sampleLog, false); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryKeepsUploadThatCommitsAfterMissingStat(t *testing.T) {
	ctx := t.Context()
	uploader, collector, repo, objects, advance := cluster(t)
	id := newID()
	objects.failBeforePut = true
	if _, err := uploader.Archive(ctx, id, sampleLog, false); !errors.Is(err, errInterrupted) {
		t.Fatalf("initial interrupted upload = %v", err)
	}
	advance(time.Minute)
	collector.objects = &afterMissingStat{Objects: objects, run: func() {
		objects.failAfterPut = true
		if _, err := uploader.Archive(ctx, id, sampleLog, false); !errors.Is(err, errInterrupted) {
			t.Fatalf("upload interrupted after Put = %v", err)
		}
	}}
	if err := collector.Reconcile(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if repo.rows[id].State != Pending || objects.sealed[id.key()] {
		t.Fatal("collector removed an upload still eligible for retry")
	}
	ack, err := uploader.Archive(ctx, id, sampleLog, false)
	if err != nil || ack.State != Ready || objects.puts != 1 {
		t.Fatalf("retry = %+v, %v, writes %d", ack, err, objects.puts)
	}
}

type afterMissingStat struct {
	Objects
	run func()
}

func (o *afterMissingStat) Stat(ctx context.Context, key string) (ObjectInfo, error) {
	info, err := o.Objects.Stat(ctx, key)
	if errors.Is(err, ErrNotFound) {
		o.run()
	}
	return info, err
}

func TestReadyReplayIgnoresCodecAndLimitChanges(t *testing.T) {
	ctx := t.Context()
	one, next, repo, objects, advance := cluster(t)
	id := newID()
	now := one.now()
	oldEncoder := bytes.Buffer{}
	w := gzip.NewWriter(&oldEncoder)
	w.Name = "legacy-encoder.log"
	if _, err := w.Write(sampleLog); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	row := Metadata{
		Identity: id, State: Pending, Truncated: true,
		Object:   ObjectInfo{Size: int64(oldEncoder.Len()), SHA256: sha256.Sum256(oldEncoder.Bytes())},
		RawBytes: int64(len(sampleLog)), RawSHA256: sha256.Sum256(sampleLog),
		RecoverAfter: now.Add(time.Minute), RetainUntil: now.Add(time.Hour),
	}
	if _, err := repo.Reserve(ctx, row, one.limits); err != nil {
		t.Fatal(err)
	}
	if err := objects.Put(ctx, id.key(), oldEncoder.Bytes(), row.Object); err != nil {
		t.Fatal(err)
	}
	previous, err := repo.Publish(ctx, id, now)
	if err != nil {
		t.Fatal(err)
	}
	next.limits.MaxRawBytes, next.limits.MaxObjectBytes = 1, 1
	if ack, err := next.Archive(ctx, id, sampleLog, true); err != nil || ack != previous || objects.puts != 1 {
		t.Fatalf("replayed archived bytes = %+v, %v, writes %d", ack, err, objects.puts)
	}
	if _, err := next.Archive(ctx, id, []byte("changed"), true); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed replay = %v", err)
	}
	if _, err := next.Archive(ctx, id, sampleLog, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed truncation flag = %v", err)
	}
	advance(time.Hour)
	if _, err := next.Archive(ctx, id, sampleLog, true); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired replay = %v", err)
	}
}

func newID() Identity { return Identity{ScopeID: uuid.New(), AttemptID: uuid.New()} }

func cluster(t *testing.T) (*Service, *Service, *memoryRepo, *memoryObjects, func(time.Duration)) {
	t.Helper()
	repo := &memoryRepo{rows: map[Identity]Metadata{}, tombstones: map[Identity]bool{}}
	objects := &memoryObjects{items: map[string]ObjectInfo{}, sealed: map[string]bool{}}
	limits := Limits{MaxRawBytes: 1024, MaxObjectBytes: 1024, QuotaBytes: 1024, QuotaObjects: 1, PendingTTL: time.Minute, Retention: time.Hour}
	now := time.Unix(100, 0)
	clock := func() time.Time { return now }
	one, err := New(repo, objects, limits, clock)
	if err != nil {
		t.Fatal(err)
	}
	two, err := New(repo, objects, limits, clock)
	if err != nil {
		t.Fatal(err)
	}
	return one, two, repo, objects, func(d time.Duration) { now = now.Add(d) }
}

type memoryRepo struct {
	mu         sync.Mutex
	rows       map[Identity]Metadata
	tombstones map[Identity]bool
}

func (m *memoryRepo) Find(_ context.Context, id Identity) (Metadata, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tombstones[id] {
		return Metadata{}, ErrExpired
	}
	if row, ok := m.rows[id]; ok {
		return row, nil
	}
	return Metadata{}, ErrNotFound
}

func (m *memoryRepo) Reserve(_ context.Context, row Metadata, limits Limits) (Metadata, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tombstones[row.Identity] {
		return Metadata{}, ErrExpired
	}
	if old, ok := m.rows[row.Identity]; ok {
		if !old.samePayload(row) {
			return Metadata{}, ErrConflict
		}
		return old, nil
	}
	used := int64(0)
	for _, other := range m.rows {
		used += other.Object.Size
	}
	if int64(len(m.rows)) >= limits.QuotaObjects || used > limits.QuotaBytes-row.Object.Size {
		return Metadata{}, ErrQuota
	}
	m.rows[row.Identity] = row
	return row, nil
}

func (m *memoryRepo) Publish(_ context.Context, id Identity, now time.Time) (Metadata, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[id]
	if !ok || row.State == Retiring || !now.Before(row.RetainUntil) {
		return Metadata{}, ErrExpired
	}
	row.State = Ready
	m.rows[id] = row
	return row, nil
}

func eligible(row Metadata, now time.Time) bool {
	return row.State == Retiring || !now.Before(row.RetainUntil) ||
		(row.State == Pending && !now.Before(row.RecoverAfter))
}

func (m *memoryRepo) Due(_ context.Context, now time.Time, limit int) ([]Metadata, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var rows []Metadata
	for _, row := range m.rows {
		if eligible(row, now) {
			rows = append(rows, row)
			if len(rows) == limit {
				break
			}
		}
	}
	return rows, nil
}

func (m *memoryRepo) Retire(_ context.Context, id Identity, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[id]
	if !ok || (row.State != Retiring && now.Before(row.RetainUntil)) {
		return false, nil
	}
	row.State = Retiring
	m.rows[id] = row
	return true, nil
}

func (m *memoryRepo) Removed(_ context.Context, id Identity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows[id].State == Retiring {
		delete(m.rows, id)
		m.tombstones[id] = true
	}
	return nil
}

type memoryObjects struct {
	mu            sync.Mutex
	items         map[string]ObjectInfo
	data          map[string][]byte
	sealed        map[string]bool
	puts          int
	failAfterPut  bool
	failBeforePut bool
	failAfterSeal bool
}

func (m *memoryObjects) Put(_ context.Context, key string, data []byte, info ObjectInfo) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sealed[key] {
		return ErrExpired
	}
	if info.Size != int64(len(data)) || info.SHA256 != sha256.Sum256(data) {
		return ErrIntegrity
	}
	if old, ok := m.items[key]; ok {
		if old != info {
			return ErrConflict
		}
		return nil
	}
	if m.failBeforePut {
		m.failBeforePut = false
		return errInterrupted
	}
	m.items[key] = info
	if m.data == nil {
		m.data = make(map[string][]byte)
	}
	m.data[key] = append([]byte(nil), data...)
	m.puts++
	if m.failAfterPut {
		m.failAfterPut = false
		return errInterrupted
	}
	return nil
}

func (m *memoryObjects) Get(_ context.Context, key string, maxBytes int64) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.data[key]
	if !ok {
		return nil, ErrNotFound
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrTooLarge
	}
	return append([]byte(nil), data...), nil
}

func (m *memoryObjects) Stat(_ context.Context, key string) (ObjectInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if row, ok := m.items[key]; ok {
		return row, nil
	}
	return ObjectInfo{}, ErrNotFound
}

func (m *memoryObjects) SealAndDelete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, key)
	delete(m.data, key)
	m.sealed[key] = true
	if m.failAfterSeal {
		m.failAfterSeal = false
		return errInterrupted
	}
	return nil
}
