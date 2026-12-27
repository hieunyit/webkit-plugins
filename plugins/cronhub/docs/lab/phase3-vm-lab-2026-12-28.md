# CronHub Phase 3 VM lab (QEMU TCG), 2026-12-25 to 2026-12-26 (file dated 2026-12-28 as requested)

The Phase 3 items that containers cannot show (`docs/lab/phase3-lab-plan.md`, "Still VM-only"), run in two real guests with a
real package manager. Product tree under test: `b55408b` (the Phase 3D branch, held at the time; merged to master as PR #71, `60f2b06`, with master merged; it contains the
PR #77 launcher-exe wait). No product code, `go.mod`, `go.sum` or migration was changed.

| Guest | Kernel | systemd | cgroup | SELinux | Package manager |
|---|---|---|---|---|---|
| Ubuntu 20.04.6 cloud image | 5.4.0-216 | 245.4 | **hybrid** (v1 controllers plus `unified` v2 on `/sys/fs/cgroup/unified`) | none (AppArmor) | apt/dpkg |
| Rocky Linux 8.10 GenericCloud | 4.18.0-553.el8_10 | 239 (239-82.el8) | **pure v1** (12 v1 mounts, no cgroup2) | **enforcing**, targeted, `semodule -DB` (dontaudit off) | dnf/rpm |

Rocky 9 (SELinux, cgroup v2) and Ubuntu 22.04: **NOT-RUN** (time; each would need another 10 minute boot).

## Result table

`PASS` = the criterion in the script held. `FAIL` = it did not (a product finding is described below, never fixed here). `NOT-RUN`
= not attempted, with the reason. Evidence is in `docs/lab/results/phase3-vm-2026-12-28/<guest>/proofs.jsonl` (the `evidence`
field is the one-line evidence) and the named files; `proofs.jsonl` is append-only and also holds the harness-artefact runs
listed under "Superseded entries".

| # | Item | Ubuntu 20.04 (hybrid, apt) | Rocky 8 (v1, enforcing, dnf) | Evidence line (proof id) |
|---|---|---|---|---|
| 1 | SELinux enforcing: runner-user flip, launcher, account/root/catalog runs, no AVC | n/a (no SELinux) | **PASS** (see caveat) | `Q4-UP2`, `RUNS-P3`, `SELINUX-LABELS`, `AVC`: runner `webkit-runner` with `CapEff` 0, `/run/webkit-runner` `2750 webkit-runner:root`, labels `var_run_t` (dir, sockets) and `bin_t` (binary), account script uid 1001 and root script uid 0 and catalog entry uid 1001 all `succeeded`; 161 AVC records since the lab began, **0 name webkit/cronhub/launcher/python/task-exec**, all stock-OS (`avc-summary.txt`) |
| 1 | same, Rocky 9 | n/a | **NOT-RUN** | needs another image and boot |
| 2 | Real package upgrade, Q4 separation, postinst output | **PASS** (apt) | **PASS** (dnf) | `Q4-UP1`: 0.5.0 (pre-Phase-2 tree 336b506) to 0.9.0: exit 0, runner restarted once, Phase 2 drop-in `10-catalog-launcher.conf` yes, Phase 3 drop-in no, user absent, message "runner-user flip skipped: this run just switched the host to Phase 2 (Q4: one phase per release)" printed once, runner root with `CapBnd` 0. `Q4-UP2`: 0.9.0 to 0.9.1: exit 0, one restart, user created (`webkit-runner:x:997:998::/nonexistent:/usr/sbin/nologin`; Rocky uid 991, `/sbin/nologin`), `20-runner-user.conf`, runner `webkit-runner`, `CapEff` 0, `/run/webkit-runner` 2750, `credentials.json` owned by `webkit-runner`. The "does not run the installed" race text (PR #77) appeared 0 times in both runs. Output: `postinst-output.txt`, `pkg-0.9.0.log`, `pkg-0.9.1.log` |
| 2 | Rollback `setup --runner-user --undo`, then package downgrade | **PASS** | **PASS** | `UNDO`: runner root, state owner root, no `20-runner-user.conf`/tmpfiles leftover, Phase 2 drop-in kept, `/run/webkit-runner` back to `700 root:root`, scripts and catalog still run. `DOWNGRADE`: 0.9.1 to 0.8.0 (Phase 2 tree dabe590) exit 0, runner root, runs succeed |
| 2 | Phase 1 host WITH a catalog entry upgraded straight to the Phase 3 tree | refused as designed; recovery circular (finding F2) | not run (same code path, apt run suffices) | `Q4-ENTRIES-REFUSE` PASS (rc 100, dpkg `half-configured`), `recover-manual.log` |
| 3 | cgroup v1 / hybrid detection and behaviour | **PASS** (hybrid) | **PASS** (pure v1) | `CGROUP`: `setup --runner-user --check` rc 0; runner and `cronhub-task-<id>.service` appear on the `name=systemd`/v1 lines (`pids:/system.slice/cronhub-task-...service`); an account script that allocates 300 MiB under the 64 MiB `limits.non_root.memory_max` is OOM-killed and the attempt is `failed` (the MemoryLimit path of `launcher_linux.go` 156/900 is inferred from the code; the launcher journal is empty in the evidence) |
| 4 | `hidepid=2` on `/proc`: plain | **PASS** (clear message) | **PASS** (clear message) | `HIDEPID`: runner journal `proc_hidepid: /proc is mounted with hidepid and the runner's groups are not exempt ... Mount /proc with gid=<the webkit-runner group id> ...`; `setup --runner-user --check` `[FAIL] /proc: ...` rc 1; the runner stays up |
| 4 | `hidepid=2,gid=<webkit-runner gid>` (the documented exemption) | **FAIL** (finding F1) | **FAIL** (finding F1) | `HIDEPID`: all three run kinds `policy_denied`; launcher journal `refused a connection: outcome=peer_refused detail="open /proc/<runner pid>/cgroup: no such file or directory"` every 30 s, no runner-side message. `HIDEPID-LAB-GROUP` (lab only): the same mount plus `SupplementaryGroups=webkit-runner` on the launcher unit: **PASS**, all runs `succeeded`. After `remount,hidepid=0` everything recovers (both guests) |
| 5 | Reboot ordering, owners, container marker not triggered | **PASS** (ordering, owners and marker from `REBOOT`; runs from the `RUNS-P3` rerun) | **PASS** | `REBOOT`: boot id changed; `systemd-tmpfiles-setup` started at 158.9 s (Rocky 233.2 s) < launcher socket active 243.0 s (243.9 s) <= runner active 276.1 s (389.4 s) (monotonic, TCG); `/run/webkit-runner` `2750 webkit-runner:root`, `exec.sock` `660 webkit-runner:root`, runner `webkit-runner`; `systemd-detect-virt` `qemu`, `--container` `none`; `/etc/webkit-runner/container` absent; scripts, root and catalog `succeeded` after the reboot (`boot-order.txt`, `boot-journal.txt`) |
| 6 | Mixed versions, runner vs launcher (real binaries) | **PASS** both directions | **PASS** both directions | `MIXED-A`: Phase 2 root runner (dabe590 binary, only drop-in 10) against the **current** launcher process: account and root scripts `succeeded`. `MIXED-B`: current runner (uid `webkit-runner`) against a Phase 2 launcher (dabe590 image): scripts end `failed`; launcher journal `peer_refused detail="peer uid 997 is not 0"`, runner journal `task launcher unavailable (start failed: ... connection reset by peer): managed scripts and root tasks are neither offered nor started` (Ubuntu text in `journal-excerpts.txt`). The center result carries no reason text (log empty) |
| 6 | Mixed versions, runner vs the real backend | see `mixed-versions-2026-12-29.md` | see `mixed-versions-2026-12-29.md` | run in containers without systemd against the real plugin (not in these guests); managed scripts and root tasks stay NOT-RUN there. Result table, evidence and findings are in that report |
| 7 | Credential renewal after the state went to `webkit-runner` | **PASS** | **PASS** | `RENEW`: `credentials.json` owned by `webkit-runner` (set by the flip), runner stopped, `expires_at` set to now+9 h (inside the 11 h `renewBefore` window of `runner_linux.go`), runner started: renewal POST to `/api/v1/auth/machine-renewals` (stand-in extended with that route, see below), generation 1 to 2, file still `webkit-runner 0600`, new `expires_at`, heartbeat and a script run succeed with the new certificate; `renewals.jsonl` |

Totals (product proofs, not harness artefacts): Ubuntu 20.04 and Rocky 8 each pass items 2, 3, 5, 6 (runner/launcher) and 7; Rocky 8 passes
item 1; item 4 passes for plain `hidepid=2` and fails for the documented `gid=` exemption on both; items 1 (Rocky 9) and 6 (real backend)
are NOT-RUN.

## Product findings (separate from harness artefacts)

### F1. `hidepid=2` with the documented `gid=<webkit-runner gid>` exemption leaves the launcher unable to authenticate the runner

Where: `cmd/webkit-runner/hidepid_linux.go` (the message tells operators to mount `/proc` with `gid=<the webkit-runner group id>`
and the runner in that group; `setup --runner-user --check` check (g) tests only the runner's own visibility) and the launcher's peer check
(`peer_linux.go`, reads `/proc/<runner pid>/cgroup`).

Evidence (the `peer_refused ... /proc/<pid>/cgroup` lines are in the Ubuntu `journal-excerpts.txt`; Rocky's journal is volatile and its `proofs.jsonl` shows all three run kinds `policy_denied`): with `mount -o remount,hidepid=2,gid=<gid> /proc` and both services restarted, the runner no longer
logs a `proc_hidepid` block (it sees every PID), but the launcher (uid 0, `CapabilityBoundingSet=CAP_WAKE_ALARM`) is not in that group and, being
a different uid without `CAP_SYS_PTRACE`, cannot open `/proc/<runner pid>/cgroup` (kernel `has_pid_permissions`, hidepid=2 needs group membership
or ptrace access). Every launcher connection is refused with `peer_refused ... open /proc/<pid>/cgroup: no such file or directory`; scripts
end `policy_denied`; the runner logs nothing that names hidepid. Plain `hidepid=2` (no `gid=`) is handled
well (clear message, runner up).

Minimal repro on a Phase 3 host: `mount -o remount,hidepid=2,gid=$(getent group webkit-runner | cut -d: -f3) /proc; systemctl restart
cronhub-task-launcher.service webkit-runner.service`, claim any managed script, read `journalctl -u cronhub-task-launcher -u webkit-runner`.
Restore: `mount -o remount,hidepid=0,gid=0 /proc`.

Lab confirmation of the cause (not a proposed fix): adding `SupplementaryGroups=webkit-runner` to the launcher unit with the same mount makes all
runs succeed (`HIDEPID-LAB-GROUP`). Options for the product: document that the launcher needs the exemption too (a group both are in), have the
launcher unit carry it, or extend check (g) and the runner's own diagnosis to cover the launcher's visibility. Severity: low (hidepid hosts are a minority,
the failure is closed, no privilege issue), but the shipped remedy text sends operators to a configuration that does not work.

### F2. Package upgrade of a Phase 1 host that has catalog entries straight to the Phase 3 tree: the refusal message is circular (off the supported sequence)

Where: `postinst` step 1 (`setup`) and `setup --catalog-launcher` checks. A host that skipped the Phase 2 release, runs the `in_process` catalog model
and has a catalog entry is refused by plain `setup` ("this release refuses the in-process catalog model under systemd ... run `webkit-runner setup
--catalog-launcher` (Phase 2) first"). Running exactly that fails: `[FAIL] launcher: cronhub-task-launcher.service differs from this release: run
`webkit-runner setup``. Plain `setup` is the step that refuses. The route that works is the README one (pin `execution.catalog_exec` to `"launcher"`,
then `setup`, restart the launcher, `setup --catalog-launcher`); after it `dpkg --configure -a` completes Phase 2 and Phase 3 **in one run**
(`recover-manual.log`), which is the README's documented re-run behaviour but is the opposite of Q4's one phase per release.

Behaviour that is as designed and good: postinst exits 1 before any restart, the running runner keeps its old binary, dpkg shows `half-configured`
(`Q4-ENTRIES-REFUSE`). Hazard the message already names: the new binary is already installed, so a restart (lab: my own `systemctl restart`) leaves
the runner down until the host is fixed. The README says every runner must already be on Phase 2, so this is outside the supported order; the
finding is only the unusable advice in the message. Hosts without catalog entries (managed scripts only) upgrade cleanly (`Q4-UP1`).

### Observations that are not bugs

- Unit and drop-in leftovers: after the package downgrade to 0.8.0 the `05-record-container.conf` drop-in of the newer release remains (the `-` prefix on its `ExecStartPre` ignores the missing flag in the older binary).
- MIXED-B reports only `failed` with an empty log to the center; the reason is in the runner and launcher journals only.
- The runner and launcher run as `unconfined_service_t` on Rocky 8 (`/usr/local/bin/webkit-runner` is `bin_t`, no shipped SELinux module). Zero CronHub AVCs therefore proves the labels and file/socket access work for an unconfined service domain; it does not test a future confined policy.

## Method, commands, artefacts

Harness (reuse of the 2026-12-24 VM lab, extended minimally): `lab/vm/vm.sh` (knobs `VM_PREFIX`, `VM_SMP`, `VM_MEM`, `VM_CPUS`, `VM_NICE`, `VM_IMAGE`),
new `lab/vm/p3vm-stage.sh` (copy artefacts, throwaway CA) and `lab/vm/p3vm-proofs.sh` (guest-side steps, real apt/dnf), `lab/r3r4/fakecenter.py` extended with
`POST /api/v1/auth/machine-renewals` (signs the CSR with the lab CA, advances the generation). `lab/phase3/*` was taken unchanged from
`origin/test/cronhub-p3-lab-product` (ebba9bb, PR #79) with `git checkout origin/test/cronhub-p3-lab-product -- plugins/cronhub/lab/phase3`; it is not
used by the VM steps above (its POSTINST/Q4 proofs assert the container skip and are wrong on a VM, the real package flow replaces them) and is carried only
so the branch and the product lab stay in step.

Resources: one VM at a time, `docker run --cpus=2`, `qemu -accel tcg,thread=multi -cpu max -smp 2 -m 3G`, `nice -n 10`; containers `cronhub-p3vm-ubuntu2004`, `cronhub-p3vm-rocky8`,
`cronhub-p3vm-rpmbuild` (all removed; `docker ps` check at the end of the run).

```
export VM_WORK=<scratch> VM_PREFIX=cronhub-p3vm VM_SMP=2 VM_MEM=3G VM_CPUS=2 VM_NICE=10 VM_IMAGE=cronhub-p3vm-qemu
docker build -t cronhub-p3vm-qemu lab/vm
# trees (git archive, no repo state touched), GOWORK=off CGO_ENABLED=0 go build -trimpath ./cmd/webkit-runner:
#   v0 = 336b506 (before the Phase 2 mechanism)  p2 = dabe590 (Phase 2 release)  cur = b55408b
# packages (lab layout from the README: /usr/local/bin/webkit-runner + /etc/systemd/system/webkit-runner.service; scriptlet = packaging/postinst of the tree):
#   deb: dpkg-deb --root-owner-group -b stage/<tree> webkit-runner_<ver>_amd64.deb   (0.5.0 v0, 0.8.0 p2, 0.9.0 cur, 0.9.1 cur)
#   rpm: rpmbuild -bb spec (in a rockylinux:8 container; %post = the postinst text)   dnf download --resolve python3 strace -> rpm-deps/
lab/vm/vm.sh up ubuntu2004 | rocky8              # 5 to 9 min boot under TCG
lab/vm/p3vm-stage.sh <vm> deb|rpm
sudo bash /opt/p3vm/p3vm-proofs.sh deb|rpm /results prep install0 up1 up2 runs cgroup renew hidepid hidepid-launcher mixed reboot-pre   # then reboot
sudo bash /opt/p3vm/p3vm-proofs.sh deb|rpm /results reboot-post runs undo avc
# package manager commands inside the steps: apt-get install -y --allow-downgrades ./webkit-runner_<v>_amd64.deb
#                                            dnf -y --disablerepo='*' install|downgrade ./webkit-runner-<v>-1.x86_64.rpm
# SELinux: semodule -DB first; AVC read from /var/log/audit/audit.log* (all of it, then since the first lab second)
```

The package layout is the lab's (the repository ships no spec or nfpm file); the postinst is the product's, unmodified. The packages carry the same binary for 0.9.0 and 0.9.1
(only the version differs) so the Q4 sequence is "Phase 1 -> Phase 3 tree twice".

Files in `docs/lab/results/phase3-vm-2026-12-28/<guest>/`: `proofs.jsonl`, `steps.log` (setup/undo output), `pkg-<ver>.log` and `postinst-output.txt` (package manager and postinst output),
`env.txt`, `runner-user-check.txt`, `hidepid-check.txt`, `boot-order.txt`, `boot-journal.txt`, `journal-excerpts.txt` (Rocky's journal is volatile, so the pre-reboot launcher lines are
only in the proof evidence), `renewals.jsonl`, `recover-manual.log` (Ubuntu), `avc-summary.txt` (Rocky). The stand-in's `center/` directory (tokens of the throwaway CA) and the raw audit log are not kept.

## Honest limits

- **TCG.** The guests are 20 to 50 times slower than real hardware. Boot took 5 to 9 minutes, every proof step minutes, so all waits were bounded condition loops. Timing facts here are
  ordering only (tmpfiles < socket <= runner), not performance; the PR #77 5 s exe wait was never hit (0 occurrences of the race text in four real postinst runs), but that is also a statement
  about TCG fork-to-exec latency being below 5 s, not a proof for slower hosts.
- **Stand-in center.** Runner-to-server skew and the real renewal rules (clock skew, server window) are not covered; the renewal route in the stand-in accepts any CSR with a valid mTLS client.
- **One window per fact.** Single run per guest, no repetition for flakiness; R13/V6-style race probes of the 2026-12-24 lab were not repeated for the non-root runner.
- **AVC evidence** is for an unconfined service domain (see above) with dontaudit off; the 161 stock records include some caused by the postinst's own `useradd`/`groupadd` (`sss_cache` transition), none by CronHub code.
- **Ubuntu 20.04 AppArmor** was not examined. Rocky 9, Ubuntu 22.04/24.04 and Debian were not run in a VM.
- **Reboot** covers one clean reboot, not a crash or a boot with a stale `/run`.
- **NOT-RUN, from the plan's "Still VM-only" list (`docs/lab/phase3-lab-plan.md`), neither round:** RHEL 8 `RestrictSUIDSGID`; `SocketGroup=` with a missing group; the socket restart with a running task; the 200-run latency gate and catalog parity under the Phase 3 unit; the spool after migration; a real `apt` upgrade on Ubuntu 24.04.

## Superseded entries in `proofs.jsonl` (harness artefacts, not product results)

| Entry | Cause | Fix |
|---|---|---|
| Ubuntu `Q4-UP1` FAIL (first) | the lab host had a catalog entry; this is finding F2's refusal, not Q4 | host reset (`RESET`), rerun without entries: PASS |
| Ubuntu `CGROUP` FAIL (first) | my OOM script ended with `echo survived`, so the attempt exit status was 0 though the kernel killed the allocation | script ends with the allocation: PASS |
| Ubuntu `RENEW` FAIL (first) | the stand-in read the CSR from `csr` instead of `csr_pem` (`enrollmentRequest`) | fixed in `fakecenter.py`: PASS (the journal line "renewal failed (HTTPS request failed)" in that evidence is from the broken stand-in) |
| Ubuntu `REBOOT` FAIL | the first script run raced the restart of the lab center after the reboot; the ordering columns were already correct | `runs` repeated after the center was up: PASS |
| Rocky `AVC` PASS (superseded), FAIL, FAIL, PASS | the first PASS came from a broken `ausearch -ts` query (one quoted argument, rejected); the two FAILs counted stock-OS records; final criterion: records naming CronHub | see item 1 |
| first `install0` hang (Ubuntu) | `labctl.py` path from the sourced R3/R4 helpers (`/opt/lab-r3r4`) did not exist in this layout; symlinked | |
| dnf lock (Rocky) | `dnf-makecache.timer` held the rpm/dnf lock for 10 minutes under TCG; masked in the guest | |

---

# Follow-up round 2026-12-26: the #71 fix round (tree e412a18)

Product tree `e412a18` (commit `e412a18`; binary built from `git archive e412a18` of this worktree after `git merge e412a18`, product code
identical). Between `e412a18` and master `60f2b06` only comments, tests and docs changed (`git diff --stat e412a18 60f2b06 -- plugins/cronhub/cmd`: README, `postinst` comments, comment-only edits in `catalogmodel_linux.go` and `setup_runneruser_linux.go`, test files), so round 2 covers what master ships. Same harness, same guests (Ubuntu 20.04 hybrid/apt, Rocky 8 v1/enforcing/dnf, fresh VMs, TCG, one at a time), packages 1.0.0 to 1.0.3 of that tree
(lab layout, product postinst; the rpms were built in a throwaway `ubuntu:22.04` container with `rpm`, the earlier `rockylinux:8` build container stalled on its mirror). New steps in
`lab/vm/p3vm-proofs.sh`: `fresh reset2 f2 hidepid2 n4`. Results: `docs/lab/results/phase3-vm-2026-12-28/{ubuntu-20.04-r2,rockylinux-8-r2}/`.

| Case | Ubuntu 20.04 (hybrid, apt) | Rocky 8 (v1, enforcing, dnf) | Evidence (proof id) |
|---|---|---|---|
| 1 Fresh install with catalog entries, never Phase 1/2 (B1), then second upgrade (Phase 3) | **PASS** | **PASS** | `B1-FRESH-INSTALL`: no binary or unit before, catalog entry in `runner.json`; 1.0.0 exit 0, postinst flips Phase 2 (drop-in 10 yes, no user), prints the in-process refusal text from `setup` and then "step 2b switches this host to the launcher model", "runner-user flip skipped: this run just switched the host to Phase 2"; runner started by hand: root, `CapBnd` 0, launcher model, no deadlock, account/root/catalog runs `succeeded`. `B1-FRESH-UP2`: 1.0.0 to 1.0.1 exit 0, one restart, runner `webkit-runner`, `/run/webkit-runner` 2750, runs succeed |
| 2 Phase 1 host with catalog entries straight to the e412a18 tree (F2) | **PASS** | **PASS** | `F2-UP1`: 0.5.0 (entry present, in_process, `CapBnd` e0) to 1.0.2: exit 0, dpkg `install ok installed` (Ubuntu), rpm rc 0 (Rocky) (no half-configured), one restart, Phase 2 (runner root, `CapBnd` 0, drop-in 10, no user, no drop-in 20), runs succeed. `F2-UP2`: 1.0.2 to 1.0.3: Phase 3. Contrast with the earlier round, where the same upgrade ended `half-configured` |
| 3a hidepid=2,gid=<runner gid> under Phase 3 (F1) | **PASS** | **PASS** | `F1-GID-EXEMPTION`: `/etc/systemd/system/cronhub-task-launcher.service.d/20-runner-group.conf` present (`SupplementaryGroups=webkit-runner`), launcher and runner restarted, account, root and catalog runs `succeeded`, 0 `peer_refused` in the window |
| 3b `setup --runner-user --undo` removes the drop-in | **PASS** | **PASS** | `F1-UNDO`: file gone, launcher service and socket active, runs succeed (root runner, Phase 2) |
| 3c plain hidepid=2 | **PASS** | **PASS** | `F1-PLAIN`: runner journal `proc_hidepid: /proc is mounted with hidepid and the runner's groups are not exempt ...`, `setup --runner-user --check` rc 1 |
| 4 Rollback sticks (N2) | **PASS** | **PASS** | `N2-STICKS`: after `--undo`, `/etc/webkit-runner/runner-user.disabled` present (`644 root:root`); a package re-run (1.0.3 reinstall) exit 0 prints "runner-user flip skipped: the operator rolled Phase 3 back" once and the host stays Phase 2 (runner root, no drop-in 20, user kept). `N2-LIFTED`: explicit `setup --runner-user` gives Phase 3 (runner `webkit-runner`, drop-in 20), marker removed |
| 5 Container verdict (N5) | **PASS** | **PASS** | `B1-FRESH-INSTALL`: on the VM `/etc/webkit-runner/container` is absent after `setup` and the postinst flips (it would print "setup recorded that this host is a container" otherwise). Not tested: a positive container marker (setup rewrites it before the gate) |
| SELinux sweep over the whole round | n/a | **PASS** | `AVC`: 41 records since the round began, all stock OS (`avc-summary.txt`); 0 name webkit/cronhub/launcher/python/task-exec |

Both earlier findings are closed as far as this lab can show: F1 (the launcher now carries the runner group through a setup-managed drop-in that `--undo` removes) and F2 (the
upgrade no longer stops half-configured). The earlier `HIDEPID` FAIL and `Q4-ENTRIES-REFUSE` behaviour are not reproduced on e412a18.

Harness notes for this round (not product results): the kept failed entry is the `RESET2` FAIL on Ubuntu: it FAILED because `setup --catalog-launcher --undo` on a host with a catalog entry refuses without
`--no-restart` (documented, the step now passes it) and the `F2` step that followed was killed by PID and rerun; `proofs.jsonl` keeps that entry (the later `RESET2` PASS follows it). Limits as before: TCG, one run per guest,
stand-in center, unconfined service domain; Rocky 9 and the real backend remain NOT-RUN.
