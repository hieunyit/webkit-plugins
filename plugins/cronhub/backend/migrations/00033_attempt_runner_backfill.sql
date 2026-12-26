-- +goose NO TRANSACTION
-- +goose Up
-- Second half of 00032: give every remaining attempt (the finished history) its runner_id, in its own statement outside
-- the lock of the ALTER, before 00034 builds the index. Without it the column is NULL for about all rows and the planner,
-- which reads whole-column statistics, estimates `runner_id = $1 OR runner_id IS NULL` as "nearly every row" and keeps the
-- history-sized plans. One-time cost: every attempt row is rewritten (the table roughly doubles until vacuum removes the
-- old versions; HOT updates, no index contains runner_id yet). The statement is idempotent; run it again by hand after the
-- last replica is upgraded (a replica on the previous build may have written open rows with a NULL runner_id).
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL;

-- +goose Down
-- Nothing to undo: the values stay and the column is dropped by 00032's Down.
SELECT 1;
