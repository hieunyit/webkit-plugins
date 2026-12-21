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

## Build it with Webkit

On the `test/cronhub-webkit-host` branch, run:

```sh
./scripts/test-webkit-host.sh
```

The script clones Webkit into a temporary directory, stages this plugin only in
that temporary checkout, links the Go module to this repository, runs
`webkit-plugin sync`, and builds/tests the Webkit server with CronHub registered.
It does not write plugin source into a Webkit checkout or repository.

The current host integration is intentionally read-only: status and scoped
observation routes. The frontend fixture is not a production host UI, and this
does not enable real runner execution.
