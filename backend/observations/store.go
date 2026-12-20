package observations

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
)

const (
	maxSnapshotEntries = 500
	maxCalendarLen     = 20
	maxTZLen           = 64
	sqlLoadSnapshot    = `SELECT version, entries FROM cronhub.runners WHERE id = $1::uuid AND scope_id = $2::uuid`
	sqlLockSnapshot    = `SELECT version, entries FROM cronhub.runners WHERE id = $1::uuid AND scope_id = $2::uuid FOR UPDATE`
	sqlSaveSnapshot    = `UPDATE cronhub.runners SET version = $3, entries = $4::jsonb WHERE id = $1::uuid AND scope_id = $2::uuid`
)

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) Load(ctx context.Context, tx pgx.Tx, scope, runner string) (*Snapshot, error) {
	return scanSnapshot(tx.QueryRow(ctx, sqlLoadSnapshot, runner, scope), scope, runner)
}

func (s *Store) Apply(ctx context.Context, tx pgx.Tx, scope, runner string, next Snapshot) (Diff, error) {
	if next.Version < 1 || next.Version > math.MaxInt64 {
		return Diff{}, ErrVersionConflict
	}
	if len(next.Entries) > maxSnapshotEntries {
		return Diff{}, ErrInvalidEntry
	}
	for _, e := range next.Entries {
		if len(e.Calendar) > maxCalendarLen || len(e.TZ) > maxTZLen {
			return Diff{}, ErrInvalidEntry
		}
	}
	prev, err := scanSnapshot(tx.QueryRow(ctx, sqlLockSnapshot, runner, scope), scope, runner)
	if err != nil {
		return Diff{}, err
	}
	diff, err := Reconcile(scope, runner, prev, next)
	if err != nil {
		return Diff{}, err
	}
	if prev != nil && next.Version == prev.Version {
		return Diff{}, nil
	}
	entries := next.Entries
	if entries == nil {
		entries = []Entry{}
	}
	payload, err := json.Marshal(entries)
	if err != nil {
		return Diff{}, err
	}
	if _, err := tx.Exec(ctx, sqlSaveSnapshot, runner, scope, int64(next.Version), payload); err != nil {
		return Diff{}, err
	}
	return diff, nil
}

func scanSnapshot(row pgx.Row, scope, runner string) (*Snapshot, error) {
	var ver *int64
	var raw []byte
	if err := row.Scan(&ver, &raw); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInvalidScope
		}
		return nil, err
	}
	if ver == nil {
		return nil, nil
	}
	var entries []Entry
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, err
		}
	}
	return &Snapshot{ScopeID: scope, RunnerID: runner, Version: uint64(*ver), Entries: entries}, nil
}
