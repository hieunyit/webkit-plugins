-- +goose NO TRANSACTION
-- +goose Up
-- Second half of 00032: give every remaining attempt (the finished history) its runner_id, outside the lock of the ALTER,
-- before 00034 builds the index. Without it the column is NULL for about all rows and the planner, which reads whole-column
-- statistics, estimates `runner_id = $1 OR runner_id IS NULL` as "nearly every row" and keeps the history-sized plans.
-- One-time cost: every attempt row is rewritten. Measured at 200 000 rows with the table's five indexes: no HOT update (the
-- new row version goes into every index), 8.6 s, about 119 MB of WAL (about 2.5 times the table), table 24 to 48 MB until
-- vacuum. Sixteen statements, one per sixteenth of the UUID space (ids are gen_random_uuid, so uniform; the ranges cover every
-- UUID exactly once, the last one has no upper bound). NO TRANSACTION runs each statement in autocommit: each range commits
-- alone (shorter row locks), lock_timeout stays at its default because the file has no CONCURRENTLY, and a 55P03 failure
-- redoes only the remaining ranges on rerun. Total WAL is unchanged. Idempotent (WHERE runner_id IS NULL): run it again by
-- hand after the last replica is upgraded (a replica on the previous build may have written open rows with a NULL runner_id).
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '00000000-0000-0000-0000-000000000000' AND a.id < '10000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '10000000-0000-0000-0000-000000000000' AND a.id < '20000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '20000000-0000-0000-0000-000000000000' AND a.id < '30000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '30000000-0000-0000-0000-000000000000' AND a.id < '40000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '40000000-0000-0000-0000-000000000000' AND a.id < '50000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '50000000-0000-0000-0000-000000000000' AND a.id < '60000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '60000000-0000-0000-0000-000000000000' AND a.id < '70000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '70000000-0000-0000-0000-000000000000' AND a.id < '80000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '80000000-0000-0000-0000-000000000000' AND a.id < '90000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= '90000000-0000-0000-0000-000000000000' AND a.id < 'a0000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= 'a0000000-0000-0000-0000-000000000000' AND a.id < 'b0000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= 'b0000000-0000-0000-0000-000000000000' AND a.id < 'c0000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= 'c0000000-0000-0000-0000-000000000000' AND a.id < 'd0000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= 'd0000000-0000-0000-0000-000000000000' AND a.id < 'e0000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= 'e0000000-0000-0000-0000-000000000000' AND a.id < 'f0000000-0000-0000-0000-000000000000';
UPDATE cronhub.execution_attempts a SET runner_id = t.runner_id
  FROM cronhub.execution_targets t WHERE t.id = a.target_id AND a.runner_id IS NULL AND a.id >= 'f0000000-0000-0000-0000-000000000000';

-- +goose Down
-- Nothing to undo: the values stay and the column is dropped by 00032's Down.
SELECT 1;
