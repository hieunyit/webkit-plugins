-- +goose Up
-- Per-scope script quota counters (docs/architecture/managed-scripts.md section 6.1: at most 500 scripts, 20 000
-- versions and 512 MiB of content per scope). The write transaction upserts this row, so concurrent writers of one
-- scope serialize on its row lock and the limits hold without scanning script_versions. scope_settings is not used
-- because its row does not exist until a manager saves settings. The limits live in Go, not in CHECKs, so a later
-- release can raise them without a migration.
CREATE TABLE cronhub.script_quota (
    scope_id UUID PRIMARY KEY,
    script_count INTEGER NOT NULL DEFAULT 0 CHECK (script_count >= 0),
    version_count INTEGER NOT NULL DEFAULT 0 CHECK (version_count >= 0),
    script_bytes BIGINT NOT NULL DEFAULT 0 CHECK (script_bytes >= 0)
);

INSERT INTO cronhub.script_quota (scope_id, script_count, version_count, script_bytes)
SELECT s.scope_id, count(DISTINCT s.id), count(v.id), coalesce(sum(octet_length(v.content)), 0)
FROM cronhub.scripts s LEFT JOIN cronhub.script_versions v ON v.script_id = s.id
GROUP BY s.scope_id;

-- +goose Down
-- Counters only: dropping them loses nothing that script_versions does not hold.
DROP TABLE cronhub.script_quota;
