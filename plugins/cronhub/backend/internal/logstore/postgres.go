package logstore

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresRepository stores archive metadata in CronHub's PostgreSQL schema.
// All replicas must use the same database and quota configuration.
type PostgresRepository struct {
	db *pgxpool.Pool
}

var _ Repository = (*PostgresRepository)(nil)

func NewPostgresRepository(db *pgxpool.Pool) (*PostgresRepository, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	return &PostgresRepository{db: db}, nil
}

const archiveFields = `scope_id, attempt_id, state, object_size, object_sha256,
	raw_bytes, raw_sha256, truncated, recover_after, retain_until`

const selectArchive = `SELECT ` + archiveFields + ` FROM cronhub.log_archives
	WHERE scope_id=$1 AND attempt_id=$2`

func scanArchive(row pgx.Row) (Metadata, error) {
	var m Metadata
	var objectSize, rawBytes *int64
	var objectHash, rawHash []byte
	var truncated *bool
	var recoverAfter, retainUntil *time.Time
	if err := row.Scan(&m.ScopeID, &m.AttemptID, &m.State, &objectSize, &objectHash,
		&rawBytes, &rawHash, &truncated, &recoverAfter, &retainUntil); err != nil {
		return Metadata{}, err
	}
	if m.State == "removed" {
		return Metadata{}, ErrExpired
	}
	m.Object.Size = *objectSize
	m.RawBytes = *rawBytes
	m.Truncated = *truncated
	copy(m.Object.SHA256[:], objectHash)
	copy(m.RawSHA256[:], rawHash)
	m.RecoverAfter = recoverAfter.UTC()
	m.RetainUntil = retainUntil.UTC()
	return m, nil
}

func archiveRow(row pgx.Row) (Metadata, error) {
	m, err := scanArchive(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Metadata{}, ErrNotFound
	}
	return m, err
}

func (p *PostgresRepository) Find(ctx context.Context, id Identity) (Metadata, error) {
	return archiveRow(p.db.QueryRow(ctx, selectArchive, id.ScopeID, id.AttemptID))
}

func lockArchiveUsage(ctx context.Context, tx pgx.Tx) (bytes, objects int64, err error) {
	err = tx.QueryRow(ctx, `SELECT used_bytes, used_objects FROM cronhub.log_archive_usage
		WHERE singleton FOR UPDATE`).Scan(&bytes, &objects)
	return
}

func (p *PostgresRepository) Reserve(ctx context.Context, m Metadata, limits Limits) (Metadata, error) {
	var saved Metadata
	err := pgx.BeginTxFunc(ctx, p.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		usedBytes, usedObjects, err := lockArchiveUsage(ctx, tx)
		if err != nil {
			return err
		}

		saved, err = archiveRow(tx.QueryRow(ctx, selectArchive, m.ScopeID, m.AttemptID))
		if err == nil {
			if !saved.samePayload(m) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}

		if m.ScopeID == uuid.Nil || m.AttemptID == uuid.Nil || m.State != Pending ||
			m.Object.Size < 1 || m.RawBytes < 0 || m.RecoverAfter.IsZero() ||
			!m.RecoverAfter.Truncate(time.Microsecond).Before(m.RetainUntil.Truncate(time.Microsecond)) {
			return ErrInvalid
		}
		if m.Object.Size > limits.QuotaBytes || usedBytes > limits.QuotaBytes-m.Object.Size ||
			usedObjects >= limits.QuotaObjects {
			return ErrQuota
		}

		saved, err = scanArchive(tx.QueryRow(ctx, `INSERT INTO cronhub.log_archives (`+archiveFields+`)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+archiveFields,
			m.ScopeID, m.AttemptID, m.State, m.Object.Size, m.Object.SHA256[:], m.RawBytes,
			m.RawSHA256[:], m.Truncated, m.RecoverAfter, m.RetainUntil))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE cronhub.log_archive_usage
			SET used_bytes=used_bytes+$1, used_objects=used_objects+1 WHERE singleton`, m.Object.Size)
		return err
	})
	if err != nil {
		return Metadata{}, err
	}
	return saved, nil
}

func (p *PostgresRepository) Publish(ctx context.Context, id Identity, now time.Time) (Metadata, error) {
	m, err := scanArchive(p.db.QueryRow(ctx, `UPDATE cronhub.log_archives SET state='ready'
		WHERE scope_id=$1 AND attempt_id=$2 AND state IN ('pending','ready') AND retain_until>$3
		RETURNING `+archiveFields, id.ScopeID, id.AttemptID, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return Metadata{}, ErrExpired
	}
	return m, err
}

func (p *PostgresRepository) Due(ctx context.Context, now time.Time, limit int) ([]Metadata, error) {
	if limit < 1 || limit > 1000 {
		return nil, ErrInvalid
	}
	// Row locks spread a concurrent sweep across distinct rows. Persist the
	// sweep order even if a collector loses its response or cannot process a row.
	rows, err := p.db.Query(ctx, `WITH due AS (
		SELECT scope_id, attempt_id, (state='retiring' OR retain_until<=$1) AS expired, sweep_order
		FROM cronhub.log_archives
		WHERE state<>'removed' AND (state='retiring' OR retain_until<=$1 OR
			(state='pending' AND recover_after<=$1))
		ORDER BY expired DESC, sweep_order, scope_id, attempt_id LIMIT $2 FOR UPDATE SKIP LOCKED
	), rotated AS (
		UPDATE cronhub.log_archives SET sweep_order=nextval('cronhub.log_archive_sweep')
		WHERE (scope_id, attempt_id) IN (SELECT scope_id, attempt_id FROM due)
		RETURNING `+archiveFields+`
	)
	SELECT `+archiveFields+` FROM rotated JOIN due USING (scope_id, attempt_id)
	ORDER BY due.expired DESC, due.sweep_order, scope_id, attempt_id`, now, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Metadata, error) {
		return scanArchive(row)
	})
}

func (p *PostgresRepository) Retire(ctx context.Context, id Identity, now time.Time) (bool, error) {
	tag, err := p.db.Exec(ctx, `UPDATE cronhub.log_archives SET state='retiring'
		WHERE scope_id=$1 AND attempt_id=$2 AND state<>'removed' AND (state='retiring' OR retain_until<=$3)`,
		id.ScopeID, id.AttemptID, now)
	return tag.RowsAffected() != 0, err
}

func (p *PostgresRepository) Removed(ctx context.Context, id Identity) error {
	return pgx.BeginTxFunc(ctx, p.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, _, err := lockArchiveUsage(ctx, tx); err != nil {
			return err
		}
		var size int64
		err := tx.QueryRow(ctx, `WITH retiring AS (
				SELECT scope_id, attempt_id, object_size FROM cronhub.log_archives
				WHERE scope_id=$1 AND attempt_id=$2 AND state='retiring' FOR UPDATE
			)
			UPDATE cronhub.log_archives a SET state='removed', object_size=NULL, object_sha256=NULL,
				raw_bytes=NULL, raw_sha256=NULL, truncated=NULL, recover_after=NULL, retain_until=NULL, sweep_order=0
			FROM retiring r WHERE a.scope_id=r.scope_id AND a.attempt_id=r.attempt_id
			RETURNING r.object_size`,
			id.ScopeID, id.AttemptID).Scan(&size)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE cronhub.log_archive_usage
			SET used_bytes=used_bytes-$1, used_objects=used_objects-1 WHERE singleton`, size)
		return err
	})
}
