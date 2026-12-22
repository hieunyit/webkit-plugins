# Webkit Plugins

This repository hosts first-party Webkit plugins. Each plugin has an isolated
directory under `plugins/`; shared CI and integration tooling stays at the
repository root.

## Plugins

| Plugin | Path | Status |
| --- | --- | --- |
| CronHub | [`plugins/cronhub`](plugins/cronhub) | API-backed job and runner control plane with revision governance and execution tracking |

## Run CronHub in the real Webkit integration stack

```sh
./scripts/compose-test.sh --keep
```

The script clones the selected Webkit branch into a temporary checkout, stages
only `plugins/cronhub` there, runs plugin synchronization and builds the actual
Webkit image. Compose starts Webkit, PostgreSQL, Redis, and Mailpit with an
empty database; it does not insert demo rows. It checks Webkit health, verifies
that CronHub's status endpoint rejects anonymous requests, and checks the SPA
route. The host needs Docker, Docker Compose, Git, and curl. If Node.js/npm are
not installed, the script uses the Node Docker image for plugin synchronization.

Open `http://localhost:28080/cronhub/jobs`. To create a real local admin and
receive its invite in Mailpit, run:

```sh
./scripts/create-test-admin.sh admin@example.test "CronHub Test Admin"
```

Open `http://localhost:28025` and follow the invite. The helper reads the
temporary build path saved by `compose-test.sh --keep`, so Compose receives the
required `WEBKIT_TEST_ROOT` automatically. Ports can be changed with
`WEBKIT_TEST_HTTP_PORT`, `WEBKIT_TEST_DB_PORT`, and
`CRONHUB_TEST_MAILPIT_PORT`. Stop the stack and remove its database volume with
the cleanup command printed by `compose-test.sh`.

The stack uses development-only keys, local PostgreSQL settings, and dev plugin
auto-approval. It is for local integration testing only.

## CronHub API and runner

The dashboard reads scoped dashboard, runner, job, revision, catalog, settings,
run, and log data from the API. Mutations can bind, disable, revoke, or re-enroll
runners; change scope settings; create and revise jobs; submit revisions for
approval; approve and publish revisions; request runs, pause jobs, cancel
attempts, inspect logs, and roll back a published revision. These routes use
Webkit permissions, elevated human authorization, audit records, idempotency
keys, and version preconditions. The API and interface do not create local
operating-system accounts, deploy runner machines, or install task binaries.

Runner enrollment starts with a privileged user binding a runner to a Webkit
service account. CronHub returns a short-lived, one-time enrollment token. On
the runner host, the Linux runner creates its key and exchanges the token for
machine credentials; remove the token after use and protect its persistent
state directory. A lost enrollment/renewal response or revoked credentials
requires an administrator to re-enroll the binding and a fresh token. See the
[runner guide](plugins/cronhub/cmd/webkit-runner/README.md).

Tasks and policies are a local, versioned allowlist configured on each runner;
the server only dispatches catalog references and never sends shell commands.
Runner heartbeats advertise task/policy IDs and versions. Scope settings and
each job revision must match an advertised catalog entry. The included
`report.health` task is a harmless smoke task, not a general-purpose job
catalog. The runner executes approved local binaries under configured user,
group, timeout, filesystem, and output-capture limits.

The Compose stack above is a local integration check using development-only
keys and an empty database. It verifies Webkit startup, protected API routing,
and SPA delivery; it does not configure a production runner or establish
production readiness. For interactive local use, follow the admin invite
instructions above, then configure a scope, service account, runner binding,
runner catalog, and job through the UI/API. Do not use its development keys or
credentials outside this isolated test stack.

Run CronHub backend tests from its plugin directory:

```sh
cd plugins/cronhub
go test -race -p 1 ./backend/...
```

## Current limitations

- Task source is the runner-local versioned catalog only, as the pilot plan specifies. Inline script, Git, and bundle sources are out of scope for the pilot and need a separate ADR.
- Job modes: Manual and Central only. Local (offline) mode is not implemented.
- A task attempt is bounded by a fixed 120 s lease with no lease renewal yet; longer tasks end as `unknown`.
- One active catalog/policy entry per scope; changing settings affects all jobs in that scope.
- Central ticks must be claimed within the scheduled minute; otherwise they are recorded as missed.
- Lists are capped at 500 rows without pagination.
- The Discovery (observations) tab and draft preview UI from CH04/CH10 were removed with the demo frontend; backend observations remain. Deferred.
- Runner enrollment requires Webkit core machine authorization (`machine_tx`, hieunyit/webkit PR #89, not yet merged). `go.mod` pins that branch commit (`d643e97`); bump the pin to the merge commit once PR #89 lands. The harness checks out the same commit.
- No end-to-end UI-to-runner test yet; the Compose stack has no runner service.
