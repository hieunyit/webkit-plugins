# CronHub Phase 3 VM lab, round 3: Rocky 9 (SELinux enforcing, cgroup v2) and Ubuntu 22.04 (cgroup v2)

File dated 2026-12-29 as requested (the guests ran on 2026-12-27 by the host clock). Follow-up to `docs/lab/phase3-vm-lab-2026-12-28.md`, where
Rocky 9 and Ubuntu 22.04 were NOT-RUN. Product tree under test: master `bba65a0` (PR #87 merged), which contains the F1 fix (launcher
group drop-in) and the F2 fix (catalog-entry upgrade). All "cur" packages (0.9.0, 0.9.1, 1.0.0 to 1.0.3) carry the same binary and the
postinst of `bba65a0`; 0.5.0 is the pre-Phase-2 tree `336b506` and 0.8.0 is the Phase 2 tree `dabe590`. No product code, `go.mod`, `go.sum` or
migration was changed; the only edits are under `lab/vm/` (harness).

| Guest | Kernel | systemd | cgroup | SELinux / MAC | Package manager |
|---|---|---|---|---|---|
| Rocky Linux 9.9 GenericCloud | 5.14.0-741.22.1.el9_9 | 252 (252-79.el9_9.rocky.0.1) | **v2** (`cgroup2fs`, one mount) | **enforcing**, targeted, `semodule -DB` (dontaudit off), auditd on | dnf/rpm |
| Ubuntu 22.04.5 cloud image | 5.15.0-208-generic | 249 (249.11-0ubuntu3.23) | **v2** (`cgroup2fs`) | none (AppArmor: 37 profiles enforcing, 0 `apparmor="DENIED"` in the kernel log, `apparmor.txt`) | apt/dpkg |

Image checksums (SHA-256, from the official files): Rocky 9 `4f88f420...6d50e` (`.CHECKSUM` next to the image), Ubuntu 22.04 `3b788f82...32143`
(`release/SHA256SUMS`). `vm.sh up` checks both.

## Result table

`PASS` = the criterion of the script held. `FAIL` = it did not (described under Findings, never fixed here). `NOT-RUN` = not attempted, with the reason.
Evidence: `docs/lab/results/phase3/<distro>/vm-2026-12-29/boot-A|boot-B/proofs.jsonl` (the `evidence` field is the one-line evidence) plus the named files.
(The directories `docs/lab/results/phase3/rockylinux-9` and `ubuntu-22.04` already hold the container lab; the VM evidence is in the `vm-2026-12-29`
subdirectory so nothing there is overwritten.) Each distro was run in two boots of a fresh overlay: boot A = `prep fresh reset2 f2 hidepid2 n4 avc` on Rocky (then, run separately afterwards, `avc` twice more and `hidepid3`) and `prep fresh reset2 f2 hidepid2 hidepid3 n4` on Ubuntu (then `sandbox-probe`)
boot B = `prep install0 up1 up2 runs cgroup renew mixed reboot-pre`, reboot, `reboot-post runs undo avc`.

| # | Item (proof id) | Rocky 9 (v2, enforcing, dnf) | Ubuntu 22.04 (v2, apt) |
|---|---|---|---|
| 1 | Fresh install, never Phase 1/2, with a catalog entry (B1, N5): `B1-FRESH-INSTALL`, `B1-FRESH-UP2` | **PASS** | **PASS** |
| 2 | Real package upgrade 0.5.0 (pre-Phase 2) to cur, Q4 one phase per release: `INSTALL0`, `Q4-UP1`, `Q4-UP2` | **PASS** (Phase 2 only at 0.9.0, one restart, message printed once, race text 0 times; Phase 3 at 0.9.1: user `webkit-runner:x:994:993::/nonexistent:/sbin/nologin`, `/run/webkit-runner` 2750, state and `credentials.json` owned by the runner, `CapEff` 0) | **PASS** (same; user uid 997, `/usr/sbin/nologin`) |
| 3 | Phase 1 host WITH a catalog entry straight to the current tree (F2): `RESET2`, `F2-UP1`, `F2-UP2` | **PASS** (rpm rc 0, Phase 2 first, Phase 3 at the next upgrade) | **PASS** (dpkg `install ok installed`, no `half-configured`) |
| 4 | Rollback `setup --runner-user --undo`, then package downgrade to the Phase 2 tree: `UNDO`, `DOWNGRADE` | **PASS** | **PASS** |
| 5 | Rollback sticks across a package re-run, explicit setup lifts it (N2): `N2-STICKS`, `N2-LIFTED` | **PASS** | **PASS** |
| 6 | cgroup v2 behaviour: `CGROUP` | **PASS** (runner and `cronhub-task-<id>.service` on `0::/system.slice/...`; a 300 MiB allocation under the 64 MiB non-root limit ends `failed` with `Killed` in the task log (that the kill came from the memory cgroup is inferred: there is no `oom_kill`/`memory.events` evidence); `setup --runner-user --check` rc 0) | **PASS** (same) |
| 7 | `hidepid=2,gid=<webkit-runner gid>` (documented exemption), launcher drop-in (F1): `F1-GID-EXEMPTION`, `F1-UNDO` | **PASS** (`20-runner-group.conf` present, runs succeed, 0 `peer_refused`; `--undo` removes it; this PASS does not test `gid=` itself: no unit sees `gid=` on these distros, see F3) | **PASS** (same) |
| 7 | Plain `hidepid=2`: runner journal names `proc_hidepid` (`F1-PLAIN`) | **FAIL** (finding F3: no runner message, the runner is not affected; `setup --runner-user --check` rc 1) | **FAIL** (finding F3, same) |
| 7 | Plain `hidepid=2`: what happens to runs (`F1-PLAIN-NS`) | **PASS** (account, root and catalog runs `succeeded` with both services restarted under the mount) | **PASS** (same) |
| 8 | Reboot: tmpfiles, socket and runner order, owners, container marker not triggered: `REBOOT` | **PASS** (boot id changed; tmpfiles-setup 160.6 s < launcher socket 171.7 s <= runner 350.9 s monotonic, TCG; `/run/webkit-runner` `2750 webkit-runner:root`, `exec.sock` `660 webkit-runner:root`; `systemd-detect-virt --container` `none`, `/etc/webkit-runner/container` absent; runs succeed) | **PASS** (80.1 s < 140.1 s <= 165.1 s; same owners and marker) |
| 9 | Mixed versions, real binaries, stand-in center `lab/r3r4/fakecenter.py`: `MIXED-A` (Phase 2 root runner against the current launcher), `MIXED-B` (current runner against a Phase 2 launcher) | **PASS** both (A: account and root scripts `succeeded`; B: scripts `failed`, launcher `peer_refused detail="peer uid 994 is not 0"`, runner `connection reset by peer`) | **PASS** both (B: `peer uid 997 is not 0`) |
| 9 | Mixed versions, runner vs the real backend | **NOT-RUN** in the VM; see `docs/lab/mixed-versions-2026-12-29.md` (PR #90): a container lab, trees `3bf995e`/`dabe590`/`336b506`, finding O2 fixed in #91; its managed scripts and runner-user flip were NOT-RUN. The combination VM + Phase 3 + real backend has not been run | **NOT-RUN** (same) |
| 10 | Credential renewal after the state went to `webkit-runner`: `RENEW` | **PASS** (generation 1 to 2, file `webkit-runner 600`, heartbeat and a script run succeed with the new certificate) | **PASS** (same) |
| 11 | SELinux enforcing: runner-user flip, launcher, account/root/catalog runs, labels, no CronHub AVC: `RUNS-P3`, `SELINUX-LABELS`, `AVC` | **PASS** (labels below; 0 AVC records name webkit, cronhub, launcher, python, task-exec, `lab-center`; `unconfined_service_t` appears only as the label of the two services, never in a denial) | n/a (no SELinux; AppArmor see above) |

Totals: every item passes on both distros except plain `hidepid=2` message (`F1-PLAIN`, finding F3, a diagnosis gap, not a failure of
the runs); item 9 (real backend) is NOT-RUN on both.

### Rocky 9: SELinux contexts and AVC

From `SELINUX-LABELS` (boot B, after the Phase 3 flip, and again after the reboot, identical):

| Object | Context |
|---|---|
| `/usr/local/bin/webkit-runner` | `system_u:object_r:bin_t:s0` |
| `/run/webkit-runner` (directory, `2750 webkit-runner:root`) | `system_u:object_r:var_run_t:s0` |
| `/run/webkit-runner/exec.sock` (`660 webkit-runner:root`) | `system_u:object_r:var_run_t:s0` |
| `/run/cronhub-task-launcher.sock` | `system_u:object_r:var_run_t:s0` |
| `/var/lib/webkit-runner` (state) | `unconfined_u:object_r:var_lib_t:s0` |
| runner process (uid `webkit-runner`) | `system_u:system_r:unconfined_service_t:s0` |
| launcher process (uid 0) | `system_u:system_r:unconfined_service_t:s0` |

The binary is `bin_t` and both services run `unconfined_service_t`, as on Rocky 8: the product ships no SELinux module, so zero CronHub AVCs
shows the labels, the new `/run/webkit-runner` directory, both sockets and the state hand-over work for an unconfined service domain; it does not test a
future confined policy.

AVC (`avc-*.txt`, `ausearch.txt`, `avc-journal.txt`, `avc-summary.txt`; criterion: no record naming a CronHub domain, binary or path):
boot A 107 records, boot B 176 records, all stock OS: sshd `siginh`/`rlimitinh`/`noatsecure` to `unix_chkpwd` and `sshd-session`, NetworkManager
dispatcher scripts (`chronyc`, `dhclient`), `systemd-logind` and `systemd-tmpfiles` `net_admin`, `setroubleshootd` `rpm` `write`/`setattr` on the rpm database.
The counts grow with every ssh login of the harness. `avc-cronhub-matches.txt` is empty in both boots. The kernel/journal `avc: denied` grep
(`avc-journal.txt`) is empty (auditd records go to `audit.log`).

## Findings

### F3. Host `hidepid=2` does not reach the runner or the launcher (observed on systemd 249/252, kernel 5.14/5.15): the setup check (g) refuses a host that would work, so a plain-hidepid host never reaches Phase 3 by package install (medium-low, fail-closed)

Where: `setup --runner-user` check (g) (`runnerUserChecks`, `cmd/webkit-runner/setup_runneruser_linux.go:163`, block 267-276) is wrong: it reads `/proc/self/mountinfo` in the namespace of the operator's shell or of the postinst. The runner start-up check (`hidepid_linux.go:76-88`, reads `/proc/self/mountinfo` inside the unit's namespace) is correct. Check (g) runs in `--check` (:426) and in the flip command (:482); the postinst runs `setup --runner-user --no-restart` (`packaging/postinst:300`).

Evidence: on Rocky 9 (systemd 252) and Ubuntu 22.04 (systemd 249), with the host mounted `rw,nosuid,nodev,noexec,relatime,hidepid=invisible` (kernel 5.8 and later
print the name, not `2`; the product already matches `invisible`), the runner's own `/proc/<runner pid>/mountinfo` shows a different procfs instance
without hidepid (`F1-PLAIN-NS`: Rocky `617 604 0:49 / /proc ... - proc proc rw`, host `0:22 ... hidepid=invisible`). `hidepid3-sandbox-probe.txt` (a transient unit per
sandbox property, same result on both guests) shows the cause: `ProtectKernelTunables=yes` and `ProtectControlGroups=yes`, both set in `webkit-runner.service`
and the launcher unit, give the service a fresh procfs mount (`0:50` / `0:51`) with no `hidepid=`; `ProtectSystem=strict`, `ProtectKernelLogs`, `ProtectKernelModules`,
`ProtectHome`, `PrivateTmp` keep the host instance (`0:22`/`0:23`, `master:` peer, `hidepid=invisible`). Consequences:

1. Plain host `hidepid=2` does not break the runner: all three run kinds succeed with both services restarted under the mount (`F1-PLAIN-NS`), so the runner never logs `proc_hidepid`
   and `F1-PLAIN` (which expects that message) cannot pass here. The criterion of that proof comes from Ubuntu 20.04 and Rocky 8 (systemd 245 and 239), where the unit does see the host mount.
2. `webkit-runner setup --runner-user --check` run from the operator's shell reads the host namespace (check (g)) and reports `[FAIL] /proc: ... hidepid ...` rc 1 ("the machine stays on Phase 2")
   although the runner would work. Because the postinst runs the same check, a Rocky 9 or Ubuntu 22.04 host with plain `hidepid=2` never moves to Phase 3 through a package install: it stays on Phase 2 (runner root). Fail-closed, not a safety defect, fixable with `gid=`; medium-low.
3. The F1 fix (launcher `SupplementaryGroups=webkit-runner` drop-in) works (`F1-GID-EXEMPTION`: present, runs succeed, 0 `peer_refused`), but this PASS does not test `gid=` on these distros (no unit sees `gid=`: the runner is shown above, the launcher's own mountinfo was not measured directly). The drop-in is almost certainly not needed here because the launcher unit has the same two properties; this lab
   does not show that it is necessary (no control run without the drop-in was made). The case where it is required (systemd 245 and 239) was shown in round 2.

Minimal repro (Rocky 9 or Ubuntu 22.04, Phase 3 host): `mount -o remount,hidepid=2,gid=0 /proc; systemctl restart cronhub-task-launcher webkit-runner`; run any managed script
(succeeds); `journalctl -u webkit-runner | grep proc_hidepid` (empty); `webkit-runner setup --runner-user --check` (rc 1);
`grep ' /proc ' /proc/$(systemctl show -p MainPID --value webkit-runner)/mountinfo` (no `hidepid`). Restore with `mount -o remount,hidepid=0,gid=0 /proc`.
Proposed fix (not applied here, a separate PR): check (g) reads `/proc/<MainPID of webkit-runner.service>/mountinfo` while the runner runs (the Phase 3 drop-in, lines 55-66, adds no namespace property); when it is not running, probe with `systemd-run --wait --pipe --uid=webkit-runner -p ProtectKernelTunables=yes -p ProtectControlGroups=yes` whether a uid 0 PID is visible in `/proc`; without systemd keep the current behaviour. `hidepid_linux.go` stays the fail-closed gate.

No other product defect was found in the rows above.

## Method

Harness: `lab/vm/vm.sh` (new `rocky9` image entry with its checksum), `lab/vm/p3vm-stage.sh`, `lab/vm/p3vm-proofs.sh`, `lab/r3r4/fakecenter.py` (unchanged). Resources: one VM at a time,
`docker run --cpus=2`, `qemu -accel tcg,thread=multi -cpu max -smp 2 -m 3G`, `nice -n 10`, no `/dev/kvm` (TCG); containers `cronhub-p3vm2-rocky9`,
`cronhub-p3vm2-ubuntu2204`, `cronhub-p3vm2-rpmbuild` (all removed), image `cronhub-p3vm2-qemu` built from `lab/vm/Dockerfile`. Boot to ssh took 369 and 353 s (Rocky 9) and 299 and 359 s (Ubuntu).

```
export VM_WORK=<scratch> VM_PREFIX=cronhub-p3vm2 VM_SMP=2 VM_MEM=3G VM_CPUS=2 VM_NICE=10 VM_IMAGE=cronhub-p3vm2-qemu
docker build -t cronhub-p3vm2-qemu lab/vm
# trees via git archive, GOWORK=off CGO_ENABLED=0 go build -trimpath ./cmd/webkit-runner:  v0=336b506  p2=dabe590  cur=bba65a0
# deb: dpkg-deb --root-owner-group -b (layout: /usr/local/bin/webkit-runner, /etc/systemd/system/webkit-runner.service, postinst of the tree)
# rpm: rpmbuild in a throwaway ubuntu:22.04 container, %post = that postinst (gzip payload)
lab/vm/vm.sh up rocky9|ubuntu2204;  lab/vm/p3vm-stage.sh <vm> rpm|deb
sudo bash /opt/p3vm/p3vm-proofs.sh rpm|deb /results prep fresh reset2 f2 hidepid2 hidepid3 n4 avc        # boot A
sudo bash /opt/p3vm/p3vm-proofs.sh rpm|deb /results prep install0 up1 up2 runs cgroup renew mixed reboot-pre   # boot B, then reboot
sudo bash /opt/p3vm/p3vm-proofs.sh rpm|deb /results reboot-post runs undo avc
```

Package manager commands inside the steps: `apt-get install -y --allow-downgrades ./webkit-runner_<v>_amd64.deb`, `dnf -y --disablerepo='*' install|downgrade|reinstall ./webkit-runner-<v>-1.x86_64.rpm`.
The `hidepid` (round 1) and `hidepid-launcher`, `up1-entries` steps were not used: their criteria belong to the pre-fix behaviour (F1/F2) and would FAIL on master by design.
Harness changes in this branch: `rocky9` in `vm.sh` and the README table; `p3vm-proofs.sh`: swap/memory in `env.txt`, `cloud-init status --wait` plus masking `apt-daily*` and
`unattended-upgrades` on deb guests (they hold the dpkg lock and the CPU under TCG), a persistent journal on Rocky (the cloud image logs to `/run` only, which would lose the pre-reboot journal), the
launcher's SELinux label in `SELINUX-LABELS`, `ausearch` and journal output in `AVC`, and the new steps `hidepid3` and `sandbox-probe`.

## Honest limits

- **TCG**: guests are 20 to 50 times slower than hardware; boots and steps take minutes, waits are bounded condition loops. Timing facts are ordering only.
- **Stand-in center** (`fakecenter.py`): runner-to-server skew and the real renewal rules are not covered; the renewal route accepts any CSR with a valid mTLS client. "N+1 runner vs N backend" needs the real plugin and was not set up.
- **One window per fact**, no repetition for flakiness. One clean reboot, not a crash or stale `/run`.
- **Package layout is the lab's** (the repository ships no spec or nfpm file); the postinst is the product's. 0.9.x and 1.0.x are the same binary, so each "upgrade" changes only version and scriptlet state.
- **SELinux**: unconfined service domain only (see above); `dontaudit` off, so stock denials show. Rocky 9 `SELinux` was enforcing throughout; permissive was not tried.
- **cgroup**: the OOM proof ends with the kernel kill (`Killed`) on both guests; the launcher's memory-limit journal line is empty in the evidence, so the memory-cgroup kill is inferred (only `Killed` is in the task log; no `oom_kill` or `memory.events`) and the `MemoryMax` path from the code, as in round 1. No swap was configured (`env.txt`).
- **Ubuntu 22.04 AppArmor** was only inspected for denials (none), no CronHub profile exists. Ubuntu 22.04 `avc` has no equivalent step.
- **Harness artefacts kept in `proofs.jsonl`**: Rocky boot A holds three `AVC` entries: the first (5 records) used `ausearch -ts`, which returned `<no matches>`; the second and third also returned `<no matches>` because `ausearch` read the pipe on stdin under ssh, not the log (fixed with `--input-logs`; the criterion rested on the `audit.log` grep, which was right in all three). The final entry is the valid one. `hidepid3-sandbox-probe.txt` on Rocky came from the same commands run by hand before the `sandbox-probe` step existed; Ubuntu's came from the step. The `F1-PLAIN-NS` entries in both boot-A `proofs.jsonl` were produced by the script version before the step was split (its in-step probe printed empty `[-p ...: ]`), not by the committed code; the committed `hidepid3` has no probe. Rocky boot A did not run in the order listed above: the first `AVC` ran before `F1-PLAIN-NS`, and `hidepid3` was run separately afterwards. Not yet applied: the AVC grep pattern for the next run also includes `exec.sock|var_run_t.*webkit`.
- **NOT-RUN, from the plan's "Still VM-only" list and not in this task's scope**: RHEL 8 `RestrictSUIDSGID`; `SocketGroup=` with a missing group; the socket restart with a running task; the 200-run latency gate and catalog parity under the Phase 3 unit; the spool after migration; Ubuntu 24.04 and Debian in a VM; the real backend in the VM (see row 9).
