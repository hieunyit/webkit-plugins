-- +goose Up
-- Managed scripts, runner side (PRs R3 and R4, docs/architecture/managed-scripts.md sections 4.4 and 4.5): the incident
-- kind runner_launcher_unavailable (warning, subject = the runner) joins the incident and notification kinds, and the
-- result and Local report bodies gain an optional reason, kept on attempt_results.reason. The kind CHECKs are the ones
-- 00024 created, replaced with the longer list; both tables are small, so the re-check under the table lock is short.
-- The new column is nullable and every existing row is NULL, so its CHECK is added NOT VALID (no scan under the lock)
-- and still binds every later write. 00001-00025 are unchanged.
ALTER TABLE cronhub.incidents DROP CONSTRAINT incidents_kind_check;
ALTER TABLE cronhub.incidents ADD CONSTRAINT incidents_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest','runner_launcher_unavailable'));
ALTER TABLE cronhub.incident_notify_state DROP CONSTRAINT incident_notify_state_kind_check;
ALTER TABLE cronhub.incident_notify_state ADD CONSTRAINT incident_notify_state_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest','runner_launcher_unavailable'));
ALTER TABLE cronhub.attempt_results ADD COLUMN reason text;
ALTER TABLE cronhub.attempt_results ADD CONSTRAINT attempt_results_reason_check
    CHECK (reason IN ('kill_switch','draining','launcher_unavailable')) NOT VALID;

-- +goose Down
-- Incidents are derived data: the rows of the new kind are dropped so the 00024 CHECKs can come back. The reason
-- column and its CHECK are dropped with the values in them.
DELETE FROM cronhub.incident_notify_state WHERE kind = 'runner_launcher_unavailable';
DELETE FROM cronhub.incidents WHERE kind = 'runner_launcher_unavailable';
ALTER TABLE cronhub.incident_notify_state DROP CONSTRAINT incident_notify_state_kind_check;
ALTER TABLE cronhub.incident_notify_state ADD CONSTRAINT incident_notify_state_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest'));
ALTER TABLE cronhub.incidents DROP CONSTRAINT incidents_kind_check;
ALTER TABLE cronhub.incidents ADD CONSTRAINT incidents_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest'));
ALTER TABLE cronhub.attempt_results DROP CONSTRAINT attempt_results_reason_check;
ALTER TABLE cronhub.attempt_results DROP COLUMN reason;
