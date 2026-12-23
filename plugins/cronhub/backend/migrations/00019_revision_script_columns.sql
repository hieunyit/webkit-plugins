-- +goose Up
-- Managed scripts, long runs, overlap policy, root and self-approval (docs/architecture/managed-scripts.md
-- sections 3.1, 5.2, 6.1). Every new column has a default that keeps today's behaviour, so 0.5 code keeps working
-- on this schema as long as no script revision exists (section 6.8).

-- A script revision pins an exact version and digest. MATCH FULL refuses a half-NULL pair, which the default
-- MATCH SIMPLE would let through unchecked.
ALTER TABLE cronhub.job_revisions
    ADD COLUMN task_kind TEXT NOT NULL DEFAULT 'catalog' CHECK (task_kind IN ('catalog', 'script')),
    ADD COLUMN script_version_id UUID,
    ADD COLUMN script_digest BYTEA,
    ADD COLUMN run_as TEXT NOT NULL DEFAULT 'catalog'
        CHECK (char_length(run_as) BETWEEN 1 AND 64 AND run_as !~ '[[:space:][:cntrl:]]'),
    ADD COLUMN arguments JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(arguments) = 'object'),
    -- Existing revisions are migrated with 3600 (the old one-hour limit). A new revision gets
    -- min(21600, workspace max_run_cap_seconds) from the application.
    ADD COLUMN max_run_seconds INTEGER NOT NULL DEFAULT 3600 CHECK (max_run_seconds BETWEEN 60 AND 21600),
    ADD COLUMN concurrency_policy TEXT NOT NULL DEFAULT 'skip' CHECK (concurrency_policy IN ('skip', 'queue', 'parallel')),
    ADD COLUMN max_parallel SMALLINT NOT NULL DEFAULT 1 CHECK (max_parallel BETWEEN 1 AND 8),
    ADD CONSTRAINT job_revisions_parallel_matches_policy CHECK ((concurrency_policy = 'parallel') = (max_parallel >= 2)),
    ADD CONSTRAINT job_revisions_script_version_fk FOREIGN KEY (script_version_id, script_digest)
        REFERENCES cronhub.script_versions (id, sha256) MATCH FULL,
    ALTER COLUMN catalog_id DROP NOT NULL,
    ALTER COLUMN catalog_version DROP NOT NULL,
    ADD CONSTRAINT job_revisions_catalog_ref CHECK (
        (task_kind = 'catalog') = (catalog_id IS NOT NULL AND catalog_version IS NOT NULL)),
    ADD CONSTRAINT job_revisions_script_ref CHECK (
        (task_kind = 'script') = (script_version_id IS NOT NULL AND script_digest IS NOT NULL));

-- Self-approval (D4). The column CHECK (decided_by <> revision_author) of 00006 names two columns, so PostgreSQL
-- auto-names it job_approvals_check (not job_approvals_decided_by_check, which the ADR draft assumed). Drop it by
-- that exact name: no IF EXISTS, no dynamic SQL. approval_kind must be true: self exactly when approver = author.
ALTER TABLE cronhub.job_approvals DROP CONSTRAINT job_approvals_check;
ALTER TABLE cronhub.job_approvals
    ADD COLUMN approval_kind TEXT NOT NULL DEFAULT 'independent' CHECK (approval_kind IN ('independent', 'self')),
    ADD COLUMN script_author_approved BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT job_approvals_kind_matches_author CHECK ((approval_kind = 'self') = (decided_by = revision_author));

-- Manual overrides, their digest (idempotency fingerprint) and the digest of the merged effective arguments
-- (root_new_digest, section 4.3). effective_args_digest is distinct from arguments_digest.
-- job_executions is the largest table: the CHECKs are added NOT VALID (all existing rows are NULL, so they hold)
-- to avoid a full-table scan under ACCESS EXCLUSIVE. They are enforced for every new or updated row.
ALTER TABLE cronhub.job_executions
    ADD COLUMN arguments JSONB,
    ADD COLUMN arguments_digest BYTEA,
    ADD COLUMN effective_args_digest BYTEA;
ALTER TABLE cronhub.job_executions
    ADD CONSTRAINT job_executions_arguments_object CHECK (arguments IS NULL OR jsonb_typeof(arguments) = 'object') NOT VALID,
    ADD CONSTRAINT job_executions_arguments_digest_len CHECK (arguments_digest IS NULL OR octet_length(arguments_digest) = 32) NOT VALID,
    ADD CONSTRAINT job_executions_effective_args_digest_len CHECK (effective_args_digest IS NULL OR octet_length(effective_args_digest) = 32) NOT VALID;

-- First start of (runner, code, account, arguments) as root; read by the incident pass.
CREATE TABLE cronhub.root_first_starts (
    runner_id UUID NOT NULL REFERENCES cronhub.runners (id),
    code_ref TEXT NOT NULL CHECK (btrim(code_ref) <> ''),
    run_as TEXT NOT NULL CHECK (btrim(run_as) <> ''),
    effective_args_digest BYTEA NOT NULL CHECK (octet_length(effective_args_digest) = 32),
    first_started_at TIMESTAMPTZ NOT NULL,
    -- No foreign key: attempts are subject to retention, and this row must outlive them.
    attempt_id UUID,
    PRIMARY KEY (runner_id, code_ref, run_as, effective_args_digest)
);
CREATE INDEX root_first_starts_recent ON cronhub.root_first_starts (first_started_at);

-- Workspace ceiling for max_run_seconds (D6), lowered with cronhub:manage.
ALTER TABLE cronhub.scope_settings
    ADD COLUMN max_run_cap_seconds INTEGER NOT NULL DEFAULT 21600 CHECK (max_run_cap_seconds BETWEEN 60 AND 21600);

-- What the runner advertises (section 4.2): accounts, root, interpreters, slots, max_run_seconds, managed_scripts.
ALTER TABLE cronhub.runner_bindings
    ADD COLUMN profile JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(profile) = 'object');

-- +goose Down
ALTER TABLE cronhub.runner_bindings DROP COLUMN profile;
ALTER TABLE cronhub.scope_settings DROP COLUMN max_run_cap_seconds;
DROP TABLE cronhub.root_first_starts;
ALTER TABLE cronhub.job_executions DROP COLUMN effective_args_digest, DROP COLUMN arguments_digest, DROP COLUMN arguments;
-- Fails when a self-approval exists: roll forward, or remove the offending approvals deliberately first.
ALTER TABLE cronhub.job_approvals
    DROP CONSTRAINT job_approvals_kind_matches_author,
    DROP COLUMN script_author_approved,
    DROP COLUMN approval_kind;
ALTER TABLE cronhub.job_approvals ADD CONSTRAINT job_approvals_check CHECK (decided_by <> revision_author);
-- Fails when a script revision exists (catalog_id would be NULL): section 6.8, roll forward instead.
ALTER TABLE cronhub.job_revisions
    DROP CONSTRAINT job_revisions_script_ref,
    DROP CONSTRAINT job_revisions_catalog_ref,
    DROP CONSTRAINT job_revisions_script_version_fk,
    DROP CONSTRAINT job_revisions_parallel_matches_policy,
    ALTER COLUMN catalog_version SET NOT NULL,
    ALTER COLUMN catalog_id SET NOT NULL,
    DROP COLUMN max_parallel,
    DROP COLUMN concurrency_policy,
    DROP COLUMN max_run_seconds,
    DROP COLUMN arguments,
    DROP COLUMN run_as,
    DROP COLUMN script_digest,
    DROP COLUMN script_version_id,
    DROP COLUMN task_kind;
