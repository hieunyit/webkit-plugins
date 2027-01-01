# One-line runner install: lab report (PR 6), built from existing evidence

Written 2027-01-01. This report closes PR 6 of the [one-line install design](../architecture/runner-oneline-install.md)
(§11.1, row 6) **as an evidence-mapping report**. No new VM was run for it: the owner decided on 2027-01-01 that the
report is built from two existing results, because lab runs are blocked on the host that would run them.

**Short answer: the PR 6 checklist is not closed.** No item was run on a real VM with `install.sh` from the current
tree. Two items are partly covered by a VM run that predates the installer's last changes, five (items 1, 4, 5, 6 and 7) have
only container evidence or none. The exact steps that would close the gaps are at the end.

## Evidence used

| Source | What it is | State |
|---|---|---|
| **PR #124**, `test(cronhub): repeat the Phase 3 labs on the merged tree`, branch `claude/project-thread-1lq902` | VM and container runs of 2027-01-01 on master `45b5654` (and `6ecb102` for the steps that #122 touched). Its report is the file `plugins/cronhub/docs/lab/phase3-rerun-2027-01-01.md` on that branch; its results are under `plugins/cronhub/docs/lab/results/phase3-rerun-2027-01-01/`. | Open, owned by another session. It is not on master, so this report names its files and does not copy them. Read only. |
| **PR #128**, `test(cronhub): one-line install demo and E2E`, merged as `fbc4d42` | The install E2E `plugins/cronhub/e2e/tests/08-one-line-install.spec.ts`, run by CI job `install-e2e`. | Merged. CI job `install-e2e`: **6 of 6 tests passed** on head `8832122` (the merged head), in run [53123469912](https://github.com/hieunyit/webkit-plugins/actions/runs/53123469912) job [164503760304](https://github.com/hieunyit/webkit-plugins/actions/runs/53123469912/job/164503760304) (event `push`, 4 m 45 s) and in run [53123473648](https://github.com/hieunyit/webkit-plugins/actions/runs/53123473648) job [164503772448](https://github.com/hieunyit/webkit-plugins/actions/runs/53123473648/job/164503772448) (event `pull_request`, 5 m 11 s). |

The six tests, in file order: `Ubuntu 24.04 (apt)`: "the dialog command installs the runner: Phase 3, Online, smoke
task", "a smoke job runs on it (Central dispatch, run now)", "running the same command again exits 0 and changes
nothing", "Re-enroll gives a command with --reenroll that replaces the credential"; `Rocky Linux 9 (dnf)`: "a wrong pin
stops the command before install.sh is fetched: nothing is installed"; `workspace deleted after the command was
minted`: "the enrollment fails with the listed causes and the host keeps the package, disabled".

## What the evidence can and cannot show

Read these four limits before the table. Each one is stated by the evidence itself or follows from it.

1. **#124 does not run `install.sh`.** Its own "Limits" section says `install.sh` (#123) was not run, and that the VM
   steps other than `RC-FRESH` used the `postinst` from before #122. `RC-FRESH` used only the fresh-host marker of the
   installer, not its script.
2. **#124 predates #128's installer changes.** #124 tested master `45b5654`. #128 then changed `install.sh` and the
   package: every `install.sh` install now writes `"execution": {"catalog_exec": "launcher"}` into `runner.json`, not only the
   smoke-task install (`513d44e`). That makes `setup` install the task launcher units, which the Phase 2 flip and so
   Phase 3 need, so it changes the path of every fresh host. The same commit moved the `report-v1` example to
   `/usr/share/webkit-runner/examples`. Re-enroll is offered on every runner (`fc7d50d`). No VM has run any of that.
3. **#128 runs in privileged containers made to look like hosts.** The design (§11.1, "PR 5 as built") says so. The
   spec neither enables nor checks SELinux, so it shows nothing about contexts or AVCs. The Ubuntu host is 24.04, not 22.04.
4. **The #128 Rocky test is mainly a wrong-pin test.** Its name and first assertions cover only the wrong pin (exit 1,
   `install.sh` never fetched, nothing installed). The spec then also runs the correct command on the same Rocky 9
   container and asserts exit 0, "privilege phase 3", Phase 3 and Online. That is a container install, without SELinux;
   it is not a Rocky 9 VM install, and it is the only Rocky install that used the UI command.

## Coverage of the PR 6 checklist

Status key: **VM** = covered on a real VM by #124; **Container** = covered in containers by the #128 E2E; **Not
covered** = no evidence. "#124 file" paths are relative to `plugins/cronhub/docs/lab/results/phase3-rerun-2027-01-01/` on
the branch `claude/project-thread-1lq902`.

| # | Item | Rocky 9 (SELinux enforcing) | Ubuntu 22.04 | Where the evidence is |
|---|---|---|---|---|
| 1 | The command from the UI | **Container**, partly: the UI command ran in a Rocky 9 container after the wrong-pin case. **Not covered** on a VM. | **Not covered** on 22.04. **Container** on 24.04 only. | #128 tests "a wrong pin stops the command…" (Rocky) and "the dialog command installs the runner: Phase 3, Online, smoke task" (Ubuntu 24.04), run 53123469912 job 164503760304. |
| 2 | `ls -Z` with no AVCs | **VM**, partly: "SELinux denials that name the runner: 0" on the real-backend run and on `RC-FRESH`. **Not covered**: no `ls -Z` output was recorded. | **Not covered** (no SELinux; "no audit log"). | #124 files `rocky9/real/summary.txt`, `rocky9/fresh/summary.txt`; `selinux=Enforcing` in the evidence of `rocky9/real/proofs.jsonl`. `restorecon` in `install.sh` (design §6, step 7) was not run on a VM. Containers: **Not covered**. |
| 3 | Phase reached: Phase 3 on a fresh host | **VM**, with the marker only: `RC-FRESH` PASS, Phase 3 before the first start, all three job kinds succeeded. **Container**: Phase 3 after the installer, Rocky 9 and Ubuntu 24.04. | **Not covered** on a fresh host (#124 ran the fresh host on Rocky only). The real-backend run reached Phase 3 by upgrade. | #124 `rocky9/fresh/proofs.jsonl` (`RC-FRESH`, `RC-RUNS`, `RC-CANCEL`, `RC-UNDO`); `rocky9/real/proofs.jsonl`; `ubuntu2204/real/proofs.jsonl`. #128 install tests, `expectPhase3` after the command. |
| 4 | An expired token, then Re-enroll | **Not covered** on a VM. | **Not covered** on a VM. | **Container**, partly: Re-enroll on a healthy Ubuntu 24.04 runner gives a command with `--reenroll` that replaces the credential (test "Re-enroll gives a command with --reenroll…"); the deleted-workspace test shows the failure text "the token expired" among the causes. **Not covered**: no test lets a token expire and then re-enrolls. |
| 5 | `install.sh --upgrade` | **Not covered.** #124's `RC-UPGRADE` upgrades with `dnf`, not with the script, and with the `postinst` from before #122. | **Not covered.** Same: `RC-UPGRADE` used `dpkg`. | #124 `rocky9/real/proofs.jsonl`, `ubuntu2204/real/proofs.jsonl` (`RC-UPGRADE`: package upgrade, PASS). The E2E has no upgrade test; the installer's upgrade is covered only by the stubbed Go harness (`TestInstallShUpgrade`), which is not lab evidence. |
| 6 | Removal (design §6.2) | **Not covered.** | **Not covered.** | #124's `RC-UNDO` and `UNDO` revert the privilege phase; they do not remove the package. The deleted-workspace test checks that the package is kept, not removal. |
| 7 | The §6.3 reset (move a host to another binding) | **Not covered.** | **Not covered.** | The deleted-workspace test (#128) ends with the host in the state that the reset starts from (package and `runner.json` kept, service disabled, no credential). The three reset commands themselves were not run anywhere. |

## Results of #124 that this report passes on

These are #124's own results, recorded as it reports them. They are about the Phase 3 runner and its packages, not about
`install.sh`.

- **Against the real backend**, Phase 2 package enrolled with a real token, then upgraded with `dpkg` or `dnf`:
  `RC-P2`, `RC-UPGRADE`, `RC-RUNS`, `RC-CANCEL`, `RC-RENEW`, `RC-LONGRUN`, `RC-LEASELOSS` and `RC-UNDO` PASS on Ubuntu 22.04,
  Ubuntu 24.04, Rocky 8.10 and Rocky 9.9 (SELinux enforcing on Rocky). QEMU without KVM, one run per guest.
- **Fresh host (#122):** `RC-FRESH` PASS on Rocky 8 and Rocky 9 (the marker only). The first Rocky 8 attempt failed
  (`rocky8/fresh-attempt1/`) because the harness created jobs before the runner had reported its catalog; it was repeated on a
  new guest. On Rocky 9 the harness script was edited while it ran and stopped after `RC-UNDO`; #124 collected the journal
  and the SELinux count by hand.
- **`MIXED-B` is recorded as FAIL** on Ubuntu 22.04 and 24.04 (`ubuntu2204/upgrade/proofs.jsonl`,
  `ubuntu2404/upgrade/proofs.jsonl`). #124 classes it as an expectation failure, not a product failure: the proof expects
  an old launcher to refuse the Phase 3 runner, which holds for `dabe590` but not for the launcher of `09d3764`, which
  already knows the runner user. #124 then checked the refusal with the `dabe590` launcher on the same guests
  (`peer_refused`, "peer uid 997 is not 0"; `ubuntu2204/launcher-dabe590/journal.txt`). This report does not judge that
  classification.
- **The claim 500 note:** #124's server log has one 500, on a `claim` of the Rocky 8 runner at 02:52:22
  (`rocky8/fresh/`). `RC-UNDO` stopped that runner at 02:52:21, so #124 names a connection closed in the middle of the
  request as the likely cause, and says the server logs no reason. The next jobs of that runner succeeded. Master has since
  merged `04db901` (#129), which answers a request that the caller cancelled with 499 instead of 500; whether it covers this
  case was not checked here. On Ubuntu 22.04 and Rocky 9 the server log has no 5xx.
- **Containers:** all 19 proofs PASS on Ubuntu 20.04, 22.04 and 24.04, and the six `postinst` proofs were repeated with #122's
  `postinst`. Not used in the table above, because containers show no SELinux behavior.
- **#124's own limits:** one run per guest, without KVM (times are upper bounds); Debian not run; on Rocky only the
  real-backend steps ran; the fresh host ran on Rocky only.

## Remaining to run on a VM

Run on a Rocky 9 VM with SELinux enforcing (`getenforce` prints `Enforcing`) and on an Ubuntu 22.04 VM, against a server
that serves the packages of the current master (`install_public` on, `install_ca_pem` and `install_origin` set). Use the
command from the UI, as root, each time.

1. **The command from the UI (item 1), both VMs.** Register a runner in the UI (Runners, Register, reason), copy the
   command, paste it. Expected: exit 0, "privilege phase 3" in the output, the runner Online, no token in the output or in
   `ps`.
2. **`ls -Z` and AVCs (item 2), Rocky 9.** After step 1:
   `ls -Zd /etc/webkit-runner /var/lib/webkit-runner /usr/local/bin/webkit-runner /usr/lib/systemd/system/webkit-runner.service`,
   and the files that `install.sh` relabels with `restorecon`: `ls -Z /etc/webkit-runner/runner.json`,
   `/etc/webkit-runner/server-ca.pem` (pinned installs) and `ls -Zd /usr/local/libexec/cronhub /usr/local/libexec/cronhub/report-v1`
   (with `--smoke-task`). Then `ausearch -m avc,user_avc -ts boot | grep -c webkit-runner`. Expected: the package's contexts and a count of 0. Save both
   outputs. Ubuntu 22.04 has no SELinux; record that instead.
3. **Phase on a fresh host (item 3), both VMs.** Use a host with no package, no `/var/lib/webkit-runner` and an empty
   `/etc/webkit-runner`. After step 1 check the drop-in `20-runner-user.conf`, the process uid, and run a smoke job
   (`--smoke-task`) and one catalog job. Expected: Phase 3 at the first start, jobs succeed.
4. **Expired token then Re-enroll (item 4), both VMs.** Register a runner, wait more than 10 minutes (the token lifetime is fixed in the core), paste the command and record the failure text and exit code. Then use Re-enroll in the UI, paste
   the new `--reenroll` command. Expected: the second command succeeds, the host holds a new credential, and the server
   has one live credential for the runner.
5. **`install.sh --upgrade` (item 5), both VMs.** On an installed host, run
   `s=$(mktemp) && curl -fsSL https://HOST/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --upgrade --url https://HOST [--ca-sha256 HEX]`
   once with the same package (expected: no change) and once after the server serves a newer package (expected: `postinst`'s
   drain probe, design §6.2, either restarts the runner and `verify_runner_process` passes, or leaves the old process
   running and prints the drain command). A server with a pinned CA needs the `ca.pem` and `--cacert` form of the UI
   command instead of the bare `curl`. Repeat a job
   after it. Also check that an older package is refused (downgrade).
6. **Removal (item 6), both VMs.** `webkit-runner drain --wait`, then `apt-get remove webkit-runner` or `dnf remove webkit-runner`.
   Expected: the service is gone, `/etc/webkit-runner` and `/var/lib/webkit-runner` are kept, then revoke the binding in
   CronHub. On Rocky 9 run `ausearch` again for AVCs.
7. **The §6.3 reset (item 7), both VMs.** Revoke the binding (or delete the workspace), then register another runner (a new binding) and run its command, and record
   the refusal text. Re-running the same runner's command on the revoked host exits 0 and prints no reset (design Q2). Run the three commands that the message prints (drain or stop, `disable --now`, `rm` of `runner.json`
   and `credentials.json`), run the command for a new binding. Expected: the host joins the new binding and the package
   is unchanged.
8. **Re-run the #124 steps that predate #128 (limit 2), both VMs,** with the installer's current packages: at least
   `RC-FRESH`, `RC-RUNS`, `RC-CANCEL` and `RC-UNDO`, and a reboot of a Phase 3 host.

When these pass, record the results as files next to this report and change the design's PR 6 row from "evidence
mapping" to "run on VMs".
