-- +goose NO TRANSACTION
-- +goose Up
-- The incident job looks at attempts that finished in the last day. CONCURRENTLY: execution_attempts is the busiest table
-- of the plugin, so the build must not block claims and results on upgrade (no transaction, own file: the migration
-- runner lifts lock_timeout only around files that hold nothing but index builds).
CREATE INDEX CONCURRENTLY IF NOT EXISTS attempts_recent_finish ON cronhub.execution_attempts (finished_at DESC) WHERE finished_at IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempts_recent_finish;
