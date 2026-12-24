-- +goose NO TRANSACTION
-- +goose Up
-- A critical incident is announced even when a user acknowledged or manually resolved it before its turn (root_new_digest
-- in every state), so the unannounced lookup is no longer limited to open incidents. This partial index serves the new
-- arm of that lookup; incidents_unannounced (00015) keeps serving the open arm. The predicate is exactly that arm
-- (announceableSQL in incidents.go), so a row leaves the index when it is announced or when it can never be announced
-- (a critical incident other than root_new_digest that auto-resolved before its round); the index only holds what is
-- still to be announced and stays small. CONCURRENTLY in its own no-transaction file; a failed concurrent build leaves an INVALID index
-- that IF NOT EXISTS would skip forever, so drop first (docs/guides/postgres-tuning.md). 00001-00026 are unchanged.
DROP INDEX CONCURRENTLY IF EXISTS cronhub.incidents_unannounced_critical;
CREATE INDEX CONCURRENTLY incidents_unannounced_critical ON cronhub.incidents (scope_id, kind) WHERE notified_at IS NULL AND severity = 'critical'
    AND (kind = 'root_new_digest' OR status = 'acknowledged' OR resolution = 'manual');

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS cronhub.incidents_unannounced_critical;
