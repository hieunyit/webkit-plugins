# Webkit Plugins

This repository hosts first-party Webkit plugins. Each plugin has an isolated
directory under `plugins/`; shared CI and integration tooling stays at the
repository root.

## Plugins

| Plugin | Path | Status |
| --- | --- | --- |
| CronHub | [`plugins/cronhub`](plugins/cronhub) | Read-only status and persisted observations; no runner execution API yet |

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

## Current CronHub API coverage

The UI reads `/api/v1/cronhub/status` and `/api/v1/cronhub/observations`. The
observations form needs a real group ID and runner ID and returns only rows
actually stored in PostgreSQL. The backend does not yet expose a runner
registration/write API or job administration endpoints, so a fresh database
will correctly show no observations and cannot execute real crontab jobs.

Run CronHub backend tests from its plugin directory:

```sh
cd plugins/cronhub
go test -race -p 1 ./backend/...
```
