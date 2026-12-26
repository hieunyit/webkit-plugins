-- +goose NO TRANSACTION
-- +goose Up
-- The runner's open attempts, for the claim statement (00032, 00033). Partial on finished_at IS NULL like 00023: the open set is
-- small, not growing with the age of the ledger. status second so the candidate list (queued, claimed) and the overlap list
-- (every open status) both read it. CONCURRENTLY, own file and no transaction, like 00023; drop first because a failed
-- concurrent build leaves an INVALID index that IF NOT EXISTS would skip forever.
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempts_open_by_runner;
CREATE INDEX CONCURRENTLY attempts_open_by_runner ON cronhub.execution_attempts (runner_id, status) WHERE finished_at IS NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS cronhub.attempts_open_by_runner;
