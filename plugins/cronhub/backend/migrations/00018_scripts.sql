-- +goose Up
-- Managed scripts (docs/architecture/managed-scripts.md section 6.1). Schema only: no API or behaviour uses these
-- tables yet. Scripts belong to a scope, not to an environment.
CREATE TABLE cronhub.scripts (
    id UUID PRIMARY KEY,
    scope_id UUID NOT NULL,
    slug TEXT NOT NULL CHECK (btrim(slug) <> ''),
    name TEXT NOT NULL CHECK (btrim(name) <> ''),
    description TEXT NOT NULL DEFAULT '',
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    create_reason TEXT NOT NULL,
    archived_by UUID,
    archived_at TIMESTAMPTZ,
    archive_reason TEXT,
    UNIQUE (scope_id, slug),
    CHECK (num_nonnulls(archived_by, archived_at, archive_reason) IN (0, 3))
);

-- Insert-only by convention (a plugin role owns its tables and may not GRANT or REVOKE). The database itself
-- guarantees that content and digest agree, and the composite foreign key of job_revisions keeps a referenced
-- version from being deleted or having its id or digest changed.
CREATE TABLE cronhub.script_versions (
    id UUID PRIMARY KEY,
    script_id UUID NOT NULL REFERENCES cronhub.scripts (id),
    version_number INTEGER NOT NULL CHECK (version_number >= 1),
    content BYTEA NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 262144),
    sha256 BYTEA NOT NULL,
    interpreter TEXT NOT NULL CHECK (interpreter IN ('bash', 'sh', 'python3')),
    parameters JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(parameters) = 'array' AND jsonb_array_length(parameters) <= 32),
    parent_version_id UUID,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    reason TEXT NOT NULL,
    UNIQUE (script_id, version_number),
    UNIQUE (id, sha256),
    UNIQUE (script_id, id),
    -- The parent must be a version of the same script.
    FOREIGN KEY (script_id, parent_version_id) REFERENCES cronhub.script_versions (script_id, id),
    CONSTRAINT script_versions_sha256_matches_content CHECK (sha256 = sha256(content)),
    CHECK (parent_version_id IS NULL OR parent_version_id <> id)
);

-- Kill of a known-bad version (section 6.7). Kept apart so the version row stays insert-only.
CREATE TABLE cronhub.script_version_revocations (
    script_version_id UUID PRIMARY KEY REFERENCES cronhub.script_versions (id),
    revoked_by UUID NOT NULL,
    revoked_at TIMESTAMPTZ NOT NULL,
    revoke_reason TEXT NOT NULL CHECK (btrim(revoke_reason) <> '')
);

-- +goose Down
-- Refuse, on purpose, while any script exists: dropping the tables would silently delete script content. The
-- CHECK (false) is validated against existing rows, so it fails with 23514 unless the table is empty.
ALTER TABLE cronhub.scripts ADD CONSTRAINT scripts_down_requires_empty CHECK (false);
DROP TABLE cronhub.script_version_revocations;
DROP TABLE cronhub.script_versions;
DROP TABLE cronhub.scripts;
