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
- A runner under systemd refuses the `in_process` catalog model (exit status 8) when it **has catalog entries** and is not
  in a container. The container image and system containers (LXC, LXD, Proxmox, nspawn; `systemd-detect-virt --container`)
  keep it (owner decision, 2026-12-25), and so does a runner without catalog entries. `setup` records the container verdict in
  `/etc/webkit-runner/container` (bound to `/etc/machine-id`, refreshed at every runner start by the drop-in `05-record-container.conf`) for the runner (the runner cannot detect a system container from inside its unit).
- Plain `setup` fails early, restarting nothing, for a machine that would end in that refusal; `setup --catalog-launcher
  --undo` is refused there unless `--no-restart` or a pinned `"launcher"`.
- Phase 3 follows Phase 2 in a **separate** upgrade: a host that this install has just moved to Phase 2 gets Phase 3 at the
  next upgrade.
- An existing `webkit-runner` account is adopted only if it is a locked, nologin, system-uid account with no home and a
  group of its own.

## OQ2 release gate checklist

Do not merge or tag until every line is ticked, with the evidence written next to it.

- [ ] The fleet view shows **no `in_process` runner**: no runner **with catalog entries** that lacks `catalog_launcher/1`,
      **excluding containers** (the image and system containers stay `in_process`, owner decision 2026-12-25). This is the
      exact condition of the refusal; a runner without catalog entries is not counted (evidence: fleet view export, date).
- [ ] The server release that contains **d059be6** (T13 digest baseline, D1) is deployed and approved **before any runner is
      upgraded**.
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

Server release d059be6 (D1) makes the first digested `code_ref` of a **root** catalog entry that the runner has already
started as root a **silent baseline**: the digest is recorded and no incident opens. Only a **new** root entry (a first start)
or a **later change of the digest** under the same task and policy versions raises `root_new_digest` (critical, always
notified). So the runner upgrade of this release does not flood on-call, provided the server already has d059be6; without it
the first digested heartbeat opens one `root_new_digest` per root entry per runner. That is why the server release comes
first (checklist above). The digest is advisory (a compromised runner can hide it).

## Operator notes

- Upgrade, verify and rollback: runner README "Phase 3", pilot runbook row P12.
- The user is never added to another group (`docker`, `libvirt`, `lxd`, `adm`, `sudo`...). Group membership that comes from
  NSS (sssd, LDAP) is not seen by the reserved-group check; the post-restart check of `setup --runner-user` reads `Groups:`
  and fails when the runner has any.
- `/proc` must not be mounted with `hidepid` unless `gid=` names the `webkit-runner` group.
- Hosts that stay on Phase 2 are expected and safe: other distributions (with the Phase 2 drop-in installed by hand), containers, runners without catalog entries. A host with catalog entries that is `in_process` outside a container is not: plain `setup` fails and the old runner keeps running until it is fixed.
