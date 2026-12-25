package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/internal/logstore"
	"github.com/hieunyit/webkit/go/module"
)

type storageStub struct {
	putData []byte
	info    module.ObjectInfo
	sealed  []string
	sealErr error
}

func (s *storageStub) Put(_ context.Context, key string, r io.Reader, _ module.PutOptions) (module.ObjectInfo, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return module.ObjectInfo{}, err
	}
	s.putData = b
	s.info = module.ObjectInfo{Key: key, Size: int64(len(b)), SHA256: hex.EncodeToString(sha256Bytes(b))}
	return s.info, nil
}
func (s *storageStub) Get(context.Context, string) (io.ReadCloser, module.ObjectInfo, error) {
	return io.NopCloser(bytes.NewReader(s.putData)), s.info, nil
}
func (s *storageStub) Stat(context.Context, string) (module.ObjectInfo, error) { return s.info, nil }
func (s *storageStub) Delete(context.Context, string) error                    { return nil }
func (s *storageStub) List(context.Context, string, string, int) (module.ObjectPage, error) {
	return module.ObjectPage{}, nil
}
func (s *storageStub) PresignGet(context.Context, string, module.PresignOptions) (string, error) {
	return "", nil
}
func (s *storageStub) Usage(context.Context) (module.StorageUsage, error) {
	return module.StorageUsage{}, nil
}
func (s *storageStub) SealAndDelete(_ context.Context, key string) error {
	s.sealed = append(s.sealed, key)
	return s.sealErr
}

func sha256Bytes(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}

func TestStorageObjectsRequireDurableFence(t *testing.T) {
	plain := module.Storage(&plainStorageStub{Storage: &storageStub{}})
	if _, err := newStorageObjects(plain); !errors.Is(err, errStorageFenceUnavailable) {
		t.Fatalf("storage without a durable fence accepted: %v", err)
	}
	if _, err := newStorageObjects(nil); !errors.Is(err, module.ErrStorageUnavailable) {
		t.Fatalf("nil storage error = %v", err)
	}
}

func TestArchiveReconcileJobIsAnIdempotentObligation(t *testing.T) {
	jobs := (&Plugin{}).Jobs()
	if len(jobs) != 3 || jobs[0].Name != "cronhub.dispatch" || jobs[0].Obligation || jobs[1].Name != "cronhub.archive_reconcile" || !jobs[1].Obligation {
		t.Fatalf("archive jobs = %+v", jobs)
	}
	if err := jobs[1].Handle(context.Background(), module.Job{}); err != nil {
		t.Fatalf("unconfigured archive job should remain a no-op: %v", err)
	}
}

func TestStorageObjectsVerifyPutAndStatAndSeal(t *testing.T) {
	store := &storageStub{}
	objects, err := newStorageObjects(store)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("redacted gzip bytes")
	want := logstore.ObjectInfo{Size: int64(len(data)), SHA256: sha256.Sum256(data)}
	if err := objects.Put(context.Background(), "logs/scope/attempt.gz", data, want); err != nil {
		t.Fatal(err)
	}
	got, err := objects.Stat(context.Background(), "logs/scope/attempt.gz")
	if err != nil || got != want {
		t.Fatalf("stat = %+v, %v; want %+v", got, err, want)
	}
	if err := objects.SealAndDelete(context.Background(), "logs/scope/attempt.gz"); err != nil {
		t.Fatal(err)
	}
	if len(store.sealed) != 1 || store.sealed[0] != "logs/scope/attempt.gz" {
		t.Fatalf("sealed keys = %v", store.sealed)
	}
	if err := objects.Put(context.Background(), "logs/scope/attempt.gz", data, logstore.ObjectInfo{}); !errors.Is(err, logstore.ErrIntegrity) {
		t.Fatalf("incorrect expected hash accepted: %v", err)
	}
	store.info.SHA256 = "invalid"
	if _, err := objects.Stat(context.Background(), "logs/scope/attempt.gz"); !errors.Is(err, logstore.ErrIntegrity) {
		t.Fatalf("invalid stored hash accepted: %v", err)
	}
}

type plainStorageStub struct{ module.Storage }

func TestJobLeasesArePinned(t *testing.T) {
	want := map[string]time.Duration{
		"cronhub.dispatch":          20 * time.Second,
		"cronhub.incidents":         20 * time.Second,
		"cronhub.archive_reconcile": 0, // jobs.lease_duration
	}
	jobs := (&Plugin{}).Jobs()
	if len(jobs) != len(want) {
		t.Fatalf("jobs = %+v", jobs)
	}
	for _, j := range jobs {
		lease, ok := want[j.Name]
		if !ok || j.Lease != lease {
			t.Errorf("job %s lease = %v, want %v (known=%v)", j.Name, j.Lease, lease, ok)
		}
		if j.Lease != 0 && j.Lease < 5*time.Second {
			t.Errorf("job %s lease %v is below the 5s floor Webkit applies", j.Name, j.Lease)
		}
	}
}
