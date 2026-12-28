# CronHub pilot: on-call guide (one page)

**English** · [Tiếng Việt](oncall.vi.md)

For the person paged at night who does not know CronHub. Full detail: [pilot runbook](ch15-pilot-runbook.md).
**Before the pilot, every `____` below must be filled in.**

## 1. First 5 minutes

1. **Webkit up:** open CronHub **Home** (`/cronhub/dashboard`). It must load. A Webkit `503 plugin_unavailable` with `reason=concurrency` is in row 7.
2. **Plugin active:** Admin > Plugins: CronHub is approved, not `pending_approval`.
3. **Critical incidents:** Incidents, filter severity `critical`, status `open` or `acknowledged`.
4. **Runs starting:** Executions. Scheduled runs are claimed in their minute (D2 at least 99.5 %, Appendix A Q1).
5. **Database:** DB CPU (R3) below 79 %; at 85 % or more, stop the rollout now (row 7). R3 is the 10-minute mean of all
   postgres processes as % of **one** core (on N cores, divide by N to compare with a host dashboard). Dashboard: ____

## 2. What to do first

| What you see | What it means | Do this first | Do not | Details |
|---|---|---|---|---|
| `tick_missed` (warning), D2 below 99.5 % | Scheduled runs were not claimed in their minute: late dispatch, clock skew, or a stopped runner | Check the clock: NTP offset under 100 ms on app servers and DB | Do not replay missed minutes (no catch-up) | [Playbook 1](ch15-pilot-runbook.md#playbook-1-scheduled-tasks-missed-tick_missed-d2-falling) |
| Plugin `pending_approval`, runners refused | A deploy changed the approval hash and CronHub is disabled | A super admin re-approves CronHub in Admin > Plugins, now | Do not wait: an attempt still unapproved after 120 s ends `unknown` | [Playbook 2](ch15-pilot-runbook.md#playbook-2-cronhub-pending_approval-after-a-deploy) |
| `attempt_unknown` (critical) | A runner lost an attempt; that runner is blocked and claims nothing | Read `attempts/` in `<state_dir>` (`/var/lib/webkit-runner`) and `sudo journalctl -u webkit-runner -u cronhub-task-launcher --since -1h` | Do not reconcile without that evidence | [Playbook 3](ch15-pilot-runbook.md#playbook-3-attempt_unknown-a-runner-is-blocked) |
| `runner_launcher_unavailable` (warning) | Script and root work on that runner is withdrawn; so are catalog tasks on a host switched to the launcher (the default in this release) | `sudo systemctl restart cronhub-task-launcher.service` (no drain needed) | Do not restart `webkit-runner` without a drain | [Playbook 4](ch15-pilot-runbook.md#playbook-4-runner_launcher_unavailable) |
| `runner_root_withheld` (warning) | The runner offers no root work while a root job targets it | Read the cause named in the incident detail | Do not remove `/etc/webkit-runner/deny-root` before the root review is done | [Playbook 4b](ch15-pilot-runbook.md#playbook-4b-runner_root_withheld) |
| `root_new_digest` (critical, always notified) | A root run used code, arguments or an account never seen on that runner | Find job, revision, approver, `approval_kind` in the audit. Nobody confirms it was expected: now `sudo touch /etc/webkit-runner/deny-root` on that host, revoke the version (catalog entry: playbook 5), pause the job, call Security | Do not acknowledge or resolve it as routine | [Playbook 5](ch15-pilot-runbook.md#playbook-5-root_new_digest-critical) |
| DB CPU above 79 %, or `503 plugin_unavailable` `reason=concurrency`, or UI actions fail | Database saturated, or the plugin's 64 in-flight cap is reached | At 85 % DB CPU: stop the rollout and add no hosts | Do not add hosts while DB CPU is above 79 % | [Playbook 6](ch15-pilot-runbook.md#playbook-6-db-saturation-or-503s-r3-d5-d6) |

## 3. Stop safely

- **Script or root work on hosts:** create `/etc/webkit-runner/deny-scripts` (scripts) or `/etc/webkit-runner/deny-root`
  (root tasks), for example `sudo touch /etc/webkit-runner/deny-scripts`. Within 2 s, running work is killed (`failed`,
  `kill_switch`) and new work is refused. Use the configuration-management tool on every pilot host. A root script
  already running keeps full root for up to 2 s. Remove the file to resume.
- **One job:** Jobs > the job > **Pause** (needs `cronhub:manage` and an elevated session). Scheduled runs stop.
  Runs already claimed keep running to their own limit.
- **One script version (irreversible):** Scripts > the script > version row > **Revoke version**, with a reason. Running
  central attempts are killed. Offline Local runners keep running until their window ends: use the host file for those.
- **One runner:** `sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json`. It has no time
  limit (a run may last up to 6 h). Ctrl-C does not cancel the drain: the runner claims nothing, exits when its runs are
  reported and stays stopped. Start it again with `sudo systemctl start webkit-runner`. To remove it: after the drain,
  Runners > row actions > **Disable**. Disable revokes the credential (only **Re-enroll** brings the runner back) and
  kills any run still going within about 2 minutes; it ends `unknown`.

## 4. Never do

- Do not delete `<state_dir>/attempts/` or `rejected/`: they are the evidence for reconcile.
- Do not restart `webkit-runner` without a drain: every run in flight becomes `unknown`.
- Do not send `SIGUSR1` to a runner older than 0.6.
- Do not Disable or Re-enroll a runner that is still running work: drain it, stop it, then act.
- Do not reconcile, resolve or acknowledge without evidence and a written reason.
- Do not reconcile, revoke or re-enroll with an API token: these need a browser session.
- Do not run migration Down sections, or roll back to 0.5.x once a script revision exists.
- Do not set `offline_max_seconds` on a workspace: Local stays off during the pilot.

## 5. Escalate when, and to whom (fill before the pilot)

- Pilot owner, stop and go/no-go decisions: ____ · channel ____
- Super admin, plugin re-approval: ____ · channel ____
- Webkit core on-call, a late dispatch after the G1 pin is a regression: ____ · channel ____
- Database owner, DB CPU and connections: ____ · channel ____
- Runner host administrator, drain and deny files: ____ · channel ____
- Security contact, `root_new_digest` you did not expect: ____ · channel ____

Escalate at once when: a `root_new_digest` you did not expect; DB CPU at 85 % or more; any 5xx, 401 or 403 (D5 and D6
must be 0); an `attempt_unknown` open for more than 15 minutes; D2 below 99.5 %.

## 6. What to write down for the handover

- Time, incident kind and subject, and who acknowledged it (with the reason).
- Every deny file, pause or revoke: which hosts, job or version, reason, time, and when it was removed.
- Every reconcile decision: outcome and evidence.
- Drain state of each host, and any runner disabled or re-enrolled.
- Open `unknown` attempts and open critical incidents (Appendix A, Q3 and Q4), D2 and DB CPU at handover.
- Anything still pending: approvals, the rollout wave in progress.
