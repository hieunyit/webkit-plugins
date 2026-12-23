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
directory.

### Credential renewal

The server accepts a renewal only when the credential expires within 12
hours of the server clock. To tolerate clock skew, the runner starts renewing
with 11 hours of the 24-hour credential left on its own clock, a 1 hour
margin that absorbs a runner clock up to 1 hour ahead of the server plus poll
and jitter delay. It writes a `renewal_pending` marker first, then asks for a new generation with
a fresh local key. The old credential stays valid until the server commits
the exchange, so repeating the request is always safe:

| Outcome of the renewal call | Runner behaviour |
| --- | --- |
| Success | Installs the new generation and clears the marker. |
| Dial error, timeout, connection reset, 408, 429, any 5xx, unusable body | Retries up to 5 times with exponential backoff (2 s doubling to 30 s, jittered). If still failing it keeps working with the old credential and retries after a cooldown of 1 to 15 minutes. |
| 401 with at least 15 minutes of validity left and a heartbeat with the same credential still accepted | Nothing was committed: the server replaces the credential in place on commit, so an accepted current credential proves it. This holds even after a lost response, a timeout or a marker left by an earlier process. Normally a runner clock more than 1 hour ahead of the server. The runner clears the `renewal_pending` marker, logs a `WARNING` naming clock skew, keeps the credential and retries after the 1 to 15 minute cooldown. No re-enrollment. Fix NTP if it repeats. A heartbeat that fails transiently is treated as a deferral too (marker kept). |
| Any other 401, 403, 409 or other 4xx | Definite refusal. The runner persists `reenroll_required`, logs the reason and exits with status 3. |
| Credential expires before a renewal succeeds | The runner exits (status 1) and tries again with the old credential on restart. |

The heartbeat with the current credential decides every 401 (with 15 minutes
of validity or more). Accepted means defer, refused means the credential is
revoked or was retired by a committed renewal and ends in re-enrollment. With
less than 15 minutes of validity left a 401 is final without a probe.

A restart with the marker still set retries the renewal with the old
credential first. If an earlier response was lost after the server
committed it, the old pair is already retired, the retry is refused with
401 and the heartbeat probe is refused too, which the runner reports as "probably lost" with exit status 3. Only
then is manual recovery needed: revoke the binding credential, issue a fresh
enrollment token, stop the service and run `enroll` again. The unit sets
`RestartPreventExitStatus=3`, so systemd does not restart a runner that only
re-enrollment can fix; apply the same rule to a container restart policy.
Keep the state directory and its attempt record during recoveries. A lost
response to the first enrollment has no old credential to retry and always
needs a fresh token.

For a container build, use `docker build -t webkit-runner ./cmd/webkit-runner`
from the plugin directory. Mount the protected configuration and persistent
state directory, enable `no-new-privileges`, restrict Linux capabilities to
`SETUID`, `SETGID` and `KILL`, and install the local catalog executables
into the runner image. Restrict supervisor network egress to DNS and the
configured Webkit HTTPS endpoint as appropriate for your deployment.

The image starts the runner under [tini](https://github.com/krallin/tini)
v0.19.0 (static binary, pinned by SHA-256 per architecture in the
Dockerfile), which is PID 1. If you override the entrypoint, use
`docker run --init` or an equivalent so PID 1 still forwards signals.
The runner also marks itself a child subreaper (`PR_SET_CHILD_SUBREAPER`)
and reaps any adopted orphan, for example a task that called `setsid` and
outlived its parent, under systemd as well. It only collects zombie
children that it did not start itself, so task exit statuses are unaffected.

## Execution and recovery

The runner polls for one versioned assignment at a time, persists an
attempt marker and receives explicit start authorization before launching
the local executable. The assignment includes no command, arguments, or
environment. The runner checks authorization while the process is active
and terminates its process group on cancellation, timeout, or loss of the
lease (see Lease renewal). Run the supervisor in its systemd control group so service shutdown
also terminates its children. The runner uses no local cron scheduler unless Local mode is enabled (next section).

Output capture is disabled by default. An opted-in task's stdout and
stderr are combined, limited to 16 KiB by default and at most 64 KiB,
and redacted before persisting or reporting. The runner masks recognizable
credential patterns and applies configured Go regular expressions from
`redact` line by line. Overlong lines are discarded. Only enable capture
for approved tasks whose output is safe for the operators who can see
it. Keep secret-bearing output disabled.

### Lease renewal

A claim grants a 2-minute lease. While the task runs the runner renews it
(`POST .../attempts/{id}/renew`) once a third of the lease has passed, that is
about every 40 s, so a task can run for as long as its `timeout_seconds` (at
most 3600, the server's maximum attempt duration of one hour from the claim).
Each request carries the next renewal number (the fence) and an event ID that
stays the same while that number is retried; a repeated request is answered
identically, a stale or duplicated runner is refused. The runner measures the
lease from the remaining seconds the server reports, taken from before it sent
the request, so the runner and server clocks do not need to agree.

| Outcome of a renewal | Runner behaviour |
| --- | --- |
| Accepted | Lease restored to 2 minutes from the server clock; the next renewal is due in a third of that. |
| Network error, timeout, 408, 429, 5xx, 401, unusable body | Retried with the same event and number, sooner than the regular interval (1 s growing to 15 s) but never later than half of the remaining lease. If the lease runs out first the attempt is lost. |
| 409 `lease_lost`, `lease_expired`, `lease_limit_reached`, `lease_revoked`, `renewal_out_of_order`, or any other definite 4xx | The attempt is lost: the runner kills the task's process group and reports `unknown`. The result stays in the spool under the usual rules, so a late result can still resolve the attempt. |
| 404 or 405 without the `not_found` code (a server without the route) | Not renewed; the attempt keeps its original 2-minute lease, as before this feature. |

Upgrade the server first: a runner configured with tasks longer than 120 s
needs a server that offers renewal. Older runners are unaffected by it.

An interrupted attempt without a durable result is reported as `unknown`.
An unacknowledged result is replayed with the same event ID. The runner
waits for acknowledgment before claiming more work.

Reporting retries only failures that can succeed later: network errors,
401 (a credential problem, not a verdict on the attempt), 408, 429 and 5xx,
with growing backoff between cycles (capped at two minutes). A 409 for an
`unknown` result, which a fast restart can send while the server still holds
the lease, is kept and retried until 30 seconds after the offer expired, so
the evidence can still resolve the attempt as a late result. Any other 4xx
answer, such as 409 for another late result after cancellation or
reconciliation, 404 or 412, is final. The runner logs it, moves the spool entry to
`rejected/` in the state directory as an audit copy with the HTTP status,
and resumes claiming. The newest 50 copies from the last 30 days are kept.
Review them when the controller shows an attempt the runner already
finished. Use persistent storage for the private state directory.

## Local (offline) schedules

Set `"local_schedule": true` in the runner configuration to let the center grant this machine the schedule of Local jobs
(default off). Upgrade the server first: the heartbeat then carries `capabilities`, which an older server rejects.

- The center sends a snapshot (schedule, time zone, a catalog task and policy reference, the offline validity, a digest).
  The runner checks the digest, the dialect and that the task and policy exist in its own catalog, persists the snapshot
  and only then holds it; the center starts the ownership after it saw the exact snapshot held. No command, argument or
  environment ever comes from the center.
- Ticks fire from the runner's own copy of the calendar rules (the image cannot import the plugin calendar; a test
  compares both over DST changes). Each tick is reported afterwards with a stable event id; reports wait in
  `<state_dir>/local/spool/` (at most 100, then no new run starts) and are retried; a report the server permanently
  refuses is kept as an audit copy in `local/rejected/`.
- The window is the offline validity from the last contact. Past it, or within a minute of its ends, no new run starts;
  a running process is not killed. A restart never extends it. A missed minute (runner down) is reported `missed`, never
  run later; a tick that finds the job still running is `skipped_overlap`; a run in flight at a restart is reported
  `unknown` once.
- If the clock differs from the server by more than one minute, or moves backwards, scheduling is suspended until a
  sync shows a normal clock. A paused job fires nothing and is not made up on resume. At most 8 Local runs at once.
