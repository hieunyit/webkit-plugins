-- +goose Up
CREATE TABLE IF NOT EXISTS cronhub.runners (
    id UUID PRIMARY KEY,
    scope_id UUID NOT NULL,
    name TEXT NOT NULL,
    env TEXT NOT NULL,
    last_seen_at TIMESTAMPTZ,
    CONSTRAINT runners_scope_env_name_unique UNIQUE (scope_id, env, name)
);

-- +goose Down
DROP TABLE IF EXISTS cronhub.runners;
