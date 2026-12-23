-- +goose NO TRANSACTION
-- +goose Up
-- The overlap policy asks, per (job, runner), how many attempts are unfinished and whether one is unknown
-- (docs/architecture/managed-scripts.md section 3.3). A partial index cannot span two tables, so the predicate joins
-- the small set of unfinished attempts to their targets: attempts_unfinished_by_target finds them by target and
-- targets_by_job_runner finds the targets of one (job, runner). CONCURRENTLY, own file and no transaction, like 00020:
-- execution_attempts is the busiest table. A failed concurrent build leaves an INVALID index that IF NOT EXISTS would
-- skip forever, so drop first (docs/guides/postgres-tuning.md).
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempts_unfinished_by_target;
CREATE INDEX CONCURRENTLY attempts_unfinished_by_target ON cronhub.execution_attempts (target_id) WHERE finished_at IS NULL;
DROP INDEX CONCURRENTLY IF EXISTS cronhub.targets_by_job_runner;
CREATE INDEX CONCURRENTLY targets_by_job_runner ON cronhub.execution_targets (job_id, runner_id);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS cronhub.targets_by_job_runner;
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempts_unfinished_by_target;
