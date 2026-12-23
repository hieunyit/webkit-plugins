-- +goose NO TRANSACTION
-- +goose Up
-- The lease renewal sweep (docs/architecture/managed-scripts.md 2.5) deletes the renewal rows of attempts finished more
-- than a day ago, oldest renewal first, in batches. Walking by renewed_at keeps each batch away from the rows of the
-- runs in flight. CONCURRENTLY: renewals are written every 40 s per running attempt, so the build must not block them
-- on upgrade (no transaction, own file: the migration runner lifts lock_timeout only around files that hold nothing
-- but index builds). A failed concurrent build leaves an INVALID index that IF NOT EXISTS would skip forever, so drop
-- first (docs/guides/postgres-tuning.md). 00001-00019 are unchanged.
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempt_lease_renewals_sweep;
CREATE INDEX CONCURRENTLY attempt_lease_renewals_sweep ON cronhub.attempt_lease_renewals (renewed_at);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempt_lease_renewals_sweep;
