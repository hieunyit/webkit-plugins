# Webkit Plugins

This repository keeps first-party plugin source outside the Webkit core repository.
CronHub is the first plugin in this repository.

## Run the fixture UI

```sh
cd frontend
npm ci
npm run dev
```

Open `http://localhost:5173/cronhub/jobs`. This is the read-only fixture demo; its
job, runner, and execution data are sample data.

## Test the backend plugin

```sh
go test -race -p 1 ./backend/...
```

PostgreSQL-backed tests run when `WEBKIT_TEST_DB` points to a disposable test
database. Without it, those integration tests are skipped.

## Run the full local integration stack

On the `test/cronhub-webkit-host` branch, run:

```sh
./scripts/compose-test.sh
```

This requires Docker Compose, Git, and curl. The script clones Webkit into a
temporary directory, stages CronHub only in that temporary checkout, runs
`webkit-plugin sync`, then builds and starts Webkit, PostgreSQL, Redis, Mailpit,
and the CronHub fixture UI. It waits for Webkit health and checks that
`/api/v1/cronhub/status` is registered and protected by authentication. By
default it removes the test containers and database volume afterward. Pass
`--keep` to leave the stack running for manual inspection.

Default URLs are `http://localhost:28080` (Webkit) and
`http://localhost:25173/cronhub/jobs` (CronHub fixture UI). Override the ports
with `WEBKIT_TEST_HTTP_PORT` and `CRONHUB_TEST_UI_PORT`.

The script does not write plugin source into a Webkit checkout or repository.
The fixture UI is served separately because CronHub's current UI is not yet a
Webkit-host frontend integration.

The current host integration is intentionally read-only: status and scoped
observation routes. The frontend fixture is not a production host UI, and this
does not enable real runner execution.
