# Webkit Plugins

CronHub source lives outside the Webkit core repository. The Webkit frontend
shows live backend status and persisted runner observations; it does not load
sample job, runner, or execution data.

## Run the real integration stack

```sh
./scripts/compose-test.sh --keep
```

The script clones the selected Webkit branch into a temporary checkout, stages
CronHub there, runs plugin synchronization and builds the actual Webkit image.
Compose starts Webkit, PostgreSQL, Redis, and Mailpit with an empty database;
it does not insert demo rows. It checks Webkit health, verifies that the
CronHub status endpoint rejects anonymous requests, and checks the SPA route.

Open `http://localhost:28080/cronhub/jobs`. To create a real local admin and
receive its invite in Mailpit, run:

```sh
WEBKIT_TEST_ROOT=/tmp/cronhub-compose-test.XXXXXX/webkit \
docker compose --project-name cronhub-integration-test \
  --project-directory "$PWD" -f docker-compose.test.yml \
  run --rm webkit create-admin admin@example.test "CronHub Test Admin"
```

Then open `http://localhost:28025` and follow the invite. Ports can be changed
with `WEBKIT_TEST_HTTP_PORT`, `WEBKIT_TEST_DB_PORT`, and
`CRONHUB_TEST_MAILPIT_PORT`. Stop the stack and remove its database volume with
the cleanup command printed by `compose-test.sh`.

Replace `XXXXXX` with the temporary build source path printed by the script.

The stack uses development-only keys, local PostgreSQL settings, and dev plugin
auto-approval. It is for local integration testing only.

## Current API coverage

The UI reads `/api/v1/cronhub/status` and `/api/v1/cronhub/observations`. The
observations form needs a real group ID and runner ID and returns only rows
actually stored in PostgreSQL. The backend does not yet expose a runner
registration/write API or job administration endpoints, so a fresh database
will correctly show no observations and cannot execute real crontab jobs.

Backend tests:

```sh
go test -race -p 1 ./backend/...
```
