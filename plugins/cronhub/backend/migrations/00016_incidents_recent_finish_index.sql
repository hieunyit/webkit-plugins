-- +goose NO TRANSACTION
-- +goose Up
-- The incident job looks at attempts that finished in the last day. CONCURRENTLY: execution_attempts is the busiest table
-- of the plugin, so the build must not block claims and results on upgrade (no transaction, own file: the migration
-- runner lifts lock_timeout only around files that hold nothing but index builds).
-- A failed concurrent build leaves an INVALID index that IF NOT EXISTS would skip forever, so drop first (docs/guides/postgres-tuning.md).
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempts_recent_finish;
CREATE INDEX CONCURRENTLY attempts_recent_finish ON cronhub.execution_attempts (finished_at DESC) WHERE finished_at IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempts_recent_finish;
