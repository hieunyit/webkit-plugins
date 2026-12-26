-- +goose Up
-- Claim plan stability (docs/load/report-2026-12-29-claim-plan.md). The claim statement looked for a runner's queued or
-- claimed attempts through the status index of the whole table (every runner's open work, probed one target at a time)
-- or through the runner's whole target history, so its cost followed the number of open attempts of all runners or the
-- age of the ledger, and the planner switched between the two. runner_id on the attempt lets the candidate list start at
-- the runner's own open attempts (index in 00033). Nullable and without a default: catalog-only change. Only open
-- attempts are backfilled: a finished attempt is never claimed, and the open set is small. An attempt inserted with a
-- NULL runner_id (a replica still on the older build during a rolling upgrade) is still seen by the claim statement,
-- which reads `runner_id = $1 OR runner_id IS NULL` (the NULL part of the index is empty once all replicas are
-- upgraded). 00001-00031 are unchanged.
ALTER TABLE cronhub.execution_attempts ADD COLUMN runner_id UUID;

UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.finished_at IS NULL AND a.runner_id IS NULL;

-- +goose Down
ALTER TABLE cronhub.execution_attempts DROP COLUMN runner_id;
