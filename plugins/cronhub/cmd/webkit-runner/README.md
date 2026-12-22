# CronHub Linux runner

The runner requires a Webkit host with CronHub machine routes enabled and a
dedicated service-account binding for this runner. It connects directly to
the configured HTTPS origin with TLS 1.3 and mutual TLS after enrollment.
Use a server certificate trusted by Linux or set `ca_file` to a protected
PEM bundle. The client does not follow redirects or use HTTP proxy settings.

## Build and configure

From the CronHub plugin directory:

```sh
CGO_ENABLED=0 go build -trimpath -o /tmp/webkit-runner ./cmd/webkit-runner
go test -race -count=1 ./cmd/webkit-runner
```

Without host Go, the runner has no external dependencies and can be checked
in an isolated Go container:

```sh
docker run --rm -v "$PWD/cmd/webkit-runner:/runner" -w /runner \
  -e GO111MODULE=off golang:1.26 sh -c 'go test -race -count=1 . && go vet .'
```

Install the binary at `/usr/local/bin/webkit-runner`, the unit under
`/etc/systemd/system/`, and the configuration at
`/etc/webkit-runner/runner.json`. Keep these files and their parent
directories root-owned and protected from changes by other users. Create
the root-owned state directory with mode `0700` before enrollment. Replace
the placeholders in [runner.example.json](runner.example.json) with the
actual runner UUID, CronHub group UUID, environment, and HTTPS origin.

Each task must be installed locally. An example catalog entry for a
locally installed report program is:

```json
{
  "id": "report.nightly",
  "version": "1.0.0",
  "policy_id": "report-policy",
  "policy_version": "1.0.0",
  "executable": "/usr/local/bin/generate-report",
  "args": ["--format", "json"],
  "working_directory": "/var/lib/report-jobs",
  "uid": 1901,
  "gid": 1901,
  "timeout_seconds": 30,
  "capture_output": false
}
```

The bundled [report-v1](catalog/report-v1) is a harmless
lifecycle smoke task: it accepts no arguments and emits a fixed JSON health
report. Install it root-owned with mode `0755` at
`/usr/local/libexec/cronhub/report-v1`; the container image includes it.
The example configuration pins `report.health@1.0.0` and
`report-readonly@1.0.0`, running as UID/GID 65534 in `/` with a five-second
timeout. Configure the same four catalog references on the server.

Create the dedicated unprivileged task account and working directory for
your installation. The executable must be a canonical root-owned
executable under protected directories. The unit makes the filesystem
read-only, with the runner's private state directory writable. If an
approved task needs to write files, grant the task account access to
its working directory and add that directory to `ReadWritePaths` in a
unit override. The supervisor starts the executable with the configured
UID and GID, empty supplementary groups, a fixed environment, and no
new privileges. Use catalog executables whose behavior and dependencies
you trust. Heartbeats advertise IDs and versions only.

## Enroll and run

Create the runner binding in Webkit and obtain a short-lived enrollment
token for this exact runner. On the runner host, use a root-only token
file or pass the token via standard input to avoid putting it in the
process arguments.

```sh
sudo install -d -m 0700 /var/lib/webkit-runner
sudo /usr/local/bin/webkit-runner enroll --token-file /run/webkit-runner.enrollment
sudo systemctl daemon-reload
sudo systemctl enable --now webkit-runner.service
```

Remove the one-time token file after enrollment. The runner creates its
P-256 private key locally and stores the issued client certificate and
dedicated bearer with that key in a root-only file within the state
directory. It renews credentials when idle with 12 hours remaining.
If the enrollment or renewal response is lost, ask the administrator to
revoke the affected binding credential and issue a fresh enrollment
token. Stop the service before running enrollment again. Keep the state
directory and its attempt record during recoveries.

For a container build, use `docker build -t webkit-runner ./cmd/webkit-runner`
from the plugin directory. Mount the protected configuration and persistent
state directory, enable `no-new-privileges`, restrict Linux capabilities to
`SETUID`, `SETGID` and `KILL`, and install the local catalog executables
into the runner image. Restrict supervisor network egress to DNS and the
configured Webkit HTTPS endpoint as appropriate for your deployment.

## Execution and recovery

The runner polls for one versioned assignment at a time, persists an
attempt marker and receives explicit start authorization before launching
the local executable. The assignment includes no command, arguments, or
environment. The runner checks authorization while the process is active
and terminates its process group on cancellation, timeout, or loss of the
lease. Run the supervisor in its systemd control group so service shutdown
also terminates its children. The runner uses no local cron scheduler.

Output capture is disabled by default. An opted-in task's stdout and
stderr are combined, limited to 16 KiB by default and at most 64 KiB,
and redacted before persisting or reporting. The runner masks recognizable
credential patterns and applies configured Go regular expressions from
`redact` line by line. Overlong lines are discarded. Only enable capture
for approved tasks whose output is safe for the operators who can see
it. Keep secret-bearing output disabled.

An interrupted attempt without a durable result is reported as `unknown`.
An unacknowledged result is replayed with the same event ID. The runner
waits for acknowledgment before claiming more work. A permanently
conflicting result requires operator reconciliation of the affected
attempt. Use persistent storage for the private state directory.
