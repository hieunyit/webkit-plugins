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

Evidence last checked on 2026-12-27 against master `8156859`: **two of four lines are ticked, two are open.** A ticked line means
that its linked evidence exists; the limits of that evidence are under "Open before release".

- [ ] The server release that contains **d059be6** (T13 digest baseline, D1) is deployed and approved **before any runner is
      upgraded** (this is also the "server release" of the ordering section below: one line, not two).
      **Open.** The code is on master ([PR #68](https://github.com/hieunyit/webkit-plugins/pull/68)), but the repository has no tag and
      no release, and holds no record of a deployment or an approval.
- [x] The **Phase 3 lab is green** (`lab/phase3`: F3, F4, L255, SOCK, MIG, STATE-REFUSE, ROLLBACK, UPGRADE, on Ubuntu
      20.04/22.04/24.04, Debian 11/12, Rocky 8/9; results under `docs/lab/results/phase3`).
      Evidence: all eight proofs PASS on all seven distros, [phase3-lab-plan.md](../lab/phase3-lab-plan.md) "Product results", on the 3D
      branch with PR #77 (merge `93128c7`). On master `8156859` they were repeated on the three Ubuntu versions only, all PASS:
      [phase3-recheck-2026-12-27.md](../lab/phase3-recheck-2026-12-27.md).
- [ ] The independent review of 3D is green (evidence: review link).
      **Open: no review link.** The description of [PR #71](https://github.com/hieunyit/webkit-plugins/pull/71) reports "MERGE-READY: YES",
      but the pull request has no review or comment, and the review itself is not in the repository.
- [x] Sub-PRs 3A to 3C are merged; this branch is merged with them and the tests pass (`go test ./cmd/webkit-runner`).
      Evidence: 3A [#66](https://github.com/hieunyit/webkit-plugins/pull/66), 3B [#65](https://github.com/hieunyit/webkit-plugins/pull/65),
      3C [#67](https://github.com/hieunyit/webkit-plugins/pull/67), 3D [#71](https://github.com/hieunyit/webkit-plugins/pull/71); CI on master
      `8156859`, [job `backend`](https://github.com/hieunyit/webkit-plugins/actions/runs/52102248268/job/161105686796) (runs the package with
      `-race`, and two root-only tests as root).

## Open before release

**Required by the checklist:** the server release (deployed and approved), a link to the independent review of 3D, and the owner's word to
tag.

**Gaps in the evidence** (not checklist lines; the owner decides which of them must be closed before the tag):

| Gap | State |
|---|---|
| Container lab on the release tree | Debian 11/12 and Rocky 8/9 not repeated since `93128c7`; PRs #71 (fix round), #91, #94 and #95 changed the runner after it |
| `POSTINST` and `Q4` container proofs | FAIL on `8156859` because the harness predates the container marker (N5), not because of a product defect found; `lab/phase3/body.sh` needs an update ([re-check](../lab/phase3-recheck-2026-12-27.md)) |
| Check (g), finding F3 (#94, #95) | Fixed after the VM labs and not run in a VM since. The plain `hidepid=2` proof `F1-PLAIN` is still recorded as FAIL on Rocky 9 and Ubuntu 22.04 ([round 3](../lab/phase3-vm-lab-2026-12-29-rocky9-jammy.md)); its criterion does not fit those systems, so it needs a new one |
| Operator cancel (#91) | Fixed; the lab that measured 37 to 38 s was not repeated with the fixed runner ([mixed versions](../lab/mixed-versions-2026-12-29.md), O2) |
| VM + Phase 3 + real backend | **Never run together**, see below |
| VM coverage | Phase 3 ran in VMs on Ubuntu 20.04, 22.04 and Rocky 8, 9. Not on Ubuntu 24.04, Debian 11 or 12 |
| Other VM-only items | RHEL 8 `RestrictSUIDSGID`; `SocketGroup=` with a missing group; socket restart with a running task; the 200-run latency gate and catalog parity under the Phase 3 unit; the spool after migration |

### VM + Phase 3 + real backend

The two halves were tested apart: the VM labs used the stand-in center `lab/r3r4/fakecenter.py`, and the mixed-versions lab used the real
plugin with container runners that have no systemd, no launcher and no runner-user flip. So no run shows a Phase 3 runner doing managed
scripts or root tasks against the real server, or a real enrollment and renewal with the state owned by `webkit-runner`. A run needs:

1. **A host** with Docker, QEMU and access to the image and package mirrors. `/dev/kvm` is not required but `lab/vm/vm.sh` always uses
   TCG, 20 to 50 times slower than hardware; using KVM needs a change there.
2. **The backend**: PostgreSQL, Redis and Webkit with the plugin from the release tree, as in
   `docs/lab/results/mixed-versions/harness/compose.yml`, with one replica.
3. **Network and TLS**: the harness publishes the backend on the host's `127.0.0.1`, which a guest reaches as `10.0.2.2` (QEMU user
   network). The server certificate (`certs.sh`) lacks that address and needs it as a SAN; the guest needs that CA.
4. **Harness work**: `lab/vm/p3vm-proofs.sh` starts the stand-in and drives it with `labctl.py`. It needs a mode with a real enrollment
   token and jobs triggered through the API. The driver `mixlab` covers catalog jobs only; managed scripts and root tasks must be added.
5. **Packages** from the release tree and from the Phase 2 tree `dabe590`, for a real upgrade.
6. **Scenarios**: enroll on Phase 2, upgrade to Phase 3, then catalog, account and root runs, cancel, credential renewal, the capabilities in
   the fleet view, lease loss, and `--undo`. At least one guest with SELinux (Rocky 9) and one Ubuntu.

## Ordering: server before runners

1. Deploy and approve the plugin (server) release **first**. Runners advertise capabilities (`catalog_launcher/1`,
   `catalog_digest/1`, `local_run_as/1`); a server that does not know a member refuses it with 422 `unknown_field`, and
   the runner steps down one heartbeat level and probes again every 10 minutes. That works, but it hides the fleet-view
   state the rollout is watched by.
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
  launcher in that group too. With plain `hidepid` (no `gid=`) the runner logs a clear `proc_hidepid` failure, stays up with the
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
- **Re-running `postinst`** (`apt --reinstall`, `dpkg --configure -a`) does Phase 3 in the same release for a host that already
  has the Phase 2 drop-in; the "one phase per release" rule holds only for the run that installs that drop-in.
- **D3 digests:** an executable only root can read (`0711`, `0700`) runs under Phase 3 but gets no catalog digest (the runner user
  cannot read it; the check stats the file only), so `root_new_digest` does not cover it. The coverage drops for those entries.
- **Root working directories:** a custom `allow_root.working_dir`, or a root entry's `working_dir`, below a root-only `0700`
  parent gives a false `root_dir_refused` or `config_refused` under Phase 3. Use a world-searchable parent. `--check` does not
  look at these paths.
- Hosts that stay on Phase 2 are expected and safe: other distributions (with the Phase 2 drop-in installed by hand), containers, runners without catalog entries. A host with catalog entries that is `in_process` outside a container is not: plain `setup` fails and the old runner keeps running until it is fixed.
