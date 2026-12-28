-- +goose Up
-- Workspace choice on self-approval (docs/architecture/managed-scripts.md section 5). The default 'allowed' is D4, so
-- existing and new workspaces behave as before; 'forbidden_privileged' and 'forbidden' ask for a second person.
-- The column has a constant default, so adding it rewrites nothing; the CHECK is validated under the table lock,
-- which is short because the table has one row per workspace. 00001-00035 are unchanged.
ALTER TABLE cronhub.scope_settings
    ADD COLUMN self_approval TEXT NOT NULL DEFAULT 'allowed'
        CONSTRAINT scope_settings_self_approval_check CHECK (self_approval IN ('allowed', 'forbidden_privileged', 'forbidden'));

-- +goose Down
-- Drops the choice with the column: every workspace is back to 'allowed'. For fresh databases and tests; a production
-- rollback rolls the application back and leaves the column.
ALTER TABLE cronhub.scope_settings DROP COLUMN self_approval;
