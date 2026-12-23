-- +goose Up
-- Incidents (plan line 82, CH12): one record per scope, kind and subject, derived from operational signals by the
-- cronhub.incidents job (docs/architecture/CH12-incidents.md). The partial unique index is the dedupe key: while an
-- incident is open or acknowledged the same condition only moves last_seen_at/count when something changed (a new
-- event, a new label or detail); once resolved, the next detection opens a new record, so every episode keeps its own
-- first/last seen and count.
CREATE TABLE cronhub.incidents (
    id UUID PRIMARY KEY,
    scope_id UUID NOT NULL,
    env TEXT,
    kind TEXT NOT NULL CHECK (kind IN (
        'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
        'local_offline_expired','pause_unacknowledged')),
    severity TEXT NOT NULL CHECK (severity IN ('critical','warning')),
    -- What the incident is about: a job, a runner, or a (job, runner) assignment. subject_key is the stable text
    -- form used by the dedupe index (job id, runner id, or "<job id>:<runner id>").
    subject_type TEXT NOT NULL CHECK (subject_type IN ('job','runner','assignment')),
    subject_key TEXT NOT NULL CHECK (btrim(subject_key) <> ''),
    job_id UUID,
    runner_id UUID,
    subject_label TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('open','acknowledged','resolved')),
    first_seen_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    -- Time of the newest failing attempt counted so far; occurrences are counted once, never re-counted.
    -- last_seen_at moves only with a new event or a change of label/detail (a no-op pass rewrites nothing).
    last_event_at TIMESTAMPTZ,
    occurrences BIGINT NOT NULL DEFAULT 1 CHECK (occurrences >= 1),
    detail JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(detail) = 'object'),
    -- Bumped only by lifecycle changes (acknowledge, resolve, auto-resolve), never by a refresh of last_seen_at or
    -- occurrences, so the ETag a client read stays valid until the lifecycle really moves.
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    acknowledged_at TIMESTAMPTZ,
    acknowledged_by UUID,
    resolved_at TIMESTAMPTZ,
    resolved_by UUID,
    resolution TEXT CHECK (resolution IN ('auto','manual')),
    -- Set when the incident was included in a notification; NULL means not announced yet.
    notified_at TIMESTAMPTZ,
    CHECK ((status = 'acknowledged') = (acknowledged_at IS NOT NULL) OR status = 'resolved'),
    CHECK ((status = 'resolved') = (resolved_at IS NOT NULL AND resolution IS NOT NULL)),
    CHECK (resolved_by IS NULL OR resolution = 'manual'),
    CHECK (first_seen_at <= last_seen_at)
);
CREATE UNIQUE INDEX incidents_dedupe ON cronhub.incidents (scope_id, kind, subject_key) WHERE status <> 'resolved';
-- The list is keyset-paginated on the immutable (first_seen_at, id), so a page boundary never moves while the job runs.
CREATE INDEX incidents_by_scope ON cronhub.incidents (scope_id, first_seen_at DESC, id DESC);
CREATE INDEX incidents_by_status ON cronhub.incidents (scope_id, status, first_seen_at DESC, id DESC);
CREATE INDEX incidents_unannounced ON cronhub.incidents (scope_id, kind) WHERE notified_at IS NULL AND status = 'open';
CREATE INDEX incidents_recently_resolved ON cronhub.incidents (scope_id, kind, subject_key, resolved_at DESC) WHERE status = 'resolved';

-- Per (scope, kind) notification state: the rate limit (a storm becomes one coalesced message per interval) and the
-- delivery of a round that is split over several passes (the core caps notify_send per minute). A round freezes what
-- is announced (count, severity, up to three labels); delivered_through is the last recipient (by user id) handled, so
-- a continued round never sends twice to the same person. progress counts committed delivery steps (compare-and-swap
-- between replicas).
CREATE TABLE cronhub.incident_notify_state (
    scope_id UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN (
        'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
        'local_offline_expired','pause_unacknowledged')),
    last_sent_at TIMESTAMPTZ NOT NULL,
    pending_count INTEGER NOT NULL DEFAULT 0 CHECK (pending_count >= 0),
    pending_severity TEXT CHECK (pending_severity IN ('critical','warning')),
    pending_labels TEXT[] NOT NULL DEFAULT '{}',
    delivered_through UUID,
    progress BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (scope_id, kind),
    CHECK ((pending_count > 0) = (pending_severity IS NOT NULL))
);

-- One row that the derivation pass locks (FOR UPDATE SKIP LOCKED): a second replica running the same pass skips it. The
-- plugin's database role cannot call advisory-lock functions, so the mutex is a row.
CREATE TABLE cronhub.incident_pass_lock (
    id SMALLINT PRIMARY KEY CHECK (id = 1)
);
INSERT INTO cronhub.incident_pass_lock (id) VALUES (1);

-- +goose Down
DROP TABLE cronhub.incident_pass_lock;
DROP TABLE cronhub.incident_notify_state;
DROP TABLE cronhub.incidents;
