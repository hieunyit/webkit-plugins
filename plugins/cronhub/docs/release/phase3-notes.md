# CronHub runner Phase 3 release notes (DRAFT)

Status: **draft, not released.** The owner dropped the release gate OQ2 (`docs/architecture/runner-privilege.md` section 4)
on 2026-12-25, so sub-PR 3D merges once the review and the Phase 3 VM lab are green. Owner, 2026-12-25: no release yet; finish all work first.

## What changes

- The runner runs as the system user `webkit-runner` with no capability at all (CapEff, CapPrm, CapBnd 0), through the
  setup-installed drop-in `webkit-runner.service.d/20-runner-user.conf`. The state directory is owned by that user,
  `/run/webkit-runner` is setgid `2750` (group root), and the launcher socket is group `webkit-runner`.
- `packaging/postinst` creates the user and runs `webkit-runner setup --runner-user --no-restart` after the Phase 2 flip,
  then restarts the runner once through the drain probe. Skips and failures print why, never fail the install, and leave
  the host on Phase 2.
- A runner under systemd refuses the `in_process` catalog model (exit status 8) when it **has catalog entries** and is not
  in a container. The container image and system containers (LXC, LXD, Proxmox, nspawn; as `setup` detects them:
  `/run/systemd/container`, `/.dockerenv`, PID 1's environment) keep it (owner decision, 2026-12-25), and so does a runner without
  catalog entries. `setup` records the container verdict in
  `/etc/webkit-runner/container` (bound to `/etc/machine-id`, refreshed at every runner start by the drop-in `05-record-container.conf`) for the runner (the runner cannot detect a system container from inside its unit).
- Plain `setup` fails early (exit status 9), restarting nothing, for a machine that would end in that refusal, **after installing
  the launcher units** so that the command it names, `setup --catalog-launcher`, works; `setup --catalog-launcher --undo` is
  refused there unless `--no-restart` or a pinned `"launcher"`. `postinst` goes on to the Phase 2 flip on status 9 and fails, before
  any restart, if the flip does not switch the host. `postinst` decides "container" from the marker `setup` just wrote, not from
  `systemd-detect-virt`.
- `setup --runner-user` also installs the launcher drop-in `cronhub-task-launcher.service.d/20-runner-group.conf`
  (`SupplementaryGroups=webkit-runner`), which makes `/proc` with `hidepid=2,gid=<webkit-runner gid>` work (lab finding F1).
- `setup --runner-user --undo` leaves `/etc/webkit-runner/runner-user.disabled`: later package upgrades skip the Phase 3 flip
  until `webkit-runner setup --runner-user` is run again (lab review N2).
- Phase 3 follows Phase 2 in a **separate** upgrade: a host that this install has just moved to Phase 2 gets Phase 3 at the
  next upgrade.
- An existing `webkit-runner` account is adopted only if it is a locked, nologin, system-uid account with no home and a
  group of its own.

## Release checklist

The OQ2 gate (no `in_process` runner in the fleet view, 30 days after the Phase 2 release, fallback date) was dropped by
the owner on 2026-12-25. Do not tag until the owner says so and every line below is ticked, with the evidence next to it.

Evidence last checked on 2027-01-01 against master `45b5654` (PR #119): **three of four lines are ticked, one is open.** A
ticked line means that its linked evidence exists; the limits of that evidence are under "Open before release".

- [ ] The server release that contains **d059be6** (T13 digest baseline, D1) is deployed and approved **before any runner is
      upgraded** (this is also the "server release" of the ordering section below: one line, not two).
      **Open.** The code is on master ([PR #68](https://github.com/hieunyit/webkit-plugins/pull/68)), but the repository has no tag and
      no release, and holds no record of a deployment or an approval.
- [x] The **Phase 3 lab is green** (`lab/phase3`: F3, F4, L255, SOCK, MIG, STATE-REFUSE, ROLLBACK, UPGRADE, on Ubuntu
      20.04/22.04/24.04, Debian 11/12, Rocky 8/9; results under `docs/lab/results/phase3`).
      Evidence: all eight proofs PASS on all seven distros, [phase3-lab-plan.md](../lab/phase3-lab-plan.md) "Product results", on the 3D
      branch with PR #77 (merge `93128c7`). On master `c113c52` they were repeated on the three Ubuntu versions only, all PASS:
      [phase3-recheck-2026-12-27.md](../lab/phase3-recheck-2026-12-27.md).
- [x] The review of 3D is green (evidence: review link).
      **Reviewed by Claude (an AI model, a Claude Code session), not by a person. The owner decided on 2027-01-01 that a Claude review is enough
      for this line.** It covered `cmd/webkit-runner` up to master `c113c52` (PR #71 `09d3764..60f2b06`, #91, #94, #95) and was not repeated
      on the fix `c13975b` (check (g)), which was written by the same session. Evidence: [phase3-3d-review.md](phase3-3d-review.md),
      2026-12-28: no blocking finding, three low ones, one of them fixed.
- [x] Sub-PRs 3A to 3C are merged; this branch is merged with them and the tests pass (`go test ./cmd/webkit-runner`).
      The sub-PRs are merged: 3A [#66](https://github.com/hieunyit/webkit-plugins/pull/66), 3B [#65](https://github.com/hieunyit/webkit-plugins/pull/65),
      3C [#67](https://github.com/hieunyit/webkit-plugins/pull/67), 3D [#71](https://github.com/hieunyit/webkit-plugins/pull/71). Evidence: the branch merged
      as [PR #119](https://github.com/hieunyit/webkit-plugins/pull/119) (merge `45b5654`); its CI run, job `backend` (the package with `-race`, and two
      root-only tests as root), passed on head `0701412`:
      [run 53072370423](https://github.com/hieunyit/webkit-plugins/actions/runs/53072370423/job/164342588084).

## Open before release

**Required by the checklist:** the server release (deployed and approved), and the owner's word to tag.

**Closed on 2026-12-28:** the `POSTINST` and `Q4` container proofs (the harness was out of date, now 19 of 19 PASS), check (g) with plain
`hidepid=2` in a VM (#94, #95), the operator cancel with the fixed runner (#91), VM + Phase 3 + the real backend (Ubuntu 22.04, 24.04, Rocky 8, 9), and the first VM run on
Ubuntu 24.04. Evidence: [phase3-real-backend-2026-12-28.md](../lab/phase3-real-backend-2026-12-28.md) and
[phase3-recheck-2026-12-27.md](../lab/phase3-recheck-2026-12-27.md).
These results predate #110 (the protocol floor), #111 (core-managed runner registration) and `a176b4f` (the gid_map-aware hidepid check). They were
repeated on 2027-01-01 on master `45b5654` with the release packages, and the package steps again after #122: [phase3-rerun-2027-01-01.md](../lab/phase3-rerun-2027-01-01.md).

**Gaps in the evidence** (not checklist lines; the owner decides which of them must be closed before the tag):

| Gap | State |
|---|---|
| Debian 11, 12 on the release tree | Not repeated since `93128c7` (containers). PRs #91, #94, #95 and `c13975b` changed the runner after it. The lab host of this check could not reach the Debian mirrors |
| Rocky 8, 9 on the release tree | Real backend with SELinux enforcing: done on 2026-12-28 and again on 2027-01-01. The container proofs, the `/proc` check, reboot, mixed versions and downgrade were not repeated there since the VM labs before #91, #94 and #95 |
| Debian 11 and 12 in a VM | Never run |
| One-line installer (`install.sh`, #123) | Not run in a VM. Its fresh-host marker (#122) was, on Rocky 8 and 9 |
| Other VM-only items | RHEL 8 `RestrictSUIDSGID`; `SocketGroup=` with a missing group; socket restart with a running task; the 200-run latency gate and catalog parity under the Phase 3 unit; the spool after migration |
| Two low findings of the 3D review | Start limit of the launcher, and `--undo` during a crash loop: see the operator notes below |

## Ordering: server before runners

1. Deploy and approve the plugin (server) release **first**. Runners advertise capabilities (`catalog_launcher/1`,
   `catalog_digest/1`, `local_run_as/1`); a server that does not know a member refuses the heartbeat, which the runner logs
   and retries (it no longer steps down: superseded 2026-12-28, compatibility removed in #104–#108, no older deployments),
   so the fleet view stays stale until the server is upgraded.
2. Then upgrade runners, in the waves of the pilot runbook. Within a host the order is the one in `postinst`: setup,
   launcher restart, Phase 2 flip, user creation and Phase 3 flip, one drain probe, one runner restart.
3. Never roll runners back below Phase 3 before `setup --runner-user --undo` (see the README).

## T13 digest baseline note

> **Superseded 2026-12-28 (no older deployments):** there is no deployed server without d059be6 to protect against. The note is kept as the record of the release ordering at the time; for new installs the baseline is simply the server's behaviour.

Server release d059be6 (D1) makes the first digested `code_ref` of a **root** catalog entry that the runner has already
started as root a **silent baseline**: the digest is recorded and no incident opens. Only a **new** root entry (a first start)
or a **later change of the digest** under the same task and policy versions raises `root_new_digest` (critical, always
notified). So the runner upgrade of this release does not flood on-call, provided the server already has d059be6; without it
the first digested heartbeat opens one `root_new_digest` per root entry per runner. That is why the server release comes
first (checklist above). The digest is advisory (a compromised runner can hide it).

## Operator notes

- Upgrade, verify and rollback: runner README "Phase 3", pilot runbook row P13.
- **Fresh install, or a Phase 1 host that goes straight to this release, with catalog entries:** `webkit-runner setup`
  (installs the launcher units, exits 9), `systemctl restart cronhub-task-launcher.service` if it ran, `webkit-runner setup
  --catalog-launcher`, restart the runner through a drain, and `webkit-runner setup --runner-user` (or the next upgrade). The package
  does the first and the third step itself on a lab distribution; on any other it stops before a restart and prints this.
- The user is never added to another group (`docker`, `libvirt`, `lxd`, `adm`, `sudo`...). Group membership that comes from
  NSS (sssd, LDAP) is not seen by the reserved-group check; the post-restart check of `setup --runner-user` reads `Groups:`
  and fails unless it is **empty, or only the `webkit-runner` gid** (`initgroups` adds the primary group; the lab shows
  `groups [997]`). Any other group fails it.
- `/proc` mounted with `hidepid=1|2|invisible` is supported under Phase 3 **only with the `gid=` exemption** naming the
  `webkit-runner` group: `hidepid=2,gid=<webkit-runner gid>`. `setup --runner-user` installs the launcher drop-in that puts the
  launcher in that group too. With plain `hidepid` (no `gid=`: the kernel then exempts only group 0, which the runner is not in; the launcher, root, is) the runner logs a clear `proc_hidepid` failure, stays up with the
  catalog withheld, and `setup --runner-user --check` fails. A launcher that still refuses the runner shows as
  `launcher_peer_refused` in the runner log.
  This is about the `/proc` the units see: on systemd 247+ with kernel 5.8+ (Rocky 9, Ubuntu 22.04) `ProtectKernelTunables=`
  and `ProtectControlGroups=` give them a procfs without the host's `hidepid=`, so plain host `hidepid=2` does not affect them,
  while on a kernel older than 5.8 the units see the host's mount; `setup --runner-user` (check (g)) measures the runner's and
  the launcher's namespace and, when the host's `/proc` has `hidepid`, also probes the unit's current settings with
  `systemd-run`, instead of reading the operator's shell (lab finding F3).
  A running launcher is read from `/proc/<MainPID>/mountinfo` and its unit's `PrivatePIDs=` (unreadable settings fail). The
  launcher is socket-activated and usually stopped: it then passes on the host view when the host's `/proc` hides nothing and
  its unit sets no `ProtectProc=`, `ProcSubset=` or `PrivatePIDs=`; otherwise check (g) probes it in a transient unit as root
  with the launcher unit's sandbox properties and capability bounding set plus the `webkit-runner` group, and a probe that
  fails (or an unreadable or empty `CapabilityBoundingSet=`) fails the check (fail closed). After the switch restarts
  the runner, the flip measures the new process the same way: a hidden `/proc` makes `setup --runner-user` exit non-zero with
  a `[FAIL] /proc` line and no "restarted" success line (the runner stays on the new user; fix `/proc` or run `--undo`). With
  `--no-restart` (postinst), or when the runner was not active before the flip, there is no restart and nothing more is
  measured. `PrivatePIDs=yes` (systemd 257 and later) on the runner or the launcher unit gives it a PID namespace of its own,
  in which it sees none of the other's processes: check (g) fails for it. Older
  systemd has no `PrivatePIDs=` and shows nothing for it; that is not an error.
- **Rollback sticks.** `setup --runner-user --undo` writes `/etc/webkit-runner/runner-user.disabled` (root-owned, 0644);
  `postinst` prints "runner-user flip skipped" and keeps the host on Phase 2 while it exists (read like the container marker: a
  regular file, no link, root-owned, not writable by others; anything else is reported and ignored). `setup --runner-user` removes it.
- **Rollback of a runner that does not stay up:** `--undo` refuses while systemd keeps restarting the runner. Run `systemctl stop webkit-runner`
  first, then `webkit-runner setup --runner-user --undo`, then `systemctl start webkit-runner` (the command does not start a runner it found stopped).
- **Several switches or package runs within 10 seconds** can hit systemd's start limit for the task launcher (5 starts in 10 s): its socket
  stays failed, or `postinst` exits 1. Run `systemctl reset-failed cronhub-task-launcher.socket cronhub-task-launcher.service`, then
  `systemctl start cronhub-task-launcher.socket`, and repeat the command.
- **Re-running `postinst`** (`apt --reinstall`, `dpkg --configure -a`) does Phase 3 in the same release for a host that already
  has the Phase 2 drop-in; the "one phase per release" rule holds only for the run that installs that drop-in.
- **D3 digests:** an executable only root can read (`0711`, `0700`) runs under Phase 3 but gets no catalog digest (the runner user
  cannot read it; the check stats the file only), so `root_new_digest` does not cover it. The coverage drops for those entries.
- **Root working directories:** a custom `allow_root.working_dir`, or a root entry's `working_dir`, below a root-only `0700`
  parent gives a false `root_dir_refused` or `config_refused` under Phase 3. Use a world-searchable parent. `--check` does not
  look at these paths.
- Hosts that stay on Phase 2 are expected and safe: other distributions (with the Phase 2 drop-in installed by hand), containers, runners without catalog entries. A host with catalog entries that is `in_process` outside a container is not: plain `setup` fails and the old runner keeps running until it is fixed.
