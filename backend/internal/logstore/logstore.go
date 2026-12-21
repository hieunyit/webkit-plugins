// Package logstore coordinates durable archives for logs that have already been redacted.
package logstore

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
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
	Truncated    bool
	State        State
	RecoverAfter time.Time
	RetainUntil  time.Time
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
	// Reserve returns the existing row for an identical retry, without extending
	// its deadlines. A different RawBytes, Truncated or Object returns ErrConflict.
	// A retired identity returns ErrExpired. New rows are charged once.
	Reserve(context.Context, Metadata, Limits) (Metadata, error)
	// Publish commits Pending -> Ready (or returns the existing Ready row).
	// Retiring and retired rows return ErrExpired, as do rows past RetainUntil.
	Publish(context.Context, Identity, time.Time) (Metadata, error)
	// Due returns up to limit recoverable Pending, expired Ready or Retiring rows.
	Due(ctx context.Context, now time.Time, limit int) ([]Metadata, error)
	// Retire atomically marks a row eligible for removal using its current state
	// and deadlines. It returns false if a concurrent publish made it ineligible.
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
	SealAndDelete(ctx context.Context, key string) error
}

type Service struct {
	repo    Repository
	objects Objects
	limits  Limits
	now     func() time.Time
}

func New(repo Repository, objects Objects, limits Limits, now func() time.Time) (*Service, error) {
	if repo == nil || objects == nil || now == nil ||
		limits.MaxRawBytes < 1 || limits.MaxRawBytes > 64<<20 ||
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
	if int64(len(redacted)) > s.limits.MaxRawBytes {
		return Metadata{}, ErrTooLarge
	}
	var compressed bytes.Buffer
	w := gzip.NewWriter(&compressed)
	if _, err := w.Write(redacted); err != nil {
		return Metadata{}, err
	}
	if err := w.Close(); err != nil {
		return Metadata{}, err
	}
	object := ObjectInfo{Size: int64(compressed.Len()), SHA256: sha256.Sum256(compressed.Bytes())}
	if object.Size > s.limits.MaxObjectBytes {
		return Metadata{}, ErrTooLarge
	}
	row, err := s.repo.Reserve(ctx, Metadata{
		Identity: id, Object: object, RawBytes: int64(len(redacted)), Truncated: truncated,
		State: Pending, RecoverAfter: now.Add(s.limits.PendingTTL), RetainUntil: now.Add(s.limits.Retention),
	}, s.limits)
	if err != nil {
		return Metadata{}, err
	}
	if !s.now().Before(row.RetainUntil) || row.State == Retiring {
		return Metadata{}, ErrExpired
	}
	if row.State == Ready {
		return row, nil
	}
	if err := s.objects.Put(ctx, id.key(), compressed.Bytes(), object); err != nil {
		return Metadata{}, err
	}
	return s.repo.Publish(ctx, id, s.now().UTC())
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
	var integrityErr error
	if row.State == Pending && now.Before(row.RetainUntil) {
		info, err := s.objects.Stat(ctx, key)
		if err == nil && info == row.Object {
			_, err = s.repo.Publish(ctx, row.Identity, s.now().UTC())
			if errors.Is(err, ErrExpired) {
				return nil // Concurrent retirement already owns cleanup.
			}
			return err
		}
		if err == nil {
			integrityErr = ErrIntegrity
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	retired, err := s.repo.Retire(ctx, row.Identity, now)
	if err != nil || !retired {
		return errors.Join(integrityErr, err)
	}
	if err := s.objects.SealAndDelete(ctx, key); err != nil {
		return errors.Join(integrityErr, err)
	}
	return errors.Join(integrityErr, s.repo.Removed(ctx, row.Identity))
}
