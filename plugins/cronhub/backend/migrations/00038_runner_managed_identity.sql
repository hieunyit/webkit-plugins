-- +goose Up
-- The runner identity is managed by the Webkit core (webkit#219): the credential is the identity, so a runner no longer
-- belongs to a service account. The column and its one-active-runner-per-account index go away (a database created from
-- 00001 onward holds no data worth migrating: a runner is registered again with the new bind). enrolled_by is the user
-- who last enrolled the runner (bind or re-enroll), kept by the plugin because the core's own enrolled_by is not
-- readable by plugins. It is display-only: the runner keeps running when that user is disabled or deleted.
DROP INDEX IF EXISTS cronhub.runner_active_account;
ALTER TABLE cronhub.runner_bindings DROP COLUMN service_account_id;
ALTER TABLE cronhub.runner_bindings ADD COLUMN enrolled_by uuid;

-- +goose Down
-- Lossy: a credential enrolled after the upgrade has no service account in the core, so an old binary cannot serve it
-- (re-enroll those runners after a rollback). Every existing binding gets its own random placeholder account id, so the
-- unique index below holds with any number of active bindings; the default is dropped again once the rows are filled.
ALTER TABLE cronhub.runner_bindings DROP COLUMN enrolled_by;
ALTER TABLE cronhub.runner_bindings ADD COLUMN service_account_id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE cronhub.runner_bindings ALTER COLUMN service_account_id DROP DEFAULT;
CREATE UNIQUE INDEX IF NOT EXISTS runner_active_account ON cronhub.runner_bindings(service_account_id) WHERE revoked_at IS NULL;
