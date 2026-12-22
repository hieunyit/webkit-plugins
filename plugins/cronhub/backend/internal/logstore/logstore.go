// Package logstore coordinates durable archives for logs that have already been redacted.
package logstore

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
)

var (
	ErrInvalid   = errors.New("invalid archive input")
	ErrTooLarge  = errors.New("archive exceeds the object limit")
	ErrQuota     = errors.New("archive quota exceeded")
	ErrConflict  = errors.New("archive differs from the existing reservation")
	ErrExpired   = errors.New("archive reservation expired")
	ErrNotFound  = errors.New("archive object does not exist")
	ErrIntegrity = errors.New("archive object metadata does not match its reservation")
	ErrNotReady  = errors.New("archive is not ready")
)

type State string

const (
	Pending  State = "pending"
	Ready    State = "ready"
	Retiring State = "retiring"
)

type Identity struct {
	ScopeID   uuid.UUID
	AttemptID uuid.UUID
}

func (id Identity) key() string {
	return "logs/" + id.ScopeID.String() + "/" + id.AttemptID.String() + ".gz"
}

type ObjectInfo struct {
	Size   int64
	SHA256 [32]byte
}

type Metadata struct {
	Identity
	Object       ObjectInfo
	RawBytes     int64
	RawSHA256    [32]byte
	Truncated    bool
	State        State
	RecoverAfter time.Time
	RetainUntil  time.Time
}

func (m Metadata) samePayload(other Metadata) bool {
	return m.RawBytes == other.RawBytes && m.RawSHA256 == other.RawSHA256 && m.Truncated == other.Truncated
}

type Limits struct {
	MaxRawBytes    int64
	MaxObjectBytes int64
	QuotaBytes     int64
	QuotaObjects   int64
	PendingTTL     time.Duration
	Retention      time.Duration
}

// Repository persists metadata shared by all replicas. Every state transition
// and quota check must be atomic. Pending and Retiring rows are charged to quota.
type Repository interface {
	// Find returns ErrNotFound for an unknown identity and ErrExpired for a
	// removed identity. It must read metadata from the shared durable store.
	Find(context.Context, Identity) (Metadata, error)
	// Reserve returns the existing row for an identical retry, without extending
	// its deadlines. A different RawBytes, RawSHA256 or Truncated returns ErrConflict.
	// A retired identity returns ErrExpired. New rows are charged once.
	Reserve(context.Context, Metadata, Limits) (Metadata, error)
	// Publish commits Pending -> Ready (or returns the existing Ready row).
	// Retiring and retired rows return ErrExpired, as do rows past RetainUntil.
	Publish(context.Context, Identity, time.Time) (Metadata, error)
	// Due returns up to limit recoverable Pending, expired rows or Retiring
	// rows. Prefer expired and Retiring rows and rotate recoverable rows so
	// waiting for one upload cannot starve another.
	Due(ctx context.Context, now time.Time, limit int) ([]Metadata, error)
	// Retire atomically marks an expired row for removal based on RetainUntil,
	// or returns true if it is already Retiring.
	Retire(context.Context, Identity, time.Time) (bool, error)
	// Removed releases quota after durable object fencing. Keep an identity
	// tombstone until old uploads are permanently ineligible.
	Removed(context.Context, Identity) error
}

// Objects is a shared durable store. Put is immutable and idempotent for the
// same hash and size. It must verify the committed bytes match ObjectInfo.
// SealAndDelete removes a key and fences delayed or in-flight puts at that key.
// Both operations must be atomic per key and safe to retry after a lost response.
type Objects interface {
	Put(ctx context.Context, key string, data []byte, info ObjectInfo) error
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	Get(ctx context.Context, key string, maxBytes int64) ([]byte, error)
	SealAndDelete(ctx context.Context, key string) error
}

type Service struct {
	repo    Repository
	objects Objects
	limits  Limits
	now     func() time.Time
}

const maxRawBytes = 64 << 20

func New(repo Repository, objects Objects, limits Limits, now func() time.Time) (*Service, error) {
	if repo == nil || objects == nil || now == nil ||
		limits.MaxRawBytes < 1 || limits.MaxRawBytes > maxRawBytes ||
		limits.MaxObjectBytes < 1 || limits.QuotaBytes < limits.MaxObjectBytes || limits.QuotaObjects < 1 ||
		limits.PendingTTL <= 0 || limits.Retention <= limits.PendingTTL {
		return nil, ErrInvalid
	}
	return &Service{repo: repo, objects: objects, limits: limits, now: now}, nil
}

// Archive returns an acknowledgement only after object and metadata commits.
// The caller authenticates the scope and attempt and supplies redacted bytes.
func (s *Service) Archive(ctx context.Context, id Identity, redacted []byte, truncated bool) (Metadata, error) {
	now := s.now().UTC()
	if id.ScopeID == uuid.Nil || id.AttemptID == uuid.Nil || now.IsZero() {
		return Metadata{}, ErrInvalid
	}
	if len(redacted) > maxRawBytes {
		return Metadata{}, ErrTooLarge
	}
	candidate := Metadata{
		Identity: id, RawBytes: int64(len(redacted)), RawSHA256: sha256.Sum256(redacted), Truncated: truncated,
		State: Pending, RecoverAfter: now.Add(s.limits.PendingTTL), RetainUntil: now.Add(s.limits.Retention),
	}
	row, err := s.repo.Find(ctx, id)
	isNew := errors.Is(err, ErrNotFound)
	if isNew {
		if candidate.RawBytes > s.limits.MaxRawBytes {
			return Metadata{}, ErrTooLarge
		}
	} else {
		if err != nil {
			return Metadata{}, err
		}
		if err := s.checkReplay(row, candidate); err != nil {
			return Metadata{}, err
		}
		if row.State == Ready {
			return row, nil
		}
	}

	var compressed bytes.Buffer
	w := gzip.NewWriter(&compressed)
	if _, err := w.Write(redacted); err != nil {
		return Metadata{}, err
	}
	if err := w.Close(); err != nil {
		return Metadata{}, err
	}
	candidate.Object = ObjectInfo{Size: int64(compressed.Len()), SHA256: sha256.Sum256(compressed.Bytes())}
	if isNew {
		if candidate.Object.Size > s.limits.MaxObjectBytes {
			return Metadata{}, ErrTooLarge
		}
		row, err = s.repo.Reserve(ctx, candidate, s.limits)
		if err != nil {
			return Metadata{}, err
		}
	}
	if err := s.checkReplay(row, candidate); err != nil {
		return Metadata{}, err
	}
	if row.State == Ready {
		return row, nil
	}
	if row.Object != candidate.Object {
		// A different encoder cannot reproduce the reserved object. Only the
		// previously stored bytes can complete this reservation.
		info, err := s.objects.Stat(ctx, id.key())
		if errors.Is(err, ErrNotFound) {
			return Metadata{}, ErrConflict
		}
		if err != nil {
			return Metadata{}, err
		}
		if info != row.Object {
			return Metadata{}, ErrIntegrity
		}
	} else if err := s.objects.Put(ctx, id.key(), compressed.Bytes(), row.Object); err != nil {
		return Metadata{}, err
	}
	return s.repo.Publish(ctx, id, s.now().UTC())
}

func (s *Service) checkReplay(row, candidate Metadata) error {
	if !s.now().Before(row.RetainUntil) || row.State == Retiring {
		return ErrExpired
	}
	if !row.samePayload(candidate) {
		return ErrConflict
	}
	return nil
}

// Read returns a verified, bounded archive. The caller must authorize the scope and audit the access before calling.
func (s *Service) Read(ctx context.Context, id Identity) ([]byte, Metadata, error) {
	if id.ScopeID == uuid.Nil || id.AttemptID == uuid.Nil {
		return nil, Metadata{}, ErrInvalid
	}
	row, err := s.repo.Find(ctx, id)
	if err != nil {
		return nil, Metadata{}, err
	}
	if row.State != Ready {
		return nil, Metadata{}, ErrNotReady
	}
	compressed, err := s.objects.Get(ctx, id.key(), s.limits.MaxObjectBytes)
	if err != nil {
		return nil, Metadata{}, err
	}
	if int64(len(compressed)) != row.Object.Size || sha256.Sum256(compressed) != row.Object.SHA256 {
		return nil, Metadata{}, ErrIntegrity
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, Metadata{}, ErrIntegrity
	}
	raw, readErr := io.ReadAll(io.LimitReader(reader, s.limits.MaxRawBytes+1))
	closeErr := reader.Close()
	if readErr != nil || closeErr != nil || int64(len(raw)) > s.limits.MaxRawBytes || int64(len(raw)) != row.RawBytes || sha256.Sum256(raw) != row.RawSHA256 {
		return nil, Metadata{}, ErrIntegrity
	}
	return raw, row, nil
}

// Reconcile recovers interrupted uploads and removes expired archives in
// bounded batches. Transient errors keep metadata available for subsequent runs.
func (s *Service) Reconcile(ctx context.Context, limit int) error {
	now := s.now().UTC()
	if now.IsZero() || limit < 1 || limit > 1000 {
		return ErrInvalid
	}
	rows, err := s.repo.Due(ctx, now, limit)
	if err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		if err := s.reconcile(ctx, row, s.now().UTC()); err != nil {
			errs = append(errs, fmt.Errorf("archive %s: %w", row.AttemptID, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) reconcile(ctx context.Context, row Metadata, now time.Time) error {
	key := row.Identity.key()
	if row.State == Pending && now.Before(row.RetainUntil) {
		info, err := s.objects.Stat(ctx, key)
		if errors.Is(err, ErrNotFound) {
			// An upload may commit after Stat. Keep the reservation until
			// its retention deadline so that upload can still be published.
			return nil
		}
		if err != nil {
			return err
		}
		if info != row.Object {
			return ErrIntegrity
		}
		_, err = s.repo.Publish(ctx, row.Identity, s.now().UTC())
		if errors.Is(err, ErrExpired) {
			return nil
		}
		return err
	}
	retired, err := s.repo.Retire(ctx, row.Identity, now)
	if err != nil || !retired {
		return err
	}
	if err := s.objects.SealAndDelete(ctx, key); err != nil {
		return err
	}
	return s.repo.Removed(ctx, row.Identity)
}
