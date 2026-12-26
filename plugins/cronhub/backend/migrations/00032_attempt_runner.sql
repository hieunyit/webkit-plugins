-- +goose Up
-- Claim plan stability (docs/load/report-2026-12-29-claim-plan.md). The claim statement looked for a runner's queued or
-- claimed attempts through the status index of the whole table (every runner's open work, probed one target at a time)
-- or through the runner's whole target history, so its cost followed the number of open attempts of all runners or the
-- age of the ledger, and the planner switched between the two. runner_id on the attempt lets the statement start at the
-- runner's own open attempts (index in 00034). Nullable and without a default: catalog-only change. Only the open attempts
-- are backfilled here (small, quick under the ALTER's lock); 00033 backfills the finished history in its own statement. An
-- attempt inserted with a NULL runner_id (a replica still on the previous build during a rolling upgrade) is still seen by the
-- claim statement, which also reads the runner_id IS NULL rows and checks the target's runner. 00001-00031 are unchanged.
ALTER TABLE cronhub.execution_attempts ADD COLUMN runner_id UUID;

UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.finished_at IS NULL AND a.runner_id IS NULL;

-- +goose Down
ALTER TABLE cronhub.execution_attempts DROP COLUMN runner_id;
