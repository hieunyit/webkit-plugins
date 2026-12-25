# CronHub catalog tasks through the launcher: functional and latency lab, 2026-12-25

Phase 1 of `docs/architecture/runner-privilege.md` (sub-PR 1: `launcher/2`, helper pinning, `execution.catalog_exec`) run
end to end with the **product** `webkit-runner` binary (runner, launcher, `task-exec` helper) in all seven container
distros, in both models, with the shipped `webkit-runner.service` and the units `webkit-runner setup` installs. Base:
`origin/master` 9b57844 (includes PR #47 `launcher/2` and #39 memory policy). Defensive, functional lab only: no exploit
code was written or run.

Harness: `plugins/cronhub/lab/catalog/` (`run.sh`, `proofs.sh`, `latency.py`, `trim-evidence.py`, `fixtures/`), on top of
`lab/r3r4` (`fakecenter.py`, `labctl.py`, extended minimally: timestamps in the center logs, the heartbeat's `tasks`,
a Local catalog grant and a wait-since command). The runner talks mTLS to the stand-in center inside the container, as in
`r3r4-lab-2026-12-24.md`. Evidence: `docs/lab/results/catalog-launcher-2026-12-25/<distro>/` (trimmed, about 660 KB in all;
`proofs.jsonl` and `proofs.log` are the verdicts, `latency.csv` has every start).

Containers and images were `cronhub-p1lab-<distro>` and are removed. Flags as `r3r4`: `--cgroupns=private`, tmpfs on
`/run`, `/run/lock`, `/tmp`, `CAP_SYS_ADMIN` and `CAP_WAKE_ALARM`, seccomp and AppArmor unconfined, writable cgroups. Host:
kernel 6.8.0-85, cgroup v2, 16 CPUs, **shared with other loads** (1-minute load average 0.6 to 10.6 during the runs, see
`env.txt` per distro).

## Result

All 12 proof groups pass on all 7 distros, **no product bug found**, and **Q11 passes on every distro** with a wide margin
(p95 added start latency 0.35 to 0.60 s against the 1 s gate, 0 failed starts in 200 per mode).

| Distro | systemd | Outcomes | Log parity | Cancel | Write paths | Root | T21 | L8 | Bus | Adv up | Adv stop | Old launcher | Q11 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Ubuntu 20.04 | 245 | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| Ubuntu 22.04 | 249 | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| Ubuntu 24.04 | 255 | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS (see baseline note) |
| Debian 11 | 247 | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| Debian 12 | 252 | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| Rocky 8 | 239 | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| Rocky 9 | 252 | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS | PASS |

Columns are the proof ids: Outcomes `C01`, Log parity `C02`, Cancel `C03`, Write paths `C04`, Root `C05`, T21 `C06`, L8
`L8-...`, Bus `C07`, Adv up `A1`, Adv stop `A2 A3 A4`, Old launcher `A5 A6`, Q11 `Q11-latency`. Where a proof exists once
per model (`C01`, `C03`, `C04`, `C05`, `C07`) both models passed.

## What was proved, and how

The catalog has 11 entries in `runner.json` (one executable, `lab/catalog/fixtures/parity`, with one behaviour per
argument): non-root entries run as uid of `labuser` with `read_write_paths: ["/srv/labrw"]`, two entries are uid 0 under
`allow_root` with the lab job id. The same file is used in both models; only `execution.catalog_exec` differs. In
`in_process` the same directory is made writable for the runner unit by a `ReadWritePaths=` drop-in, which is how an
in-process machine does it today.

### 1. Parity (`in_process` against `launcher`, same entry)

| Check | Result (all 7 distros, both models) |
|---|---|
| succeeded, failed (exit 3), signal (SIGKILL of itself) | `succeeded`/0, `failed`/3, `failed` in both models |
| timed_out (`timeout_seconds: 5`, `sleep`) | `timed_out` after 5.8 to 6.4 s (launcher) and 5.8 to 6.1 s (in process) |
| stdout/stderr capture | `ok`, `fail`, `sig`, `big`, `write`: status, exit code, log and truncation flag **byte-identical** between the models. Both capture stdout and stderr in one stream and sequence; the fixed environment (`PATH`, `LANG`, `PWD`) is the same |
| head of a long output | `big` (2000 lines, `log_limit_bytes` 4096): `log_truncated: true`, 4037 bytes, begins `line-0-`, same in both models |
| kill on cancel | `cancelled`; the task and its child are gone; no `cronhub-task-*` unit left. Time from cancel to result: launcher 0.6 to 4.1 s, in process 0.1 to 3.2 s (the runner's check interval dominates both; no systematic difference) |
| escaped descendant (`setsid sleep` started by the task) | **killed** at the end of the unit in the launcher model; **survives** in `in_process` (the runner cgroup keeps it, as ADR 2.1 predicts). A parity difference in the intended direction; the lab removed the survivor |
| non-root entry with `read_write_paths` | writes `/srv/labrw`; `/srv/labother` (mode 0777), `/etc` and its own working directory are read-only (`ProtectSystem=strict`). The host sees the probe file only in `/srv/labrw` |
| root entry with `allow_root` | uid 0, writable `/etc`, `CapEff` full; with `deny-root` the claim is `policy_denied`/`kill_switch`. In `in_process` a root entry already used `launcher/1`, so this is parity of a path that does not change |
| T21 (launcher model only) | A `launcher/1` `kind: catalog` start sent from the runner's own unit identity gets `config_refused`; `launcher/2` for an unknown key gets `unknown_task`; `features` answers `{"v":2,"ok":true,"features":["memory_max"]}`. Journal lines of the launcher confirm. The request came from a temporary drop-in of `webkit-runner.service` that ran a small socket client as the unit's ExecStart (the launcher serves only that cgroup); the drop-in is removed afterwards |

Not a difference but worth knowing: head only is kept for runs under an hour in both models (ADR: head and tail for runs
over 3 600 s). The tail path (runs above an hour) is **not** exercised here, see "Not covered".

### 2. L8: the helper reads `runner.json` inside a real non-root unit

`l8-task-unit.txt` per distro, taken while a `c.sleep` run is active: the task unit's `ExecStart` is `webkit-runner
task-exec --attempt <uuid> --uid <labuser> --gid <labuser> --config /etc/webkit-runner/runner.json --task-id c.sleep
--task-version 1 --policy-id lab-policy --policy-version 1`, the unit has `ProtectSystem=strict`, `NoNewPrivileges=yes`,
`CapabilityBoundingSet=cap_setgid cap_setuid cap_wake_alarm` (no `CAP_DAC_OVERRIDE`, no `CAP_DAC_READ_SEARCH`) and
`ReadWritePaths=/srv/labrw`; the task process then runs as the entry's uid with `CapEff 0` and `NoNewPrivs 1`. A run with
`runner.json` at **mode 0600 root:root** still succeeds (`ok-runnerjson-0600.json`). The helper therefore reads the file
and pins the entry (the run would be refused otherwise; the log shows the entry's executable and arguments ran), without
`CAP_DAC_OVERRIDE`. Passes on all 7. The check covers a root-owned file read by uid 0; a `runner.json` owned by
another user is not a supported layout.

### 3. Advertisement (fake center's view, `heartbeat-changes.jsonl`)

| Step | Observed (identical on all 7) |
|---|---|
| Launcher up | `catalog_launcher/1` and `task_launcher/1`, 11 catalog keys, profile `launcher: true`; no `managed_scripts`, no accounts or interpreters (the machine opted in to root only) |
| Launcher (socket and service) stopped | within 28.9 to 29.4 s (the 30 s recheck): `task_launcher/1` dropped, `catalog_launcher/1` kept, `tasks: []`, profile `launcher: false` |
| Local tick while stopped | next tick reported `policy_denied`, reason `launcher_unavailable` (`local-reports.jsonl`) |
| Launcher back | heartbeat shows `task_launcher/1` and the 11 keys again; the next Local tick is `succeeded` |
| Launcher binary replaced by the pre-#47 build (96a6df1) under the running runner, service restarted | the old launcher answers `features` with `unsupported_version` (launcher journal: `op=features ... outcome=unsupported_version`); runner logs "the task launcher does not answer launcher/2 (an older launcher process?)", treats it as unavailable, withholds the keys, drops `task_launcher/1`; Local tick `policy_denied`/`launcher_unavailable`. Restoring the shipped binary and restarting the launcher recovers |

The downgrade test swaps the binary while `runner.json` already holds `catalog_exec`; the old launcher still answered
`unsupported_version`, as the README says. The documented rollback (remove the Phase 1 members from
`runner.json` first) was not needed and not tested here.

### 4. Q11 latency: 200 catalog starts per distro per model

**Marker.** Start mark: the instant the fake center answers the claim (`claims.jsonl`, `time.time()` in the center
process). End mark: the instant the task process reads the clock as its first command (`date +%s.%N`, printed as the first
line of the output and read back from the reported log). Both are `CLOCK_REALTIME` of the same host, so no skew. The
start covers everything the runner does after a claim: `/start` round trip to the center, the lease and ceiling checks,
and, in the launcher model, the `launcher/2` start, the transient unit, the helper's connect to the exec socket, the
uid drop and the exec. The claim polling interval (`poll_seconds` 1) is **outside** the measured interval. `latency.csv`
also has the secondary mark, the result report, for the claim-to-result time.

**Design.** 8 blocks of 50 starts in the order launcher, in_process, launcher, in_process, in_process, launcher, launcher,
in_process (so drifting host load hits both models), 400 starts per distro, one at a time (`central_slots` 1), each
block enqueued in advance. A warm-up start follows every runner restart and is not counted. A
start counts as failed unless its result is `succeeded` and its marker was read. "Added" is the launcher percentile minus
the in_process percentile of the same distro: a difference of two percentiles, not a percentile of per-start differences
(starts are not paired).

| Distro | starts IP/L | failed IP/L | start p50 IP / L (ms) | start p95 IP / L (ms) | max IP / L (ms) | **added p50** | **added p95** | max-minus-max (not a percentile; indicative only) | claim-to-result p95 L (ms) | **Q11** |
|---|---|---|---|---|---|---|---|---|---|---|
| Ubuntu 20.04 | 200/200 | 0/0 | 56 / 377 | 93 / 440 | 114 / 470 | +320 | **+347** | +356 | 642 | **PASS** |
| Ubuntu 22.04 | 200/200 | 0/0 | 56 / 627 | 96 / 693 | 120 / 744 | +571 | **+597** | +624 | 867 | **PASS** |
| Ubuntu 24.04 | 200/200 | 0/0 | 55 / 456 | 95 / 506 | 103 / 566 | +400 | **+411** | +463 | 736 | **PASS** (baseline note) |
| Debian 11 | 200/200 | 0/0 | 54 / 440 | 94 / 488 | 98 / 525 | +385 | **+394** | +427 | 679 | **PASS** |
| Debian 12 | 200/200 | 0/0 | 55 / 478 | 95 / 525 | 99 / 596 | +424 | **+430** | +497 | 724 | **PASS** |
| Rocky 8 | 200/200 | 0/0 | 68 / 407 | 102 / 480 | 117 / 568 | +339 | **+378** | +451 | 694 | **PASS** |
| Rocky 9 | 200/200 | 0/0 | 65 / 498 | 103 / 567 | 111 / 598 | +433 | **+464** | +487 | 729 | **PASS** |

Gate: p95 added at most 1000 ms and 0 failed of 200. Largest p95 added: 597 ms (Ubuntu 22.04); the launcher's own start
p95 is at most 693 ms and its worst single start 744 ms, so even the raw launcher number (not the difference) is under 1 s.
The launcher start costs roughly 320 to 570 ms more than a fork and exec (about 55 ms), spread tight (max minus p50 under
200 ms). The cost is per start, not a per-distro tail: no start of the 1400 launcher starts failed or exceeded 744 ms.

**Limits of this number.** One start at a time (concurrency 1): the launcher serves 128 requests at once and the ADR's
CH14-style concurrent load is a separate test. A shared host, a container, a tiny task and no journald pressure: a
pilot host with a real journal and heavier units will be slower in absolute terms. A busy PID 1 or system bus (`StartTransientUnit` during a
`daemon-reload`, a host with many units) is the likely source of real-host tail latency, and is not represented here.
Treat the margin (0.4 to 0.65 s) as the useful figure, and re-measure in the VM lab.

**Baseline note (Ubuntu 24.04): cause UNEXPLAINED.** In the 24.04 container the shipped runner unit could not do its
in-process `setuid()` (the runner's non-root catalog start failed with an empty log; `setuid` returned EPERM). A bare
`systemd-run -p User=root -p NoNewPrivileges=yes -p SystemCallArchitectures=native` with a Python `os.setuid` reproduced it,
and `/proc/self/status` there showed `CAP_SETUID` missing from `CapPrm`/`CapEff` although present in `CapBnd`. The earlier
`runner-dbus-deny-2026-12-24.md` saw the same on Ubuntu 24.04 (`setpriv: setresuid failed: Operation not permitted`) and called
it a container artefact; it is only seen on systemd 255 (systemd-executor). This lab did **not** establish the cause, and
the simple explanation "NoNewPrivileges plus seccomp drops CAP_SETUID" is contradicted by this lab's own evidence: in
`l8-task-unit.txt` a launcher task unit on the same 24.04 container has `NoNewPrivileges=yes`, a seccomp filter and
`cap_setuid` in its bounding set, and its helper did drop to the entry's uid. On a real Ubuntu 24.04 host journald also keeps
`CapPrm=CapBnd` under NNP plus seccomp. Properties that differ in the shipped runner unit and were not bisected: explicit
`User=root`/`Group=root`, `AmbientCapabilities=` (empty), `StateDirectory=`/`RuntimeDirectory=`, `UMask=`. So it may be
the container, the systemd 255 executor, or something in the runner unit; it is not shown to be harmless to the product.
**Verification on a real Ubuntu 24.04 host (VM lab) is required before the pilot.**

**Root cause (found 2026-12-25 on a real Ubuntu 24.04.5 host, systemd 255.4-1ubuntu8.18, kernel 6.8.0-85).** The unexplained
property above is `User=`. A bisect with transient units using the shipped sandbox: the full settings give `CapPrm 0x60`
(`CAP_SETUID` missing, `CapBnd 0xe0`); without `User=root` `0xe0`; `Group=root` alone makes no difference; without
`NoNewPrivileges=` `0xe0`; `User=root` + NNP + `CapabilityBoundingSet=` and no seccomp `0xe0`; removing any single seccomp-based
setting still gives `0x60`; without `CapabilityBoundingSet=` `0x1ffffffff7f` (only bit 7 is dropped). So on systemd 255, `User=`
(even `User=root`) with `NoNewPrivileges=yes` and any seccomp filter drops `CAP_SETUID` from the permitted set. The launcher task
unit does not set `User=`, which is why L8 passed. Fixed by removing `User=` and `Group=` from the shipped units (a test keeps
them out); see `docs/architecture/managed-scripts.md` 4.4 "systemd 255". The "Verification on a real host" requirement above is
met by that bisect for this cause.

For this one distro the `in_process` baseline ran with a lab drop-in `AmbientCapabilities=CAP_SETUID CAP_SETGID CAP_KILL`
on the runner unit (`env.txt` says so; task processes lose them at their own `setuid`). The other six distros used the
shipped unit unchanged. The launcher numbers use the shipped unit on all distros; only the 24.04 baseline differs.

### 5. Bus hiding

`parity/<mode>/bus.json` and `rootbus.json`. A non-root catalog unit (launcher model): `/run/dbus/system_bus_socket` does
not exist and `/run/systemd/private` does not exist; `/run/dbus` itself **exists as an empty, mode 0, root-owned
mount point** that cannot be opened (`ls: cannot open directory '/run/dbus': Permission denied`), which is what
`InaccessiblePaths=/run/dbus` leaves. So "no /run/dbus" is accurate for everything inside it but a bare `test -e /run/dbus`
is true. A root catalog unit sees `/run/dbus` (mode 755, `system_bus_socket` is a socket) and `/run/systemd/private`. The
`in_process` model shows the same for the non-root entry (the runner's own `InaccessiblePaths=`). Documentation or tests
that check `! -e /run/dbus` would be wrong; check the socket.

## Findings

1. **No product bug.** Nothing in the launcher model diverged from the in-process model except what the ADR predicts
   (escaped descendants are now killed with the unit, writable paths come from the entry, `PrivateTmp` is per run).
2. Wording nit: the "no /run/dbus" promise holds for the socket and the contents; the directory exists as an inaccessible
   stub (above).
3. Withdrawal of `task_launcher/1` and the catalog takes up to the runner's 30 s recheck after the launcher stops (28.9 to
   29.4 s measured); what the center offers in that window was not measured (the center here is a stand-in).
4. **Open anomaly, cause unexplained:** the shipped runner unit could not do its in-process `setuid()` in the Ubuntu 24.04
   container (baseline note). It must be checked on a real Ubuntu 24.04 host before the pilot; it is not classified as a
   container artefact or as a product defect.

## Not covered

- **cgroup v1 and hybrid** (Rocky 8's default, Ubuntu 20.04's default) and **SELinux enforcing** (Rocky 8 and 9): containers
  on this host are cgroup v2 only, with no SELinux. `MemoryLimit=` on v1/hybrid, the `name=systemd` peer parsing, and the
  helper's memfd/exec and connect under SELinux need the VM lab. Every container here reported `cgroup2fs` (`env.txt`), including the Rocky 8 and Ubuntu 20.04 images.
- A kernel without `SO_PEERPIDFD` (RHEL 8's 4.18): every peer here was read through the pidfd on kernel 6.8.
- Concurrency and load (more than one slot, the launcher's 128-request limit, journal volume): the latency run is serial.
- Parity cases not run: lease loss, OOM kill and `MemoryMax=` in the catalog model, head-and-tail capture above 3 600 s,
  "launcher restart during a catalog run" (R10 and R14 of the r3r4 lab cover those paths for scripts), and the
  `Result=` mapping for a helper that is SIGKILLed. Unit tests cover the capture; the others are Phase 2 candidates.
- Local catalog ticks that **run**: one Local tick ran and succeeded after the launcher returned (`A4`); parity of Local
  against Central catalog output was not compared.
- The real Webkit server: the center is the `r3r4` stand-in. The server-side offer filter on `catalog_launcher/1`
  and `task_launcher/1` is not exercised.
- `setup --catalog-launcher`, the `ReadWritePaths=` override detection and the Phase 2 unit are not written yet (ADR 3.4),
  so they are not tested. `setup` installed the launcher here because `allow_root` and `catalog_exec: launcher` opt in; a
  catalog-only machine (no `allow_root`) was not run: every entry here includes a root entry so the same config can run in
  both models.
- Nothing outside containers.

## Reproduce

```
plugins/cronhub/lab/catalog/run.sh ubuntu:24.04                           # one distro, about 13 minutes
plugins/cronhub/lab/catalog/run.sh --proofs "SETUP PARITY" debian:12      # functional part only
plugins/cronhub/lab/catalog/run.sh --proofs "SETUP LAT LATN=20" rockylinux:9   # a short latency run
python3 plugins/cronhub/lab/catalog/trim-evidence.py <raw-dir> <out-dir>  # what the results directory keeps
```

`run.sh` builds this checkout and the pre-#47 launcher (`LAB_OLD_COMMIT`, default 96a6df1) with the host Go
(`GOWORK=off`), one distro at a time. It uses only `cronhub-p1lab-*` containers and images; remove the images afterwards
with `docker rmi $(docker images -q 'cronhub-p1lab-*')`.
