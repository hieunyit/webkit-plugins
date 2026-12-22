-- +goose Up
CREATE TABLE IF NOT EXISTS cronhub.jobs (
    id UUID PRIMARY KEY,
    scope_id UUID NOT NULL,
    env TEXT NOT NULL CHECK (env = lower(env)),
    slug TEXT NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    active_revision_id UUID,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    create_reason TEXT NOT NULL,
    pause_requested_by UUID,
    pause_requested_at TIMESTAMPTZ,
    pause_reason TEXT,
    archived_by UUID,
    archived_at TIMESTAMPTZ,
    archive_reason TEXT,
    UNIQUE (scope_id, env, slug),
    CHECK (num_nonnulls(pause_requested_by, pause_requested_at, pause_reason) IN (0, 3)),
    CHECK (num_nonnulls(archived_by, archived_at, archive_reason) IN (0, 3))
);

-- Revision and lifecycle history is insert-only through the governance domain.
CREATE TABLE IF NOT EXISTS cronhub.job_revisions (
    id UUID PRIMARY KEY,
    job_id UUID NOT NULL REFERENCES cronhub.jobs (id),
    revision_number BIGINT NOT NULL CHECK (revision_number >= 1),
    catalog_id TEXT NOT NULL,
    catalog_version TEXT NOT NULL,
    policy_id TEXT NOT NULL,
    policy_version TEXT NOT NULL,
    schedule TEXT,
    timezone TEXT,
    mode TEXT NOT NULL CHECK (mode IN ('local', 'central', 'manual')),
    target_mode TEXT NOT NULL CHECK (target_mode IN ('pinned', 'fan_out')),
    target_ids UUID[] NOT NULL,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    create_reason TEXT NOT NULL,
    rollback_of_id UUID,
    UNIQUE (job_id, revision_number),
    UNIQUE (job_id, id, created_by),
    CHECK (
        (mode = 'manual' AND schedule IS NULL AND timezone IS NULL)
        OR (mode IN ('local', 'central') AND schedule IS NOT NULL AND timezone IS NOT NULL)
    ),
    CHECK (
        array_ndims(target_ids) = 1
        AND cardinality(target_ids) >= 1
        AND array_position(target_ids, NULL) IS NULL
        AND (target_mode = 'fan_out' OR cardinality(target_ids) = 1)
    ),
    CHECK (rollback_of_id <> id)
);

CREATE TABLE IF NOT EXISTS cronhub.job_submissions (
    job_id UUID NOT NULL,
    revision_id UUID NOT NULL,
    revision_author UUID NOT NULL,
    submitted_by UUID NOT NULL,
    submitted_at TIMESTAMPTZ NOT NULL,
    reason TEXT NOT NULL,
    PRIMARY KEY (job_id, revision_id),
    UNIQUE (job_id, revision_id, revision_author),
    FOREIGN KEY (job_id, revision_id, revision_author)
        REFERENCES cronhub.job_revisions (job_id, id, created_by)
);

CREATE TABLE IF NOT EXISTS cronhub.job_approvals (
    job_id UUID NOT NULL,
    revision_id UUID NOT NULL,
    revision_author UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approve', 'reject')),
    decided_by UUID NOT NULL CHECK (decided_by <> revision_author),
    decided_at TIMESTAMPTZ NOT NULL,
    reason TEXT NOT NULL,
    PRIMARY KEY (job_id, revision_id),
    UNIQUE (job_id, revision_id, decision),
    FOREIGN KEY (job_id, revision_id, revision_author)
        REFERENCES cronhub.job_submissions (job_id, revision_id, revision_author)
);

CREATE TABLE IF NOT EXISTS cronhub.job_publications (
    job_id UUID NOT NULL,
    revision_id UUID NOT NULL,
    decision TEXT NOT NULL DEFAULT 'approve' CHECK (decision = 'approve'),
    published_by UUID NOT NULL,
    published_at TIMESTAMPTZ NOT NULL,
    reason TEXT NOT NULL,
    PRIMARY KEY (job_id, revision_id),
    FOREIGN KEY (job_id, revision_id, decision)
        REFERENCES cronhub.job_approvals (job_id, revision_id, decision)
);

ALTER TABLE cronhub.jobs
    ADD CONSTRAINT jobs_active_revision_published
    FOREIGN KEY (id, active_revision_id)
    REFERENCES cronhub.job_publications (job_id, revision_id);

ALTER TABLE cronhub.job_revisions
    ADD CONSTRAINT job_revisions_rollback_source_published
    FOREIGN KEY (job_id, rollback_of_id)
    REFERENCES cronhub.job_publications (job_id, revision_id);

-- +goose Down
ALTER TABLE cronhub.jobs DROP CONSTRAINT jobs_active_revision_published;
ALTER TABLE cronhub.job_revisions DROP CONSTRAINT job_revisions_rollback_source_published;
DROP TABLE cronhub.job_publications;
DROP TABLE cronhub.job_approvals;
DROP TABLE cronhub.job_submissions;
DROP TABLE cronhub.job_revisions;
DROP TABLE cronhub.jobs;
