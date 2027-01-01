-- +goose Up
-- execution_attempts.runner_id is NOT NULL. 00032 added it nullable and the claim statement also read the runner_id IS NULL rows
-- (written by a replica on the previous build during a rolling upgrade); that branch is gone, and so is the backfill it needed.
-- This supersedes the NULL-handling comments of 00032-00034. Assumes no NULL rows (a database created from 00001 onward by a
-- build that sets runner_id on insert); the statement fails otherwise. attempts_open_by_runner (00034) stays: the claim reads it.
ALTER TABLE cronhub.execution_attempts ALTER COLUMN runner_id SET NOT NULL;

-- +goose Down
ALTER TABLE cronhub.execution_attempts ALTER COLUMN runner_id DROP NOT NULL;
