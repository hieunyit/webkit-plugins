-- +goose NO TRANSACTION
-- +goose Up
-- Revisions by pinned script version (PR B6, docs/architecture/managed-scripts.md section 6.8): the machine fetch
-- authorization and the revoke effects look up the revisions that pin a version. Partial, because catalog revisions
-- (the vast majority) have no version. CONCURRENTLY in its own no-transaction file so the build never blocks
-- revision writes on upgrade; a failed concurrent build leaves an INVALID index that IF NOT EXISTS would skip forever,
-- so drop first (docs/guides/postgres-tuning.md). 00001-00024 are unchanged.
DROP INDEX CONCURRENTLY IF EXISTS cronhub.job_revisions_script_version;
CREATE INDEX CONCURRENTLY job_revisions_script_version ON cronhub.job_revisions (script_version_id) WHERE script_version_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS cronhub.job_revisions_script_version;
