-- +goose Up
-- This quota covers the whole CronHub namespace, including pending uploads and
-- objects awaiting confirmed deletion.
CREATE TABLE cronhub.log_archive_usage (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    used_bytes BIGINT NOT NULL CHECK (used_bytes >= 0),
    used_objects BIGINT NOT NULL CHECK (used_objects >= 0)
);
INSERT INTO cronhub.log_archive_usage (used_bytes, used_objects) VALUES (0, 0);

CREATE SEQUENCE cronhub.log_archive_sweep;
CREATE TABLE cronhub.log_archives (
    scope_id UUID NOT NULL,
    attempt_id UUID NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('pending', 'ready', 'retiring', 'removed')),
    object_size BIGINT CHECK (object_size > 0),
    object_sha256 BYTEA CHECK (octet_length(object_sha256) = 32),
    raw_bytes BIGINT CHECK (raw_bytes >= 0),
    raw_sha256 BYTEA CHECK (octet_length(raw_sha256) = 32),
    truncated BOOLEAN,
    recover_after TIMESTAMPTZ,
    retain_until TIMESTAMPTZ,
    -- New rows join the sweep behind work that has already waited longer.
    sweep_order BIGINT NOT NULL DEFAULT nextval('cronhub.log_archive_sweep'),
    PRIMARY KEY (scope_id, attempt_id),
    CHECK (recover_after < retain_until),
    CHECK (num_nonnulls(object_size, object_sha256, raw_bytes, raw_sha256, truncated, recover_after, retain_until)
        = CASE WHEN state = 'removed' THEN 0 ELSE 7 END)
);
CREATE INDEX log_archives_expiry ON cronhub.log_archives (retain_until) WHERE state <> 'removed';
CREATE INDEX log_archives_recovery ON cronhub.log_archives (recover_after) WHERE state = 'pending';
CREATE INDEX log_archives_retiring ON cronhub.log_archives (sweep_order) WHERE state = 'retiring';

-- +goose Down
DROP TABLE cronhub.log_archives;
DROP SEQUENCE cronhub.log_archive_sweep;
DROP TABLE cronhub.log_archive_usage;
