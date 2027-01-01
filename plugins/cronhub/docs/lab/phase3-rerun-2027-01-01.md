# CronHub Phase 3, repeated on the merged tree

Run on 2027-01-01, after #118 and #119 were merged. The [lab of 2026-12-28](phase3-real-backend-2026-12-28.md) tested a runner and a server
from before the protocol floor (#110), core-managed registration (#111), the removal of compatibility code (#104 to #108), the `hidepid` default
of `a176b4f` and the deb and rpm packages (#117). This run repeats it with the packages that a release would contain.

**Result: every step passes on the merged tree.** One step, `MIXED-B`, was recorded as FAIL: its expectation does not fit the Phase 2 package of this run (below).

| | |
|---|---|
| Tree under test | master `45b5654`: runner, server and packages. #122 changed `packaging/postinst` during the run; the steps it touches were repeated on `6ecb102` |
| Packages | `scripts/build-runner-packages.sh`, unsigned: `.deb` on Ubuntu, `.rpm` on Rocky |
| Phase 2 runner | tree `09d3764`, the last one before the Phase 3 switch (#71), in the lab's own package layout. The older `dabe590` is refused by the floor |
| Server | Webkit at the `go.mod` pin with the CronHub plugin of `45b5654`, PostgreSQL, Redis, one replica |
| Guests | QEMU without KVM, 2 CPUs, 3 GB: Ubuntu 22.04 and 24.04, Rocky 8.10 and 9.9 (SELinux enforcing). Containers: Ubuntu 20.04, 22.04, 24.04 |
| Evidence | `results/phase3-rerun-2027-01-01/` |

## Against the real backend

Each guest installed the Phase 2 package, enrolled with a real one-time token and was upgraded with `dpkg` or `dnf`.

| Step | Ubuntu 22.04 | Ubuntu 24.04 | Rocky 8 | Rocky 9 |
|---|---|---|---|---|
| `RC-P2`, `RC-UPGRADE`, `RC-RUNS` | PASS | PASS | PASS | PASS |
| `RC-CANCEL`: task gone after | 0.6 to 1.5 s | 1.4 to 2.0 s | 1.1 to 1.6 s | 0.4 to 1.3 s |
| `RC-RENEW`, `RC-LONGRUN` | PASS | PASS | PASS | PASS |
| `RC-LEASELOSS`: attempt `unknown` after | 127 s | 143 s | 167 s | 170 s |
| `RC-UNDO` | PASS | PASS | PASS | PASS |

The attempts in the database match these results, the server log has no 5xx answer, and on Rocky no SELinux denial names the runner. The packages
moved the unit from `/etc/systemd/system` (lab package) to `/usr/lib/systemd/system` and kept it enabled.

## A new host that goes straight to Phase 3 (#122)

`RC-FRESH` installs the package with the fresh-host marker, enrolls afterwards and starts the runner for the first time. Only the marker of
the one-line installer is used, not its script (`install.sh`, #123), which was merged after these runs.

| Step | Rocky 8 | Rocky 9 |
|---|---|---|
| `RC-FRESH`: Phase 3 before the first start, all three job kinds run | PASS | PASS |
| `RC-RUNS`, `RC-CANCEL` (task gone after 0.6 to 3.2 s), `RC-UNDO` | PASS | PASS |

- The first Rocky 8 attempt failed (`rocky8/fresh-attempt1/`): the harness created the jobs before the new runner had reported its catalog and
  `managed_script/1`, and the server refused them. The step now waits for both; it was repeated on a new guest.
- On Rocky 9 the harness script was edited while it ran, so it stopped after `RC-UNDO`; its journal and SELinux count were collected by hand.
- The server log has one 500, on a `claim` of the Rocky 8 runner at 02:52:22. `RC-UNDO` stopped that runner at 02:52:21, so the likely cause is the
  connection closed in the middle of the request. The server logs no reason. The next jobs of that runner succeeded.

## Stand-in center: `/proc`, upgrade, reboot

| Proof | Ubuntu 22.04 | Ubuntu 24.04 |
|---|---|---|
| Fresh install without the marker, and a Phase 1 host, one phase per upgrade (`B1-*`, `F2-*`) | PASS | PASS |
| `hidepid` (`F1-*`, `F3-CHECK`, `F3-FLIP`, `F3-LAUNCHER`) | PASS | PASS |
| Rollback survives a package run (`N2-*`) | PASS | PASS |
| `Q4-UP1`, `Q4-UP2`, `RUNS-P3`, `CGROUP`, `RENEW`, `MIXED-A` | PASS | PASS |
| `REBOOT`, `UNDO`, `DOWNGRADE` | PASS | PASS |
| `MIXED-B`, Phase 3 runner with a Phase 2 launcher | FAIL (expectation) | FAIL (expectation) |

`MIXED-B` expects an old launcher to refuse the Phase 3 runner. That is true for `dabe590`, but the launcher of `09d3764` already knows the runner
user (#65 to #67), accepted it, and the job succeeded as the right user. The refusal itself was checked
afterwards on the same guests with the `dabe590` launcher: it refused the runner (`peer_refused`, "peer uid 997 is not 0"), the job was not started, the runner logged
`task launcher unavailable` and stopped offering scripts, and offered them again once the current launcher was back (`launcher-dabe590/journal.txt`).

The evidence texts name the trees of earlier labs: "336b506" (0.5.0) is `dabe590` here, and "dabe590" (0.8.0) is `09d3764`.

## Containers

All 19 proofs PASS on Ubuntu 20.04, 22.04 and 24.04 with `45b5654` (`container-ubuntu-*`). With the `postinst` of #122, `POSTINST`, `POSTINST-W`, `Q4`,
`Q4-W`, `UPGRADE` and `ROLLBACK` were repeated: PASS on all three (`container-ubuntu-*-pr122`).

## Limits

- One run per guest, without KVM: the times are upper bounds.
- Debian was not run: the lab host could not reach its mirrors.
- On Rocky only the steps against the real backend ran. The fresh host ran on Rocky only, not on Ubuntu.
- The VM steps other than `RC-FRESH` used the `postinst` from before #122. The runner's Go code is the same in both trees.
- `install.sh` (#123) was not run.
