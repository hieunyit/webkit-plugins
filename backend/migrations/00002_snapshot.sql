-- +goose Up
ALTER TABLE cronhub.runners
    ADD COLUMN version BIGINT,
    ADD COLUMN entries JSONB,
    ADD CONSTRAINT runners_snapshot_consistent CHECK (
        (version IS NULL AND entries IS NULL)
        OR (
            version IS NOT NULL
            AND entries IS NOT NULL
            AND version >= 1
            AND jsonb_typeof(entries) = 'array'
            AND jsonb_array_length(entries) <= 500
        )
    );

-- +goose Down
ALTER TABLE cronhub.runners
    DROP CONSTRAINT IF EXISTS runners_snapshot_consistent,
    DROP COLUMN IF EXISTS entries,
    DROP COLUMN IF EXISTS version;
