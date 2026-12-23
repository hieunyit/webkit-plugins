-- +goose Up
-- Support the list filters of docs/plans/cronhub-ui.md: every list is keyset-ordered inside one scope, and the
-- run list narrows by job, runner and attempt status. Plain indexes: goose runs each migration in a transaction.
CREATE INDEX jobs_scope_history ON cronhub.jobs (scope_id, created_at DESC, id DESC);
CREATE INDEX runners_scope_name ON cronhub.runners (scope_id, name, id);
CREATE INDEX executions_by_job ON cronhub.job_executions (job_id, created_at DESC, id DESC);
CREATE INDEX executions_by_trigger ON cronhub.job_executions (scope_id, trigger_kind, created_at DESC, id DESC);
CREATE INDEX targets_by_runner ON cronhub.execution_targets (runner_id, execution_id);
CREATE INDEX attempts_by_status ON cronhub.execution_attempts (status, target_id);

-- +goose Down
DROP INDEX cronhub.attempts_by_status;
DROP INDEX cronhub.targets_by_runner;
DROP INDEX cronhub.executions_by_trigger;
DROP INDEX cronhub.executions_by_job;
DROP INDEX cronhub.runners_scope_name;
DROP INDEX cronhub.jobs_scope_history;
