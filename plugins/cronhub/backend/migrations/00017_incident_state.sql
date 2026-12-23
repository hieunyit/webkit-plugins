-- +goose Up
-- Incremental incident derivation (CH14 F7, docs/architecture/CH12-incidents.md section 7). The minutely pass used to read
-- every attempt finished in the last 24 h (a sequential scan, 2-3 s at 500 000 attempts). The result path now mirrors each
-- finished attempt into these two small tables in the same transaction as the attempt, so the pass reads only the failures
-- of the window and the last success per (job, runner). An hourly reconciliation inside the pass rebuilds both tables from
-- execution_attempts and repairs any drift. The tables hold derived data only: dropping them loses nothing (the next pass
-- rebuilds them).

-- One row per failing attempt (failed, timed_out, missed) finished within the last 25 hours that no later success of the
-- same (job, runner) has ended. No foreign key: the row is written with its attempt and pruned by time or by a success,
-- and a constraint would only add locking on the busiest table.
CREATE TABLE cronhub.incident_events (
    attempt_id UUID PRIMARY KEY,
    scope_id UUID NOT NULL,
    env TEXT NOT NULL,
    job_id UUID NOT NULL,
    runner_id UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('attempt_failed','tick_missed')),
    execution_id UUID NOT NULL,
    runner_name TEXT NOT NULL,
    finished_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX incident_events_by_finish ON cronhub.incident_events (finished_at);
CREATE INDEX incident_events_by_pair ON cronhub.incident_events (job_id, runner_id, finished_at);

-- The newest success of a (job, runner) finished within the last 25 hours: a failure counts only if it is newer.
CREATE TABLE cronhub.incident_pair_state (
    job_id UUID NOT NULL,
    runner_id UUID NOT NULL,
    last_success_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (job_id, runner_id)
);

-- When the pass last rebuilt the two tables from the attempts; NULL (also after this migration) makes the next pass
-- build them.
ALTER TABLE cronhub.incident_pass_lock ADD COLUMN reconciled_at TIMESTAMPTZ;

-- The pass looks up what it resolved itself (resolved_at = the pass instant) to check that nothing vanished unexplained.
CREATE INDEX incidents_resolved_at ON cronhub.incidents (resolved_at) WHERE status = 'resolved';

-- +goose Down
DROP INDEX cronhub.incidents_resolved_at;
ALTER TABLE cronhub.incident_pass_lock DROP COLUMN reconciled_at;
DROP TABLE cronhub.incident_pair_state;
DROP TABLE cronhub.incident_events;
