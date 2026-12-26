-- +goose NO TRANSACTION
-- +goose Up
-- Ledger retention (README, Data retention): a background job deletes finished executions older than 30 days with
-- everything that hangs off them, oldest first, in small batches. NUMBERING: 00032-00034 belong to the unmerged
-- perf/cronhub-claim-plan-flip branch; if this file merges first it is renumbered.
-- Two indexes, built CONCURRENTLY like 00020 and 00023 (job_executions is the largest table; no transaction, own file;
-- a failed concurrent build leaves an INVALID index that IF NOT EXISTS would skip forever, so drop first,
-- docs/guides/postgres-tuning.md). 00001-00031 are unchanged.
-- 1. The age scan walks executions by (created_at, id), oldest first. No existing index leads with created_at
--    (execution_history and executions_by_job lead with the scope or the job).
-- 2. The self reference (job_id, parent_id) of a rerun has no index: deleting an execution looks for its reruns (the
--    sweep, and the foreign key check itself), which would otherwise read every execution of the job.
DROP INDEX CONCURRENTLY IF EXISTS cronhub.executions_by_age;
CREATE INDEX CONCURRENTLY executions_by_age ON cronhub.job_executions (created_at, id);
DROP INDEX CONCURRENTLY IF EXISTS cronhub.executions_by_parent;
CREATE INDEX CONCURRENTLY executions_by_parent ON cronhub.job_executions (job_id, parent_id) WHERE parent_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS cronhub.executions_by_parent;
DROP INDEX CONCURRENTLY IF EXISTS cronhub.executions_by_age;
