-- +goose Up
-- Lease renewal (plugin-cronhub.md section 2.3: only central observation expires a lease, and an expired attempt is
-- unknown). lease_renewals is the fence: the runner sends the next number, so a stale or duplicated renewer cannot
-- revive or skip ahead. The renewal ledger makes a repeated request return the original answer.
ALTER TABLE cronhub.execution_attempts ADD COLUMN lease_renewals integer NOT NULL DEFAULT 0 CHECK (lease_renewals >= 0);

CREATE TABLE cronhub.attempt_lease_renewals (
    attempt_id uuid NOT NULL REFERENCES cronhub.execution_attempts (id),
    source_id uuid NOT NULL,
    renewal_no integer NOT NULL CHECK (renewal_no >= 1),
    lease_until timestamptz NOT NULL,
    renewed_at timestamptz NOT NULL,
    PRIMARY KEY (attempt_id, source_id),
    UNIQUE (attempt_id, renewal_no)
);

-- +goose Down
DROP TABLE cronhub.attempt_lease_renewals;
ALTER TABLE cronhub.execution_attempts DROP COLUMN lease_renewals;
