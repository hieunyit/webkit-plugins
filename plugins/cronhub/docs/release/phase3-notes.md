# CronHub runner Phase 3 release notes (DRAFT)

Status: **draft, not released.** The branch that carries this file (sub-PR 3D) stays unmerged until the owner's release
gate (OQ2, `docs/architecture/runner-privilege.md` section 4) is met. Owner, 2026-12-25: no release yet; finish all work first.

## What changes

- The runner runs as the system user `webkit-runner` with no capability at all (CapEff, CapPrm, CapBnd 0), through the
  setup-installed drop-in `webkit-runner.service.d/20-runner-user.conf`. The state directory is owned by that user,
  `/run/webkit-runner` is setgid `2750` (group root), and the launcher socket is group `webkit-runner`.
- `packaging/postinst` creates the user and runs `webkit-runner setup --runner-user --no-restart` after the Phase 2 flip,
  then restarts the runner once through the drain probe. Skips and failures print why, never fail the install, and leave
  the host on Phase 2.
- A runner under systemd refuses the `in_process` catalog model (exit status 8). The container image keeps it.

## OQ2 release gate checklist

Do not merge or tag until every line is ticked, with the evidence written next to it.

- [ ] The fleet view shows **no `in_process` runner**: no runner with catalog entries that lacks `catalog_launcher/1`
      (evidence: fleet view export, date).
- [ ] At least **30 days** have passed since the **Phase 2 release** (Phase 2 release date: ______; earliest Phase 3
      date: ______).
- [ ] The **Phase 3 lab is green** (`lab/phase3`: F3, F4, L255, SOCK, MIG, STATE-REFUSE, ROLLBACK, UPGRADE, on Ubuntu
      20.04/22.04/24.04, Debian 11/12, Rocky 8/9; results under `docs/lab/results/phase3`).
- [ ] Fallback only: a date set by the owner **and** one machine blocked for more than 2 weeks (name it: ______). That
      machine then gets the failing `setup` of 3D and its old runner keeps running; it does not block the release.
- [ ] The server release (see ordering below) is deployed and approved.
- [ ] Sub-PRs 3A to 3C are merged; this branch is rebased on them and the tests pass (`go test ./cmd/webkit-runner`).

## Ordering: server before runners

1. Deploy and approve the plugin (server) release **first**. Runners advertise capabilities (`catalog_launcher/1`,
   `catalog_digest/1`, `local_run_as/1`); a server that does not know a member refuses it with 422 `unknown_field`, and
   the runner steps down one heartbeat level and probes again every 10 minutes. That works, but it hides the fleet-view
   state the gate depends on.
2. Then upgrade runners, in the waves of the pilot runbook. Within a host the order is the one in `postinst`: setup,
   launcher restart, Phase 2 flip, user creation and Phase 3 flip, one drain probe, one runner restart.
3. Never roll runners back below Phase 3 before `setup --runner-user --undo` (see the README).

## T13 digest baseline note

The first heartbeat of a runner that starts sending `catalog_digest/1` (this upgrade, for any runner that was below the
release that added it) records a baseline: the server folds the executable's SHA-256 into the code reference of each
**root** catalog entry (`...#sha256:<hex>`), so the first start of every root entry opens **one new `root_new_digest`
incident per root entry per runner**. These are critical and always notified. Warn the on-call before the wave and
treat them as the baseline, not as a changed binary: check that the digest matches the build you shipped, then
acknowledge. A digest that changes later under the same task and policy versions is the real signal. The digest is
advisory (a compromised runner can hide it).

## Operator notes

- Upgrade, verify and rollback: runner README "Phase 3", pilot runbook row P12.
- The user is never added to another group (`docker`, `libvirt`, `lxd`, `adm`, `sudo`...). Group membership that comes from
  NSS (sssd, LDAP) is not seen by the reserved-group check; the post-restart check of `setup --runner-user` reads `Groups:`
  and fails when the runner has any.
- `/proc` must not be mounted with `hidepid` unless `gid=` names the `webkit-runner` group.
- Hosts that stay on Phase 2 are expected and safe: other distributions, containers, a pinned `in_process`.
