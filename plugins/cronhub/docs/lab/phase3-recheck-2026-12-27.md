# CronHub Phase 3 container lab: partial re-check on master `8156859`

Run on 2026-12-27. The recorded 7-distro container run ([phase3-lab-plan.md](phase3-lab-plan.md), "Product results") predates the last
runner changes (PR #71 fix round, #91, #94, #95). This re-check runs the same harness, `lab/phase3/run.sh`, unmodified, with the
runner built from master `8156859`. Evidence: `results/phase3-recheck-2026-12-27/`.

Host: kernel 6.18, **cgroup v1** (the recorded run: kernel 6.8, cgroup v2), Docker 29.10, Go 1.27.5 (CI uses 1.26). The base images
were given a package proxy; nothing in the harness or the product was changed.

| Proof | Ubuntu 20.04 | Ubuntu 22.04 | Ubuntu 24.04 | Debian 11, 12, Rocky 8, 9 |
|---|---|---|---|---|
| `F3` `F4` `L255` `SOCK` `STATE-REFUSE` `MIG` `ROLLBACK` `UPGRADE` | PASS | PASS | PASS | **NOT-RUN** |
| `BASE-*` and `*-FIX` (baseline and fixtures) | PASS | PASS | PASS | **NOT-RUN** |
| `POSTINST` `POSTINST-W` `Q4` `Q4-W` | **FAIL** (harness, below) | **FAIL** (harness) | **FAIL** (harness) | **NOT-RUN** |

**Update 2026-12-28:** the harness was fixed and all 19 proofs, `POSTINST` and `Q4` included, PASS on the three Ubuntu versions: see
[After the harness fix](#after-the-harness-fix-2026-12-28).

Debian 12 and Rocky 9 were tried: their package mirrors were not reachable from this host, so the images could not be built.
Debian 11 and Rocky 8 were not tried.

## Why `POSTINST` and `Q4` fail: the harness is out of date

These proofs hide the container from `postinst` by stubbing `systemd-detect-virt` and removing `/.dockerenv`. Since `6e18f74` (N5,
part of PR #71) `postinst` takes the verdict only from the marker `/etc/webkit-runner/container` that `setup` writes, so the stub no
longer has an effect and both flips are skipped. The log says so (`postinst-first.log`):

    catalog-launcher flip skipped: setup recorded that this host is a container (/etc/webkit-runner/container); it keeps in_process

The first half of `POSTINST` also greps for the old wording ("running in a container"). When `ROLLBACK` runs first, its
`runner-user.disabled` marker (N2) causes a further skip.

Checks made:

- Control: tree `93128c7` (3D plus PR #77, before N5) with the harness of `ebba9bb` passes `POSTINST` and `Q4` on this same host
  (`control-93128c7-ubuntu-22.04/`).
- `POSTINST` and `Q4` alone on `8156859`, without `ROLLBACK` before them, still fail on the container marker.

So these FAILs show no product defect, and they give no evidence for the positive `postinst` path either.

## After the harness fix (2026-12-28)

`lab/phase3/body.sh` now hides the container the way `setup` looks for it (`/run/systemd/container`, `/.dockerenv` and the environment of
PID 1), removes the rollback marker between proofs, and expects the current skip message. With the runner of master `c113c52`:

| Proof | Ubuntu 20.04 | Ubuntu 22.04 | Ubuntu 24.04 | Debian 11, 12, Rocky 8, 9 |
|---|---|---|---|---|
| All 19 proofs, with `POSTINST` `POSTINST-W` `Q4` `Q4-W` | PASS | PASS | PASS | **NOT-RUN** (package mirrors blocked) |

Evidence: `results/phase3-recheck-2026-12-27/fixed-harness/`. This is the last of several runs. In the earlier ones Ubuntu 24.04 failed
`POSTINST` and `Q4-W` because the proofs restart the launcher more than 5 times in 10 seconds and systemd's start limit stopped it; the
harness now runs `systemctl reset-failed` before each `postinst`. The limit is a real property of the product, see finding 2 of the
[3D review](../release/phase3-3d-review.md). The runner was later changed once more (`c13975b`, check (g) only); the container proofs were not
repeated for that.

## Limits

One run per distro, the stand-in center `lab/r3r4/fakecenter.py`, no SELinux, no real package manager. In one log
of the first run (`ubuntu-24.04/postinst-upgrade.log`) the restart of `cronhub-task-launcher.service` failed and `postinst` continued as
designed; the start limit described above is the likely cause, seen in the journal of a later run.
