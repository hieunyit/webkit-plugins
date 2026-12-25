# CronHub Phase 3 lab plan and baseline (runner as `webkit-runner`), sub-PR 3L

Lab harness for Phase 3 of `docs/architecture/runner-privilege.md` (the runner runs as the non-root user `webkit-runner`,
`CapabilityBoundingSet=` empty). Harness only: no product code. The runs that gate sub-PR 3D need 3A (ownership, state
trust, non-root `run`), 3B (sockets, peer policy, `hidepid`) and 3C (`setup --runner-user`, `migrate-state`), which do not
exist yet. Until then every product proof prints `SKIP: needs 3A/3B/3C`. What runs today is the **baseline** (the "before"
column) and **fixture** runs that check the systemd and kernel facts the design relies on. Defensive permission probes only:
no exploit payloads (`kill(pid, 0)` and one `connect()`/`open()` per probe, connect-only for sockets, nothing sent). A signal
to PID 1 is sent only after `kill(1, 0)` returned `EPERM`: then `SIGRTMIN+22` (systemd's debug log level, restored by
`+23`) must be `EPERM` too. `SIGRTMIN+1` is never sent (it isolates `rescue.target`).

Base: `origin/master` dabe590 (the product binary and `webkit-runner.service` are those of this commit, Phase 1 and 2).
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
| `F3-FIX`, `F3` | privileged probes denied: `/run/docker.sock` (root:docker 0660), `ssh_host_ed25519_key`, `/etc/shadow`, bus, `/proc/<pid>/root` routes to another user's process (connect and open for write), journald varlink socket (connect only) | FIX yes; PRODUCT skips | `setup --runner-user` |
| `F4-FIX`, `F4` | `kill(1,0)`, `kill(root process,0)` and (sent only after the first `EPERM`) `kill(1,SIGRTMIN+22)` are `EPERM` | FIX yes; PRODUCT skips | `setup --runner-user` |
| `L255-FIX`, `L255` | `User=webkit-runner` with an empty bounding set starts; `CapBnd`/`CapEff`/`CapPrm` 0, `NoNewPrivs` 1, `Seccomp` 2 (the systemd 255 `CAP_SETUID` interaction is moot with no capability) | FIX yes, all distros (255 = Ubuntu 24.04); PRODUCT skips | `setup --runner-user` |
| `SOCK-FIX`, `SOCK` | `/run/webkit-runner` is `2750 webkit-runner:root`, socket `0660`; a bounded uid 0 helper (`SETUID SETGID WAKE_ALARM`) connects; `labuser` gets `EACCES`; a full-capability root service reaches the socket at DAC level (its refusal is the peer check, only testable with the product) | FIX yes (tmpfiles + stand-in listener); PRODUCT skips | `setup --runner-user` |
| `STATE-FIX` | `StateDirectory=` recursive-chown skip (finding 0.1): a root-created file in a runner-owned top directory stays root-owned after a restart; a unit without `User=` chowns everything back to root | yes, 7 distros | none |
| `STATE-REFUSE` | the same file: the runner names it and refuses to start | skips | `setup --runner-user` |
| `MIG` | `migrate-state --to-user/--to-root` on a non-default `state_dir`: refusals for symlink, hardlink, FIFO, setuid file and a live runner-uid process; nothing outside the dir changes (assumes `migrate-state --to-user\|--to-root --config PATH`) | skips | `migrate-state --to-user` in its help |
| `ROLLBACK` | `setup --runner-user --undo`, `--catalog-launcher --undo`, `runner.json` reverted, old binary (`/opt/lab-bin-old`), state back to root, root runner starts | skips | `setup --runner-user` |
| `UPGRADE` | `drain --wait` honoured with a 25 s attempt in flight, then the flip; attempt result; runner user after. Credential renewal after migration and the spool are manual steps (short-expiry certificate from `lab/r3r4/fakecenter.py`) | skips | `setup --runner-user` |
| `SELINUX` | `/run/webkit-runner` label and zero AVCs for tmpfiles labelling, the helper's connect through the setgid dir and the runner's connect to the group socket | skips (containers have no SELinux; run in the Rocky VM) | SELinux enforcing and `setup --runner-user` |

Gates look at what the binary offers (`setup --help` mentioning `runner-user`, or `setup --runner-user --check` not being an
unknown flag; `migrate-state --help` mentioning `--to-user`), never at a version number.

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

Output goes to `docs/lab/results/phase3/<distro>/` (`proofs.jsonl`, `proofs.log`, `env.txt`, `probe-*.json`); a skipped proof
has `"pass": null` and a `skip` reason. Same flags as `lab/r3r4` (`--cgroupns=private`, tmpfs, `SYS_ADMIN`, seccomp and
AppArmor unconfined). Nothing needs sudo or host root. In the VM lab the same `lab/phase3/body.sh` is appended by
`lab/vm/run-proofs.sh` (`lab/vm/run.sh` stages `lab/phase3` and `lab/units`): `VM_WORK=<dir> lab/vm/run.sh rocky8 BASE-P1 STATE-FIX SELINUX ...`.
The VM path is written but **not run** here (it needs QEMU images and a long boot; see `lab/vm/README.md`). Host root would be
needed only for things this lab avoids: `hidepid` on the host `/proc`, a reboot test on the host.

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

Notes for whoever runs the product proofs: `ROLLBACK`, `UPGRADE` and the product `SOCK`/`SELINUX` expect the stand-in center and
credentials of `lab/r3r4/proofs.sh` (they run inside `lab/vm/run-proofs.sh`; in the plain container harness they skip
or fail with a pointer until the center is started the same way, which is left to 3D). The product-proof bodies are
**written but unexecuted**: expect small fixes when the first product build exists (CLI flag spellings for `migrate-state`
are assumed from the ADR).
