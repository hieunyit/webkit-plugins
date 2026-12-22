-- +goose Up
ALTER TABLE cronhub.jobs ADD CONSTRAINT jobs_scope_env_id UNIQUE (scope_id, env, id);

-- The ledger serializes assignment changes on the job row. Expiry alone
-- never releases ownership. A handoff also requires stop confirmation.
CREATE TABLE IF NOT EXISTS cronhub.schedule_assignments (
    job_id UUID NOT NULL,
    revision_id UUID NOT NULL,
    runner_id UUID NOT NULL,
    effective_from TIMESTAMPTZ NOT NULL,
    valid_until TIMESTAMPTZ NOT NULL,
    stopped_at TIMESTAMPTZ,
    -- Preserve both the grant and the stop confirmation. A late
    -- confirmation must never extend the original grant.
    effective_until TIMESTAMPTZ GENERATED ALWAYS AS (LEAST(valid_until, stopped_at)) STORED,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
    PRIMARY KEY (job_id, runner_id, effective_from),
    FOREIGN KEY (job_id, revision_id) REFERENCES cronhub.job_publications (job_id, revision_id),
    CHECK (effective_from < effective_until)
);
CREATE UNIQUE INDEX IF NOT EXISTS assignments_unreleased ON cronhub.schedule_assignments
    (job_id, runner_id) WHERE stopped_at IS NULL;

CREATE TABLE IF NOT EXISTS cronhub.job_executions (
    id UUID PRIMARY KEY,
    scope_id UUID NOT NULL,
    env TEXT NOT NULL,
    job_id UUID NOT NULL,
    -- Highest effective revision number for a scheduled tick. Individual
    -- targets can have different publications during a rolling handoff.
    revision_id UUID NOT NULL,
    trigger_kind TEXT NOT NULL CHECK (trigger_kind IN ('schedule', 'manual', 'rerun')),
    scheduled_for_utc TIMESTAMPTZ,
    actor_id UUID,
    idempotency_key UUID,
    parent_id UUID,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (job_id, id),
    UNIQUE (scope_id, env, job_id, id),
    FOREIGN KEY (scope_id, env, job_id) REFERENCES cronhub.jobs (scope_id, env, id),
    FOREIGN KEY (job_id, revision_id) REFERENCES cronhub.job_publications (job_id, revision_id),
    FOREIGN KEY (job_id, parent_id) REFERENCES cronhub.job_executions (job_id, id),
    CHECK (parent_id <> id),
    CHECK ((trigger_kind = 'rerun') = (parent_id IS NOT NULL)),
    CHECK ((trigger_kind = 'schedule') = (scheduled_for_utc IS NOT NULL)),
    CHECK ((trigger_kind = 'schedule') = (actor_id IS NULL)),
    CHECK ((trigger_kind = 'schedule') = (idempotency_key IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS one_execution_per_tick ON cronhub.job_executions
    (job_id, scheduled_for_utc) WHERE trigger_kind = 'schedule';
CREATE UNIQUE INDEX IF NOT EXISTS one_execution_per_request ON cronhub.job_executions
    (scope_id, actor_id, trigger_kind, idempotency_key) WHERE trigger_kind <> 'schedule';
CREATE INDEX IF NOT EXISTS execution_history ON cronhub.job_executions (scope_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS cronhub.execution_targets (
    id UUID PRIMARY KEY,
    execution_id UUID NOT NULL,
    job_id UUID NOT NULL,
    runner_id UUID NOT NULL,
    runner_name TEXT NOT NULL CHECK (btrim(runner_name) <> ''),
    scope_id UUID NOT NULL,
    env TEXT NOT NULL,
    revision_id UUID NOT NULL,
    UNIQUE (execution_id, runner_id),
    FOREIGN KEY (scope_id, env, job_id, execution_id)
        REFERENCES cronhub.job_executions (scope_id, env, job_id, id),
    FOREIGN KEY (job_id, revision_id)
        REFERENCES cronhub.job_publications (job_id, revision_id)
);

CREATE TABLE IF NOT EXISTS cronhub.execution_attempts (
    id UUID PRIMARY KEY,
    target_id UUID NOT NULL REFERENCES cronhub.execution_targets (id),
    attempt_no INTEGER NOT NULL CHECK (attempt_no >= 1),
    version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
    status TEXT NOT NULL CHECK (status IN (
        'queued','claimed','running','cancel_requested','unknown','succeeded','failed',
        'timed_out','cancelled','policy_denied','missed','skipped_overlap','skipped_maintenance'
    )),
    lease_until TIMESTAMPTZ,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    UNIQUE (target_id, attempt_no),
    CHECK ((status IN ('claimed','running','cancel_requested','unknown')) = (lease_until IS NOT NULL)),
    CHECK ((status NOT IN ('queued','claimed','running','cancel_requested','unknown')) = (finished_at IS NOT NULL)),
    CHECK (started_at <= finished_at)
);
CREATE INDEX IF NOT EXISTS attempts_reconciliation ON cronhub.execution_attempts (lease_until, id)
    WHERE lease_until IS NOT NULL;

-- Keep only typed evidence. Source timestamps need not match arrival order.
CREATE TABLE IF NOT EXISTS cronhub.execution_events (
    attempt_id UUID NOT NULL REFERENCES cronhub.execution_attempts (id),
    source_id UUID NOT NULL,
    version BIGINT NOT NULL CHECK (version > 1),
    status TEXT NOT NULL CHECK (status IN (
        'claimed','running','cancel_requested','unknown','succeeded','failed',
        'timed_out','cancelled','policy_denied','missed','skipped_overlap','skipped_maintenance'
    )),
    occurred_at TIMESTAMPTZ NOT NULL,
    lease_until TIMESTAMPTZ,
    received_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (attempt_id, source_id),
    UNIQUE (attempt_id, version),
    CHECK ((status = 'claimed') = (lease_until IS NOT NULL)),
    CHECK (lease_until > occurred_at)
);

-- +goose Down
DROP TABLE cronhub.execution_events;
DROP TABLE cronhub.execution_attempts;
DROP TABLE cronhub.execution_targets;
DROP TABLE cronhub.job_executions;
DROP TABLE cronhub.schedule_assignments;
ALTER TABLE cronhub.jobs DROP CONSTRAINT jobs_scope_env_id;
