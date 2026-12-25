-- +goose Up
-- Managed scripts, runner side (docs/architecture/managed-scripts.md section 4.7): the reason config_refused joins the
-- result and Local report reasons, kept on attempt_results.reason. The runner's host checks (account, catalog entry,
-- root directory) answer it with policy_denied; until now only the log said why. The CHECK is the one 00026 created,
-- replaced with the longer list. It is added NOT VALID (no scan of attempt_results under the lock): every existing
-- row holds one of the three old values or NULL, so it would pass, and it still binds every later write. 00001-00029
-- are unchanged.
ALTER TABLE cronhub.attempt_results DROP CONSTRAINT attempt_results_reason_check;
ALTER TABLE cronhub.attempt_results ADD CONSTRAINT attempt_results_reason_check
    CHECK (reason IN ('kill_switch','draining','launcher_unavailable','config_refused')) NOT VALID;

-- +goose Down
-- The rows that carry the new reason keep their status and log; only the reason is cleared, so the 00026 CHECK can
-- come back.
UPDATE cronhub.attempt_results SET reason = NULL WHERE reason = 'config_refused';
ALTER TABLE cronhub.attempt_results DROP CONSTRAINT attempt_results_reason_check;
ALTER TABLE cronhub.attempt_results ADD CONSTRAINT attempt_results_reason_check
    CHECK (reason IN ('kill_switch','draining','launcher_unavailable')) NOT VALID;
