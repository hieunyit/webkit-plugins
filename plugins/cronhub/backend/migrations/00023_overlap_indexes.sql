-- +goose NO TRANSACTION
-- +goose Up
-- The overlap policy asks which attempts of a job are unfinished (docs/architecture/managed-scripts.md section 3.3). The
-- partial index finds the small set of unfinished attempts without walking the busiest table; their targets are reached by
-- primary key. CONCURRENTLY, own file and no transaction, like 00020: execution_attempts is the busiest table. A failed
-- concurrent build leaves an INVALID index that IF NOT EXISTS would skip forever, so drop first
-- (docs/guides/postgres-tuning.md). A (job_id, runner_id) index on execution_targets was measured and dropped: no plan
-- chooses it once the counts are read from the unfinished attempts (docs/load/claim-plan-2026-12-24.md).
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempts_unfinished_by_target;
CREATE INDEX CONCURRENTLY attempts_unfinished_by_target ON cronhub.execution_attempts (target_id) WHERE finished_at IS NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempts_unfinished_by_target;
