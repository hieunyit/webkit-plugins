-- +goose Up
-- Backfill for 00027's announce rule (docs/architecture/CH12-incidents.md section 3). From this release a critical
-- incident that a user acknowledged or manually resolved before its round, and every root_new_digest in any state, is
-- still announced. Without this, the first pass after the upgrade would announce every historical such incident at once.
-- Existing rows that match the new rule and are not open are marked as announced now, so the upgrade sends nothing for
-- the past. Open rows keep their behaviour (they are announced as before). A one-off update of the unannounced critical
-- rows only (the partial index from 00027 finds them); no table rewrite beyond those rows. 00001-00027 are unchanged.
UPDATE cronhub.incidents SET notified_at = now()
 WHERE notified_at IS NULL AND status <> 'open' AND severity = 'critical'
   AND (kind = 'root_new_digest' OR status = 'acknowledged' OR resolution = 'manual');

-- +goose Down
-- The stamps cannot be told from real announcements afterwards, and clearing them would announce the past: no-op.
SELECT 1;
