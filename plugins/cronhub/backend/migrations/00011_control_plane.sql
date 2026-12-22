-- +goose Up
CREATE TABLE IF NOT EXISTS cronhub.scope_settings (
    scope_id uuid PRIMARY KEY,
    version bigint NOT NULL CHECK (version > 0),
    catalog_id text NOT NULL,
    catalog_version text NOT NULL,
    policy_id text NOT NULL,
    policy_version text NOT NULL
);
CREATE TABLE IF NOT EXISTS cronhub.mutation_receipts (
    scope_id uuid NOT NULL,
    actor_id uuid NOT NULL,
    operation text NOT NULL,
    request_key uuid NOT NULL,
    fingerprint bytea NOT NULL,
    response jsonb,
    PRIMARY KEY (scope_id, actor_id, operation, request_key)
);
-- A historical observation does not enroll a machine.
CREATE TABLE IF NOT EXISTS cronhub.runner_bindings (
    runner_id uuid PRIMARY KEY REFERENCES cronhub.runners(id),
    service_account_id uuid NOT NULL,
    catalog jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(catalog)='array'),
    generation bigint NOT NULL CHECK(generation>0),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    revoked_at timestamptz,
    disabled_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS runner_active_account ON cronhub.runner_bindings(service_account_id) WHERE revoked_at IS NULL;
CREATE TABLE IF NOT EXISTS cronhub.online_claims (
    attempt_id uuid PRIMARY KEY REFERENCES cronhub.execution_attempts(id),
    generation bigint NOT NULL CHECK (generation > 0)
);
CREATE TABLE IF NOT EXISTS cronhub.attempt_results (
    attempt_id uuid NOT NULL REFERENCES cronhub.execution_attempts(id),
    source_id uuid NOT NULL,
    status text NOT NULL CHECK(status IN ('succeeded','failed','timed_out','cancelled','policy_denied','unknown')),
    fingerprint bytea NOT NULL,
    exit_code integer,
    output text NOT NULL CHECK(octet_length(output) <= 65536),
    truncated boolean NOT NULL,
    PRIMARY KEY(attempt_id,source_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS one_unknown_report ON cronhub.attempt_results(attempt_id) WHERE status='unknown';
CREATE UNIQUE INDEX IF NOT EXISTS one_terminal_report ON cronhub.attempt_results(attempt_id) WHERE status<>'unknown';
CREATE TABLE IF NOT EXISTS cronhub.attempt_log_chunks (
 attempt_id uuid NOT NULL REFERENCES cronhub.execution_attempts(id),
 event_id uuid NOT NULL,
 seq integer NOT NULL CHECK(seq BETWEEN 0 AND 255),
 output text NOT NULL CHECK(octet_length(output) BETWEEN 1 AND 65536),
 PRIMARY KEY(attempt_id,event_id),
 UNIQUE(attempt_id,seq)
);
CREATE TABLE IF NOT EXISTS cronhub.schedule_cursors (job_id uuid PRIMARY KEY REFERENCES cronhub.jobs(id), checked_at timestamptz NOT NULL);
-- +goose Down
DROP TABLE cronhub.schedule_cursors;
DROP TABLE cronhub.attempt_log_chunks;
DROP TABLE cronhub.attempt_results;
DROP TABLE cronhub.online_claims;
DROP TABLE cronhub.runner_bindings;
DROP TABLE cronhub.mutation_receipts;
DROP TABLE cronhub.scope_settings;
