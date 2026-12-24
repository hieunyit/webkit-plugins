-- +goose Up
-- Managed scripts at run time (PR B6, docs/architecture/managed-scripts.md section 4.3): the incident kind
-- root_new_digest (critical, grouped notification) joins the incident and notification kinds. It is derived from
-- cronhub.root_first_starts (migration 00019), which the Central start and the Local report write; nothing else in
-- the schema changes. The kind CHECKs are the auto-named column constraints of 00015, replaced with the longer list.
-- Both tables are small (one row per open condition and per (scope, kind)), so the re-check under the table lock is
-- short. 00001-00023 are unchanged.
ALTER TABLE cronhub.incidents DROP CONSTRAINT incidents_kind_check;
ALTER TABLE cronhub.incidents ADD CONSTRAINT incidents_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest'));
ALTER TABLE cronhub.incident_notify_state DROP CONSTRAINT incident_notify_state_kind_check;
ALTER TABLE cronhub.incident_notify_state ADD CONSTRAINT incident_notify_state_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged','root_new_digest'));

-- +goose Down
-- Incidents are derived data: the rows of the new kind are dropped so the older CHECKs can come back. The first
-- starts in root_first_starts stay (00019 owns that table), so a later Up derives the open ones again.
DELETE FROM cronhub.incident_notify_state WHERE kind = 'root_new_digest';
DELETE FROM cronhub.incidents WHERE kind = 'root_new_digest';
ALTER TABLE cronhub.incident_notify_state DROP CONSTRAINT incident_notify_state_kind_check;
ALTER TABLE cronhub.incident_notify_state ADD CONSTRAINT incident_notify_state_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged'));
ALTER TABLE cronhub.incidents DROP CONSTRAINT incidents_kind_check;
ALTER TABLE cronhub.incidents ADD CONSTRAINT incidents_kind_check CHECK (kind IN (
    'attempt_failed','attempt_unknown','tick_missed','runner_offline','runner_reenroll_required',
    'local_offline_expired','pause_unacknowledged'));
