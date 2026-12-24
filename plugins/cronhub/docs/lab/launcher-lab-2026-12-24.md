# CronHub launcher lab, 2026-12-24

Container lab for design D10 (managed scripts R3/R4, `docs/architecture/managed-scripts.md` section 4.4): the
`cronhub-task-launcher` root service, `launcher/1`, transient units over D-Bus, the `task-exec` helper, the startup
sweep and the supported-host table. Harness: `plugins/cronhub/lab/` (README there). Raw evidence:
`docs/lab/results/<distro>/` (`proofs.jsonl`, `env.txt`, per-proof artifacts, `journal.txt`).
The prototype is lab-only, has its own `go.mod`, and is not product code.

## 1. Headline

- **One proof FAILS on all seven distros and it invalidates a premise of D10.** `StartTransientUnit` over the system bus is
  authorised by *uid 0*, not by `CAP_SYS_ADMIN`. A root process with a bounding set of `CAP_SETUID CAP_SETGID CAP_KILL` (the
  R1 runner unit), or of `CAP_CHOWN` only, starts units as easily as a full-capability root; a non-root uid that holds
  `CAP_SYS_ADMIN` is denied. So the R1 runner **can already start arbitrary root units today**, and the launcher alone does not
  take that right away. The R4 `AccessDenied` test as written would fail. A one-line unit change that hides the two bus
  sockets from the runner restores the intended property on all seven distros (section 5, finding 1).
- Everything else the lab could reach passes on 239, 245, 247, 249, 252 and 255: all transient properties, the full launcher
  protocol, peer check, refusals, helper (memfd after uid drop for sh, bash, python3), limits, `RuntimeMaxSec`, runner
  SIGKILL handling and the sweep, `ProtectControlGroups`.
- cgroup v1 and hybrid behaviour (Rocky 8, Ubuntu 20.04) **could not be reproduced**; those items need a VM.

## 2. Environment and exact docker flags

Host: Ubuntu, kernel 6.8.0-85-generic, Docker 29.9.0, pure cgroup v2 host, no Go toolchain (the prototype is built in a
`golang:1.26` container). Images: `images/Dockerfile` with `--build-arg BASE=<distro>`: systemd as PID 1, dbus, python3, a
`labuser` account, no polkit. `dbus-daemon` everywhere except Rocky 9 (`dbus-broker`). Debian 11 is end-of-life, so its
image points apt at `archive.debian.org`.

```
docker run -d --name cronhub-lab-<distro> \
  --cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  --cap-add SYS_ADMIN --security-opt seccomp=unconfined --security-opt apparmor=unconfined \
  --security-opt writable-cgroups=true \
  -v lab/out:/opt/lab:ro -v lab/in-container:/opt/lab-proofs:ro -v lab/units:/opt/lab-units:ro cronhub-lab-<distro>
```

This minimal profile is what produced every result below. `--privileged` with the same cgroupns/tmpfs flags also boots
(checked by hand on Ubuntu 22.04 only, `run.sh --profile privileged`). Bind-mounting the host `/sys/fs/cgroup` was tried
once and discarded (it defeats the cgroup namespace). Inside the container `/sys/fs/cgroup` is `cgroup2fs`, controllers
`cpuset cpu io memory hugetlb pids rdma misc` delegated, `/proc/1/cgroup` = `0::/init.scope`.

| Distro | systemd | cgroup in lab | dbus |
|---|---|---|---|
| Ubuntu 20.04 | 245.4 | v2 (production default is hybrid) | dbus-daemon |
| Ubuntu 22.04 | 249.11 | v2 | dbus-daemon |
| Ubuntu 24.04 | 255.4 | v2 | dbus-daemon |
| Debian 11 | 247.3 | v2 | dbus-daemon |
| Debian 12 | 252.39 | v2 | dbus-daemon |
| Rocky 8 | 239 (82.el8_10) | v2 (production default is v1) | dbus-daemon |
| Rocky 9 | 252 (79.el9_9) | v2 | dbus-broker |

## 3. Matrix (distro x proof)

PASS means every assertion of the proof held; the evidence line is in each `proofs.jsonl`.

| Proof | What | 20.04 | 22.04 | 24.04 | D11 | D12 | R8 | R9 |
|---|---|---|---|---|---|---|---|---|
| P01 | every transient property accepted (20 individually, plus the root and non-root combined sets) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P02 | start through the hardened socket-activated launcher (root and account): exit status, uid, sandbox | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P03 | `list`, `status`, `kill`, `stop` | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P04 | peer check: root in other unit, non-root in matching cgroup, peer exits before the check, foreign root on the exec socket; with and without SO_PEERPIDFD | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| **P05** | **runner unit and other root services get `AccessDenied`** | **FAIL** | **FAIL** | **FAIL** | **FAIL** | **FAIL** | **FAIL** | **FAIL** |
| P05B | same, with the mitigation of finding 1 | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P06 | memfd exec after uid drop (sh, bash, python3), foreign uid in spec ignored, exit/signal/kill message, leftovers killed | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P07 | MemoryMax (OOM) and TasksMax (fork bomb) enforced | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P08 | `RuntimeMaxSec` stops a unit when kill message and EOF-kill are both disabled (~10 s for 5 s deadline + 5 s lab margin) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P09 | runner SIGKILL: EOF-kill; BindsTo during auto-restart; sweep when neither acts | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P10 | `ProtectControlGroups=yes` blocks cgroup mkdir / move (root and account units; control without it succeeds) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P11 | refusals and config freshness (21 cases, see 4.4) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P12 | launcher stopped/restarted: tasks survive, kill via exec socket, no claims until sweep succeeds | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| P13 | SO_PEERPIDFD used for the real runner on kernel 6.8 | PASS | PASS | PASS | PASS | PASS | PASS | PASS |

Regenerate with `lab/summarize.py`.

## 4. Evidence by proof

### 4.1 P01 transient properties, including systemd 239
Accepted by the manager on every distro: `Type` (`exec` only on 240+, `simple` on 239; the prototype chooses from the manager
`Version`), `After`, `BindsTo`, `CollectMode=inactive-or-failed`, `RuntimeMaxUSec`, `KillMode`, `NoNewPrivileges`,
`ProtectControlGroups`, `CapabilityBoundingSet`, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`, `PrivateDevices`,
`ProtectKernelTunables`, `ProtectKernelModules`, `ReadWritePaths`, `MemoryMax`, `MemoryLimit`, `TasksMax`, `ExecStart`.
`OOMPolicy` (optional, see finding 3) is rejected on 239 only ("unknown property"). Per-property JSON:
`results/<distro>/props-probe.json`. Caveat: acceptance is a user-space manager property; on a real v1 host `MemoryMax` is
accepted but its enforcement was not observable here (section 6).

### 4.2 P02/P03 launcher protocol
Real units (`units/cronhub-task-launcher.{socket,service}`, section 4.4 hardening verbatim: `CapabilityBoundingSet=CAP_SYS_ADMIN`,
`NoNewPrivileges`, `PrivateNetwork`, `RestrictAddressFamilies=AF_UNIX`, `ProtectSystem=strict`, `MemoryDenyWriteExecute`,
`SystemCallFilter=@system-service`) start tasks through socket activation on all seven distros, so that hardening does not
break Go, D-Bus or the cgroup read. A root task unit sees `uid=0`, `CapEff=...a82425fb`; an account task unit sees the account's
uid, `NoNewPrivs=1`, `CapBnd=0xc0` (SETGID, SETUID), a read-only `/etc`, a writable `ReadWritePaths` directory. The `kill` op
SIGKILLs the whole unit including the helper, so the runner sees no final status and records `unknown` (matches step 7 of the ADR);
`stop` returns in about 0.1 s for a `sleep` task.

### 4.3 P04 peer check
Second launcher instances (full root, not hardened) were configured with a different `--runner-cgroup` so each case could be
exercised from a throwaway unit: root in the right cgroup is served; root in another unit gets `peer_refused`; a non-root uid in a
matching cgroup gets `peer_refused` (the uid check is independent of the cgroup check); a client that connects and exits before
a delayed check is refused on both paths (`open /proc/<pid>/cgroup: no such file or directory`; on the pidfd path the pid is still
resolved from the pidfd and the missing cgroup file is what refuses, the explicit "peer exited" branches were not hit); a foreign root process connecting to the runner's `exec.sock` is closed and the
runner logs `exec-sock REFUSED`. The pidfd and `--no-pidfd` paths were both run on every distro, and the journal confirms the
accepted peer took the path the test selected (`via_pidfd=true|false`). **Not reproduced: an actual PID reuse** (it cannot be
forced deterministically). The pidfd path avoids it by construction (the pid comes from the pidfd and the pidfd must still be alive
after the read); the fallback relies on the double read and was only shown to refuse an already-exited peer.

### 4.4 P11 refusals (all at the launcher, each against a re-read config)
`root` without `allow_root` (`root_not_allowed`); adding `allow_root` takes effect on the next request with no launcher restart;
`deny-root`; `job_id` outside `allow_root.job_ids`; `deny-scripts` (and `catalog` still allowed); `managed_scripts: false`; unknown
account; `deadline_seconds` 59 and 361 refused, 60 and 360 accepted; malformed JSON, unknown field, trailing second object, `v: 2`,
unknown op, non-UUID attempt id, a 5000-byte request (`request_too_large`); a `runner.json` with mode 0666 refused by the
trusted-file rule.

### 4.5 P06 helper
`/bin/sh`, `/bin/bash` and `/usr/bin/python3` read `/dev/fd/3` after the uid drop on every distro (`sh` is dash on Debian/Ubuntu and
bash on Rocky). `/proc/self` is owned by the account inside the script, so the process is dumpable after `execve`. A `uid` field in the
exec spec is ignored (the script ran as the launcher-resolved account). Exit 3 is reported as 3, `kill -9 $$` as `killed`, a runner
`kill` message ends a `sleep 100` after about 3.4 s with the output so far, and a background child is killed with the unit.

### 4.6 P07 limits (cgroup v2)
`MemoryMax=134217728` and `TasksMax=32` appear in `systemctl show` and in `memory.max` / `pids.max`. A 400 MiB allocation is killed
(control with 40 MiB passes); a fork loop stops at 26 children with `EAGAIN`. The OOM *status* differs by systemd version, see
finding 3.

### 4.7 P08, P09 runner death
- **P08**: with the kill message and EOF-kill disabled, `RuntimeMaxSec` stops the unit at deadline + margin (about 10 s;
  journal `Service reached runtime time limit`). The runner receives no status (`unknown`).
- **P09 (a)** all mechanisms on, runner SIGKILL: the helper sees EOF and SIGKILLs its process group; the task is inactive at the
  first sample while the runner shows `activating (auto-restart)`.
- **P09 (b)** EOF-kill off: **BindsTo alone stopped the task immediately on all seven systemd versions (239 to 255), even while
  the runner was in `activating (auto-restart)`.** The ADR says it need not; here it did.
- **P09 (c)** BindsTo/After omitted (lab flag) and EOF-kill off, so only the sweep can act: the task stayed active for the whole
  restart window (8 of 8 samples), the restarted runner swept it (`list` then `stop`, `ok`), and the next job was only claimed after
  the sweep finished.

### 4.8 P10 ProtectControlGroups
Root and account task units: `mkdir /sys/fs/cgroup/x` and `echo $$ > cgroup.procs` fail with `Read-only file system`. A control unit
with `ProtectControlGroups=no` can create the directory.

### 4.9 P12 launcher down
A launcher restart during a 12 s task leaves it running and its output arrives. With the launcher socket and service stopped, a
`kill` message over the exec socket still kills the task. A runner started while the launcher is down reports `launcher: false`,
claims nothing (a queued job stays unclaimed for 5 s); once the socket is back the sweep succeeds and the queued job runs.

## 5. Findings and recommended design changes

1. **D10's authorisation premise is false (blocking, P05 FAIL on all seven).** systemd (239 to 255, `dbus-daemon` and
   `dbus-broker`) does not look at the caller's capabilities for `StartTransientUnit`; uid 0 is enough. Measured with
   `bus-probe` from transient units: default root ALLOWED; root with `CapabilityBoundingSet=~CAP_SYS_ADMIN` ALLOWED; root with
   only `CAP_SETUID` ALLOWED; root with only `CAP_CHOWN` (and the ordinary "other sandboxed root service") ALLOWED; uid 1000 DENIED;
   uid 1000 with ambient `CAP_SYS_ADMIN` DENIED. Both `/run/dbus/system_bus_socket` and `/run/systemd/private` were usable by the
   R1 runner unit. Consequences:
   - T18's "the runner has no bus rights (tested `AccessDenied`)" and the "AccessDenied for another sandboxed root service"
     lab proof are not true as specified. Other root services are unchanged only in the trivial sense that every root process could
     already do this.
   - The launcher's `CapabilityBoundingSet=CAP_SYS_ADMIN` is not what lets it start units; the capability is neither needed nor
     sufficient for the bus. (P05 shows a root service holding only `CAP_CHOWN` and `CAP_NET_BIND_SERVICE` succeeds; the launcher unit
     itself was not re-run with an empty set.)
   - **Mitigation verified (P05B, all seven distros):** add `InaccessiblePaths=/run/dbus /run/systemd/private` to
     `webkit-runner.service`. Every route then fails with `permission denied` on connect (the error is no longer `AccessDenied`),
     including `/proc/1/root/run/...` (refused because the runner's capability set is not a superset of PID 1's), and the full
     launcher flow still works for such a runner. The R4 test should become "the runner unit cannot reach either bus socket" plus a
     check that the shipped unit contains the setting, not a D-Bus `AccessDenied` assertion.
   - Residual, untested: `InaccessiblePaths` is a denylist. Any other root-reachable control socket under `/run` (for example a
     container engine socket) is outside it. An allowlist such as `TemporaryFileSystem=/run:ro` with `BindPaths=` for the launcher
     socket and the runtime directory would be stronger but was not tried. The structural fix, a non-root runner user, would make
     the bus deny it by uid (proven here for uid 1000), but changes R1.
2. **BindsTo behaves better than the ADR assumes, keep the other mechanisms anyway.** P09 (b) on 239 to 255. Keep EOF-kill, the
   sweep and `RuntimeMaxSec` as defence in depth (P09 (c), P08 prove each acts alone); consider rewording "BindsTo is not enough" to
   "not relied on".
3. **OOM status depends on the systemd version.** On 245 to 255 (observed; `OOMPolicy` was added in 243) the default `OOMPolicy=stop` stops the whole unit, helper included, so the
   runner gets no final status (`unknown`; journal `Failed with result 'oom-kill'`): Ubuntu 20.04 to 24.04, Debian 11/12, Rocky 9.
   On 239 (no `OOMPolicy`) only the script is killed and the helper reports `killed`. With `OOMPolicy=continue` (accepted on 245
   and newer) the helper survives everywhere and reports `killed`. Recommend the launcher sets `OOMPolicy=continue` when the manager
   `Version` is >= 243, so the "output and exit status for OOM" line holds uniformly.
4. **`CollectMode=inactive-or-failed` collects a failed unit immediately** (`LoadState=not-found` one second after a SIGKILL or an OOM
   kill), so `status`/`ExecMainStatus` for a failed unit is effectively never available. Step 7's "ask the launcher for
   `ExecMainStatus` before the unit is collected" only works for a unit that is still running. The attempt will be `unknown` in those
   cases, which the ADR already allows; if the status is wanted, `CollectMode=inactive` plus a `reset-failed` in `stop`/sweep keeps it.
5. **`ReadWritePaths` under `/tmp` or `/var/tmp` break the unit** when `PrivateTmp=yes` (spawn fails with `status=226/NAMESPACE`:
   the path does not exist in the private tmp). The launcher should refuse such account paths at validation time (the lab first hit
   this with `/var/tmp/lab-work`).
6. **`Type=exec` needs systemd >= 240.** On 239 the prototype falls back to `simple` (works; a failing `ExecStart` is not reported as a
   start-job failure there, the runner times out waiting for the helper instead). The property set must be version-aware.
7. Debian 11 is end of life (security archive removed); the lab needed `archive.debian.org`. Consider marking it best-effort in the
   supported-host table.

## 6. Limitations and classification

Containers share the host kernel (6.8) and the host cgroup v2; the lab cannot reproduce a distro kernel (RHEL 8 4.18, Ubuntu 20.04 5.4/5.15)
or a v1/hybrid hierarchy. I tried: a private cgroup namespace cannot mount a v1 hierarchy (`mount: permission denied`, kernel rule: v1
only from the initial cgroup namespace); the controllers (memory, pids, cpu) are owned by the host v2 tree and cannot be mounted as v1
anyway. A single earlier experiment with `--cgroupns=host` established only that a controller-less `name=systemd` v1 hierarchy can be
mounted there; I did not boot systemd that way, because it hands the container the host's cgroup namespace (the harness refuses it).
So Rocky 8 and Ubuntu 20.04 ran their real systemd 239 / 245 in v2 mode. The container is also privileged enough to do
`CAP_SYS_ADMIN` mount-namespace sandboxing, which a normal host needs no special flags for.

| ADR lab-only proof | Status |
|---|---|
| 239 accepts every transient property incl. `BindsTo`, `CollectMode`, `RuntimeMaxSec`, sandbox props | **Proven in container** (real systemd 239 binary), v2 mode only |
| `MemoryMax`/`TasksMax` enforced on v1/hybrid (`MemoryLimit` mapping) | **Needs a VM / real host.** v2 enforcement is proven on all seven (partial) |
| Launcher on 239 and on v1/hybrid: all ops with every property | **Partially**: all ops proven on 239 and 245 in v2 mode; v1/hybrid not run |
| Peer check `name=systemd` line on pure v1, `0::` on hybrid/v2, refusing another unit on each | **Partially**: `0::` path proven on seven distros; the v1 and hybrid parsing is covered only by `peer_test.go` on sample `/proc/<pid>/cgroup` contents. **Needs a VM.** Note: a real hybrid host shows both a `0::` and a `name=systemd` line and the ADR rule picks `0::` |
| `AccessDenied` for the runner and for other sandboxed root services | **Disproved** (finding 1); mitigation proven in container |
| Peer check: another root process, another cgroup, reused PID, with and without SO_PEERPIDFD | **Proven** except PID reuse (**not reproducible**, partial). The no-pidfd path is exercised with a flag, not on a kernel lacking the option (RHEL 8 4.18): **needs a real host** for that detail |
| SO_PEERPIDFD availability | **Proven on kernel 6.8** (works); says nothing about distro kernels |
| Launcher refusals (root, deny, accounts, deadlines, malformed, oversized) | **Proven** |
| Launcher down: no claims, `policy_denied` gating, catalog unaffected, kill via exec socket | **Proven for the launcher and exec socket behaviour**; the runner-side `policy_denied` / incident wiring belongs to product code (simulated by "claims nothing") |
| bash, sh, python3 on `/dev/fd/3` after uid drop | **Proven** |
| Runner SIGKILL then auto-restart; sweep before the first claim | **Proven** |
| `RuntimeMaxSec` with both other mechanisms off | **Proven** (lab-shortened to 10 s; same property) |
| Output and exit status for exit, signal, OOM, timeout | **Proven**, with the OOM caveat of finding 3 |

Other limits: the runner is a simulation (`runner-sim`), not `webkit-runner`; `task-exec` is a prototype of the ADR protocol, not the R3
code; the unit R1 ships was copied with only the `ExecStart` swapped and `RuntimeDirectory` added; timeouts were shortened with lab-only
launcher flags (`--lab-*`) that are never part of the design; `runner.json` is a trimmed schema; SELinux (Rocky) was not enforcing in the
container, so SELinux-specific denials of the launcher or helper were not tested.

## 7. Reproduce

```
plugins/cronhub/lab/run.sh                      # everything, about 4-5 minutes per distro (several can run in parallel with LAB_SKIP_GOBUILD=1)
plugins/cronhub/lab/run.sh --proofs "P05 P05B" ubuntu:22.04
plugins/cronhub/lab/summarize.py
```
