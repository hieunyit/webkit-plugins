# CronHub Phase 3 lab plan and baseline (runner as `webkit-runner`), sub-PR 3L

Lab harness for Phase 3 of `docs/architecture/runner-privilege.md` (the runner runs as the non-root user `webkit-runner`,
`CapabilityBoundingSet=` empty). Harness only: no product code. The product proofs need 3A (ownership, state trust,
non-root `run`), 3B (sockets, peer policy, `hidepid`), 3C (`setup --runner-user`, `migrate-state`) and 3D (postinst); they
print `SKIP: needs 3A/3B/3C` on a binary without them. **They have run against the real product: see "Product results"
below** (branch `test/cronhub-p3-lab-product`, based on `feat/cronhub-p3d-release` e78f0d8). The baseline (the "before"
column) and the **fixture** runs check the systemd and kernel facts the design relies on. Defensive permission probes only:
no exploit payloads (`kill(pid, 0)` and one `connect()`/`open()` per probe, connect-only for sockets, nothing sent). A signal
to PID 1 is sent only after `kill(1, 0)` returned `EPERM`: then `SIGRTMIN+22` (systemd's debug log level, restored by
`+23`) must be `EPERM` too. `SIGRTMIN+1` is never sent (it isolates `rescue.target`).

The container 19/19 was run on `d375191` and not re-run on `60f2b06` (master with PR #71); the VM round 2 (`docs/lab/phase3-vm-lab-2026-12-28.md`, tree `e412a18`) covers the fix-round changes.

Base of the baseline and fixture runs: `origin/master` dabe590 (Phase 1 and 2). The product runs below use `feat/cronhub-p3d-release` e78f0d8.
Host: kernel 6.8, cgroup v2, Docker. Containers and images are `cronhub-p3lab-*` and are removed (images are kept until
`docker rmi $(docker images -q 'cronhub-p3lab-img-*')`).

## Matrix

Result kinds: **BASE** = observed on the current product unit (P1: `CapabilityBoundingSet=SETUID SETGID KILL`) and the
Phase 2 unit (P2: empty bounding set, uid 0); **FIX** = a Phase 3 *fixture* unit (`lab/units/webkit-runner.service.d/20-runner-user.conf`,
written from the ADR, not the product drop-in; it proves facts about systemd, not about the runner); **PRODUCT** = the real
Phase 3 runner (skipped until 3A to 3C).

| Proof | What | Runs today | Gate (skips when) |
|---|---|---|---|
| `BASE-P1`, `BASE-P2` | probe set from the current and the Phase 2 unit ("before") | yes, 7 distros | none |
| `F3-FIX`, `F3` | privileged probes denied: `/run/docker.sock` (root:docker 0660), `ssh_host_ed25519_key`, `/etc/shadow`, bus, `/proc/<pid>/root` routes to another user's process (connect and open for write), journald varlink socket (connect only) | FIX yes; PRODUCT runs | `setup --runner-user` |
| `F4-FIX`, `F4` | `kill(1,0)`, `kill(root process,0)` and (sent only after the first `EPERM`) `kill(1,SIGRTMIN+22)` are `EPERM` | FIX yes; PRODUCT runs | `setup --runner-user` |
| `L255-FIX`, `L255` | `User=webkit-runner` with an empty bounding set starts; `CapBnd`/`CapEff`/`CapPrm` 0, `NoNewPrivs` 1, `Seccomp` 2 (the systemd 255 `CAP_SETUID` interaction is moot with no capability) | FIX yes, all distros (255 = Ubuntu 24.04); PRODUCT runs | `setup --runner-user` |
| `SOCK-FIX`, `SOCK` | `/run/webkit-runner` is `2750 webkit-runner:root`, socket `0660`; a bounded uid 0 helper (`SETUID SETGID WAKE_ALARM`) connects; `labuser` gets `EACCES`; a full-capability root service reaches the socket at DAC level (its refusal is the peer check, only testable with the product) | FIX yes (tmpfiles + stand-in listener); PRODUCT runs | `setup --runner-user` |
| `STATE-FIX` | `StateDirectory=` recursive-chown skip (finding 0.1): a root-created file in a runner-owned top directory stays root-owned after a restart; a unit without `User=` chowns everything back to root | yes, 7 distros | none |
| `STATE-REFUSE` | the same file: the runner names it and refuses to start | runs (product) | `setup --runner-user` |
| `MIG` | `migrate-state --to-user/--to-root` on a non-default `state_dir` (a config copy under `/etc/webkit-runner`; the runner is stopped, the command refuses an active unit): refusals for symlink, hardlink, FIFO, setuid file and a live runner-uid process; nothing outside the dir changes; group/other-writable entries and a POSIX ACL are repaired (#69); `--to-root` gives it back | runs (product) | `migrate-state` help mentions `to-user` (Go prints `-to-user`) |
| `ROLLBACK` | Phase 3 up, then `setup --runner-user --undo` (runner root, state root, drop-in, tmpfiles file and socket variant gone), then `setup --catalog-launcher --undo` (Phase 1 bounding set). Old-binary downgrade is not run (VM/manual) | runs (product) | `setup --runner-user` |
| `UPGRADE` | from Phase 2: `drain --wait` honoured with a 25 s attempt in flight (it reports `succeeded`), then `setup --runner-user`; runner user and `credentials.json` owner after; a new script succeeds. Credential renewal after migration and the spool are manual steps (short-expiry certificate from `lab/r3r4/fakecenter.py`) | runs (product) | `setup --runner-user` |
| `POSTINST`, `POSTINST-W` | the real `packaging/postinst` from a Phase 2 host: first unmodified in the container (the container gate must skip the flip and create no user), then with only that shell gate stubbed (see below): user created, `setup --runner-user` runs, one runner restart, runner `webkit-runner` with `CapEff` 0, `/run/webkit-runner` 2750, a catalog task as `labuser` succeeds through the launcher. `-W` adds a lab `systemctl` wrapper that waits 2 s after the launcher `try-restart` (race below) | runs (product) | `setup --runner-user` |
| `Q4`, `Q4-W` | pre-Phase-2 host: the first postinst must install Phase 2 only (no user, no Phase 3 drop-in, one restart, "just switched to Phase 2"), the second Phase 3 (user, drop-in, one restart, runner `webkit-runner`) | runs (product) | `setup --runner-user` |
| `SELINUX` | `/run/webkit-runner` label and zero AVCs for tmpfiles labelling, the helper's connect through the setgid dir and the runner's connect to the group socket | skips (containers have no SELinux; VM only) | SELinux enforcing and `setup --runner-user` |

Gates look at what the binary offers (`setup --help` mentioning `runner-user`, or `setup --runner-user --check` not being an
unknown flag; `migrate-state --help` mentioning `to-user`), never at a version number.

Not in this harness yet (still to write once 3A to 3C land, listed in the plan section 4): R12/R13 and V6 repeats with the
non-root runner, catalog parity and the 200-run latency gate under the Phase 3 unit, mixed-version cases (N+1 root runner
against an N+2 launcher, N+1 to N+3, runner uid against an old launcher), `hidepid=2` (remounts `/proc`: VM only),
the tmpfiles-before-socket reboot test, `SocketGroup=` with a missing group, the socket restart with a running task, and
`MemoryLimit=` on v1/hybrid. These need the VM lab (`lab/vm`, Rocky 8 and Ubuntu 20.04) and cannot run in containers.

## How to run

```
lab/phase3/run.sh                                # all seven distros, every proof; needs only Docker
lab/phase3/run.sh ubuntu:24.04 rockylinux:9      # some distros
lab/phase3/run.sh --proofs "BASE-P1 F3-FIX" debian:12
lab/phase3/run.sh --bin DIR ...                  # use a prebuilt DIR/webkit-runner and DIR/webkit-runner.service
```

Output goes to `docs/lab/results/phase3/<distro>/` (`proofs.jsonl`, `proofs.log`, `env.txt`, `probe-*.json`, `setup.log`, `migrate.log`, `postinst-*.log`); a skipped proof
has `"pass": null` and a `skip` reason. Same flags as `lab/r3r4` (`--cgroupns=private`, tmpfs, `SYS_ADMIN`, seccomp and
AppArmor unconfined). Nothing needs sudo or host root. In the VM lab the same `lab/phase3/body.sh` is appended by
`lab/vm/run-proofs.sh` (`lab/vm/run.sh` stages `lab/phase3` and `lab/units`): `VM_WORK=<dir> lab/vm/run.sh rocky8 BASE-P1 STATE-FIX SELINUX ...`.
The VM path is written but **not run** here (it needs QEMU images and a long boot; see `lab/vm/README.md`). Host root would be
needed only for things this lab avoids: `hidepid` on the host `/proc`, a reboot test on the host.

`run.sh` builds a throwaway CA and runner certificate and mounts `lab/r3r4` (the stand-in center `fakecenter.py`/`labctl.py`, whose setup block `proofs.sh` runs first, as `lab/vm/run-proofs.sh` does), `lab/units` and `cmd/webkit-runner/packaging` (the postinst). Container flags add `SYS_PTRACE` to the r3r4 set: `setup` reads `/proc/<pid>/exe` of the launcher (a root process with a reduced capability set) and gets EACCES without it. The image also carries `acl` (`setfacl`, for the #69 repair proof).

Files: `lab/phase3/{run.sh,proofs.sh,body.sh,probe3.py,connect.py,listener.py}`; fixtures `lab/units/webkit-runner.service.d/20-runner-user.conf`,
`lab/units/cronhub-task-launcher.socket.d/20-runner-group.conf`, `lab/units/tmpfiles.d/webkit-runner.conf`.
`TestShippedUnitsSetNoUserOrGroup` scans a fixed list that does not include these drop-ins (they are not `webkit-runner.service`
itself), so it still passes; 3C decides whether to add the drop-in directory to that list.

## Baseline results (2026-12-25, 7 distros, all `BASE-*`, `*-FIX` pass)

Probe results ("allowed" means the call succeeded; the rest is the errno). Identical on all seven distros except where noted.

| Probe | P1 current unit (uid 0, SETUID SETGID KILL) | P2 Phase 2 unit (uid 0, no caps) | Phase 3 fixture (uid `webkit-runner`, no caps) |
|---|---|---|---|
| `kill(1, 0)` | allowed | allowed | `EPERM` |
| `kill(1, SIGRTMIN+22)` | not sent (`kill(1,0)` succeeded) | not sent | `EPERM` |
| `kill(<root process>, 0)` | allowed | allowed | `EPERM` |
| connect `/run/docker.sock` (root:docker 0660) | allowed (owner) | allowed (owner) | `EACCES` |
| open `/etc/ssh/ssh_host_ed25519_key` (0600 dummy) | allowed | allowed | `EACCES` |
| open `/etc/shadow` | allowed; `EACCES` on Rocky 8/9 (mode 0000) | same | `EACCES` |
| connect system bus (hidden by the unit) | `EACCES` | `EACCES` | `EACCES` |
| connect `/run/systemd/private` (hidden) | `ENOENT` | `ENOENT` | `ENOENT` |
| `/proc/<labuser pid>/root` bus connect, write-open of `/etc/passwd` and of a user file | `EACCES` | `EACCES` | `EACCES` |
| `chmod u+s` on a state file (`RestrictSUIDSGID`) | `EPERM` | `EPERM` | `EPERM` |
| connect journald varlink socket (nothing sent) | informational: `ok` for root, `ENOENT` on Rocky 8 | same | `EACCES` (Rocky 8: `ENOENT`) |
| `CapBnd` / `CapEff` | `e0` / `e0` | 0 / 0 | 0 / 0 |

So the "before" column of F4 is as the ADR says: **`kill(1)` is accepted today (`kill(1,0)` succeeds in the current and Phase 2 units; no acting signal is sent) and is `EPERM` as
a non-root user.** The bus, `/proc/<pid>/root` and `RestrictSUIDSGID` rows are already closed in Phase 1 and 2 by the unit
(the F2 column), so Phase 3's added value is the rows in between: signals to root processes and PID 1, root-owned sockets that
root owns, `ssh_host_*_key` and other root-only files.

Other results:

| Check | Result |
|---|---|
| `L255-FIX` | passes on all seven distros, Ubuntu 24.04 (systemd 255.4) included: `User=webkit-runner` with an empty bounding set starts, uid 997 (the system uid differs per distro), `CapBnd`/`CapEff`/`CapPrm` 0, `NoNewPrivs` 1, `Seccomp` 2 |
| `SOCK-FIX` | all seven: dir `2750 webkit-runner:root`, socket `660 webkit-runner:root` (group inherited from the setgid directory), bounded uid 0 helper `ok`, `labuser` `EACCES`, full-capability root `ok` at DAC level |
| `STATE-FIX` | all seven, systemd 239 (Rocky 8), 245, 247, 249, 252 (Debian 12, Rocky 9), 255: the skip exists exactly as finding 0.1 says (root file and root subdir stay root-owned inside the runner-owned top), and a unit without `User=` chowns the whole tree back to root. Containers on a cgroup v2 host; the pure cgroup v1 case of Rocky 8 remains a VM item |
| `RestrictSUIDSGID` on systemd 239 | honoured in the Rocky 8 container (`chmod u+s` is `EPERM`); the container shares the host kernel, so the VM check on a real RHEL 8 guest is still required |
| Product proofs `F3 F4 L255 SOCK STATE-REFUSE MIG ROLLBACK UPGRADE`, and `SELINUX` | skipped (`SKIP: needs 3A/3B/3C`; `SELINUX` also needs an enforcing guest) |

## Product results

### Re-run with the launcher-race fix (2026-12-25, product = 3D e78f0d8 merged with PR #77, commit d375191)

The bug below is fixed in PR #77 (`launcherBinaryProblem` waits up to 5 s for MainPID and `exe` to settle). The branch merges
`origin/fix/cronhub-launcher-exe-race` into the 3D branch (merge commit 93128c7; the conflicts in `setupDeps`, `realSetupDeps` kept the 3D
container fields and the fix's `now`/`sleep`/`readlink`; `go test -p 1 ./cmd/webkit-runner` passes outside Docker's `/.dockerenv`, which the
container-verdict tests would otherwise see). All proofs were run again on all seven distros with the rebuilt binary:
**every proof in the table below is PASS on all seven, including `Q4` as shipped (no `systemctl` wrapper)**, `POSTINST`, and `UPGRADE`/`ROLLBACK`.
`Q4`: first postinst installs Phase 2 only (drop-in yes, no user, no Phase 3 drop-in, one restart, "just switched to Phase 2" printed, runner root with an empty
bounding set); second installs Phase 3 only (user created, drop-in, one restart, runner `webkit-runner` with `CapEff` 0). The race counter in the postinst logs is 0 on
every distro. `env.txt` now reports `migrate-state: 1 help lines` (grep corrected). `POSTINST-W` and `Q4-W` (with the lab `systemctl` wrapper) are kept as control rows and also pass.
The table below is the first run (against the unfixed e78f0d8); only its `Q4` row changes: FAIL becomes PASS with the fix.

### First run (2026-12-25, branch `test/cronhub-p3-lab-product`, product = `feat/cronhub-p3d-release` e78f0d8, PR #71)

Real `webkit-runner` built from that tree, run in seven systemd containers (host kernel 6.8, cgroup v2, no SELinux) against the
stand-in center. `PASS` / `FAIL` / `SKIP` per distro (`-` would mean not run); evidence in `docs/lab/results/phase3/<distro>/`.
systemd: Ubuntu 20.04 245, 22.04 249, 24.04 255, Debian 11 247, Debian 12 252, Rocky 8 239, Rocky 9 252.

| Proof | ubuntu 20.04 | ubuntu 22.04 | ubuntu 24.04 | debian 11 | debian 12 | rocky 8 | rocky 9 |
|---|---|---|---|---|---|---|---|
| `BASE-P1`, `BASE-P2` (before) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `F3-FIX` `F4-FIX` `L255-FIX` `SOCK-FIX` `STATE-FIX` (fixture) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `F3` privileged probes denied | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `F4` `kill(1,0)`, `+22` after EPERM, `kill(root,0)` all `EPERM` | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `L255` caps 0, NoNewPrivs 1, Seccomp 2 | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `SOCK` `2750` dir, `0660` socket, helper ok, `labuser` `EACCES` | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `STATE-REFUSE` | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `MIG` (refusals, #69 writable/ACL repair, `--to-root`) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `ROLLBACK` (`--runner-user --undo`, `--catalog-launcher --undo`) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `UPGRADE` (attempt in flight through drain) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `POSTINST` as shipped (Phase 2 host, container gate stubbed) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `POSTINST-W` (plus the 2 s launcher wait, lab only) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `Q4` as shipped (pre-Phase-2 host, two upgrades) | **FAIL** | **FAIL** | **FAIL** | **FAIL** | **FAIL** | **FAIL** | **FAIL** |
| `Q4-W` (plus the 2 s launcher wait, lab only) | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| `SELINUX` | SKIP | SKIP | SKIP | SKIP | SKIP | SKIP | SKIP |

`SELINUX` is not in the default list (needs an enforcing guest: VM only). ROLLBACK and UPGRADE use the r3r4 stand-in center in
all seven containers, so none of them is VM-only.

What the product proofs show (Ubuntu 24.04 and Rocky 8 numbers are representative; the others read the same):

- `F3`/`F4`/`L255`: under the product drop-in the probe unit runs as the system uid with `CapBnd`, `CapEff` and `CapPrm` 0, `NoNewPrivs` 1,
  `Seccomp` 2; `docker.sock`, the ssh host key, `/etc/shadow`, the bus, the `/proc/<pid>/root` routes and a journald connect are denied;
  `kill(1,0)` and `kill(root process,0)` are `EPERM`, and `SIGRTMIN+22` (sent only after the `EPERM`) is `EPERM`.
- `SOCK`: `/run/webkit-runner` is `2750 webkit-runner:root`, the exec socket `660 webkit-runner:root`; a bounded uid 0 helper connects,
  `labuser` gets `EACCES`. The product socket is `SOCK_SEQPACKET`: `connect.py` retries with that type on `EPROTOTYPE`.
- `STATE-REFUSE`: the runner names `/var/lib/webkit-runner/lab-root-created` ("is not owned by the webkit-runner user") and does not start.
- `MIG`: symlink, hardlink, FIFO, setuid file and a live runner-uid process are refused with "nothing was changed", nothing outside the
  directory changes; on a clean tree with 0666/0777/0664 entries and two POSIX ACLs: owners `webkit-runner`, modes 0700/0600, 0 ACL entries
  left, "repaired 4 group- or other-writable entries and 2 POSIX ACLs"; `--to-root` hands it back. `migrate-state` refuses while the unit is
  active and reads a config only from a root-protected directory (the proof stops the runner and puts its config copy in `/etc/webkit-runner`).
- `ROLLBACK`: `/run/webkit-runner` 2750 and the state directory are the runner's; after `--runner-user --undo` the runner is root with `CapEff` 0
  (Phase 2), the drop-in, tmpfiles file and socket variant are gone; after `--catalog-launcher --undo` it is root with `CapBnd` `e0` (Phase 1).
- `UPGRADE`: `drain --wait` returned 0 after 26 s with a 25 s attempt in flight; that attempt reported `succeeded`; after the flip the runner is
  `webkit-runner`, `credentials.json` belongs to it and a new script runs.
- `POSTINST`: the unmodified `postinst` in a container prints "runner-user flip skipped: running in a container" and creates no user
  (the Q2 rule works). With the shell gate stubbed (below) the real script creates `webkit-runner` (system uid, `/nonexistent`, `nologin`, no extra
  group), runs `setup --runner-user --no-restart`, restarts the runner once, which then runs as `webkit-runner` with `CapEff` 0 and `/run/webkit-runner`
  2750; a catalog task as `labuser` succeeds through the launcher (the script `id -u` is `labuser`, `CapEff` 0).
- `Q4-W`: first postinst on a Phase 1 host: Phase 2 drop-in installed, "this run just switched the host to Phase 2" printed, no user, no Phase 3 drop-in,
  one restart, runner root with an empty bounding set. Second postinst: user created, Phase 3 drop-in, one restart, runner `webkit-runner`.

### Product bug found (fixed in PR #77): `setup` races the launcher restart that `postinst` does just before it (`Q4` FAIL)

`packaging/postinst` runs `systemctl try-restart cronhub-task-launcher.service` (step 2) and then `setup --catalog-launcher --no-restart` (step 2b).
`launcherBinaryProblem` (`cmd/webkit-runner/setup_check_linux.go`) compares `/proc/<MainPID>/exe` of the launcher with the installed binary. A
`Type=simple` unit reports `MainPID` as soon as systemd forks, but until the sandbox is set up and `execve` runs, `exe` is still
`/usr/lib/systemd/systemd-executor` (systemd 255; the fork of systemd itself on older versions). Observed on Ubuntu 24.04 right after a restart:
`readlink /proc/$PID/exe` gives `/usr/lib/systemd/systemd-executor`, 0.3 s later `/usr/local/bin/webkit-runner`. So the check says "the launcher
process N does not run the installed /usr/local/bin/webkit-runner (replaced since it started)" and fails. Reproduced 5 of 5 times with a manual loop
(`systemctl try-restart ...; webkit-runner setup --catalog-launcher --check`) and in every postinst run on all seven distros
(`postinst-first.log`, `postinst-second.log`, `postinst-upgrade.log`).

Effects: the Phase 2 flip (2b) fails every time, so a pre-Phase-2 host is **never** moved to Phase 2 by the package, and therefore also never to Phase 3
(`Q4`: after the first and after the second postinst: no `10-catalog-launcher.conf`, no user, no `20-runner-user.conf`; the package install still exits 0 and prints
"the catalog-launcher flip did not happen ... stays on in_process"). On a host that is already on Phase 2 the same failure is harmless but prints that misleading
message (`POSTINST` passes: the Phase 3 step runs its own checks, which do not include the launcher process check). A VM or real host would behave the same:
the window is the sandbox set-up time of the launcher unit, not a container artefact. Not fixed here (lab only). Suggested fixes for the product session:
wait for `exe` to match (or for the unit to reach `active` with the exec done) in `launcherBinaryProblem`, or run the flip before the launcher `try-restart`,
or have `postinst` wait. `Q4-W`/`POSTINST-W` show the rest of the path is correct once the race is stepped around (a `systemctl` wrapper in the lab that sleeps 2 s after
the launcher `try-restart`); they are evidence about the remaining logic, not a substitute for the fix.

### How the postinst proofs differ from a real host

`postinst` skips both flips when `systemd-detect-virt --container` succeeds or `/.dockerenv` exists, and these containers are containers. `POSTINST` first runs the
script untouched (container gate proof), then with a `systemd-detect-virt` that exits 1 ahead of the real one in `PATH` and `/.dockerenv` removed for the run.
`setup` itself (plain, `--catalog-launcher`, `--runner-user`) needs no stub: it does not refuse in a container, and the runner's container marker only matters for the
`in_process` refusal. Everything else is the product. The host's `/proc/1/environ` and `/run/systemd/container` still say "docker", so `--record-container`
writes a `docker` marker at every runner start; that does not affect the launcher model. This is not a real package install (no dpkg/rpm): a real `apt`/`dnf`
upgrade, `dpkg --configure -a` re-run and the unattended-upgrades interaction stay VM items.

### Still VM-only (not run in containers)

Progress: `docs/lab/phase3-vm-lab-2026-12-28.md` closed on Ubuntu 20.04 and Rocky 8 (QEMU TCG): SELinux labels and AVCs (Rocky 8), real apt/dnf upgrade and downgrade after `--undo`, real cgroup v1/hybrid, `hidepid=2`, the tmpfiles-before-socket reboot test, mixed runner/launcher versions (not the real backend) and credential renewal. Still open are the items it lists under "Honest limits" (RHEL 8 `RestrictSUIDSGID`, `SocketGroup=` with a missing group, socket restart with a running task, the 200-run latency gate, spool after migration, apt on Ubuntu 24.04, Rocky 9). The list below is the original plan.

`SELINUX` (label of `/run/webkit-runner`, zero AVCs: Rocky VM, enforcing); a real package upgrade through `apt`/`dnf` on Ubuntu 24.04 and Rocky 9 (the container postinst
proof stubs the container gate); downgrade to an old binary after `--undo`; Rocky 8 and Ubuntu 20.04 with real cgroup v1/hybrid and RHEL 8 `RestrictSUIDSGID`; `hidepid=2`;
the tmpfiles-before-socket reboot test; `SocketGroup=` with a missing group; the socket restart with a running task; the 200-run latency gate and catalog parity under the Phase 3 unit;
mixed-version cases (N+1 root runner against an N+2 launcher, runner uid against an old launcher); credential renewal after migration and the spool. `env.txt` of this run counts
`migrate-state` help lines with a `--to-user` pattern (Go prints `-to-user`), so it shows 0 where the gate itself (fixed pattern) saw it; the harness grep is corrected in `proofs.sh`.
