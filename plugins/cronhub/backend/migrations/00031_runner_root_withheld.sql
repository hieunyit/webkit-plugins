-- +goose Up
-- Managed scripts, root withheld (owner decision F1 2026-12-25, docs/architecture/managed-scripts.md section 4.3): the
-- incident kind runner_root_withheld (warning, subject = the runner) joins the incident and notification kinds. The kind
-- CHECKs are the ones 00026 created, replaced with the longer list. They are added NOT VALID (no scan under the lock,
-- following 00030): the new list is a strict superset of the old one, so every existing row passes, and the CHECK still
-- binds every later write. The migration runner sets lock_timeout itself, so the file does not. No other table changes: the reason is stored in runner_bindings.profile like the rest of the
-- profile. 00001-00030 are unchanged.
ALTER TABLE cronhub.incidents DROP CONSTRAINT incidents_kind_check;
ALTER TABLE cronhub.incidents ADD CONSTRAINT incidents_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest','runner_launcher_unavailable','runner_root_withheld')) NOT VALID;
ALTER TABLE cronhub.incident_notify_state DROP CONSTRAINT incident_notify_state_kind_check;
ALTER TABLE cronhub.incident_notify_state ADD CONSTRAINT incident_notify_state_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest','runner_launcher_unavailable','runner_root_withheld')) NOT VALID;

-- +goose Down
-- Incidents are derived data: the rows of the new kind are dropped so the 00026 CHECKs can come back.
DELETE FROM cronhub.incident_notify_state WHERE kind = 'runner_root_withheld';
DELETE FROM cronhub.incidents WHERE kind = 'runner_root_withheld';
ALTER TABLE cronhub.incident_notify_state DROP CONSTRAINT incident_notify_state_kind_check;
ALTER TABLE cronhub.incident_notify_state ADD CONSTRAINT incident_notify_state_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest','runner_launcher_unavailable'));
ALTER TABLE cronhub.incidents DROP CONSTRAINT incidents_kind_check;
ALTER TABLE cronhub.incidents ADD CONSTRAINT incidents_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest','runner_launcher_unavailable'));
