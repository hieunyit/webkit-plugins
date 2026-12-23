-- +goose Up
-- Local (offline) mode, docs/architecture/local-mode.md. Offline is off by default: a workspace opts in with
-- offline_max_seconds (0 = off, at most 4 hours, plan line 38) and each Local revision carries its own validity
-- window, so the approver sees it and it never changes after approval.
ALTER TABLE cronhub.scope_settings
    ADD COLUMN offline_max_seconds integer NOT NULL DEFAULT 0 CHECK (offline_max_seconds BETWEEN 0 AND 14400);

ALTER TABLE cronhub.job_revisions
    ADD COLUMN offline_ttl_seconds integer CHECK (offline_ttl_seconds BETWEEN 300 AND 14400),
    ADD CONSTRAINT job_revisions_offline_only_local CHECK (offline_ttl_seconds IS NULL OR mode = 'local');

-- What the runner says it understands (heartbeat). A Local target must advertise local_schedule/1, so an older
-- runner rejects the new configuration instead of ignoring it (plan line 40).
ALTER TABLE cronhub.runner_bindings
    ADD COLUMN capabilities text[] NOT NULL DEFAULT '{}';

-- Handover state of one machine's ownership: when the owner last confirmed (extends valid_until), when it
-- acknowledged a pause, and the digest of the snapshot it holds.
ALTER TABLE cronhub.schedule_assignments
    ADD COLUMN confirmed_at timestamptz,
    ADD COLUMN pause_acked_at timestamptz,
    ADD COLUMN digest bytea;

-- A Local runner also reports ticks it did not run (plan lines 47-48); dedupe keeps one row per event.
ALTER TABLE cronhub.attempt_results DROP CONSTRAINT attempt_results_status_check;
ALTER TABLE cronhub.attempt_results ADD CONSTRAINT attempt_results_status_check
    CHECK (status IN ('succeeded','failed','timed_out','cancelled','policy_denied','unknown','missed','skipped_overlap'));

-- +goose Down
ALTER TABLE cronhub.attempt_results DROP CONSTRAINT attempt_results_status_check;
DELETE FROM cronhub.attempt_results WHERE status IN ('missed','skipped_overlap');
ALTER TABLE cronhub.attempt_results ADD CONSTRAINT attempt_results_status_check
    CHECK (status IN ('succeeded','failed','timed_out','cancelled','policy_denied','unknown'));
ALTER TABLE cronhub.schedule_assignments DROP COLUMN digest, DROP COLUMN pause_acked_at, DROP COLUMN confirmed_at;
ALTER TABLE cronhub.runner_bindings DROP COLUMN capabilities;
ALTER TABLE cronhub.job_revisions DROP CONSTRAINT job_revisions_offline_only_local, DROP COLUMN offline_ttl_seconds;
ALTER TABLE cronhub.scope_settings DROP COLUMN offline_max_seconds;
