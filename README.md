# Webkit Plugins

**English** · [Tiếng Việt](README.vi.md)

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

The stack serves **HTTPS** (TLS 1.3) on `127.0.0.1:28443` with throwaway
certificates and a machine CA, so runner registration works here. Open
`https://localhost:28443/cronhub/jobs`. The script prints the server CA path and
its SHA-256 fingerprint: either import that CA into your browser/OS trust store,
or accept the certificate warning. Runners use the same file as `ca_file`.

To reach it from another machine either bind and name the host explicitly (the
server certificate then includes that name, and a warning is printed because the
stack uses fixed development keys):

```sh
WEBKIT_TEST_BIND=0.0.0.0 WEBKIT_TEST_PUBLIC_HOST=demo.example.test ./scripts/compose-test.sh --keep
```

or keep the default loopback bind and use an SSH tunnel
(`ssh -L 28443:127.0.0.1:28443 user@host`, then open `https://localhost:28443`).
`WEBKIT_TEST_HTTPS_PORT` changes the port. To create a real local admin and
receive its invite in Mailpit, run:

```sh
./scripts/create-test-admin.sh admin@example.test "CronHub Test Admin"
```

Open `http://localhost:28025` and follow the invite. The helper reads the
temporary build path saved by `compose-test.sh --keep`, so Compose receives the
required `WEBKIT_TEST_ROOT` automatically. Other ports can be changed with
`WEBKIT_TEST_DB_PORT` and
`CRONHUB_TEST_MAILPIT_PORT`. Stop the stack and remove its database volume with
the cleanup command printed by `compose-test.sh`.

The stack uses development-only keys, local PostgreSQL settings, and dev plugin
auto-approval. It is for local integration testing only.

## End-to-end tests

```sh
./scripts/e2e.sh            # build, run the suite, remove what the script started
./scripts/e2e.sh --keep     # leave the stack running afterwards
./scripts/e2e.sh -- --grep reconcile   # extra arguments go to `playwright test`
```

`scripts/e2e.sh` stages the plugin into Webkit at the ref pinned by `go.mod`, then starts its own Compose project
(`cronhub-e2e`, overridable with `CRONHUB_E2E_PROJECT`; it only ever tears down that project) from
`docker-compose.test.yml` plus `docker-compose.e2e.yml`: Webkit served over direct TLS 1.3 with a machine CA (throwaway
CAs and certificates are generated into a temporary directory at test time through `tls.cert_file`, `tls.key_file`,
`machine_ca.file` and `machine_ca.key_file`), PostgreSQL, Redis and a real `webkit-runner` container whose local
catalog holds harmless `/usr/bin/dash -c ...` tasks. It then runs the Playwright suite in
`plugins/cronhub/e2e` against the UI. Nothing real is involved: no pilot targets, no credentials.

The suite is one serial scenario (workers: 1, files run in order): admin sign-in with MFA and elevation; runner
registration through the UI with a name and an environment only (no service account), one-time enrollment token, mTLS enrollment and
heartbeat with the advertised catalog; job creation, approval and publishing by a second user, a self-approved revision labelled as such, manual vs central mode; a run executed by the runner with its redacted output, the log
permission check and the separate download permission; an `unknown` attempt (runner killed mid-task) reconciled through the UI with `If-Match`, reason and
an audit record. Plan items the product does not provide yet are `test.fixme` with their plan reference
(`tests/99-plan-gaps.spec.ts`). The Local mode case enables the workspace opt-in, creates and publishes a Local job, and waits for the runner to take the schedule and to confirm a pause. Users, roles, the workspace group and service
accounts are seeded through Webkit's own API (invitations, MFA enrollment, roles, role bindings); the only direct SQL
is a fast-forward of the 2-minute lease for the `unknown` case. Tests wait on UI/API conditions, never on fixed delays.

Requirements: Docker with Compose, Git, curl, OpenSSL, Node.js 22 or newer (the first run downloads the images and
the pinned Webkit sources, so it needs network access). The browser is Playwright's Chromium (`npx playwright install
--with-deps chromium`, which CI does). If the host lacks its system libraries, run `E2E_BROWSER=docker
./scripts/e2e.sh` to run only the browser from the official Playwright image. Ports can be changed with
`WEBKIT_E2E_HTTPS_PORT`, `WEBKIT_E2E_DB_PORT` and `CRONHUB_E2E_MAILPIT_PORT`. A failed run leaves the Playwright
traces in `plugins/cronhub/e2e/test-results` together with `compose.log` and `runner.log`; the `e2e` CI job uploads
them with the HTML report. These artifacts (traces, `compose.log`, `runner.log`) contain the suite's throwaway
credentials (seeded passwords, TOTP secrets, enrollment tokens, session cookies for a stack that is destroyed after
the run); they are retained for 7 days, so keep the repository's artifact access limited to people who can read CI.
The suite takes about 6 minutes after the images are built.

## CI Docker image cache

Public registries rate-limit anonymous pulls (`429` from `public.ecr.aws`), so CI jobs do not pull base images
directly. `.github/actions/docker-images` restores the images a job needs from an `actions/cache` tarball
(`docker save`), and only on a miss pulls them with bounded retries (6 attempts, 600 s total) and saves the tarball.
The jobs start PostgreSQL with `scripts/ci/start-postgres.sh` (same image, credentials, port and `pg_isready`
check as the old `services: postgres`, which was pulled before any step and could not use the cache).

- `scripts/ci/docker-images.txt` is the single list of pinned refs (`<group> <ref>`). Groups: `postgres`, `webkit`
  (base images and the `# syntax=docker/dockerfile:1.7` BuildKit frontend of Webkit's `deploy/Dockerfile` at the `go.mod` pin), `compose` (`docker-compose.test.yml`), `runner`
  (`cmd/webkit-runner/Dockerfile`).
- To bump a pin, edit the line there and the file that uses it in the same PR. `scripts/ci/docker-images.sh verify`
  (run by every job, and on the staged Webkit Dockerfile in CI) fails when a Dockerfile, compose file or the workflow
  uses an image that is not listed, so the cache cannot go stale silently. After a Webkit pin bump, copy the new
  digests from Webkit's `deploy/Dockerfile` into the `webkit` group.
- The runner uses Docker's containerd image store (the action enables it). With the classic store `docker load`
  drops the manifest digest and BuildKit would still ask the registry to resolve `FROM repo:tag@sha256:...`; with
  the containerd store the loaded image satisfies it locally. On a cache hit the action proves this by building
  `# syntax=docker/dockerfile:1.7` + `FROM <ref>` for every ref with the registry hosts black-holed in `/etc/hosts`
  (restored by a trap). `verify` also reads a Dockerfile's `# syntax=` directive.
- The cache key hashes the selected refs and a calendar month, so tag-only refs (`postgres:16`, `redis:7.2-alpine`,
  ...) are refreshed monthly. Never add a `services:` container to a workflow; `verify` rejects it.

## CronHub API and runner

The dashboard reads scoped dashboard, runner, job, revision, catalog, settings,
run, and log data from the API. Mutations can bind, disable, revoke, or re-enroll
runners; change scope settings; create and revise jobs; submit revisions for
approval; approve and publish revisions; request runs, pause jobs, cancel
attempts, inspect logs, and roll back a published revision. These routes use
Webkit permissions, elevated human authorization, audit records, idempotency
keys, and version preconditions. The API and interface do not create local
operating-system accounts, deploy runner machines, or install task binaries.

Runner enrollment starts with a user who holds `cronhub:manage` on the workspace
registering a runner by name and environment; no service account, role or role
binding is needed, because the core manages the runner's identity. CronHub returns a short-lived, one-time enrollment token. On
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
instructions above, then configure a scope, runner binding,
runner catalog, and job through the UI/API. Do not use its development keys or
credentials outside this isolated test stack.

Run CronHub backend tests from its plugin directory:

```sh
cd plugins/cronhub
go test -race -p 1 ./backend/...
```

## Current limitations

- Task source is the runner-local versioned catalog only, as the pilot plan specifies. Inline script, Git, and bundle sources are out of scope for the pilot and need a separate ADR.
- Job modes: Manual, Central and Local (runner schedule). Local is off by default: a workspace allows it with `offline_max_seconds` in Settings (at most 4 hours), each Local revision carries its own offline validity, and the runner must enable `local_schedule`. Decisions and open items: `plugins/cronhub/docs/architecture/local-mode.md`. Not built: an operator route to confirm the stop of an unreachable runner (its schedule stays unreleased, so the center never takes the job back), a reported-versus-expected comparison for Local runs, and cancelling a Local run in flight.
- An attempt holds a 2-minute lease that the runner renews every 40 s while the task runs, up to one hour after the claim (`ledger.MaxAttemptDuration`); a task that needs longer ends as `unknown`. A per-job maximum duration is not configurable yet.
- One active catalog/policy entry per scope; changing settings affects all jobs in that scope.
- Central ticks must be claimed within the scheduled minute; otherwise they are recorded as missed.
- Lists are capped at 500 rows without pagination.
- The Discovery (observations) tab and draft preview UI from CH04/CH10 were removed with the demo frontend; backend observations remain. Deferred.
- Runner enrollment requires Webkit core machine authorization (`machine_tx`, hieunyit/webkit PR #89). `go.mod` pins the Webkit release `v1.1.0` (it has PR #219, core-managed runner identity, and `module.GroupScope` with `scope.deleted`, PR #223), and `plugin.yaml` asks for `webkit_compat: ">=1.1.0 <2.0.0"`; it includes per-job leases (`module.JobHandler.Lease`, PR #183), the two-transaction machine request (PR #184, migration `202612291000`) and `module.NoReplayStore()` (#175). The harness checks out the same tag.
- End-to-end coverage (UI to runner) is in `scripts/e2e.sh`; see "End-to-end tests" above for what it covers and the plan items still open.
