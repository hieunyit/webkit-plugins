-- +goose Up
-- Memory policy of task units (docs/architecture/runner-privilege.md 2.1, Q5): a revision may carry a per-job memory
-- limit, in bytes. NULL (every existing row, and the default) means "the machine default": 80 % of the host's RAM, or
-- the administrator's fixed cap in runner.json. The runner's launcher enforces min(memory_max, machine cap) itself.
-- The bounds are 64 MiB and 1 TiB (the same numbers as backend maxMemoryMax and minMemoryMax); only a script revision
-- may carry one for now, because a catalog task that does not run through the launcher has no unit of its own to
-- limit. The column is nullable and every existing row is NULL, so the CHECKs are added NOT VALID (no scan under the
-- lock) and still bind every later write. 00001-00028 are unchanged.
ALTER TABLE cronhub.job_revisions ADD COLUMN memory_max BIGINT;
ALTER TABLE cronhub.job_revisions ADD CONSTRAINT job_revisions_memory_max_check
    CHECK (memory_max IS NULL OR memory_max BETWEEN 67108864 AND 1099511627776) NOT VALID;
ALTER TABLE cronhub.job_revisions ADD CONSTRAINT job_revisions_memory_max_kind_check
    CHECK (memory_max IS NULL OR task_kind = 'script') NOT VALID;

-- +goose Down
ALTER TABLE cronhub.job_revisions DROP CONSTRAINT job_revisions_memory_max_kind_check;
ALTER TABLE cronhub.job_revisions DROP CONSTRAINT job_revisions_memory_max_check;
ALTER TABLE cronhub.job_revisions DROP COLUMN memory_max;
