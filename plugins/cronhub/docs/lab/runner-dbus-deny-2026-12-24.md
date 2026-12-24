# CronHub runner: bus denial with the real unit, 2026-12-24

Follow-up to the launcher lab (PR #21, `docs/lab/launcher-lab-2026-12-24.md`, finding 1). That lab showed that systemd
239 to 255 authorises `StartTransientUnit` by uid 0 and not by `CAP_SYS_ADMIN`. It then proved the fix
`InaccessiblePaths=/run/dbus /run/systemd/private` as a lab drop-in (P05B). This run repeats the proof with the
**product** `cmd/webkit-runner/webkit-runner.service` that now ships the line. It adds journal and name-resolution
checks, the bypass through `/proc/<pid>/root`, a launcher with no capabilities, and a host without `/run/dbus`.

Harness: the PR #21 lab (`plugins/cronhub/lab`, same container flags, same Go prototype), with these changes:
- container names `cronhub-lab-dbus-*`;
- `units/webkit-runner.service` generated from the product unit, with only `ExecStart` swapped for `runner-sim` and
  the `RuntimeDirectory` that R3 adds;
- new proofs P05R, P14 and P15;
- a `bus-probe path <socket>` probe.

The new files and the diffs are in `results/dbus-deny/harness/`; raw evidence is in `results/dbus-deny/<distro>/`.
Containers and images were removed afterwards.

| Distro | systemd | dbus | Proofs run |
|---|---|---|---|
| Ubuntu 24.04 | 255.4 | dbus-daemon | E0 P02 P03 P05R P06 P09 P12 P14 P15: all PASS |
| Rocky 8 | 239 | dbus-daemon | E0 P02 P03 P05R P06 P09 P12 P14 P15: all PASS |

Both distros ran on a cgroup v2 container on host kernel 6.8. The production default of Rocky 8 (cgroup v1) is not
reproduced, as in PR #21.

## Results

**P05R, product unit.** `systemctl show -p InaccessiblePaths` lists both paths, with no drop-in.
- The runner reaches neither the system bus nor `/run/systemd/private`, directly or via `/proc/1/root/...`. Each
  attempt fails with `connect: permission denied`.
- In the same sandbox (the probe unit is the product unit with a probe script as `ExecStart`):
  - `systemctl is-system-running` and `systemctl start <unit>` as root fail with `Failed to connect to bus:
    Permission denied`;
  - on Rocky 8, a uid 65534 child, as a catalog task runs, gets the same error. On Ubuntu 24.04 this sub-check could
    not run: the container gives the unit no `CAP_SETUID` with or without the new line, which is a container artefact.
- Unaffected:
  - runner stdout reaches the journal;
  - `logger` (`/dev/log`) and `systemd-cat` reach the journal;
  - `getent passwd` and `getent hosts` work;
  - the launcher flow works for an account task (uid 1000/1001) and a root task (uid 0).

**Bypass through `/proc/<pid>/root` (both distros).**

| Target process | Result |
|---|---|
| PID 1 | Denied |
| Root service with `CapabilityBoundingSet=` (empty) | **ALLOWED**: the runner starts a transient unit through `/proc/<pid>/root/run/dbus/system_bus_socket` and `/proc/<pid>/root/run/systemd/private` |
| The same service after `prctl(PR_SET_DUMPABLE, 0)` | Denied |
| `cronhub-task-launcher` with `CapabilityBoundingSet=` (empty) | **ALLOWED** |

The kernel rule behind this: reading another process's `/proc/<pid>/root` needs the same uid and gid, a dumpable
target, and target permitted capabilities that are a subset of the caller's. The caller can skip all three only with
`CAP_SYS_PTRACE`.

`InaccessiblePaths=` is therefore a denylist on the runner's own mount namespace. Any root process that the runner may
ptrace-read, and that still sees the bus, reopens it. The launcher with the hardening of section 4.4
(`CapabilityBoundingSet=CAP_SYS_ADMIN`) is not a subset, so by the same rule as PID 1 it is closed. That case was not
measured separately.

**P14, launcher with no capabilities.** With `CapabilityBoundingSet=` empty, the launcher still starts root and
account units and kills them: `StartTransientUnit` needs uid 0 only. Combined with the row above, a launcher without
capabilities **must** mark itself non-dumpable.

**P15, host without `/run/dbus`.** The runner unit fails with `status=226/NAMESPACE` and keeps restarting. It does not
start without the protection.

**Other sockets visible to the runner** (`find /run -type s`):
- Rocky 8: journal (`dev-log`, `socket`, `stdout`), `notify`, `coredump`.
- Ubuntu 24.04 adds `io.systemd.ManagedOOM`, `io.systemd.sysext`, `journal/io.systemd.journal` and others. They are
  not analysed one by one here. They are not the unit-management API, but this list is why the residual stays a
  denylist.

## Not covered

- cgroup v1 and hybrid hosts: these still need a VM, as in PR #21.
- SELinux enforcing.
- Distribution kernels.
- The real `webkit-runner` binary: the runner is `runner-sim`. A code search finds no D-Bus, `sd_notify` or
  `systemctl` use in `cmd/webkit-runner` apart from text in operator messages.
