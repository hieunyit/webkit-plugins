# CronHub

CronHub is a Webkit plugin for governed scheduled and manual jobs executed by
Linux runners. Its API-backed dashboard shows scoped runner, job, revision,
settings, execution, and log state. The backend also retains the observations
and status endpoints.

## Control plane

Users with the relevant Webkit permissions can manage runner bindings, scope
catalog/policy settings, and job revisions. A job is created or revised against
an advertised task and policy version, submitted for review, approved by a
separate reviewer, then published. Published jobs may be paused, manually run,
or rolled back to a prior published revision (rollback creates a new revision
that follows approval and publication). Operators can inspect execution
attempts and logs, or cancel attempts. Changes require reasons, elevated
authorization, audit records, idempotency keys, and version preconditions.

Useful API resources are `/api/v1/cronhub/dashboard`, `runners`, `catalog`,
`settings`, `jobs`, and `runs`, each scoped with `scope_id`. Revision history is
under `/api/v1/cronhub/jobs/{id}/revisions`; attempt output is under
`/api/v1/cronhub/attempts/{id}/logs`. Write routes cover runner binding,
re-enrollment, disable/revoke, settings, job creation/revision, approval,
publish, rollback, pause, run, and attempt cancellation. See
[the OpenAPI contract](api/cronhub.openapi.yaml) for request shapes and
permissions.

Every error is `application/problem+json` with a stable `code`
(`validation_failed`, `permission_denied`, `not_found`, `etag_mismatch`,
`if_match_required`, `invalid_state_transition`, `unavailable`, ...). A `422
validation_failed` lists `errors[]` entries with a JSON `pointer` for a body
field (for example `/schedule`) or a `parameter` for a query parameter (for
example `scope_id`). An Authz denial is `403`; an Authz infrastructure failure
is `503`. An approver who authored the revision gets `409 self_action_forbidden`
(the database CHECK stays as defense in depth). The runner protocol reads only the status code of an error.

`jobs`, `runs`, `runners` and `catalog` are keyset-paginated: `page_size`
(default 50, maximum 200), `page_token` and optional `include_total=true`; the
response is `{items, next_page_token, total_size?}` and `next_page_token` is
absent on the last page. Each list has one stable order (jobs and runs newest
first, runners by name, catalog by runner and task) and the token is bound to
`scope_id`, so a tampered token or one replayed for another scope is `400
invalid_request`. A request without paging parameters returns the first page,
so callers that need every row must follow `next_page_token`. The dashboard
counters are still computed per request over the scope's attempts.

The revision history `GET /jobs/{id}/revisions` uses the same `page_size`, `page_token`
and `include_total` (newest revision first); its token is bound to the scope and
the job. The old `limit`, `before` and `next_before` are gone.

## Runner enrollment and task catalog

An administrator first binds a runner name and environment to a Webkit service
account. The response contains a short-lived, one-time enrollment token. Use it
on the runner host with the enrollment command in the [Linux runner guide](cmd/webkit-runner/README.md).
The runner generates its private key locally and stores credentials in its
protected persistent state directory. Delete the enrollment token after use.
To recover from a lost enrollment/renewal response or revoked credentials, an
administrator re-enrolls the binding and issues a fresh token; stop the runner
before enrolling again.

Task execution is constrained by a local runner catalog. Each configured entry
pins a task ID/version and policy ID/version to a locally installed executable,
arguments, working directory, uid/gid, timeout, and output-capture choice. The
server dispatches only catalog references; it does not provide commands or
install executables. Heartbeats advertise catalog IDs and versions, and scope
settings and published revisions must be compatible with an enabled runner.
The bundled `report-v1` program is a harmless fixed-output lifecycle smoke
example. It does not represent a production task catalog. Captured output is
disabled by default and should be enabled only for output safe for authorized
log readers.

## Local Compose check

From the repository root, start the isolated Webkit integration stack:

```sh
./scripts/compose-test.sh --keep
```

It clones the selected Webkit branch to a temporary directory, stages the
CronHub plugin there, builds Webkit, and starts Webkit, PostgreSQL, Redis, and
Mailpit with an empty database. It checks host health, anonymous API rejection,
and SPA routing; it does not enroll a runner or run a job. Open
`http://localhost:28080/cronhub/jobs`. Create a local test administrator and
receive the invite in Mailpit with:

```sh
./scripts/create-test-admin.sh admin@example.test "CronHub Test Admin"
```

Open `http://localhost:28025` to follow the invite. The helper obtains the
retained temporary Webkit path from the compose script. The script prints the
exact cleanup command; it removes the test database volume. The stack uses
development-only keys and settings and is not a production deployment recipe.

Build and run backend tests from this directory with:

```sh
go test -race -p 1 ./backend/...
```

For runner build, install, enrollment, hardening, and recovery instructions,
see [cmd/webkit-runner/README.md](cmd/webkit-runner/README.md).

## Current limitations

- Task source is the runner-local versioned catalog only, as the pilot plan specifies. Inline script, Git, and bundle sources are out of scope for the pilot and need a separate ADR.
- Job modes: Manual and Central only. Local (offline) mode is not implemented.
- A task attempt is bounded by a fixed 120 s lease with no lease renewal yet; longer tasks end as `unknown`.
- One active catalog/policy entry per scope; changing settings affects all jobs in that scope.
- Central ticks must be claimed within the scheduled minute; otherwise they are recorded as missed.
- Lists are capped at 500 rows without pagination.
- The Discovery (observations) tab and draft preview UI from CH04/CH10 were removed with the demo frontend; backend observations remain. Deferred.
- Runner enrollment requires Webkit core machine authorization that is not yet on Webkit master; the plugin's `go.mod` pin must be bumped once it lands.
- No end-to-end UI-to-runner test yet; the Compose stack has no runner service.
