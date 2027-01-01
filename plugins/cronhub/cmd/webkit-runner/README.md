# CronHub Linux runner

**English** · [Tiếng Việt](README.vi.md)

The runner requires a Webkit host with CronHub machine routes enabled and a
runner registered for it in CronHub (a name and an environment; no service account is involved). It connects directly to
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

To install from a deb or rpm, see "Packages" below. By hand, install the
binary at `/usr/local/bin/webkit-runner`, the unit under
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

The unit also hides systemd's unit-management endpoints. systemd lets any
uid 0 process start, stop or replace units, whatever its capability set, so
without this the root runner could manage every service on the host. The unit
uses `InaccessiblePaths=/run/dbus` for the system bus, and
`TemporaryFileSystem=/run/systemd:ro` for systemd's private socket and its
varlink sockets. It then binds back read-only the directories
`/run/systemd/journal` and, where they exist, `/run/systemd/userdb` and
`/run/systemd/resolve`, with every socket in them. Those include the
journal's varlink socket (`io.systemd.journal`) and resolved's
`io.systemd.Resolve.Monitor`, which accept some calls from uid 0. The
architecture document (`managed-scripts.md`, T25) lists this residual. It hides
whole directories, not socket files: a mask on a socket file is lost when the
daemon re-creates the file, for example on `systemctl daemon-reexec`.
`SystemCallFilter=~ptrace process_vm_readv process_vm_writev pidfd_getfd
setfsuid setfsgid setfsuid32 setfsgid32` with `SystemCallErrorNumber=EPERM`
forbids ptrace-class access to other processes and switching the file-access
identity alone (the kernel checks `/proc/<pid>/root` with the fsuid and fsgid).
The runner's own uid drop uses `setgroups`, `setgid` and `setuid` only. The
`setfs*` deny is **partial**: with `CAP_SETUID` the runner can still switch its
effective uid (and keep, for example, an `O_PATH` descriptor opened meanwhile),
so it removes the simplest route only. This is the open part of T25 in the
architecture document.

The runner checks that it cannot connect to `/run/dbus/system_bus_socket` or
`/run/systemd/private`, and logs the reason if it can:

* **At start**, it exits with status 7. The namespace was just built, so the
  unit does not hide the endpoints, usually because an override drops these
  lines. The unit lists 7 in `RestartPreventExitStatus=`, so systemd does not
  restart it; fix the unit, then start the runner.
* **Every 30 seconds afterwards**, it exits with status 6: a hidden path came
  back into its namespace. Running tasks end as on any other exit, and
  `Restart=on-failure` starts it again in a freshly built namespace.

Consequences:

* The runner and every catalog task cannot use `systemctl`, `busctl`,
  `loginctl`, `hostnamectl` or any other D-Bus or varlink client. This
  includes read-only queries such as `systemctl is-active`, which fail with
  "Failed to connect to bus" or "System has not been booted with systemd". A
  catalog task that needs the bus is not supported.
* `/run/systemd/system` is hidden too, so tools that test it report
  "System has not been booted with systemd" inside the unit.
* Catalog tasks cannot use `strace`, `gdb` or other ptrace-based tools; the
  calls fail with `EPERM`. A catalog program that calls `setfsuid` or
  `setfsgid` (some file servers do) gets `EPERM` too.
* Journal logging keeps working: standard output, `logger` and `systemd-cat`.
  User and host lookups keep working through files and DNS, and through
  `systemd-resolved` and `systemd-userdb` where they run. An NSS module that
  needs the bus returns UNAVAIL, so the next source in `nsswitch.conf` is
  used.
* The unit does not start (`status=226/NAMESPACE`) on a host without
  `/run/dbus`. Every supported distribution installs dbus by default; check
  with `test -d /run/dbus` before installing.
* Do not remove these lines in an override. They hide paths in the runner's
  own view only. A process that can still see the bus is a way around them
  through `/proc/<pid>/root` when its capabilities are a subset of the
  runner's (`SETUID`, `SETGID`, `KILL`, or none) and it has not made itself
  non-dumpable. Because the runner holds `CAP_SETUID` and `CAP_SETGID`, this
  is not limited to root processes: an ordinary non-root process of any
  account qualifies. CronHub's own non-root task units hide the bus like the
  runner, but other services and user sessions on the host do not. This is
  the open part of T25 in the architecture document; the definitive fix, a
  runner without setuid capabilities, is tracked in its own ADR (pending owner
  approval). Until then: give root services one capability outside that set
  (for example `CAP_WAKE_ALARM`) rather than an empty
  `CapabilityBoundingSet=`, and add `InaccessiblePaths=/run/dbus` to services
  that do not need the bus.

In the container deployment, do not mount the host's `/run/dbus` or
`/run/systemd` into the runner container.

## Packages

A deb and an rpm can be built from the repository, for amd64 and arm64. They are **not signed and not published**: no
package repository and no release exists, and nobody but the person who builds them vouches for them. The package
version is the argument of the build; the binary itself reports no version. The repository has no LICENSE file, and the
packages say so (`LicenseRef-NoLicenseDeclared`).

### Build and verify

From the repository root (needs Go and the Go module proxy, which provides the pinned `nfpm`):

```sh
scripts/build-runner-packages.sh 0.7.0 dist/runner    # deb, rpm and SHA256SUMS
scripts/test-runner-packages.sh                       # needs Docker; the systemd suites run privileged containers
```

A clean checkout of the same commit, with the same version and Go toolchain, gives the same bytes (`SOURCE_DATE_EPOCH` defaults to the commit time). The CI
job `runner-packages` builds and tests them and keeps them as a workflow artifact with the version
`0.0.0~ci.<run number>`. After copying a package to a host, check it in the directory that holds it and `SHA256SUMS`:

```sh
sha256sum --check --ignore-missing SHA256SUMS
```

`SHA256SUMS` detects a damaged or swapped file only when the sums reach the host by a way you trust.

### What the package contains

| Path | Note |
| --- | --- |
| `/usr/local/bin/webkit-runner` | static binary; this path is the one in the units, `setup` and its drop-ins |
| `/usr/lib/systemd/system/webkit-runner.service` | a copy in `/etc/systemd/system/` overrides it |
| `/usr/lib/webkit-runner/postinst` | the post-install script, to run it again by hand |
| `/etc/needrestart/conf.d/webkit-runner.conf` | configuration file (conffile; rpm `noreplace`): keeps `needrestart` from restarting the runner and running task units, see "Drain and upgrade runbook"; no effect without `needrestart` |
| `/usr/share/doc/webkit-runner/` | this README, `copyright`, and `examples/`: `runner.example.json`, `catalog-concurrency.conf` (hosts that strip documentation do not get them) |
| `/usr/share/webkit-runner/examples/` | `report-v1`, the smoke task that `install.sh --smoke-task` installs (not under `/usr/share/doc`, which minimal and container images exclude) |

Under `/etc` the package owns only the `needrestart` rule above, and nothing under `/var`. The post-install script creates `/etc/webkit-runner` (root, `0755`) and
`/var/lib/webkit-runner` (root, `0700`) when they are missing and never changes existing ones. `webkit-runner setup`
writes the task launcher units. Dependencies: systemd 239 or later, dbus, the account tools (`passwd` or
`shadow-utils`), CA certificates, and on rpm `findutils`, `grep` and `sed`.

### Install

```sh
sudo apt install ./webkit-runner_0.7.0-1_amd64.deb        # Debian, Ubuntu
sudo dnf install ./webkit-runner-0.7.0-1.x86_64.rpm       # Rocky, RHEL, Alma
```

A first install configures, enables and starts nothing. Write `/etc/webkit-runner/runner.json` (start from the
example), then:

```sh
sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json
sudo /usr/local/bin/webkit-runner setup --catalog-launcher --config /etc/webkit-runner/runner.json
sudo /usr/local/bin/webkit-runner enroll --token-file /run/webkit-runner.enrollment
sudo systemctl enable --now webkit-runner.service
```

On a host that is not a container, with catalog entries in `runner.json`, the first `setup` installs the task launcher and
**exits 9**: this is expected, and `setup --catalog-launcher` then makes the switch. Do not skip it: the runner would
refuse to start (exit status 8). In a container, or without catalog entries, `setup` exits 0; skip the second command.

### Upgrade

Install the newer package the same way. Nothing stops the runner during an upgrade; the post-install script restarts it
only when the drain probe reports nothing in flight (see "Drain and upgrade runbook"). Installing over an install by
hand, or over the hand-made lab packages, works the same way:

* A unit **copied by hand** to `/etc/systemd/system/webkit-runner.service` stays and keeps overriding the packaged one.
  The install says so. Upgrades do not update the unit in use until you remove the copy.
* The unit that an earlier lab package installed in `/etc/systemd/system/` goes away with that package, and an enabled
  runner stays enabled on the packaged unit. With rpm the restart inside the upgrade still uses the old unit; the packaged
  one applies from the next start.

**When the post-install script fails** (an invalid `runner.json`, see "If `setup` fails" below), nothing is restarted:

* deb: the command fails and the package stays `half-configured`. Fix the cause and run `sudo dpkg --configure -a`.
  Until then apt and unattended upgrades report the error on each run. This is intended: the binary on disk does not
  accept the configuration, so the next reboot would leave the runner down, and a successful install would hide that.
  Revisit this if the package is ever served from a repository with automatic upgrades.
* rpm: **the transaction reports success.** The script's message and a closing "THE INSTALL IS NOT COMPLETE" banner are
  in the output, and the journal has a `webkit-runner` error. Fix the cause and run
  `sudo /usr/lib/webkit-runner/postinst`. Automation must check the output or the journal, not the exit status.

To go back a version use `apt install --allow-downgrades` or `dnf downgrade`, after the downgrade steps of this README
that apply to the host (they concern `runner.json` and the privilege drop-ins).

### Remove

Drain first:

```sh
sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json
sudo apt remove webkit-runner       # or: sudo dnf remove webkit-runner
```

While the runner is running with attempts in flight (or the probe fails), removal is **refused** and nothing is changed.
The probe and the stop are two commands: work claimed between them ends `unknown`, so drain first even so. A removal
stops and disables the runner and the task launcher and deletes the launcher units that `setup` wrote.

| Kept | On `remove` (deb and rpm) | On `apt purge` |
| --- | --- | --- |
| `/etc/webkit-runner` (`runner.json`, CA, kill switches) | kept | kept |
| `/var/lib/webkit-runner` (key, credential, undelivered run results) | kept | kept |
| user and group `webkit-runner` | kept | kept |
| drop-ins written by `setup` (Phase 2, Phase 3, container record) and `/etc/tmpfiles.d/webkit-runner.conf` | kept | deleted; kept if `/usr/local/bin/webkit-runner` or `/etc/systemd/system/webkit-runner.service` exists (an install by hand) |
| `/etc/needrestart/conf.d/webkit-runner.conf` | deb: kept; rpm: removed (an edited copy is saved as `.rpmsave`) | deleted, also on a host since installed by hand: add it again there |
| your own drop-ins and a unit copied by hand | kept | kept |

rpm has no purge. After a reinstall, enable the runner again. On a Phase 3 host, **purge** removes the drop-in that runs
the runner as `webkit-runner` but leaves the state directory owned by that user: after reinstalling, either run
`webkit-runner setup --catalog-launcher` and `webkit-runner setup --runner-user`, or, with the runner stopped,
`webkit-runner migrate-state --to-root`. Delete the kept directories by hand only when the machine is retired, and
revoke its binding in CronHub.

### What was tested

| Where | What |
| --- | --- |
| `ubuntu:24.04` container with systemd as PID 1, apt, `needrestart`, real runner (center unreachable) | install with dependencies, no enable or start, reinstall and upgrade restart, in-flight upgrade and removal, `needrestart` leaves the runner and a task unit running `task-exec` alone, remove, purge, upgrade from the lab layout |
| the same image made to look like a host, not a container | the commands of "Install" end with a running runner |
| `ubuntu:24.04` container, dpkg with a `systemctl` stub | file list and modes, reinstall, upgrade, `abort-upgrade`, half-configured and recovery, remove, purge, a unit copied by hand |
| `rockylinux:9` container, `rpm --nodeps` with the same stub | the rpm cases: scriptlet counts, `%post` failure, removal refused, remove, lab layout |
| `rockylinux:9` container with systemd as PID 1 (privileged), real `rpm` | the steps of the Ubuntu systemd suite on the rpm: install, reinstall and upgrade restart an idle runner once, drain and removal refused with an attempt in flight, remove (rpm has no purge), the lab layout, the Phase 3 process check (pass, and fail with the `disk` group); no needrestart (EPEL only) and no host run. Suite `systemd-rpm` |
| arm64 | built and inspected only; **never run** |

**Not tested:** any virtual or physical machine, Rocky or RHEL on a machine, and any SELinux policy (the container does not enforce it), Debian, Ubuntu 20.04 and 22.04,
Rocky 8, and the Phase 2 and Phase 3 switches through these packages (the container suites skip them; the VM labs ran
the post-install script of an earlier commit in hand-made packages).

## One-line install

The CronHub server serves the installer and the packages itself, once the install endpoints land (a later change; until
then the script exists only as the template `packaging/install.sh`, and nothing serves it). After **Register runner** or
**Re-enroll**, the dialog then shows one command for the runner host:

```sh
s=$(mktemp) && curl -fsSL https://cronhub.example.com/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --url https://cronhub.example.com --token wken_... --runner RUNNER_UUID --group WORKSPACE_UUID --env prod
```

The installer is POSIX `sh` and needs root, systemd, `/run/dbus`, curl or wget, and apt-get or dnf. It supports Ubuntu
20.04/22.04/24.04, Debian 11/12 and Rocky 8/9 on x86_64 and aarch64, and refuses anything else (there is no `--force`).

* It downloads the package that this server embeds, checks its SHA-256 (written into the script), writes
  `/etc/webkit-runner/runner.json` (Central only, `"execution": {"catalog_exec": "launcher"}` so that the task launcher units are installed for the Phase 2/3 switches, `"tasks": []`; Local mode stays an edit of `runner.json`), installs the
  package, enrolls with the one-time token, and runs `systemctl enable --now webkit-runner.service`.
* With a self-signed certificate or a private CA, add `--ca-sha256 HEX` (the SHA-256 of the CA certificate's DER). The
  installer fetches `ca.pem`, checks the fingerprint, stores it as `/etc/webkit-runner/server-ca.pem` and uses it for
  every later download, for enrollment and for the runner's mTLS (`ca_file`).
* The token is valid for 10 minutes. It never appears in the output and is never in a child's environment: it reaches
  `webkit-runner enroll` on standard input only. It is visible in `ps` and in the shell history while the command runs.
* A fresh host (package not installed, no `/var/lib/webkit-runner`, `/etc/webkit-runner` absent or empty) gets a
  `/etc/webkit-runner/fresh-install` marker while the package installs, and the installer removes it at the end. After
  the first start the installer checks that a Phase 3 runner really runs as the `webkit-runner` user with no capability,
  and stops it otherwise.
* If the package install itself fails, a retry is no longer a fresh host (the package or the configuration directory
  may exist), so it takes one privilege phase per release instead of going straight to the final phase.
* A re-run on a host that holds a credential for the same runner exits 0 and does not use the token. A host that is
  configured for another runner, workspace or environment is refused, and the refusal prints the reset steps.
* `--reenroll` (the Re-enroll command) probes `drain --wait --timeout 0`, warns when attempts are in flight (their runs end
  `unknown`: the old credential is revoked, and an `unknown` attempt blocks the runner until a manager reconciles it),
  stops the service, and enrolls again.
* `--smoke-task` adds the bundled `report.health` task and installs `report-v1`.
* `--upgrade --url ...` (no token) installs the version this server serves; the post-install script then restarts the
  runner only when nothing is in flight. Uninstall is the "Remove" steps above.
* When enrollment fails, the package and `runner.json` stay and the service is not started. The causes are an expired or
  used token, a revoked or re-enrolled binding or a deleted workspace, a disabled or unapproved plugin, or a `--url` that
  is not the Webkit TLS endpoint. Re-enroll in CronHub and run the new command.

## Enroll and run

Create the runner binding in Webkit and obtain a short-lived enrollment
token for this exact runner. On the runner host, use a root-only token
file or pass the token via standard input to avoid putting it in the
process arguments.

```sh
sudo install -d -m 0700 /var/lib/webkit-runner
sudo systemctl daemon-reload
sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json
sudo /usr/local/bin/webkit-runner setup --catalog-launcher --config /etc/webkit-runner/runner.json
sudo /usr/local/bin/webkit-runner enroll --token-file /run/webkit-runner.enrollment
sudo systemctl enable --now webkit-runner.service
```

As in "Packages", "Install": with catalog entries outside a container the first `setup` exits 9 (expected) and the
second command is required; otherwise `setup` exits 0 and you skip it.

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
`RestartPreventExitStatus=3 7 8`, so systemd does not restart a runner that only
re-enrollment (3), a fixed unit (7, see "Build and configure") or a fixed `runner.json` or unit (8, `catalog_exec:
"in_process"` without `CAP_SETUID`, see "Phase 2 switch") can fix; apply the same rule to a container restart policy.
Keep the state directory and its attempt record during recoveries. A lost
response to the first enrollment has no old credential to retry and always
needs a fresh token.

For a container build, use `docker build -t webkit-runner ./cmd/webkit-runner`
from the plugin directory. Mount the protected configuration and persistent
state directory, enable `no-new-privileges`, restrict Linux capabilities to
`SETUID`, `SETGID` and `KILL`, and install the local catalog executables
into the runner image. The container runs catalog entries in process: without `SETUID` the runner would select the
launcher model, which a container does not have, and withhold its catalog; setting `execution.catalog_exec:
"in_process"` there makes a missing capability a refused start (exit status 8) instead. Restrict supervisor network egress to DNS and the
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

The runner polls for versioned assignments, persists an attempt record
(`<state_dir>/attempts/<attempt_id>.json`) and receives explicit start
authorization before launching the local executable. Every claimed attempt
runs in a worker of its own, so the main loop keeps sending heartbeats,
renewing the credential, reporting finished attempts and claiming more work
while a task runs for hours. The assignment includes no command, arguments, or
environment. The runner checks authorization while the process is active
and terminates its process group on cancellation, timeout, or loss of the
lease (see Lease renewal), or when it has run for its own maximum or reached the
server's lease ceiling (see Run limits). Run the supervisor in its systemd control group so service shutdown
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
most 21600, see Run limits).
Each request carries the next renewal number (the fence) and an event ID that
stays the same while that number is retried; a repeated request is answered
identically, a stale or duplicated runner is refused. The runner measures the
lease from the remaining seconds the server reports, taken from before it sent
the request, so the runner and server clocks do not need to agree.

| Outcome of a renewal | Runner behaviour |
| --- | --- |
| Accepted | Lease restored to 2 minutes from the server clock; the next renewal is due in a third of that. |
| Network error, timeout, 408, 429, 5xx, 401, unusable body | Retried with the same event and number, sooner than the regular interval (1 s growing to 15 s) but never later than half of the remaining lease. If the lease runs out first the attempt is lost. |
| 409 `lease_lost`, `lease_expired`, `lease_limit_reached`, `lease_revoked`, `renewal_out_of_order`, or any other definite 4xx | The attempt is lost: the runner kills the task's process group and reports `unknown` (see below for the one exception, an operator cancel). The result stays in the spool under the usual rules, so a late result can still resolve the attempt. |
| 404 or 405 without the `not_found` code (a server without the route) | Not renewed; the attempt keeps its original 2-minute lease, as before this feature. |

An operator cancel is the one exception: it leaves the attempt in
`cancel_requested`, where renewal answers 409 `lease_lost` but check answers
`canceled`. After a `lease_lost` the runner makes one check before it kills the
task. The runner advertises `cancel_signal/1`, and the server adds
`cancel_requested` to the check answer: true only for an explicit operator
cancel. The attempt then ends `cancelled`; with `cancel_requested` false (an
attempt that reconcile already made `unknown`, a revocation, an expired lease)
or a failed check it ends `unknown`. `lease_expired`,
`lease_revoked` and the other refusals never consult the check. The periodic
check is unchanged: it stops the run on `canceled`, whatever the cause.

Upgrade the server first: a runner configured with tasks longer than 120 s
needs a server that offers renewal. Older runners are unaffected by it.

A credential renewal in the middle of a run does not touch the run: the
server moves the attempts in flight to the new credential generation, and every
worker reads the current client for each request. A re-enrollment still ends
them (`unknown`).

An interrupted attempt without a durable result is reported as `unknown`.
An unacknowledged result is replayed with the same event ID. A record that is
still waiting for its report holds its slot, so a runner with one Central slot
waits for the acknowledgment before claiming more work.

### Slots and pools

| `runner.json` | Meaning | Default |
| --- | --- | --- |
| `execution.central_slots` | Central and Manual attempts held at once (1 to 16). Advertised to the center in the heartbeat profile (`slots`) with the capability `slots/1`. | 1 |
| `execution.local_slots` | Local runs at once (1 to 64). Local runs hold no lease at the center and are not advertised. | 8 |
| `execution.max_tasks` | One machine-wide limit on running tasks, shared by both pools (1 to 128). | `central_slots + local_slots` |
| `execution.max_run_seconds` | The longest a run may last here (60 to 21600). Advertised in the heartbeat profile; the center refuses a revision above it. | 21600 |

A task takes a token from its pool and from `max_tasks`; a Local tick that
finds none is `skipped_overlap` (a pending Local `queue` tick waits for a token until its deadline). With the defaults nothing changes
from earlier releases. The claim carries `held_attempt_ids` (the runner's
attempt records, at most one per slot) so the server never replays an attempt
the runner already holds, and one request claims at most one attempt.

More than one Central slot, or a catalog task with `timeout_seconds` above
3600, means catalog tasks share the runner's cgroup (`MemoryMax=256M`,
`TasksMax=64` in the shipped unit). Install the drop-in
[packaging/catalog-concurrency.conf](packaging/catalog-concurrency.conf) as
`/etc/systemd/system/webkit-runner.service.d/catalog-concurrency.conf`, size it
for the tasks that can run at once, `systemctl daemon-reload` and restart. The
runner reads its own cgroup limits at start and refuses these settings while
the shipped limits are still in place. A container or a host where the limits
cannot be read is not checked. The unit sets `OOMPolicy=continue`, so one task
hitting the OOM killer does not stop the runner; the setting exists from
systemd 243, and systemd 239 (RHEL 8) ignores it with a warning, so one OOM kill
still stops the runner there. Earlier releases put that line in the drop-in; a
copy that still has it is harmless.

### Run limits

A catalog entry's `timeout_seconds` is at most `execution.max_run_seconds`
(default and maximum 21600, 6 hours). The runner stops a task at the earliest
of: its catalog timeout, the revision's `max_run_seconds` (sent in the claim),
the machine cap, and the server's lease ceiling minus one minute. The server
tells the runner how much of the ceiling is left (`ceiling_remaining_seconds`
in the claim, start and check answers, measured like the lease so the clocks
need not agree). The ceiling counts from the claim and the timer from the
start, so a slow start shortens the run instead of turning a timeout into
`unknown`: the result is `timed_out`, delivered inside the 120 s grace. A claim
without the maximum is refused as invalid.

Running attempts are checked by one request for all of them (`POST
.../attempts/check`): every 2 s while a run is younger than 10 minutes, every
10 s after. A failed check (network, 5xx, 429, a credential problem) does not
stop a task; the lease renewal is the authority, and it stops a run whose lease
is gone. If the batch is refused or its answer cannot be used, that round
checks each attempt on its own; the next round asks for the batch again.

## Drain and upgrade runbook

A restart turns every run in flight into `unknown`, so upgrade through a drain.

**`needrestart` (Debian, Ubuntu).** It runs after apt transactions (Ubuntu 24.04 installs it by default) and restarts a
service whose binary was replaced, attempts in flight or not. The deb and rpm ship
`/etc/needrestart/conf.d/webkit-runner.conf`, which keeps it off `webkit-runner.service` and off the task units
`cronhub-task-<uuid>.service`, whose main process is `webkit-runner task-exec`: restarting one kills the running task.
The task launcher may be restarted: it holds no run. **A host installed by hand has no such rule**: any later apt run,
unattended upgrades included, can restart the runner and running task units once the binary has been replaced. Add the
rule before replacing the binary:

```sh
sudo install -d /etc/needrestart/conf.d
sudo tee /etc/needrestart/conf.d/webkit-runner.conf >/dev/null <<'EOF'
$nrconf{override_rc}{qr(^webkit-runner\.service$)} = 0;
$nrconf{override_rc}{qr(^cronhub-task-[0-9a-f]{8}-)} = 0;
EOF
```

The file must hold exactly these two lines, with nothing added (no "managed by" header): the package ships the same file
as a conffile. If an existing file differs by one byte, dpkg asks which to keep; with nobody to answer (a
noninteractive install), a first install fails and leaves the package unconfigured. To keep a file of your own, which
must still contain both lines, install with `-o Dpkg::Options::=--force-confold`:
`sudo apt install -o Dpkg::Options::=--force-confold ./webkit-runner_0.7.0-1_amd64.deb`. After such a failure run
`sudo dpkg --force-confold --configure -a`.

The task launcher (`cronhub-task-launcher.service`) is a separate process and keeps the old binary until it is
restarted. The package's postinst runs `systemctl try-restart cronhub-task-launcher.service` on every upgrade, with no
drain: the launcher holds no run (task units are their own transient units and survive its restart; a start that races the
restart may end `failed` or `launcher_unavailable`, running tasks are unaffected). If you upgrade by hand, run it yourself. Until the launcher runs the
new binary it neither applies the 80%-of-RAM default and swap policy nor accepts a per-job memory limit, and the runner
does not advertise `memory_max/1` (it asks the launcher, `features`, at every probe), so the center sends it no limited
revision.
`SIGUSR1`, or the file `<state_dir>/drain`, puts the runner in drain: it stops
claiming Central work and starting Local ticks (they are reported
`skipped_overlap`; the log says why), keeps renewing and reporting what is in
flight, and **exits 0 when nothing is left**. With `Restart=on-failure` the unit
then stays stopped.

```sh
sudo webkit-runner drain --wait --config /etc/webkit-runner/runner.json   # asks, waits until nothing is in flight
# install the new package or binary
sudo systemctl start webkit-runner
```

| Command | Effect |
| --- | --- |
| `webkit-runner drain` | Creates the drain file and returns (exit 0). |
| `webkit-runner drain --wait` | Creates it and waits, without limit, until the attempt records and Local runs are gone. |
| `webkit-runner drain --wait --timeout 5m` | The same, for at most 5 minutes; exit status 4 if attempts remain. |
| `webkit-runner drain --wait --timeout 0` | Asks for nothing: reports and exits 0 (nothing in flight) or 4 (attempts in flight). |

`drain --wait` returns when the records are gone **and** the runner process has exited (it reads the state directory
lock), so an install that follows never replaces the binary under a runner that is still shutting down.

If the runner is not running and records remain, `drain --wait` says so and exits
4 instead of waiting: start the runner so it can report them. A starting runner
removes a leftover drain file. While the runner is stopped, Central attempts for
it become `missed` at their deadlines and Local ticks are reported `missed` after
the restart (there is no catch-up).

The package post-install script ([packaging/postinst](packaging/postinst)) does, in this order
(`docs/architecture/runner-privilege.md` 3.3, Q9), and an install by hand repeats the same steps:

1. `webkit-runner setup --config /etc/webkit-runner/runner.json`: validates `runner.json` with the **new** binary and
   installs, updates or removes the task launcher units (idempotent). It is skipped, with a note, when `runner.json`
   does not exist yet (first install).
2. `systemctl try-restart cronhub-task-launcher.service` (no drain needed).
3. The Phase 2 flip (below).
4. The drain probe, and `systemctl try-restart webkit-runner` only when `drain --wait --timeout 0` reports nothing in
   flight; otherwise it leaves the old binary running and prints the drain commands above. There is no blocking
   `ExecReload`. The probe and the restart are two commands: a runner that claims work between them leaves that attempt
   `unknown`. Drain the runner first (as above) to close the window.
   On a host with the Phase 3 drop-in `20-runner-user.conf`, every such restart is followed by a check of the new main
   process (`MainPID`, then `/proc/<pid>/status`): all four uids are the user `webkit-runner`'s, `CapEff` is 0 and the only
   group allowed is the user's own. On a mismatch (an sssd or LDAP group added since, say) or when the runner is not running,
   `postinst` prints what was wrong, runs `systemctl stop webkit-runner`, leaves the failure marker and exits 1.

**A host that would run the in-process model** (catalog entries, no `catalog_exec`, the unit still holds `CAP_SETUID`, no Phase 2
drop-in: a fresh install with entries in `runner.json`, or a Phase 1 host that goes straight to this release) is refused by plain `setup`,
which exits **9** after it has installed and enabled the launcher units and restarted nothing. The units are what
`setup --catalog-launcher` checks first, so the command the refusal names works. The post-install script treats status 9 as "not
yet": it goes on to the launcher restart and the Phase 2 flip (step 3), and **fails after the flip, before any restart,** if the
flip did not switch the host (a failed check, a distribution outside the lab list, or `in_process` pinned). By hand, on such a host:

    webkit-runner setup --config /etc/webkit-runner/runner.json    # installs the launcher units; exits 9
    systemctl restart cronhub-task-launcher.service                # only if the launcher already ran (the check wants this release's binary)
    webkit-runner setup --catalog-launcher                         # the Phase 2 switch (it restarts the runner through a drain probe)

and then, for Phase 3 on a later upgrade or at once, `webkit-runner setup --runner-user` (see "Phase 3"). This host gets Phase 2 only
from one run of the post-install script; Phase 3 comes at the next upgrade (but see "Re-running the script" below).

**If `setup` fails** (the file is not valid for the new binary, or a systemctl step failed), steps 2 to 4 do not run
and the script exits 1: the binary is already replaced, so restarting the launcher or the runner would load it with a
file it refuses and take the runner down. A running runner and launcher keep running their old binaries with the
configuration they started with; a stopped runner stays stopped, and the script says which. Fix `runner.json` (or roll
back, below) and run the script again: it does everything that is still open. Until then a restart for any other reason
(a crash, a reboot) runs the new binary against the invalid file.
The deb keeps this `exit 1` although it leaves the package half-configured (see "Packages", "Upgrade").

**When `runner.json` drops its opt-in in the same upgrade** (no catalog entries, no scripts or root, `catalog_exec`
not `launcher`), `setup` runs `disable --now` on the launcher and removes its units, while the old runner process
still runs. Running task units survive (they are separate units), but until the runner restarts it can no longer stop
them through the launcher.

On the first upgrade that changes the launcher units, the launcher is restarted twice (by `setup`, then by the
script); the second is harmless.

`setup` also warns when `webkit-runner.service` has an effective `ReadWritePaths=` (from a drop-in, the unit file or
`ReadWriteDirectories=`) or `BindPaths=` and the machine has catalog entries: catalog task units do not inherit it, so move the paths into the entries' `read_write_paths`.
`webkit-runner setup --catalog-launcher --check` is the read-only preparation for the later switch of catalog entries
to task units: it reports whether the launcher units match this release, the socket is enabled and active and a running launcher
process runs the installed binary (it does not ask the launcher, which serves the runner's cgroup only; `launcher/2`
support shows as the runner's `task_launcher/1` advertisement), whether any effective `ReadWritePaths=` remains, whether every catalog entry is valid for task units,
and whether `runner.json` pins `catalog_exec: "in_process"`; it exits non-zero when one check fails and changes nothing.
`webkit-runner setup --catalog-launcher` (without `--check`) is the switch itself: see "Phase 2 switch" below. **From
this release the post-install script runs it** (step 3 below; `docs/architecture/runner-privilege.md` Q9, Q11).

**Step 3, the flip:** `webkit-runner setup --catalog-launcher --no-restart --config /etc/webkit-runner/runner.json`,
between the launcher restart and the drain probe; the runner restart of the next step then applies the drop-in with
one restart. It is best effort: when a check fails, it prints the reason, changes nothing, leaves the host on
`in_process` and the package install continues (exit 0). It is skipped, with a reason on stderr, when `runner.json`
does not exist yet, pins `execution.catalog_exec` to `"in_process"`, the script runs in a container, the distribution
(`/etc/os-release` `ID` and `VERSION_ID`) is not Ubuntu 20.04, 22.04 or 24.04, Debian 11 or 12, or Rocky Linux 8 or 9
(the hosts on which the Q11 latency gate passed), or systemd is older than 239. The step is idempotent.
An install by hand repeats it as written, then does step 4.

**Opt-out and rollback of the default flip.** To keep a host on the in-process model, set
`"execution": { "catalog_exec": "in_process" }` in `runner.json` **before** the upgrade: the flip is skipped (a
container image keeps `in_process` as well). On a host that is already flipped, first `webkit-runner setup
--catalog-launcher --undo` (removes the drop-in, reloads systemd and restarts the runner through a drain probe), then pin
`in_process`; plain `setup` refuses to pass with the pin while the drop-in is installed, so the runner is never restarted
into the exit-8 refusal. `--undo` alone does not persist: without the pin the next upgrade flips the host again. On a host that
still runs a release without `execution.catalog_exec` (Phase 1, the release with `launcher/2`, introduced it; an older decoder
rejects the member), add the pin immediately before installing the new package, or upgrade first and then run `--undo` and add
the pin. In
Phase 2 the opt-out is temporary: Phase 3 (the release after Phase 2) removes `in_process` under systemd for a
runner with catalog entries; the container image and system containers (LXC, LXD, Proxmox, nspawn) keep it. In a build that
contains the Phase 3 release the pin makes plain `setup` fail for such a runner (nothing is restarted), so do not rely on it.

### Upgrade notes

* **Catalog through the launcher (opt-in).** Nothing changes unless `runner.json` sets `execution.catalog_exec` to
  `"launcher"` (see "Catalog tasks through the launcher"). That member and a catalog entry's `read_write_paths` make an
  older runner and launcher refuse the whole file: before any downgrade, remove them from `runner.json` first.
* **Runner sandbox hardening (2026-12-24).** Before installing, check the
  configuration against the new account rules under "Managed scripts and root
  tasks". A writable path over a root-owned tree makes the configuration
  invalid, as other validation errors do. The host checks (groups, where
  writable paths resolve, root working directories) only disable what fails
  them, with a log line at runner start: the account, the catalog entry or root
  scripts; everything else keeps running, and `drain`, `enroll` and `setup`
  never run them.
  Non-root managed scripts lose the bus (as catalog tasks already did); look for
  `systemctl` and other bus clients in them with the grep below. Run
  `webkit-runner setup` again after the upgrade so the launcher unit gets its
  new lines (setup reloads systemd and restarts the launcher itself).
* **Server first.** The runner always sends the full heartbeat and never steps down. The heartbeat carries `profile`,
  the capabilities (among them `catalog_root/1`, `catalog_digest/1` and `root_withheld/1`), `root: true` on each catalog
  entry that runs as uid 0, and `sha256` on each catalog entry (the SHA-256 of its executable, at most 256 MiB, cached by
  file stamp); while root is withheld it adds `profile.root_withheld` and `profile.root_withheld_tasks`. The claim carries
  `held_attempt_ids` and the check is batched. A Local report of a started catalog tick carries `run_as` (`root` or
  `catalog`, capability `local_run_as/1`). A server that refuses the heartbeat (any status) is an error: each try
  logs `runner will retry: heartbeat: …` and the runner retries on the normal schedule with the same body. Only a 422
  also produces the line that names the fields the answer refused, at most every 10 minutes. Upgrade the server before the runners, to the same release or newer:
  the server treats the first digested reference of an already-started root entry as a silent baseline.
* **Cancel through the periodic check.** A cancelled run stops at the next periodic check (on `canceled`; the answer
  also carries `cancel_requested`, which only the check after `lease_lost` uses). A batched check answer the runner
  cannot read is logged, at most every 10 minutes.
* **Bus hidden.** The shipped unit now hides systemd's unit-management
  endpoints and forbids ptrace-class syscalls (see "Build and configure").
  Before you upgrade:
  1. Check that `test -d /run/dbus` succeeds. If it does not, install the
     distribution's dbus package first; otherwise the runner does not start.
  2. Look for catalog executables that use the bus, and for scripts they call:

     ```sh
     grep -lE 'systemctl|busctl|dbus-send|gdbus|loginctl|hostnamectl|timedatectl|journalctl +--rotate|(^|[^a-z])service +[a-z]|invoke-rc\.d|needrestart|strace|gdb' <executables>
     ```

     A hit does not always mean a break, and a miss does not prove there is
     none: a program can reach the bus through a library.
  3. For a dry run, start each catalog executable once in the new sandbox as
     its task account, and look for "Failed to connect to bus" or "not been
     booted with systemd":

     ```sh
     systemd-run --wait --pipe \
       -p InaccessiblePaths=/run/dbus -p TemporaryFileSystem=/run/systemd:ro \
       -p BindReadOnlyPaths=/run/systemd/journal \
       -p 'SystemCallFilter=~ptrace process_vm_readv process_vm_writev pidfd_getfd setfsuid setfsgid setfsuid32 setfsgid32' \
       -p SystemCallErrorNumber=EPERM \
       -p User=<task-user> <executable> <args>
     ```

  A runner unit installed by hand or by configuration management is not
  replaced on upgrade (the packaged unit is, unless such a copy overrides it), so replace it with this release's copy and run
  `systemctl daemon-reload` as part of the usual drain, install and start. An
  older copy under `/etc/systemd/system/` needs the lines added by hand. The runner refuses to start without them (status 7).

Burst smoothing. The first cycle of a process waits a random part of `poll_seconds` (uniform in [0, poll)), and every
regular poll waits `poll_seconds` shortened by up to 20 %, so a fleet that started together drifts apart instead of
claiming in the same second after each tick; work is never delayed by more than one poll interval. A 429 or 503 with
`Retry-After` (seconds or HTTP-date) makes the next cycle, credential renewal retry and lease renewal retry wait at
least that long, capped at 30 s and spread by up to 25 %. A lease renewal is still retried no later than half of the
lease that is left, so a `Retry-After` can never push a renewal past the lease; the cancellation check pauses for the same
bounded time (the lease renewal, not the check, ends a run that lost its lease). Because a poll is shortened by 10 % on
average, a steady fleet sends about 11 % more claims than with a fixed poll.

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
(default off). Upgrade the server first: a server without Local mode rejects the `capabilities` the heartbeat carries (the heartbeat is refused and logged, and Local mode does not start).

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
  run later; a run in flight at a restart is reported `unknown` once.
- Overlap policy (capability `local_overlap/1`, advertised together with `local_schedule/1`). A grant in snapshot
  format 3 carries the revision's `concurrency_policy`, `max_parallel` and `max_run_seconds` (covered by the digest; the
  runner refuses a grant whose fields are out of range or whose digest does not match). `skip`: a tick that finds the
  job running is `skipped_overlap`. `queue`: the first such tick is kept as the one pending tick until its deadline
  (tick + `max_run_seconds` + 300 s) and starts when the previous run ends, inside the offline window only; later ticks
  are `skipped_overlap`. `parallel`: up to `max_parallel` runs of the job at once, inside the `local_slots` and
  `max_tasks` pools. A pending tick that cannot start (deadline, end of the window, stop, pause, hold, drain, an
  unknown run, a restart) is reported `missed`, with its own event id, and never runs. A run that ends `unknown` puts
  the job in hold until the center answers `run`, so nothing starts behind it, under every policy. A run is killed at
  its start + the smallest of the task's `timeout_seconds`, the grant's `max_run_seconds` and `execution.max_run_seconds`
  (reported `timed_out`); expiry of the window never kills it. A grant without the fields (format 1) is `skip` with
  the task's timeout capped at 3600 s. The state file keeps `runs` and `pending` per job; an older runner cannot read it, so
  downgrade only from a drained state (`webkit-runner drain --wait`).
- If the clock differs from the server by more than one minute, or moves backwards, scheduling is suspended until a
  sync shows a normal clock. A paused job fires nothing and is not made up on resume. At most `execution.local_slots`
  (default 8) Local runs at once, and none starts while the runner drains.

## Managed scripts and root tasks

Managed scripts and root tasks are off unless this machine opts in. The architecture document
(`docs/architecture/managed-scripts.md`, sections 4 and 6) explains the design; this section is the operator's view.

### Opt in

Add to the `execution` block of `runner.json`. Only the machine sets these; the center can choose only among them:

```json
"execution": {
  "max_run_seconds": 21600,
  "managed_scripts": true,
  "interpreters": { "bash": "/usr/bin/bash", "sh": "/usr/bin/dash", "python3": "/usr/bin/python3.12" },
  "accounts": [
    { "name": "backup", "uid": 1901, "gid": 1901, "working_directory": "/var/lib/backup",
      "home": "/var/lib/backup", "read_write_paths": ["/var/backups/db"] }
  ],
  "limits": { "non_root": { "tasks_max": 256 }, "root": { "tasks_max": 1024 } },
  "allow_root": { "scope_ids": ["<cronhub-group-uuid>"], "environments": ["prod"], "job_ids": [], "working_directory": "/root" },
  "capture_script_output": false
}
```

* Interpreter paths must be canonical (`readlink -f`), root-owned, not writable by others and not setuid; one that is
  not is neither advertised nor used. Fixed flags: bash `--noprofile --norc`, sh none, python3 `-I -B`.
* Accounts are never root. A script's writable paths are exactly the account's `working_directory` and
  `read_write_paths` (at most 16). Paths under `/tmp` or `/var/tmp` (the task unit has a private `/tmp`) and under
  `/home`, `/root` or `/run/user` (hidden by `ProtectHome=yes`) are refused when the configuration is loaded.
* A writable path may not be at, under or above a place where a write gives root: `/etc` (so `/etc/webkit-runner`),
  `/usr` (so `/usr/local/bin`), `/bin`, `/sbin`, `/lib*`, `/boot`, `/proc`, `/sys`, `/dev`, `/run/systemd`,
  `/run/dbus`, `/run/webkit-runner`, the launcher socket, `/var/lib/systemd`, `/var/lib/dpkg`, `/var/lib/rpm`,
  `/var/spool/cron`, the runner's `state_dir`, an interpreter, the root working directory, or a root catalog entry's
  working directory or executable. So `/`, `/run`, `/var` and `/var/lib` are refused too (they hold those). Such a
  configuration is invalid. Another `/run/<app>` path is allowed with a warning.

The next checks read the host (`/etc/group`, `/etc/passwd`, `/etc/os-release`, the directory tree). The runner runs
them at start and the launcher on each start request, for the requested account or root directory only. A failure
disables only what it concerns, logged as `runner configuration: account "x" is disabled on this machine: …`: the
account leaves the heartbeat profile, root becomes false, or the catalog entry is no longer offered. A run that still
names it is refused before it starts, as `policy_denied` (or `failed` for a Central attempt already started) with a
log line `not started: … (config_refused): <why>`. The server (migration 00030) also receives the reason
`config_refused` (Central shows it on the attempt); the log line carries the explanation too. A refused attempt that already started at the center ends `failed` and carries no reason.

* Each writable path is also checked where it resolves, because systemd follows links in `ReadWritePaths=`.
* An account, or a non-root catalog entry, may not be in a root-equivalent group, as its primary group or as a
  supplementary one in `/etc/group` (or the primary group of its uid in `/etc/passwd`): `root`, `disk`, `kmem`,
  `shadow`, `docker`, `lxd`, `incus-admin`, `libvirt`, `libvirtd`, `microk8s`, `sudo`, `wheel`. The task itself gets
  only its primary group, but other processes of the same uid hold the rest and a task can reach them. `adm` and
  `systemd-journal` (they read every log) are disabling as the primary group and a warning as a supplementary group.
  `staff` disables only where `/usr/local` or `/usr/local/bin` is group-writable by it (old Debian), and `admin` only
  on Ubuntu; elsewhere both are warnings. Groups that come only from LDAP or SSSD are not seen: check those yourself.
* The root working directory (`allow_root.working_directory`, default `/root`) and the working directory of a root
  catalog entry must exist and, with every directory above them, be owned by root and not writable by group or
  others. The path is resolved one component at a time and every directory entered on the way, including the
  directory that holds each link and the directory a link points into, is checked, so a link in a user-owned
  directory is refused even when its target is safe. The check is made at runner start and again before every start
  of a root catalog entry; a change between the check and the start of the task is not prevented.
  Under `/home` or `/run/user` they are always refused. `/root` and paths under it are not checked (the runner and
  the launcher cannot see into it).
* **One account per trust domain.** Tasks of the same account are not isolated from each other or from other
  processes of that uid: they see each other in `/proc` (command lines, and environments they can read, parameters
  included), can signal each other, reach each other's private `/tmp` through `/proc/<pid>/root`, and, where Yama
  `ptrace_scope` is 0, read and write each other's memory. Give each team, data set or sensitivity level its own
  account.
* Root needs `allow_root`, and its `scope_ids` and `environments` must name this runner's own scope and environment:
  otherwise the runner refuses to start, so a copied file never grants root. A non-empty `job_ids` allows root for those
  jobs only. A catalog entry may have `uid: 0` and `gid: 0` only with `allow_root`; it then runs through the launcher.
* `limits` sets `MemoryMax=` and `TasksMax=` of each task unit. `memory_max` is a size (`512M`, `4G`) or a percentage of
  the host's RAM (`50%`). Without it a unit gets **80 % of the host's RAM**, read at every start; swap is allowed
  (`MemorySwapMax=` is not set). A job's own `memory_max` (set in its revision and approved with it) can lower the
  limit of its unit and never raise it: the unit gets the smaller of the two. `tasks_max` defaults to 256 non-root and
  1024 root. Leave `memory_max` out to follow the RAM, as the example above does.
  A runner advertises `memory_max/1`, so the center sends a per-job limit to it and to no older runner.
  If the launcher cannot determine the host's RAM, or the default or percentage cap comes out below 64 MiB, it refuses the
  start with `memory_cap_unknown`; the runner reports that as `config_refused` like the other host-check refusals (set a
  fixed `memory_max` in `runner.json`). The launcher's `features` reply also lists `memory_cap_unknown` when it cannot
  compute the cap (an older launcher never does, which the runner reads as "fine"). Unless `runner.json` sets a fixed byte
  `memory_max` for the classes in use, the runner then stops advertising `task_launcher/1`, `managed_script/1`,
  `memory_max/1` (`catalog_launcher/1` stays, as for a launcher that is down, so the unavailable-launcher incident
  still fires), refuses managed and launcher catalog starts, and logs one line saying to set a
  fixed `memory_max` or fix the host memory reading. In-process catalog entries are unaffected. The next probe restores
  the capabilities when the cap is computable.
  If only the root class is uncomputable (`allow_root` set, a fixed or computable non-root cap, none for root), the
  launcher sends `memory_cap_unknown_root` as well (older runners read `memory_cap_unknown` and withdraw everything, a
  newer runner narrows). The runner then keeps `task_launcher/1`, `managed_script/1`, `memory_max/1` and non-root
  managed and catalog work, and withholds root: `root: false` in the profile, root catalog entries left out of
  `tasks[]`, root starts refused as `config_refused` (set `execution.limits.root.memory_max`), one log line at the change.
  The unavailable-launcher incident does not fire, since the launcher works. Instead the heartbeat says why root is withheld (`profile.root_withheld`, capability `root_withheld/1`: `memory_cap_unknown`, `deny_root` or `root_dir_refused`) and the center raises `runner_root_withheld` while a root job targets this runner.
* `capture_script_output` keeps script output in the attempt log (same limit and redaction as catalog tasks). For runs
  that may last more than an hour the log keeps the first and the last half of the limit, with a
  `[… truncated …]` marker between them.

Then install the launcher:

```sh
webkit-runner setup --config /etc/webkit-runner/runner.json
systemctl restart webkit-runner
```

`setup` installs and enables `cronhub-task-launcher.socket` (and its service) when the file has catalog entries, opts in
to managed scripts or root, or sets `catalog_exec` to `"launcher"`, and disables and removes them when none of these is
present. Run it again after every change of those
settings. The units are shipped in `packaging/`.

### How tasks run

Every managed script and every root task runs in its own transient unit `cronhub-task-<attempt or event id>.service`,
started by `cronhub-task-launcher`, the only CronHub process that talks to systemd (the runner unit cannot reach the
bus). The launcher authenticates the runner (uid 0 in `webkit-runner.service`'s cgroup), re-reads `runner.json` and the
kill-switch files on every request, and builds every unit property from them: account uid and gid, `ReadWritePaths=`,
limits, `RuntimeMaxSec=` (the run limit plus 60 s), `OOMPolicy=continue` on systemd 243 or later, `Type=exec` on 240 or
later (`simple` on 239). A non-root task unit also hides the bus exactly as `webkit-runner.service` does (see
"Build and configure"): a non-root script cannot use `systemctl`, `busctl` or any other D-Bus or varlink client, and
sees "Failed to connect to bus" or "not been booted with systemd"; journal logging and user and host lookups keep
working, and the unit does not start on a host without `/run/dbus`. This is the trade-off already accepted for the
runner and its catalog tasks. A script that needs the bus must run as root; root task units keep the bus, and so
does a process that a root script starts as another user (`runuser -u`), which the runner can reach (T25). The unit's process is `webkit-runner task-exec`, which connects to the runner's exec socket
`/run/webkit-runner/exec.sock`, receives the script in a sealed memory file and the output pipe, drops to the account
and runs the interpreter on `/dev/fd/3`. The script's environment is only `PATH`, `LANG`, `HOME`, `CRONHUB_JOB_ID`,
`CRONHUB_EXECUTION_ID`, `CRONHUB_ATTEMPT_ID`, `CRONHUB_SCHEDULED_FOR` (those known for the run) and one
`CRONHUB_PARAM_<NAME>` per argument; arguments never reach argv.

Scripts are fetched from the center and checked against the SHA-256 of the claim or grant before they are cached in
`<state_dir>/scripts/` (root, 0600, at most 64 MiB, least recently used and 30-day-old entries evicted) and re-hashed
before every run; a mismatch is never run and the attempt is `policy_denied`. A Local job is held only after its script
is cached and verified.

Stopping a task (cancel, timeout, lease loss, kill switch) is a message on the exec socket; the launcher's stop is the
backup after 10 s. If the runner dies, the helper sees the socket close and kills the task; at the next start the runner
asks the launcher to stop every `cronhub-task-*` unit before it takes any script or root work, and later it also stops
any task unit that belongs to no running task.

### Launcher unavailable

When the launcher does not answer (socket missing, stopped, another schema version, a failed sweep), the runner
advertises `launcher: false`, stops offering `managed_script/1` and root, reports Local script and root ticks
`policy_denied` with reason `launcher_unavailable`, and checks again every 30 s. Catalog tasks are not affected while the
runner starts them itself; with the launcher model (`catalog_exec: "launcher"` or the Phase 2 switch, below) they are withheld too, and a running task can still be stopped through the exec socket. The center shows the incident `runner_launcher_unavailable`
while such a runner is the target of an active script revision, or, with the launcher model, of an active catalog revision. The launcher can be restarted or upgraded without a
drain: running task units are separate units held by the runner.

### Catalog tasks through the launcher (opt-in)

(From the Phase 3 release, `in_process` under systemd is refused for a runner with catalog entries; see "Phase 3".) By default
the runner starts catalog entries itself: it drops to the entry's uid and gid in its own process tree,
which is why `webkit-runner.service` holds `CAP_SETUID` and `CAP_SETGID` (`docs/architecture/runner-privilege.md`
explains why that has to end). A pilot machine can instead run every catalog entry in its own `cronhub-task-<id>`
unit, exactly as root entries and scripts run:

```json
"execution": { "catalog_exec": "launcher" },
"tasks": [
  { "id": "report.health", "version": "1.0.0", "policy_id": "report-readonly", "policy_version": "1.0.0",
    "executable": "/usr/local/libexec/cronhub/report-v1", "working_directory": "/var/lib/report-jobs",
    "uid": 1901, "gid": 1901, "timeout_seconds": 30, "read_write_paths": ["/var/lib/report-jobs/out"] }
]
```

* `catalog_exec` is `"in_process"` or `"launcher"`. The runner reads it at start. When it is not set, the runner picks
  by its capability set: `"in_process"` while it holds `CAP_SETUID` (the shipped unit), `"launcher"` without it (after
  the Phase 2 switch below). Neither `managed_scripts` nor `allow_root` is needed for non-root entries.
* Run `webkit-runner setup` after setting it: setup installs the launcher when `catalog_exec` is `"launcher"`, as it
  does for scripts and root. Restart the launcher after every package upgrade
  (`systemctl try-restart cronhub-task-launcher.service`): an older launcher process answers `unsupported_version` to the
  runner's probe in the new protocol, and the runner treats that as "launcher unavailable". If the launcher is replaced
  by an older one between a successful probe and a start (a downgrade in mid-run), that older launcher answers the start
  `malformed` (it does not know the `task` member) and the run is reported `failed`; the runner marks the launcher unavailable at once and rechecks
  it, and that probe gets `unsupported_version`. Lowering an entry's `timeout_seconds` needs a runner restart: until
  then its runs fail with `deadline`.
* Right after every runner start in this model, until the first probe in the new protocol has succeeded (normally a
  second or two), the runner withholds its catalog and the center may show `runner_launcher_unavailable` briefly.
* The runner asks the launcher with the catalog key only (task and policy id and version). The launcher looks the
  entry up in its own reading of `runner.json` and takes the uid, gid, root flag, writable paths and limits from it;
  the task helper in the unit reads the entry again before it drops its identity and runs the entry's executable,
  arguments and working directory with the fixed `PATH` and `LANG`. A runner that asks for anything else is refused,
  so a compromised runner can start configured entries only, as configured. On such a machine the launcher also refuses
  the older catalog start in which the runner names the executable (`config_refused`), root entries included. An
  in-process runner that is still draining when `catalog_exec` is switched on therefore gets its root catalog starts
  refused until it restarts, which the switch needs anyway.
* `runner.json` is read by the launcher and again by the task helper. Between the two reads it is root-owned and not
  attacker-controlled; the helper re-checks the entry's uid, gid and executable, not the directory and group checks the
  launcher made a moment earlier.
* **Writable paths.** A task unit has `ProtectSystem=strict`, a private `/tmp` and `ProtectHome=yes`, and a
  `ReadWritePaths=` override on `webkit-runner.service` does **not** reach it. Give each non-root entry that writes
  files its own `read_write_paths` (at most 16; the working directory is not writable unless listed). They are checked
  like an account's: no path under `/tmp`, `/var/tmp`, `/home`, `/root` or `/run/user`, none at, under or above a
  protected tree (see "Opt in"), and the same check where each path resolves at runner start and at every launch. A
  root entry may not have `read_write_paths` (a root unit writes everywhere). With `in_process` the member is accepted
  and has no effect (the runner logs a warning).
* An entry whose working directory is under `/tmp`, `/var/tmp` or a home directory cannot run in a unit and is
  disabled at start (`config_refused`), as is an entry whose uid or gid is that of a `webkit-runner` user or group, if
  one exists on the host (reserved for the runner), or whose groups are root-equivalent (as for accounts).
* **Limits.** Each run gets its own `MemoryMax=` and `TasksMax=` from `execution.limits` (`non_root` or `root`): 80 % of
  the host's RAM by default, swap allowed, 256 tasks non-root and 1024 root. Catalog runs no longer share the runner's
  cgroup, so `catalog-concurrency.conf` is not needed and its start-time check is skipped. Catalog revisions carry no
  per-job `memory_max` yet.
* **Root entries** (`uid: 0`) still need `allow_root` and a job id, and obey `deny-root` and `allow_root.job_ids`;
  `deny-scripts` touches no catalog entry. Non-root entries get the bus hiding of non-root scripts.
* Output capture, kill, timeout and `RuntimeMaxSec=` are those of scripts (head and tail kept for runs over an hour).
  Without the launcher (or with an old one) the runner withholds every catalog entry from the heartbeat, reports Local
  catalog ticks `policy_denied` with reason `launcher_unavailable`, and runs nothing in process.
* The heartbeat carries `catalog_launcher/1` while this model is selected, whether the launcher is up or not, and
  `task_launcher/1` while the launcher answers in the new protocol; a machine that did not opt in to scripts or root
  sends no profile member beyond `slots` and `max_run_seconds`.

**Rollback.** An older runner and an older launcher refuse a `runner.json` that has `catalog_exec` or any
`read_write_paths` in a catalog entry. Roll back in this order: drain; **remove those members from `runner.json`
first**; install the older binary; restart the launcher, then the runner. Move writable paths back into a
`ReadWritePaths=` override of `webkit-runner.service` if the entries still need them in process. If the package upgrade
stopped at a failed `setup`, the same applies: the old runner is still running, so revert `runner.json`, install the
older binary and restart as above. An older release's postinst does not run `setup`; the launcher units that `setup`
installed stay and are harmless.

### Phase 2 switch

`webkit-runner setup --catalog-launcher` moves a machine to the launcher model without a `runner.json` member
(`docs/architecture/runner-privilege.md` 3.1, 3.3). The post-install script runs it on every upgrade
(`--no-restart`, see "Drain and upgrade runbook") on the seven distributions on which the Q11 latency gate passed, and an
operator can run it by hand on any host.

1. It runs every check of `--check` and prints them. **If one fails it changes nothing** and exits non-zero: the
   runner keeps `CAP_SETUID CAP_SETGID CAP_KILL` and its catalog model.
2. It installs `/etc/systemd/system/webkit-runner.service.d/10-catalog-launcher.conf`, whose empty
   `CapabilityBoundingSet=` (and `AmbientCapabilities=`) takes every capability from the runner, and runs
   `systemctl daemon-reload`.
3. It reads the effective `CapabilityBoundingSet=` of `webkit-runner.service`. If it still holds `CAP_SETUID` (a drop-in
   sorted later adds it back) or cannot be read (a value that names no capability counts as holding it), it removes
   its drop-in again, reloads and fails.
4. It restarts the runner only through the drain probe of the post-install script: `drain --wait --timeout 0`, then
   `systemctl try-restart webkit-runner` when nothing is in flight. With attempts in flight it restarts nothing, keeps
   the drop-in (the runner gets it at its next start), prints the drain commands and exits 4. A stopped runner is not started. `--no-restart` stops after step 3 and leaves the restart to the caller.
   After a restart it reads the new main process's `CapEff`: it reports "restarted with the new capability set" only
   when that matches, and warns otherwise.

**Between the switch and the restart** (exit 4, or `--no-restart`) the old runner keeps running in process with its
capabilities, but the drop-in is already installed, so the launcher refuses that runner's root catalog starts (the
older start in which the runner names the executable) with `config_refused`: those attempts are reported `policy_denied` (a started Central attempt ends `failed`) until the
restart. Non-root catalog entries (in process) and scripts are unaffected. Drain and restart soon, or
pause the machine's root catalog jobs first.

It is idempotent: an identical drop-in is not rewritten, systemd is reloaded only when something changed or
`NeedDaemonReload` says so, and a running runner that already lacks `CAP_SETUID` is not restarted. Running it again
after exit 4 finishes the restart.

At start the runner resolves its catalog model in this order: `execution.catalog_exec` if set; otherwise `launcher`
when the process lacks `CAP_SETUID` in its effective set; otherwise `in_process`. It logs the result (`catalog model:
launcher (...)`). With `catalog_exec: "in_process"` and no `CAP_SETUID` it refuses to start with **exit status 8**,
which the unit lists in `RestartPreventExitStatus=` (a restart gets the same capability set); the message names the
cause and the way out (remove the member, or undo the switch; or, in the systemd 255 case below, remove `User=`/`Group=`
from the unit). Plain `webkit-runner setup` fails on the same combinations (the drop-in, or `User=` on the runner unit,
with `in_process` pinned), so the post-install script never restarts a runner into that refusal.

**A unit with `User=` on systemd 255** (see "systemd 255 note" below) starts the runner without `CAP_SETUID` in its
effective set, although the bounding set still holds it. In-process catalog execution cannot work then, so a runner
without `catalog_exec` selects the launcher model there too, but logs at every start: `WARNING: ... the unit sets User=
with NoNewPrivileges and a seccomp filter; systemd 255 drops CAP_SETUID; remove User=/Group= from webkit-runner.service
...; running the catalog through the launcher meanwhile`. The fix is the one in that note.

After the switch `catalog-concurrency.conf` is no longer needed. The launcher refuses the older catalog start in which
the runner names the executable (`config_refused`) on such a machine too: while the drop-in exists, or when the
requesting runner process lacks `CAP_SETUID` (or either cannot be checked), not only when `runner.json` sets
`catalog_exec: "launcher"`.

**Rollback** of the switch (in the Phase 3 release, `--undo` is **refused** for a runner with catalog entries outside a
container unless it is run with `--no-restart` or `runner.json` pins `"launcher"`: its restart would run `in_process`, which that
release refuses with exit status 8; use the downgrade order below): `webkit-runner setup --catalog-launcher --undo` removes the drop-in, reloads systemd and
restarts the runner through the same drain probe (idempotent; it runs no check, so it works whatever state the machine
is in). It warns when another drop-in still empties the bounding set, and when `runner.json` sets `catalog_exec:
"launcher"` (the runner then keeps the launcher model). For a downgrade to a release before the switch, the order is
(`docs/architecture/runner-privilege.md` 3.3, "Rollback"):

1. drain: `webkit-runner drain --wait --config /etc/webkit-runner/runner.json`;
2. revert `runner.json` to members the older release knows (remove `catalog_exec` and every entry's
   `read_write_paths`), when Phase 1 members were added;
3. `webkit-runner setup --catalog-launcher --undo --no-restart` (with the binary that is still installed);
4. remove `/etc/systemd/system/webkit-runner.service.d/05-record-container.conf` and run `systemctl daemon-reload` (the Phase 3
   release's container-marker drop-in; an older binary fails on its unknown `--record-container` flag, which only adds journal
   noise because of the `-` prefix, but the file should not outlive the release; `/etc/webkit-runner/container` is harmless and can go too);
5. install the older binary;
6. `systemctl try-restart cronhub-task-launcher.service`, then `systemctl start webkit-runner`.

Without a downgrade, `--undo` restores the capabilities, but **it does not persist**: the next package upgrade runs the
flip again unless `"execution": { "catalog_exec": "in_process" }` is pinned in `runner.json`. A pin needs a release that knows
`execution.catalog_exec` (Phase 1, the release with `launcher/2`; the configuration decoder rejects unknown fields, so an
older runner and launcher refuse a `runner.json` with the pin). On a host that still runs an older release, add the pin immediately before installing the new package, or upgrade first, then run `--undo` and add the pin. Writable paths that entries need in process go back into a
`ReadWritePaths=` override of `webkit-runner.service`.

### Phase 3: the runner as the user `webkit-runner`

`webkit-runner setup --runner-user` runs the runner as the unprivileged system user `webkit-runner` with no capability
(`docs/architecture/runner-privilege.md` 2.3, 3.5). It is opt-in by hand on a build before the Phase 3 release; **the
Phase 3 release (sub-PR 3D) runs it from `postinst`** (see "Upgrade to Phase 3" below). That release is not cut yet
(the owner dropped the OQ2 gate on 2026-12-25; no release until the owner says so).

#### Upgrade to Phase 3 (the release with the `postinst` step)

1. **Server before runners.** Deploy and approve the server (plugin) release first, then upgrade runners.
2. Every runner must already be on Phase 2 (drop-in `10-catalog-launcher.conf`; `catalog_launcher/1` in the fleet view). A
   host with catalog entries that is still `in_process` (a Phase 1 host, a pin in `runner.json`, an unlisted distribution) makes plain `setup`
   exit 9 (after installing the launcher units): the package then tries the Phase 2 flip, and if that does not switch the host it
   prints why and stops before any restart, so the old runner keeps running. Fix it first: remove `catalog_exec` or set
   `"launcher"` and run `webkit-runner setup --catalog-launcher` (the launcher units are already installed; see "A host that would run the in-process model"). A runner that keeps `in_process` under systemd refuses to
   start with exit status 8 (it is in `RestartPreventExitStatus=`). Only containers keep `in_process`: the image and system containers (as `setup` detects them: `/run/systemd/container`, `/.dockerenv`, PID 1's environment; owner decision 2026-12-25).
   A runner without catalog entries is not affected. Container detection: plain `setup` records the verdict in
   `/etc/webkit-runner/container` (root-owned, 0644; the container type and the `/etc/machine-id`; removed on a host that is not a
   container) and installs the drop-in `webkit-runner.service.d/05-record-container.conf`, whose `ExecStartPre=-+... setup
   --record-container` refreshes that file as root at every runner start. So a cloned or re-templated container needs no manual step
   (a failing refresh never blocks the start; a stale marker of another machine is ignored). The runner trusts only that file (and
   `/.dockerenv` for the image). `postinst` decides "container" from the same marker that `setup` has just written
   (not from `systemd-detect-virt`), so the package, `setup` and the runner always agree.
3. Install the package. After the Phase 2 flip, `postinst` creates the group and user `webkit-runner` if missing (system
   uid, no login shell, no home, no other group; an existing account of that name is adopted only if `setup --runner-user`
   finds it a plain locked system account) and runs `webkit-runner setup --runner-user --no-restart`, then restarts
   the runner once through the drain probe. It does this in a run of its own: a host whose Phase 2 drop-in this run has just
   installed gets Phase 3 at the next upgrade. It prints "runner-user flip skipped" with the reason when the Phase 2 drop-in is
   absent or fresh, or when the host is on no lab distribution, has systemd older than 239, is a container (the marker), has
   no catalog entries and pins `in_process`, or **the operator rolled Phase 3 back** (the marker
   `/etc/webkit-runner/runner-user.disabled`, below); the host then stays on Phase 2. A host that would stay `in_process` with catalog
   entries (setup's exit 9, then no Phase 2 flip) stops the install after step 3: `postinst` exits 1 before any restart and
   nothing is restarted. If creating the user fails, the message names the tool and its exit status (`useradd failed with exit status N`). A failed flip does not fail the install ("runner-user flip did not happen"); fix the cause, check
   with `webkit-runner setup --runner-user --check`, and run the flip by hand. Because `postinst` restarts the runner itself
   (`--no-restart`), it also does what `setup`'s own post-restart check would do: it verifies the running process (uid
   of `webkit-runner`, `CapEff` 0, no supplementary group) and, if that fails, stops the runner and exits 1.
   **Fresh host (exception to "one phase per release").** The one-line installer (`runner-oneline-install.md` 6.1) writes
   `/etc/webkit-runner/fresh-install` (root, 0644, the contents of `/etc/machine-id`) only on a host with no earlier install.
   `postinst` honours it once and then goes straight to Phase 3 in the same run. It refuses the marker, with a message
   ("the fresh-host marker ... is ignored"), and falls back to one phase per release, when the marker is a link or not a root-owned
   file that only root can write, when its machine id is not this machine's, when a credential or an `attempts/` directory exists
   in the state directory, or when the unit is enabled or running. It deletes the marker on every run. The container skip,
   `runner-user.disabled` and every other check still apply. The unit is not running on such a host, so there is no restart and no
   process check in `postinst`; the first start, after enrollment, is a Phase 3 start, and `install.sh` checks the process after it (uid, `CapEff`, `Groups`). A failed `postinst` run also consumes
   the marker, so a later `dpkg --configure -a` takes one phase per release; finish by hand with
   `webkit-runner setup --runner-user --config /etc/webkit-runner/runner.json` (after `setup --catalog-launcher` if the Phase 2
   drop-in is missing). A masked unit is not fresh either.
4. With attempts in flight the drop-in is installed and the runner is not restarted; drain and restart it as in the
   Phase 2 notes. Verify the result with the pilot runbook row P13.
5. **Rollback:** `webkit-runner setup --runner-user --undo` (drains, `migrate-state --to-root`, removes the drop-in, the
   tmpfiles file, the launcher's group drop-in and the socket variant, starts the runner as root). The user is left in place.
   **The rollback sticks:** `--undo` leaves the marker `/etc/webkit-runner/runner-user.disabled` (root-owned, 0644), and
   `postinst` skips the Phase 3 flip while it exists ("the operator rolled Phase 3 back"), so a package upgrade does not switch
   the host back. An explicit `webkit-runner setup --runner-user` (not `--check`) removes the marker and switches the host again;
   `--check` only mentions it. postinst reads the marker like the container marker (a regular file, no link, owned by root, not writable by others); anything else at that
   path is reported ("IGNORED") and does not hold Phase 3 back. To go back below Phase 3
   also run `webkit-runner setup --catalog-launcher --undo` afterwards (it is refused while the Phase 3 drop-in exists), then
   follow the Phase 2 rollback. For a downgrade also remove `/etc/systemd/system/webkit-runner.service.d/05-record-container.conf`
   and run `systemctl daemon-reload` (`--undo` leaves it: it belongs to plain `setup`, not to the Phase 3 switch).

Prerequisites: the Phase 2 switch is done (the launcher model is required), and you created the user yourself (setup never
creates it): `useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin webkit-runner`.
Never add it to another group (`docker`, `libvirt`, `lxd`, `adm`, `sudo`, `systemd-journal`...).

**`/proc` and `hidepid`.** The runner identifies the task helpers through `/proc/<pid>`, and the launcher identifies the runner
the same way. Under Phase 3 the supported way to run with `hidepid` is the **`gid=` exemption**: mount `/proc` with
`hidepid=2,gid=<the webkit-runner group id>`. The runner is in that group (its primary group), and `setup --runner-user` installs
the launcher drop-in `cronhub-task-launcher.service.d/20-runner-group.conf` (`SupplementaryGroups=webkit-runner`, removed by
`--undo`), so the launcher is in it too; without that the launcher could not read `/proc/<runner pid>/cgroup` and would refuse every
connection with `peer_refused` (the Phase 3 VM lab, F1). The drop-in is not in the base unit because the group does not exist before
Phase 3. A runner whose `/proc` is mounted with `hidepid` and **no** exemption for its group fails clearly: it logs `proc_hidepid: ...`,
stays up (heartbeat and incident visible) with the catalog and scripts withheld, and `setup --runner-user --check` fails
(`[FAIL] /proc`). What counts is the `/proc` **the units see**, not the operator's shell: `ProtectKernelTunables=yes` and
`ProtectControlGroups=yes` give both units a procfs of their own without the host's `hidepid=` on systemd 247 and later with
kernel 5.8 and later (seen on Rocky 9 and Ubuntu 22.04: plain `hidepid=2` on the host does not reach them), while on a kernel
older than 5.8 (seen on Rocky 8, kernel 4.18, and Ubuntu 20.04 with its GA kernel 5.4; an HWE kernel is newer) they see the host's
mount and need `gid=`. The host's view is PID 1's mount table (`/proc/1/mountinfo`, the namespace units start from; the shell's
only when it cannot be read). The check reads
`/proc/$(systemctl show -p MainPID --value webkit-runner)/mountinfo` while the runner runs its binary (not the systemd helper
of the first moments after a start, whose `/proc` is not yet the unit's), with the runner's group whatever the running process
is, and the launcher's the same way (with root and the `webkit-runner` group) while it runs. A hidden reading fails. A
not-hidden reading decides alone only when the host's `/proc` has no `hidepid` and the unit sets no `ProtectProc=` or
`ProcSubset=`; otherwise the probe with the unit's current settings must pass too (a drop-in such as `ProtectKernelTunables=no`
added after the start with only `daemon-reload` shows in the process only at the restart of the switch). When the runner does
not run and the host sees `hidepid`, the probe alone decides: `systemd-run --wait --pipe --collect
--uid=webkit-runner --gid=webkit-runner -p ...` with the runner unit's effective `ProtectKernelTunables=`,
`ProtectControlGroups=`, `ProtectProc=`, `ProcSubset=` and `MountAPIVFS=`, running `<the unit's binary> probe-proc`, which must
read `/proc/1/status` and `/proc/1/cgroup`. A probe that cannot run fails the check (fix it and run the check again, or use
`gid=`). Without systemd the host's mount table decides, as before. The line says which view it measured. If the launcher still refuses the runner, the runner logs `launcher_peer_refused: ...` once per streak, with this
hint; the launcher's journal has the detail. Apply a `gid=` change with `systemctl restart cronhub-task-launcher.service webkit-runner.service`.

    webkit-runner setup --runner-user --check      # report only: PASS or FAIL per check, nothing changed
    webkit-runner setup --runner-user [--no-restart]

1. **Checks (all run, nothing is written if one fails):** the user exists, is not uid 0, has a group of its own and no
   privileged group; the Phase 2 drop-in is installed and in effect; the launcher units match; `runner.json` does not pin
   `in_process`; no `ReadWritePaths=` override besides the `-/run/webkit-runner` that the Phase 3 drop-in sets; no catalog
   entry or account uses the reserved identity; the state directory is the runner's with nothing foreign in it, checked by a
   descriptor walk that never follows or opens what the runner planted (or the default directory while the effective
   `StateDirectory=` is `webkit-runner`, which systemd then hands over at the next start; any other root-owned directory needs
   `migrate-state --to-user` first); `/proc` is not hidden in the runner's and the launcher's namespace (see "`/proc` and `hidepid`"); and a **probe run as the runner user** can read `runner.json`, the CA file and every catalog
   executable (a read as root would pass on files the runner cannot open). The executable check **stats** the file (found, root-owned,
   protected, executable, in a trusted directory); it does not open it. A root-only executable (`0711`, `0700`) therefore passes,
   but the runner user cannot read it to compute its catalog digest (D3): such an entry runs normally and is advertised **without a digest**.
   See "Known limits of Phase 3".
2. It installs `/etc/tmpfiles.d/webkit-runner.conf`, runs `systemd-tmpfiles --create` and verifies that
   `/run/webkit-runner` is `2750`, owned by `webkit-runner`, group `root`.
3. It installs the runner-group variant of the launcher socket (`SocketGroup=webkit-runner`, `SocketMode=0660`) and
   restarts the socket, before the runner changes, so a draining root runner keeps its launcher. It also installs the launcher drop-in
   `cronhub-task-launcher.service.d/20-runner-group.conf` (`SupplementaryGroups=webkit-runner`, see "`/proc` and `hidepid`") and
   restarts the launcher if it runs (it holds no run).
4. It installs `webkit-runner.service.d/20-runner-user.conf` (`User=`, `Group=`, empty `CapabilityBoundingSet=` and
   `AmbientCapabilities=`, a reset `RuntimeDirectory=`, `ReadWritePaths=-/run/webkit-runner`; no `ProtectProc=`), reloads
   systemd and verifies the effective unit (User, Group, empty bounding set, `RuntimeDirectory=` and `SupplementaryGroups=`,
   the runtime directory in `ReadWritePaths=`). If anything in steps 2 to 4 fails, everything this run wrote is taken back (the
   drop-in, the socket variant with a socket restart, the tmpfiles file, and the owner and mode of `/run/webkit-runner`).
5. It restarts the runner only through the drain probe (exit 4 with attempts in flight), then
   reads the new main process: it succeeds only for the runner's uid with an empty `CapEff` and no supplementary group
   other than the runner's own primary group (`Groups:` is empty, or only the `webkit-runner` gid, which `initgroups` adds; any other
   group, also from NSS, fails), and **exits non-zero otherwise**. The launcher's added group is the launcher's: the runner's own
   unit still has an empty `SupplementaryGroups=`. It removes the marker `runner-user.disabled` once the drop-in is installed.
   `--no-restart` stops after step 4.
   Plain `webkit-runner setup` keeps the runner-group socket while the drop-in exists, so an upgrade does not revert it.

It is idempotent. systemd 255's `User=` with `NoNewPrivileges=yes` and seccomp drops `CAP_SETUID`; that does not matter
here because the runner holds no capability at all.

`webkit-runner migrate-state --to-user|--to-root [--config PATH]` hands the state directory to the runner user or back to
root. It is the only root process that writes into a tree the runner owns, so it refuses unless the runner unit is
inactive, no process of the runner's uid (or, when the user is gone, of the directory owner) exists and `runner.lock` is free (it then holds the lock for the whole run); the top directory must be 0700 and owned by root or the runner; it walks with `openat(O_NOFOLLOW)` and refuses
symlinks, FIFOs, sockets, devices, hard-linked files, setuid or setgid files and entries on another filesystem (nothing is changed when it refuses). Group- or other-writable entries and POSIX ACLs
(`system.posix_acl_access`, `system.posix_acl_default`) are **repaired, not refused**: the check pass records them and the second pass, under the held lock with no live runner-uid process, locks each directory down (owner, `fchmod` to 0700/0600, ACLs removed through `/proc/self/fd/N`) before it lists it. So the operator never has to run `chmod -R go-w` or `setfacl -bR` over a tree the runner owns. Every repair is printed (`repaired PATH: chmod 0666 -> 0600 ...`, `repaired PATH: removed the POSIX ACL (...)`) and counted in the summary line. `setup --runner-user` and `--check` run while the runner may be running, so their state-directory check still **refuses** such entries and says: stop the runner, then run `migrate-state --to-user`. It
sets directories to 0700 and files to 0600, prints each change, and is idempotent. It also serves the default directory, as a
repair tool.

**Rollback:** `webkit-runner setup --runner-user --undo` drains, stops the runner, runs `migrate-state --to-root`, writes the marker
`/etc/webkit-runner/runner-user.disabled` (so that a package upgrade does not switch the host back), removes the
drop-in, the launcher's group drop-in, the tmpfiles file and the socket variant (the root-only 0600 socket is written back), reloads and starts the runner
as root. With attempts in flight it changes nothing and exits 4. With `--no-restart` a running runner is left alone, and so is the group socket (a restart with the root-only text would cut it off): stop the runner, run `migrate-state --to-root`, run `webkit-runner setup` (it also removes the launcher's group drop-in) and restart the socket, start the runner. `setup --catalog-launcher --undo` is **refused** while the Phase 3 drop-in exists
(a non-root runner cannot be in process): undo Phase 3 first.

#### Known limits of Phase 3

* **Re-running the script.** `apt --reinstall webkit-runner` or `dpkg --configure -a` runs `postinst` again in the same release. A host
  that already has the Phase 2 drop-in (from an earlier run, or from the run that failed half way) then gets Phase 3 **in that run**: the
  "one phase per release" rule only holds for the run that installs the Phase 2 drop-in. Put the marker `runner-user.disabled` in
  place (or pin `catalog_exec` `"in_process"` before the Phase 2 release) to stop it.
* **Catalog digests (D3) for root-only executables.** The runner user computes the digest by reading the executable. An executable
  that only root can read (mode `0711` or `0700`) runs, but has **no digest** under Phase 3, so the server's `root_new_digest` and
  digest-change signals do not cover it; the Phase 3 check does not flag this (it stats the file). Make the executable world-readable
  (`0755`, root-owned, not writable by others) to keep the digest.
* **Root working directories under a root-only parent.** A custom `allow_root.working_dir`, or the `working_dir` of a root catalog
  entry, whose parent directory is `0700` and root-only cannot be checked by the runner user: the host checks of the runner report a
  false `root_dir_refused` (scripts) or `config_refused` (entries) under Phase 3, although the launcher (root) could use the directory.
  `setup --runner-user --check` does not look at these paths. Keep those directories below world-searchable parents (`0755`), or stay on
  Phase 2 for that host.

### Kill switch

Create `/etc/webkit-runner/deny-scripts` or `/etc/webkit-runner/deny-root` (any content, owner or mode; a file that
cannot be checked counts as present). Within two seconds, without the network: running scripts (or root tasks) are
killed and reported `failed` with reason `kill_switch`, nothing matching starts (`policy_denied`, reason
`kill_switch`), the heartbeat reports `managed_scripts: false` or `root: false`, and the launcher refuses such starts
too. Remove the file to switch back. Removing `allow_root` from `runner.json` needs a runner restart (the launcher sees
it at once).

The kill switch stops new work and kills running units; it does not contain a root script that is already running. In
the up to two seconds before the kill, such a script has full root and can leave persistence (a unit, a cron entry, a
changed binary) that the switch cannot undo. Use `allow_root.job_ids` and the approval flow to keep untrusted root
scripts from starting.

A script can signal its own helper (they run as the same account after the helper's drop). That only ends its own
attempt as `failed`, `killed` or `unknown`; it can never report a success it did not have.

### Hosts

systemd 239 or later. Proven in containers on Ubuntu 20.04/22.04/24.04, Debian 11/12 and Rocky 8/9 with cgroup v2
(`docs/lab/r3r4-lab-2026-12-24.md`); cgroup v1 or hybrid hosts (Rocky 8 default, Ubuntu 20.04 default) and SELinux
enforcing still need a VM proof. A host without systemd (containers) runs catalog tasks only.

### systemd 255 note (Ubuntu 24.04)

The shipped units must not set `User=` or `Group=` (`webkit-runner.service`, `cronhub-task-launcher.service`). On systemd 255
(Ubuntu 24.04), `User=`, even `User=root`, together with `NoNewPrivileges=yes` and any seccomp-based setting drops `CAP_SETUID`
from the runner's permitted set, and the catalog uid drop fails with `setresuid failed: Operation not permitted`. A system
service runs as root without it. If you keep your own copy of the unit or a drop-in, do not add `User=`. Check the running
runner (bit 7, `CAP_SETUID`, must be set; `...e0` with the shipped bounding set):

```sh
grep CapPrm /proc/$(systemctl show -p MainPID --value webkit-runner)/status
```

On a host the Phase 2 flip switched (the drop-in `10-catalog-launcher.conf` exists) `CapPrm` and `CapEff` are 0 by design: the check above applies to hosts that stay on `in_process`; for flipped hosts see the pilot runbook check P11.

A host with the old units: the runner unit is the one that matters, and no post-install step replaces it (it is installed by hand or by your configuration-management tool under `/etc/systemd/system/`). Replace `/etc/systemd/system/webkit-runner.service` with this release's copy, run `systemctl daemon-reload`, then restart the runner through a drain (Drain and upgrade runbook). The launcher units are rewritten by `webkit-runner setup --config /etc/webkit-runner/runner.json`, which the package's post-install script runs; `webkit-runner setup --catalog-launcher --check` reports a launcher unit that differs from this release. Then check `CapPrm` as above. Plain `setup` also warns when the runner unit sets `User=`.

### Known limits on cgroup v1 and older kernels

* **Memory limit and swap.** Swap is allowed by default on every host (owner decision 2026-12-24): a task over its
  `MemoryMax=` is pushed to swap before it is killed, so the limit bounds resident memory. On cgroup v1 and hybrid hosts
  (Rocky 8, Ubuntu 20.04) `MemoryLimit=` is set next to it and never limited swap anyway (VM lab 2026-12-24: a 300 MiB
  allocation under a 64M limit survived with swap on); the launcher does not write `memory.memsw.limit_in_bytes`. To
  make a limit hard on a host, disable swap (`swapoff -a`, and remove it from `/etc/fstab`) or set a lower cap; the runner does not report this to the center (the heartbeat's capabilities and profile are
  validated by the server, so a new field would be an API change).
* **PID reuse on kernels without `SO_PEERPIDFD`** (before Linux 6.5: every supported host except Ubuntu 24.04, that is
  RHEL, Rocky and Alma 8 and 9, Ubuntu 20.04 and 22.04, Debian 11 and 12). The peer's cgroup is read twice instead of
  through a pidfd, which leaves a residual window; see T26 in `docs/architecture/managed-scripts.md`. A kernel 6.5 or
  later closes it.
* **Status recheck on those kernels.** The task helper stays up for a moment after its final status so the runner's
  second cgroup read sees it in its unit. This is covered by unit tests only; it has not been re-verified on a real
  4.18 kernel (VM re-verification pending).
