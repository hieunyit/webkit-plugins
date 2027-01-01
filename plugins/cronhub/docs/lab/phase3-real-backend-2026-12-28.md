# CronHub Phase 3 in virtual machines, with the real backend

Run on 2026-12-28. Two questions were open before a release: does a Phase 3 runner work against the real server in a booted system, and
do the fixes [#91](https://github.com/hieunyit/webkit-plugins/pull/91), [#94](https://github.com/hieunyit/webkit-plugins/pull/94) and
[#95](https://github.com/hieunyit/webkit-plugins/pull/95) hold there.

**Result: yes against the real backend on Ubuntu 22.04, 24.04 and Rocky 8, 9 (SELinux enforcing), and yes for the `/proc` check on the two
Ubuntu versions.** Debian was not run: its image server redirects to a mirror that the lab host could not reach.

**Older than master:** these runs used a server before core-managed runner registration (#111) and the runner protocol floor (#110). The
operator in `lab/realcenter` now registers runners without a service account; the Phase 2 package `dabe590` predates the floor and a current
server refuses it, so the `p2` step needs a newer Phase 2 package. They were repeated on
master on 2027-01-01: [phase3-rerun-2027-01-01.md](phase3-rerun-2027-01-01.md).

| | |
|---|---|
| Runner under test | master `c113c52` plus `c13975b` (check (g) of `setup --runner-user`); binary SHA-256 `5a671163…` in all packages from 0.9.0 on. Exceptions are named below |
| Phase 2 runner | tree `dabe590`, package 0.8.0 |
| Server | Webkit 1.0.0 with the CronHub plugin of master `c113c52`, PostgreSQL and Redis, one replica |
| Guests | Ubuntu 22.04.5 (kernel 5.15, systemd 249) and 24.04.5 (kernel 6.8, systemd 255), cgroup v2, QEMU without KVM, 2 CPUs, 3 GB. For the real backend also Rocky 8.10 (kernel 4.18, systemd 239, cgroup v1) and 9.9 (kernel 5.14, systemd 252, cgroup v2), SELinux enforcing |
| Harness | [`lab/realcenter`](../../lab/realcenter/README.md), [`lab/vm`](../../lab/vm/README.md) |
| Evidence | `results/phase3-real-backend-2026-12-28/` |

## Against the real backend

Each guest installed the Phase 2 package, enrolled with a real one-time token, and was upgraded with `dpkg` to the tree under test. Jobs were
created and started through the public API.

| Step | Ubuntu 22.04 VM | Ubuntu 24.04 VM | What was seen |
|---|---|---|---|
| `RC-P2` enroll and run on Phase 2 | PASS | PASS | Runner as root without capabilities; catalog, account and root jobs succeeded |
| `RC-UPGRADE` package upgrade | PASS | PASS | Runner is `webkit-runner`, CapEff and CapBnd 0, credentials owned by it; the center lists `catalog_launcher/1` and nine other capabilities |
| `RC-RUNS` jobs on Phase 3 | PASS | PASS | All three kinds succeeded; their logs, read back through the API, show the right user (1001, 1001, 0) |
| `RC-CANCEL` operator cancel (#91) | PASS | PASS | Task gone after 0.7 to 2.0 s and 1.0 to 2.2 s; `cancelled` in the center after at most 2.5 s. Before the fix: [37 to 38 s](mixed-versions-2026-12-29.md) |
| `RC-RENEW` credential renewal | PASS | PASS | New generation, file still owned by `webkit-runner`, the next job succeeded |
| `RC-LONGRUN` 170 s job, 120 s lease | PASS | PASS | Four renewals, job succeeded |
| `RC-LEASELOSS` network cut | PASS | PASS | Attempt `unknown` after 149 s and 139 s, no task left on the host; reconciled, the next job succeeded |
| `RC-UNDO` rollback to Phase 2 | PASS | PASS | Runner is root again without capabilities, state owned by root, all three jobs succeeded |

On Rocky 8 and Rocky 9 with SELinux enforcing, the same eight steps PASS (package upgrade with `dnf`). The cancel stopped the task after 0.4 to
2.0 s; the network cut made the attempt `unknown` after 165 s and 119 s. The audit log has no denial that names the runner, its launcher or its
tasks. The policy has no domain for the runner, so this shows that SELinux does not get in the way, not that it confines the runner. A first
attempt on both guests stopped at the enrollment because the harness did not find `/usr/local/bin` under `sudo`; the package was removed and
the steps were run from the start.

Evidence: the `real/` directory of each guest, and for `RC-UNDO` the `real-undo/` directories.

The same steps except `RC-LEASELOSS` passed in an Ubuntu 22.04 container with the runner of master `c113c52` (before `c13975b`): there the cancel
took 0.7 s and the center showed it after at most 1.2 s. The server log has no 5xx answer.

`RC-UNDO` was run twice in the VMs. In the first run the rollback worked, but the server's rate limit on re-authentication refused the
harness, so no job was started afterwards and the harness printed the status of earlier runs. It now reports such a job as `not-started`, and
the step was repeated on fresh guests against a fresh backend. Every other result was compared with the attempts in the database.


## The `/proc` check (finding F3, #94 and #95)

These steps use the stand-in center `lab/r3r4/fakecenter.py`. On both guests the units have a procfs of their own, so plain `hidepid=2` on the host does not affect them.

| Proof | Ubuntu 22.04 | Ubuntu 24.04 | What it shows |
|---|---|---|---|
| `F1-PLAIN` (new criterion) | PASS | PASS | The runner works and `--check` passes under plain `hidepid=2` |
| `F1-GID-EXEMPTION`, `F1-UNDO` | PASS | PASS | The `gid=` exemption and its removal still work |
| `F3-CHECK` | PASS | PASS | `--check` passes with the launcher running or stopped, and fails when the runner's own unit hides `/proc` |
| `F3-FLIP` | PASS | PASS | The switch to Phase 3 works under `hidepid=2`, by hand and by the package |
| `F3-LAUNCHER` | PASS | PASS | The verdict for the launcher matches real jobs: default and `invisible` pass and run, `ptraceable` fails and every job is refused |

These steps ran with the runner of master `c113c52` (binary `b3cdc2b9…`), except `F3-LAUNCHER` on 24.04, which ran with the fixed one.
The evidence of the fresh 22.04 guest (`ubuntu2204/upgrade/proofs.jsonl`) also holds a FAIL of `F3-LAUNCHER`: by mistake it ran right after
`DOWNGRADE`, so it tested the Phase 2 binary, which has no such check. It says nothing about the release tree.


The first run of `F3-CHECK` failed on both guests. The harness expected a failure for `ProtectProc=invisible` on a stopped launcher, but the launcher's
socket had started it again, and the check passed with a note that it had measured nothing. That is finding 1 of the
[3D review](../release/phase3-3d-review.md) and is fixed. The expectation was wrong too: the launcher runs as root with gid 0, which that mount
exempts, and real jobs run in that state. `F3-LAUNCHER` replaces it: the verdict must match what the launcher then does.

## Upgrade, reboot and rollback on a fresh guest

Real packages with `apt`, the stand-in center, and a reboot of the guest.

| Proof | Ubuntu 22.04 | Ubuntu 24.04 | What it shows |
|---|---|---|---|
| `Q4-UP1`, `Q4-UP2` | PASS | PASS | Phase 1 to 2 in the first upgrade and 2 to 3 in the second, one runner restart each |
| `RUNS-P3`, `CGROUP`, `RENEW` | PASS | PASS | Jobs, cgroup placement and credential renewal as `webkit-runner` |
| `MIXED-A`, `MIXED-B` | PASS | PASS | A Phase 2 runner with the new launcher, and a Phase 3 runner with the old launcher |
| `REBOOT` | PASS | PASS | After a real reboot the runner comes back as `webkit-runner`, in the right start order, and runs jobs |
| `UNDO`, `DOWNGRADE` | PASS | PASS | Rollback to Phase 2, then a downgrade to the Phase 2 package; jobs run after both |

This is the first Phase 3 run on Ubuntu 24.04 in a virtual machine.


## Limits

- One run per guest. QEMU without KVM is many times slower than hardware, so the times are upper bounds, not performance figures.
- On Rocky only the steps against the real backend ran. The `/proc` check, the reboot, the mixed versions and the downgrade were not repeated
  there; Rocky 8 and 9 passed them in earlier VM labs, on trees older than #91, #94 and #95.
- The credential was made due by moving its expiry on both sides, not by waiting 13 hours.
- `leaseloss` cut only the guest's traffic to the center. The server itself was never restarted during these runs.
