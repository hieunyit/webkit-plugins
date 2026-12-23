-- +goose Up
-- Overlap policy for Central and Manual runs (docs/architecture/managed-scripts.md sections 3.2 and 3.3, PR B3).
-- not_after is the claim deadline of a queued attempt of a job with concurrency_policy 'queue': the tick (or the
-- Manual request) plus max_run_seconds plus 300 s. NULL keeps today's rule: the end of the tick's minute for a
-- schedule execution, no deadline for a Manual one. A nullable column without a default is a catalog-only change.
ALTER TABLE cronhub.execution_attempts ADD COLUMN not_after TIMESTAMPTZ;

-- +goose Down
ALTER TABLE cronhub.execution_attempts DROP COLUMN not_after;
