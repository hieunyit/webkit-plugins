# Review of the CronHub runner Phase 3D code

Verdict: **no finding blocks the merge that already happened or a release. One low finding was fixed, two are open and low.**

| | |
|---|---|
| Date | 2026-12-28 |
| Reviewer | Claude (Claude Code session), asked for by the owner of the repository. It did not write the 3D code or the fixes #91, #94, #95. It is not a human review: the reviewer is an AI model. The owner accepted a Claude review for the release checklist on 2026-12-29. The same session wrote the fix of finding 1 (`c13975b`), which is outside the reviewed range `c113c52` and which nobody else has reviewed yet |
| Code | [PR #71](https://github.com/hieunyit/webkit-plugins/pull/71) (`09d3764..60f2b06`) and every later change of `cmd/webkit-runner` up to master `c113c52` ([#91](https://github.com/hieunyit/webkit-plugins/pull/91), [#94](https://github.com/hieunyit/webkit-plugins/pull/94), [#95](https://github.com/hieunyit/webkit-plugins/pull/95)) |
| Read | `packaging/postinst`, `setup_runneruser_linux.go`, `setup_procview_linux.go`, `catalogmodel_linux.go` in full; the diffs of `setup_linux.go`, `setup_flip_linux.go`, `setup_check_linux.go`, `managed_linux.go`, `main_linux.go`, `runneruser_linux.go`, `api_linux.go`, `worker_linux.go`, `runner_linux.go` |
| Not reviewed | The server side (T13 digest baseline), Phase 1, 2 and 3A to 3C code that 3D does not change, the test code as such, SELinux policy |

The description of PR #71 mentions an earlier independent review with mutation tests. That review is not in the repository, so this one does not
rely on it.

## Findings

| # | Severity | Finding | State |
|---|---|---|---|
| 1 | Low | Check (g) of `setup --runner-user` could pass without having measured the launcher. When the launcher's socket woke it between two commands, the check saw a process that had not run its binary yet, printed a `[note]` and still reported `result: PASS`. Everywhere else the check fails closed. Seen in the VM lab. The gate at runner start (`hidepid_linux.go`) and the `launcher_peer_refused` log line still catch the real problem | **Fixed** in `c13975b`: the probe decides, as it already does for the runner. The new test fails on the old code |
| 2 | Low | systemd's default start limit (5 starts in 10 s) applies to `cronhub-task-launcher.service`. One upgrade starts the launcher 1 to 3 times, so several switches or package runs within 10 s can hit it. The launcher socket then stays failed, or `postinst` exits 1. It happened in the container lab on Ubuntu 24.04, where the proofs restart it far more often than an operator does | Open. Three package upgrades in a row stayed under the limit. Recovery: `systemctl reset-failed cronhub-task-launcher.socket cronhub-task-launcher.service`, start the socket, run the command again. In the operator notes of the [release notes](phase3-notes.md#operator-notes) |
| 3 | Low | `setup --runner-user --undo` refuses to run while the runner is in a crash loop (`activating`). This protects the state directory and the message says to stop the runner first, but a crash loop is when an operator needs the rollback. After `systemctl stop` the command works and leaves the runner stopped, so it must be started by hand | Open in the code. The steps are in the operator notes of the [release notes](phase3-notes.md#operator-notes) |

## What was checked

- **Failure leaves the host on Phase 2.** All checks run before the first write, and a failed step takes back the drop-ins, the socket variant,
  the tmpfiles file and `/run/webkit-runner` in reverse order. `postinst` treats a failed flip as a skip and still finishes.
- **The runner is not restarted into a refusal.** `setup` exits 9 before any restart, and `postinst` stops unless the Phase 2 switch then succeeds.
- **One phase per upgrade.** `phase2_before` is read before the Phase 2 flip, so a host that this run moved to Phase 2 waits for the next upgrade.
- **Markers cannot be forged without root.** The container and rollback markers must be root-owned regular files that nobody else can write;
  the container marker is also bound to `/etc/machine-id`. An untrusted rollback marker is reported and ignored.
- **An existing `webkit-runner` account** is accepted only when locked, without a login shell or home, with a system uid and a group of its own.
  The process is read again after the restart: uid, empty effective capabilities, no extra group.
- **Rollback order.** Drain, stop, hand the state back to root, write the rollback marker, then remove the drop-in. A failed migration leaves the
  runner stopped under Phase 3 and the command can be repeated.
- **Cancel (#91).** The batched check answer has to be decoded strictly and now accepts `cancel_requested`; an answer it cannot use is logged
  instead of being dropped silently.

## Suspicions tested on a running system

| Suspicion | Result |
|---|---|
| `--undo` during a crash loop races with systemd's automatic restart and leaves a mixed owner on the state directory | Not the case: it refuses and changes nothing (finding 3) |
| An upgrade of a host already on Phase 3 loses the group socket or the user | Not the case: three upgrades in a row kept the user, the socket group and the state owner, with one launcher start each |
| `ProtectProc=invisible` on the launcher unit hides the runner from it and check (g) wrongly passes | Not the case: the launcher runs as root with gid 0, which that mount exempts; real jobs ran in that state |

These ran in an Ubuntu 22.04 container with systemd, the last one in Ubuntu 22.04 and 24.04 virtual machines. The lab runs of the same day are in
[phase3-real-backend-2026-12-28.md](../lab/phase3-real-backend-2026-12-28.md).
