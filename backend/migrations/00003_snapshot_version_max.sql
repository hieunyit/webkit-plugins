-- +goose Up
ALTER TABLE cronhub.runners
    ADD CONSTRAINT runners_snapshot_version_exact CHECK (version <= 9007199254740991);

-- +goose Down
ALTER TABLE cronhub.runners
    DROP CONSTRAINT IF EXISTS runners_snapshot_version_exact;
