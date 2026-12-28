# ADR: Long runs, overlap policy, root execution, self-approval and managed scripts

> **Superseded 2026-12-28 (no deployments exist):** the server no longer gates on `slots/1`, `long_run/1`, `cancel_signal/1`, `local_overlap/1`, `local_run_as/1` or `catalog_digest/1`. Every current runner advertises them, so the 3 600 s default and the `long_run` / `local_overlap` target refusals, the reply-field gating on those capabilities (`max_run_seconds`, `ceiling_remaining_seconds`, `cancel_requested`, `job_id`) and the digest and `run_as` filtering are gone; a binding that has not sent a heartbeat yet has one slot. A **protocol floor** replaces the gates: a heartbeat without a profile, or without `slots/1`, `long_run/1`, `cancel_signal/1`, `catalog_root/1`, `catalog_digest/1` and `root_withheld/1` (plus `local_overlap/1` and `local_run_as/1` next to `local_schedule/1`), is refused with 422 `runner_protocol_too_old` and nothing from it is recorded, so the server reads `catalog_root/1` and `root_withheld/1` as always present too. That removes the **unreported** root state: `root_unreported_target_ids` (revision reads), the fail-closed branch of the `forbidden_privileged` self-approval check that counted an unreported target as root, and the `not_reported` cause of `runner_root_withheld` no longer exist (a runner that cannot mark its entries is refused at the heartbeat and has no catalog stored). The `unreported` text below is kept for the record. `local_schedule/1`, `managed_script/1`, `task_launcher/1`, `catalog_launcher/1` and `memory_max/1` are unchanged. The sections below describe the design as written and keep the compatibility text for the record.
>
> **Also superseded 2026-12-28 (no older deployments; compatibility removed in #104–#108):** `execution_attempts.runner_id` is NOT NULL (00037) and the claim has no NULL branch; the runner sends one full heartbeat and never steps down (no `unknown_field` levels, no 10-minute re-probe), and keeps no one-slot, no-`reason`, no-`run_as` or single-check fallback for an older server; the runner has no pre-0.6 state or drain compatibility (no `attempt.json` migration, no `drain-capable` marker, no drain exit 5; `attempts/` stays after a drain and a drained runner has no `*.json` records in it). Statements below about 0.5 or early-0.6 runners and servers, mixed fleets, step-down, the 00033 backfill, `attempt.json` and rollback to 0.5.x are history, not current behaviour.

**Status:** Proposed (2026-12-23), design and security review; owner decisions D1–D5 below are binding · **Base:**
CronHub `e4513b6` (plugin 0.5.0, migrations 00001–00016), Webkit pin `725e3a87eda6` in `go.mod`, Webkit standard
`origin/master@1bef858` (AGENTS.md, docs/ai/RULES.md) · **Plan:** [plugin-cronhub.md](../plans/plugin-cronhub.md),
[cronhub-acceptance.md](../plans/cronhub-acceptance.md) · **Extends or supersedes:** [CH00](CH00.md) §2 (catalog only, no
remote script, concurrency `forbid` only, "no self-approval even for super admin"), [CH05](CH05.md) §4 (no self-approval),
[CH13](CH13.md), [local-mode.md](local-mode.md) §2.2, §2.5, §4 Q5 and Q7, [CH12-incidents.md](CH12-incidents.md) §1.
**Revision 3 (2026-12-23):** independent review (CHANGES REQUIRED) addressed and further owner decisions applied (§0
D4–D10); re-reviews of d13f62e and bd9d262 also addressed. **Revision 4 (2026-12-24):** the container lab of D10 (PR #21) showed
that systemd authorises unit management by uid 0, not by `CAP_SYS_ADMIN`; D10's rationale, §4.4, T18, T25 and the R4
tests follow the lab. The independent review of cd9d737 replaced the socket-file mask with a directory-level one,
added a periodic self-check and closed the exec-to-`prctl` race (§4.4, T25). **Runner hardening (2026-12-24):** an
internal design review widened T25; the interim reduction and the isolation limits are in §4.7. See the resolution lists in §14. **Scope:** documentation only. No code, migration or OpenAPI change lands with this ADR; §12 splits the work into PRs,
to start after CH14.

The CH14 load work runs in parallel on `feat/cronhub-ch14-load`. Nothing here changes what that branch measures.
§11.3 lists what must be measured again once this ADR is built.

## 0. Owner decisions (binding, 2026-12-23)

| # | Decision | Earlier rule it replaces |
|---|---|---|
| D1 | Tasks may run 2–3 h. Raise the per-run maximum to a **6 h cap**, with a per-job value inside the cap. | `ledger.MaxAttemptDuration = 1h`, runner `maxTaskTimeout = 1h`, local-mode Q5 |
| D2 | Overlap policy per job: **skip** (default, today's behaviour), **queue** (at most 1 pending run, started when the previous one finishes), **parallel** (at most N). | CH00 §2 and plan line 48 ("`allow` not enabled for the pilot"); local-mode Q7 |
| D3 | Root execution is allowed **only when the machine opts in beforehand** in its local `runner.json`. There is no extra approval step for root: the normal revision flow applies. | runner `task.validate`: "UID and GID must identify a non-root task account" |
| D4 (revised the same day) | A user who holds `cronhub:approve` on the scope (default role `owner`) may approve **their own** revision. Publishing still needs `cronhub:publish`. Users without approve (`editor` and others) still need someone with approve. **No new permission.** This covers every revision, including managed scripts and root jobs. A workspace may opt in to requiring a second person (§5.4); the default is this decision. | CH05 §4 and CH00 §2 ("no self-approval, even for a super admin"); `job_approvals.decided_by <> revision_author` |
| D5 | Scripts are stored, versioned, diffed and approved **in CronHub** and delivered to runners. Operators no longer place them on machines by hand. Authoring is part of `cronhub:write` (**no new permission**). Script source is visible to holders of `cronhub:write` or `cronhub:approve`; read-only users see metadata and digests only. | CH00 §2 and plan line 11 ("only a versioned local catalog, no free remote script"); local-mode §2.2 ("never receives a script") |
| D6 | **Default run cap 6 h** everywhere: the workspace `max_run_cap_seconds` and the machine `execution.max_run_seconds` both default to 21 600. A workspace or a machine may lower it. | — |
| D7 | **No self-approval incident or notification.** Self-approval is visible through the `approval_kind` label, badge, filter, MCP field and the audit action `cronhub.self_approve` only. `root_new_digest` stays and is **critical with a grouped notification**. | — |
| D8 | **No external signing key for the pilot.** The database and the TLS terminator are trusted; this is a documented residual risk (§10 T3, T4). | local-mode Q6 stays open for after the pilot |
| D9 | Hosts that cannot run the task launcher of D10 get **no scripts and no root**; catalog tasks still work. **No fallback that widens the runner** (no extra capability, no bus access). New revisions default to `max_run_seconds` = `min(21 600, workspace max_run_cap_seconds)`. | — |
| D10 | Task units are started by a **dedicated small root service `cronhub-task-launcher`**, installed and enabled only when the machine opts in to scripts or root. It starts, stops/kills and lists units named `cronhub-task-<attempt-uuid>` and nothing else, for a caller it authenticates as the runner. **No polkit rule is shipped.** systemd lets any uid 0 caller manage units, whatever its capabilities (lab 2026-12-24), so the root runner is **denied the bus by hiding it**: on every machine, opted in or not, `webkit-runner.service` hides `/run/dbus` and all of `/run/systemd` except the journal sockets, forbids ptrace-class syscalls, and the runner exits (status 6) whenever it can still connect to the bus or systemd's private socket. The launcher is the only CronHub process that talks to systemd. | the polkit design of revision 4; the claim of revision 3 that the bus needs `CAP_SYS_ADMIN` |

D3 and D4 together bring back the risk that CH00 and CH05 were written to close. The threat model (§10) states this
plainly: **one owner (any holder of `cronhub:approve` and `cronhub:publish`) with an elevated session can publish a root script, alone, to every machine that opted
in to root in that scope.** The mitigations in this ADR keep the owner's decisions. They make that action visible and
limited to opted-in machines, and the machine owner can switch it off. They do not prevent it, and per D7 **nothing alerts in
real time on the self-approval itself**: detection is the audit trail and labels, plus the critical `root_new_digest`
incident when the new code first runs as root on a machine.

## 1. Findings in the current code that shape the design

These findings come from reading `e4513b6`. Several of them become blockers once runs last hours, so they are
decisions here and not follow-ups.

1. **A runner runs one attempt at a time.** `claimAttempt` refuses a claim while any other attempt of that runner holds a
   lease (`NOT EXISTS ... other.lease_until IS NOT NULL`). The runner keeps a single `attempt.json`, and `cycle` blocks
   in `monitor` until the run ends. With 3 h tasks, a runner's other Central and Manual jobs would wait or show as missed
   for 3 h. Parallel slots per runner (§3.4) are therefore a prerequisite of D1, not only of D2.
2. **A credential renewal in the middle of a run revokes the run.** `machineAttempt` requires `online_claims.generation =`
   the current binding generation. A runner credential lasts 24 h and renewal starts with 11 h left. Today renewal
   happens between runs because `cycle` blocks, so the problem stays hidden. With slots, or a 6 h run, the renewal would
   cancel every in-flight attempt at its next `check`. §2.3 fixes this.
3. **Pausing a job or publishing a new revision kills a running Central attempt.** The `allowed` predicate requires
   `active_revision_id = t.revision_id AND pause_requested_at IS NULL`. `check` answers `canceled` and `renew` answers
   `lease_revoked`. This contradicts local-mode §2.4 ("a pause never interrupts a running attempt") and the `resumeJob`
   comment. At 1 h it was tolerable. At 3 h, fixing a typo in a schedule would kill a backup. §2.4 decides the rule.
4. **The runner unit limits what a task can do.** `CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_KILL`,
   `NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`, `MemoryMax=256M`, `TasksMax=64` and
   `KillMode=control-group` all apply to the children. A "root" task under this unit has UID 0 without
   `CAP_DAC_OVERRIDE` or `CAP_CHOWN`, on a read-only file system, sharing 256 MiB with the runner. That is not the root
   that operators mean. §4.4 decides how root tasks are launched.
5. **The renewal ledger grows with run length.** One `attempt_lease_renewals` row is written per renewal, about every
   40 s, so a 6 h run writes about 540 rows. The renewal rows are swept after 24 h (§2.5), and the ledger as a whole after 30 days (§9).
6. **Fan-out Local siblings become `missed` at `tick + offline_ttl_seconds`** (local-mode §2.5, known limitation). With
   3 h runs and a 1 h TTL, a healthy sibling would be refused routinely (§3.3).
7. **The approval table forbids self-approval at the schema level.** `job_approvals.decided_by` has
   `CHECK (decided_by <> revision_author)`. The Go transition also refuses with `ErrSelfApproval`, answered as `409
   self_action_forbidden`. D4 needs a new migration (§5) and makes that code unreachable.
8. **Default roles.** The default roles are `super_admin`, `owner`, `auditor`, `editor` and `viewer`
   (`go/module/module.go`), and **"super admin always has all" permissions**. CronHub gives `cronhub:approve` and
   `cronhub:publish` to `owner` only, and a workspace often has one owner. That is the reason for revised D4.
9. **Approval is already two steps.** The author creates the revision and it is submitted at once. Someone else with
   `cronhub:approve` approves it. Anyone with `cronhub:publish`, including the author, publishes it after approval.
   Every human write runs `Human.RequireInTx` with `RequireElevated: true` (`humanChange`), so step-up applies to every
   operation, in production and elsewhere.

## 2. Long runs (D1)

### 2.1 Limits

| Value | Today | Decision |
|---|---|---|
| Lease term (claim, each renewal) | 2 min | **Unchanged.** Short leases keep crash detection at about 2 minutes, whatever the run length. |
| Renewal cadence | lease/3 ≈ 40 s | Unchanged |
| Per-run maximum | 1 h constant | New revision field `max_run_seconds`, 60–21 600. Existing revisions are migrated with 3 600, so they keep the 1 h behaviour; **a new revision defaults to `min(21 600, workspace max_run_cap_seconds)`** (D9). Consequence, stated in the editor ("a hung run keeps its slot and causes skipped runs for up to 6 hours; set a lower value if the job is short") and in §10 T19: with the default, a hung job holds its slot, and under `skip` every tick for up to 6 h is `skipped_overlap`. |
| Platform cap | 1 h | `ledger.MaxAttemptCeiling = 6h` (constant). The workspace setting `max_run_cap_seconds` (**default 21 600** per D6, at most 21 600, may be lowered with `cronhub:manage`) limits what a revision may ask for, the same pattern as `offline_max_seconds`. |
| Lease lifetime ceiling | claim + 1 h | claim + `max_run_seconds` + 120 s. The 120 s grace covers the runner's own timeout kill (SIGKILL to the group plus `WaitDelay`) and its result report. |
| Machine cap | catalog `timeout_seconds` ≤ 3 600 | New `runner.json` field `execution.max_run_seconds` (**default 21 600** per D6; a machine may lower it). Catalog `timeout_seconds` ≤ 21 600. The runner advertises its cap in the heartbeat profile (§4.2). A revision whose `max_run_seconds` exceeds a target's advertised cap is refused with `422 /max_run_seconds`, the same mechanism as `local_schedule/1`. |
| Capability gate | — | A revision with `max_run_seconds` > 3 600 may target only runners that advertise **`long_run/1`**. A runner advertises it only when it has slots (§3.4), the claim-time ceiling (below) and drain (§2.2). An older runner, whose catalog cap is 1 h and which blocks on one attempt, can therefore never be given a long run. |

**Two deadlines, one rule.** The server ceiling counts from the **claim**; the runner's timer counts from the **start**.
The claim and start replies therefore carry `ceiling_remaining_seconds` (the server's ceiling minus its own clock,
measured like `remaining_seconds` so the clocks need not agree). The runner kills the task at the earlier of
`start + min(revision, catalog or script, machine cap)` and `ceiling − 60 s` on its own clock, reports `timed_out`, and
still has the rest of the 120 s grace to deliver the result. A slow start never turns a timeout into `unknown`.

The approver sees `max_run_seconds`, and it is immutable in the revision. `lease_limit_reached` keeps its meaning: the
run used up its own maximum.

The total lease lifetime **does** rise with the run, up to 6 h 2 min. A cap shorter than the run would kill the run at
the cap (`lease_limit_reached` leads to SIGKILL), which defeats D1. Safety still comes from the short term, not from the
ceiling. A dead runner loses its lease within 2 minutes, and the next `reconcileAttempts` pass records `unknown`.

### 2.2 Interaction matrix

| Situation | Behaviour (new) | Why it stays safe |
|---|---|---|
| Runner process crash or restart mid-run (Central) | In-unit catalog tasks die with the runner (`KillMode=control-group`). Transient task units are stopped by three independent means (§4.4 "Runner death"): the helper kills its task when the exec socket closes, the runner has the launcher list and stop every leftover `cronhub-task-*` unit at start **before** any script or root claim or tick, and `RuntimeMaxSec` bounds the rest. The lease runs out within ≤ 2 min and the attempt becomes `unknown`. On restart the runner reports `unknown` from its attempt record. | No resurrection; same as today. A 3 h run lost at 2 h 50 min is `unknown`, not `failed`. The operator reconciles (CH12 `attempt_unknown`, critical). |
| Runner upgrade | **Asynchronous drain** (PR R1). `SIGUSR1`, or the file `<state_dir>/drain`, puts the runner in drain: it stops claiming Central work and starting Local ticks (those are reported `skipped_overlap` with reason `draining`), keeps renewing and reporting in-flight runs, and exits 0 when none is left. `webkit-runner drain --wait [--timeout D]` creates the file and waits, reading the state directory, until the attempt records are gone. There is no blocking `ExecReload`. The package post-install script runs `systemctl try-restart` only when `drain --wait --timeout 0` reports no attempt in flight; otherwise it leaves the old binary running and prints the command to drain first. **After a clean drain the runner exits 0 and, with `Restart=on-failure`, stays stopped**: the runbook is drain, install, `systemctl start webkit-runner`. While it is stopped, Central attempts for it become `missed` at their deadlines and Local ticks are reported `missed` after the restart (no catch-up). | Without drain, every upgrade turns in-flight long runs into `unknown`. |
| Runner state format | `attempt.json` becomes `attempts/<attempt_id>.json`. A new runner moves an existing `attempt.json` into `attempts/` at start (same content, atomic rename), and on a clean drain exit leaves `attempts/` empty and removed. | An older runner does not know `attempts/` and cannot refuse it, so **downgrade is supported only from a drained state** (README and runbook). A new runner refuses to start if both `attempt.json` and a non-empty `attempts/` exist. **Superseded 2026-12-28:** there is no `attempt.json` migration or refusal any more; `attempts/` stays after a drain and a drained runner has no `*.json` records in it. |
| Network loss mid-run (Central) | Renewals fail. The runner retries inside the lease and kills the task when the lease runs out (existing rule). | The center never thinks a run holds a lease it cannot renew. Long Central jobs on flaky links should be Local (§2.2 last row). |
| Local run longer than `offline_ttl_seconds` | Expiry stops new starts and never kills a running process (local-mode §2.3). The run finishes and its report is spooled. | Unchanged rule. Offline TTL (5 min–4 h) limits when a run may **start**, never how long it may last. |
| Local report of a long run arriving late | Accepted when its tick lies in an assignment interval of that runner, whatever the arrival time (unchanged). | — |
| Local fan-out sibling horizon | `tick + offline_ttl_seconds + queue_wait + max_run_seconds + 300 s`, where `queue_wait = max_run_seconds` under `queue` and 0 otherwise (§3.3). Replaces `tick + offline_ttl_seconds` in `reconcileAttempts`. | A sibling can still hold valid unreported work until then. Before that horizon it cannot be declared missed. |
| Handover (Local→Central/new revision) during a long run | Unchanged two-phase rule. The runner stops starting ticks at once, waits for the in-flight run, then acknowledges `stopped`. **A handover can now take up to about 12 h**: up to 6 h for the run in flight plus up to 6 h for a run started from the queue before the stop arrived. Under `queue`, the pending tick is reported `missed` at stop and never started (§3.3). | The single-owner rule holds. The cost is a longer release, and the owners view (`GET /jobs/{id}/owners`, state `releasing`) gains `running_until` (start + `max_run_seconds`) so operators see the worst case. The publish dialog of a Local job states it in plain words: "the machine may keep running the previous version for up to N hours before the change takes effect". |
| Release cursor rule | Unchanged. `stopped_at` = max(acknowledgement, `last_fired_tick`). The cursor = max(own cursor, `last_fired_tick`, now + 1 min). A queued tick dropped at stop counts as handled in `last_fired_tick`. | The center never ticks a label that the runner handled. |
| Central job published as Local while a Central run is in flight | Unchanged. The snapshot is offered only when no attempt of the job on that runner is unfinished or `unknown`, so the handover waits for the run (≤ 6 h). | — |
| Incidents | `runner_offline` (5 min) is unaffected: heartbeats continue during runs. `attempt_unknown` and `attempt_failed` are unchanged. New `attempt_overrunning` is **not** added: the lease ceiling makes an overrun impossible, it becomes `timed_out` or `unknown`. | — |

### 2.3 Credential renewal during a run (fixes finding 2)

The authority of an attempt follows the **lineage** of the runner's credential, not one exact generation. When the
machine handler sees `verified > binding.generation` on a valid credential, it sets `online_claims.generation =
verified` in the same transaction for that runner's attempts in `claimed`, `running` or `cancel_requested`, where the
claim generation equals the old binding generation. The handler already updates `runner_bindings.generation` in that
place.

`reenroll`, `revoke` and `disable` go through `changeRunner`, never through this path. They therefore still leave
in-flight attempts on a stale generation and revoke them. This is the current intent ("same credential generation"),
now limited to real identity changes.

A test must show that a renewal at hour 2 of a 3 h run keeps the run alive, and that a re-enrollment at the same moment
kills it.

**Single machine gate (2026-12-24).** Every machine request (heartbeat, claim, start, check, renew, result, log, the
batched check, Local sync and report, script fetch) calls `Machines.RequireInTx` exactly once, as the final gate after
every domain and audit write, as the Webkit contract asks. The earlier call at the top of the transaction is gone:
the host middleware has already authenticated the credential for the request, the final call's row locks cover
revocation and expiry until commit, and a refusal rolls back everything before it. The binding lookup that opens the
transaction is keyed by the caller's runner id (`r.id` = the host-set actor of type `machine`, whose id is the runner id since
the core manages the runner identity, Webkit PR #219), so before the gate a credential only reads, locks or writes its own runner's rows; another runner's ids
answer the same 404 as unknown ones, and the refused-fetch log of §6.5 names the caller's own runner. This also fixes an
older hole: a valid credential sending another runner's ids took `FOR UPDATE` on that runner's binding before any
identity check (cross-runner lock and 404/403 oracle). The renewal move above needs the verified generation before the
attempts are read, so a renewal is handled by a retry: when the gate returns a generation newer than the binding, the
transaction rolls back and the request runs once more, moving the attempts and the binding first, with its own final
gate (two gate calls for the first request after a renewal, about once per 12 h per runner). Saving: one
`machine_require` and one proof insert/delete per request (`docs/load/db-profile-2026-12-24.md`, item 3). Accepted
residual: a credential revoked in the short window between the host's authentication and this transaction can still
get its **own** runner's domain error (404, 409 or 422) instead of 403, with the transaction rolled back, and the
refused-fetch warning of §6.5 can name its own runner in that window; the next request fails at the host. Tests:
`machine_gate_db_test.go` (single gate per path, foreign runner, renewal retry, re-enrollment between the two passes,
a second renewal seen by the second pass).

### 2.4 Pause and revision change during a run (fixes finding 3)

**Decision: drain, do not kill.** A running attempt stays authorized after a pause or after the publication of another
revision. It is also authorized when the runner binding changes to another catalog, as long as the attempt's own task
was trusted at claim. It continues to its own `max_run_seconds`.

How the runner learns of a cancel or a revocation decides the outcome:

- An explicit operator cancel sets `cancel_requested`. `check` then answers `canceled: true` while a renewal is refused
  with 409 `lease_lost`. On `lease_lost` the runner makes one `check` before it kills (without it the outcome depended
  on which poll came first).
- `canceled` alone cannot tell a cancel from other causes: it is also true for a revocation (`!allowed`), for an expired
  lease (`!now.Before(until)`) and for an attempt that already ended, and `lease_lost` also covers an attempt that
  reconcile turned `unknown` after the lease expired. So **`check` carries `cancel_requested: bool`**, true only while
  the attempt is in `cancel_requested`. It is sent to the single and the batched check (not to start, renew or claim)
  and **only to a runner that advertises `cancel_signal/1`**, because the 0.5 and early 0.6 runners decode these replies
  strictly and would refuse an unknown member (same rule as `ceiling_remaining_seconds`, below). After `lease_lost` the
  runner ends `cancelled` only when `cancel_requested` is true; with it false (or the check failing) the attempt ends
  `unknown`. A server without the field (old server, new runner) keeps the previous rule: `canceled` alone ends
  `cancelled`. No reason enum (`cancel`, `revoked`, `lease_expired`) was added: nothing consumes it, and the runner
  decides on the one distinction that matters, cancel or not. It can be added later behind the same capability.
- Every other renewal refusal (`lease_expired`, `lease_limit`, `renewal_order`, `not_found`, `lease_revoked`, so also
  the revocations below) and a local lease expiry end `unknown`: the check is not consulted, because after
  `lease_expired` it also answers `canceled`. A revocation is a security event, not an operator cancel, so on the
  renewal path it stays `unknown` and never `cancelled`.
- The periodic check path (a check seeing `canceled`) is unchanged: it kills and reports `cancelled` for cancels and
  revocations alike. This remains the one inconsistency between the paths. Making it follow `cancel_requested` would
  turn revocations seen by check into `unknown`; that is a behaviour change left to the owner's decision.

The things that revoke a running attempt (`lease_revoked`, then SIGKILL) are listed below:

- an explicit `cancel`
- archiving the job
- revoking or disabling the runner, or re-enrolling it
- **changing the workspace catalog or policy reference** (`scope_settings`): deliberate, because changing what a
  workspace trusts is a security act, not a routine edit
- **revoking the script version** (§6.7)
- the machine's own kill switch (§4.5)

Drain applies to attempts that have **started**. A queued attempt that has not been claimed follows the new state:
`claimAttempt` stays strict (active revision, job not paused), so a queued attempt of a superseded revision or a paused
job is never claimed and becomes `missed` at its claim deadline (`not_after` or the tick's minute). Note the existing
rule that **publishing clears a pause** (`control_jobs.go`: publish sets `pause_requested_at = NULL`). The publish
dialog of a paused job says so.

| Option | For | Against |
|---|---|---|
| Drain (chosen) | Matches local-mode §2.4 and the `resumeJob` comment. A schedule edit never kills a 3 h job. Central and Local behave the same. | A revision published to fix a harmful script does not stop the old one. The operator must also press cancel, and the UI publish dialog shows "N runs of the previous revision are still running" with a cancel link. |
| Revoke (today's code) | Publishing is also a kill. | A destructive side effect of a routine edit. Local cannot do it anyway, so the two modes differ. |

### 2.5 Renewal ledger retention (finding 5)

The `cronhub.archive_reconcile` obligation job gets a bounded sweep. It deletes `attempt_lease_renewals` rows of
attempts finished more than 24 h ago, in batches of 1 000 with `SKIP LOCKED`, looping until a **2-second time
budget** per pass is used up (not a fixed row count, which could fall behind under the long-run load of §11.3). The replay of a renewal only
matters while the attempt runs. After it finishes, a stale renewer gets `lease_lost` whatever the ledger holds, so the
rows have no further use.

Migration **00020** adds the index for the sweep, built `CONCURRENTLY` in its own no-transaction file, as 00016 does.

### 2.6 Implementation notes (PR B2)

- **Older runners take exactly 3 600 s.** A runner without `long_run/1` kills at its own catalog timeout (up to 1 h
  from the start) and does not know the ceiling. Above 3 600 its timer could outlive the lease; below, the lease
  ceiling (claim + value + 120 s) would end before its timer (`lease_limit_reached`, SIGKILL, `unknown`). So the gate is
  `max_run_seconds = 3600 OR long_run/1`, at revision write, claim, start, Central dispatch, reconciliation and Local
  sync. A workspace cap below 3 600 is therefore refused for such targets (422 on write, 409 on approve, publish, run).
- **Default `max_run_seconds` (pending owner confirmation of this D9 deviation).** For a new job:
  `min(21 600, max_run_cap_seconds)`, lowered to every target's advertised machine cap, and exactly 3 600 as soon as one
  target lacks `long_run/1`. Without this, the 6 h default would make every revision for a 0.5 runner fail the gate,
  and the 0.5 UI (which does not send the field) could no longer write revisions. A new revision of an existing job
  that omits the field keeps the latest revision's value, so a client that does not know it never resets it. Any value
  is then checked strictly (422 as in §2.1).
- **Lowered workspace cap.** Like `offline_max_seconds`: a stored revision above the cap cannot be approved, published,
  rolled back to or run (409), claims skip it, Central ticks and queued attempts end `policy_denied`, and Local sync
  stops the schedule. A run in flight is never killed by it.
- **Reply fields only for `long_run/1`.** The 0.5 runner decodes claim, start and check replies with
  `DisallowUnknownFields`. `max_run_seconds` (claim) and `ceiling_remaining_seconds` (claim, start, check) are therefore
  sent only to a runner whose binding advertises `long_run/1`; an older runner gets exactly the 0.5 fields.
- **Drain scope.** The relaxed rule applies once `started_at` is set. A claimed attempt that has not started is still
  checked strictly at `start` (active revision, no pause, binding catalog, `long_run/1`), like `claimAttempt`.
- **Machine cap.** `checkTargets` reads `runner_bindings.profile -> max_run_seconds` when it is a number. B2 does not
  write the profile; the heartbeat `profile` arrives with R1.
- **Sweep index.** 00020 indexes `attempt_lease_renewals (renewed_at)`. Every renewal precedes the finish of its
  attempt, so walking old renewals finds all rows of attempts finished before the cutoff without touching the rows of
  runs in flight. Unknown attempts (no `finished_at`) keep their rows until resolved, and each pass walks past those
  older than the cutoff again: at most about 540 rows per unresolved unknown attempt, which is a critical incident an
  operator reconciles. The CH14 long-run re-run (§11.3) measures the pass time with unknown attempts left unresolved;
  a durable cursor is the fallback if it does not fit the 2 s budget.
- **Local grants** do not carry `max_run_seconds` yet and the Local digest is unchanged: the runner keeps its catalog
  timeout for Local runs until R1/R2 add the field (a Local long revision is only offered to `long_run/1` runners).
- **Sweep and archive** run independently in `cronhub.archive_reconcile`; both errors are returned (`errors.Join`).

### 2.7 Implementation notes (PR R1)

R1 carries both sides of §3.4: the runner and the server routes B2 left open (the profile write, the slot predicate,
claim replay, the batched check), so a 0.6 runner and a 0.6 server meet on the final wire.

- **Wire.** Heartbeat takes `profile {slots 1-16, max_run_seconds 60-21 600}` (stored in `runner_bindings.profile`; a
  heartbeat without one clears it, so a downgrade leaves no stale count). The claim takes `held_attempt_ids` (at most
  `min(slots, 16)` distinct UUIDs, 422 `/held_attempt_ids`). `POST .../attempts/check` answers 1-16 attempts, each as a
  single check plus `attempt_id`, and `code: not_found` (with `canceled: true`) for an attempt that does not exist for
  the runner. The slot count is the profile's `slots` only together with the capability `slots/1`; any other runner has
  exactly one. All server request bodies stay strict.
- **Old server, new runner.** *(Superseded 2026-12-28: the runner no longer steps down; a refused heartbeat is logged and retried. Kept as history.)* The runner always sends `capabilities` (`slots/1`, `long_run/1`, `local_schedule/1` when
  configured) and the profile. A server that does not know a field answers 422 (`unknown_field`), and the heartbeat
  repeats one level down: without the profile (a B2 server), then without capabilities (a server before Local mode).
  Only a 422 that names an unknown field steps down. The level is remembered after a success, the full level is tried
  again every 10 minutes and after each credential renewal (a server upgraded in place is noticed), and the level decides
  the rest. At the capabilities level (a B2 server) the runner still advertises `long_run/1`, so that server sends
  `max_run_seconds` and the ceiling and runs may last up to 6 h; the runner keeps one Central slot, sends no
  `held_attempt_ids` and checks attempt by attempt. Only at the bare level (no capabilities, a server before Local mode)
  the claim has no `max_run_seconds` and the runner caps a run at 3 600 s. A missing batched route (404/405) falls back to
  single checks.
- **Local attempts and slots.** A Local attempt that is unknown keeps a lease at the center but holds no Central slot (the
  slot count joins the revision and skips `mode = 'local'`).
- **First upgrade from 0.5.** *(Superseded 2026-12-28: no 0.5 runner exists; the `drain-capable` marker and exit 5 are removed.)* A 0.5 runner knows neither the drain file nor `SIGUSR1` (which kills it). `drain` writes
  nothing for a runner that did not announce itself in `<state_dir>/drain-capable` (its PID, removed at exit) and exits 5;
  the post-install script then tells the operator to wait for `drain --wait --timeout 0` to exit 0 and restart. The probe
  and the restart are two commands, so a claim between them leaves one attempt `unknown` (documented race).
- **Machine cap lowered after publish.** The runner uses the lower value: the run is killed at the cap and reported
  `timed_out`.
- **Old runner, new server.** *(Superseded 2026-12-28: only the no-profile default of one slot remains.)* Unchanged by construction: no `slots/1` means one slot, no `profile` clears the stored one,
  an absent `held_attempt_ids` is an empty list, and replies to a runner without `long_run/1` carry exactly the 0.5
  fields (also in the batched route).
- **Claim.** The replay of a lost claim skips a claimed attempt listed in `held_attempt_ids`; a claim of a free slot takes
  the next queued attempt. The lease count excludes the attempt itself, so a replay never counts against its own slot.
  Concurrent claims of one runner are serialized by the lock on its binding (tested with eight racing claimers).
- **Runner structure.** One worker goroutine per attempt (start, task, renewals, outcome), a main loop that never waits for
  a run, and one checker goroutine for all running attempts. A cycle that acknowledged results claims on the next pass.
  An attempt record without a result and without a worker in this process (restart) is reported `unknown`, as before.
- **Behaviour changes inside a run.** A failed check no longer kills the task: the lease renewal is the authority (a
  transient failure of a 6 h run must not end it). The heartbeat is no longer sent from inside the monitor loop, and a
  failed heartbeat no longer stops a task; the main loop sends it.
- **Deadlines.** Kill at `min(start + min(catalog, revision, machine cap), ceiling - 60 s)`, reported `timed_out`. A start
  already inside the 60 s margin does not launch the task and reports `timed_out`.
- **Drain.** As §2.2. `drain --wait --timeout 0` is a read-only probe (it asks for nothing), which is what the post-install
  script needs; `--wait` without `--timeout` waits without limit; exit status 4 means attempts remain (also when the
  runner is not running and cannot report them). The runner removes a stale drain file at start.
- **Unit limits.** The drop-in check reads the runner's own cgroup limits (`memory.max`, `pids.max`) instead of the unit
  properties over the bus, which keeps the runner free of a D-Bus dependency and works under its own hardening. A limit
  that cannot be read (container, cgroup v1) is not checked. `OOMPolicy` cannot be read from the cgroup, so it is
  documented, not enforced.
- **Deferred.** The Local `reason` field (`draining`, §2.2) needs the R3 wire field: until then the tick is reported
  `skipped_overlap` and the reason is in the runner log. Local runs use the catalog timeout until R2 (§3.6 adds the maximum to Local grants). The `LockOSThread` fix has no deterministic test (the Go runtime offers no way to observe thread
  retirement); it is documented in the code and covered only by the existing process tests.

## 3. Overlap policy (D2)

### 3.1 Revision fields

`concurrency_policy` ∈ `skip | queue | parallel` (default `skip`). `max_parallel smallint NOT NULL DEFAULT 1 CHECK
(max_parallel BETWEEN 1 AND 8)`, with `CHECK ((concurrency_policy='parallel') = (max_parallel >= 2))`. The column is
NOT NULL, so the equality never meets a NULL and needs no `coalesce`. Both fields are part of the
revision, so they are approved, immutable, and included in the Local snapshot digest.

The policy is evaluated **per (job, runner)**, as CH00 §2 already states. In a fan-out job each target is independent.
One busy machine never delays or skips the others.

### 3.2 Semantics

| Policy | A tick, or a Manual request, finds on that (job, runner) … | Outcome |
|---|---|---|
| any | an attempt in `unknown` | `skipped_overlap`. **An unknown attempt blocks every policy** (plan line 48, local-mode §2.3): the earlier run may still be running. |
| `skip` | an unfinished attempt | `skipped_overlap` (today's behaviour) |
| `queue` | an unfinished attempt and no pending one | The new attempt stays `queued` with `not_after = tick + max_run_seconds + 300 s`. It is claimable only once no earlier unfinished attempt of the same (job, runner) exists. |
| `queue` | an unfinished attempt and already one pending | `skipped_overlap` for the new tick. **The oldest pending run is kept.** It is already recorded, and replacing it would rewrite a ledger row. |
| `queue` | pending passes `not_after`, or the predecessor became `unknown` | The pending attempt becomes `missed`. It is never started behind an unknown predecessor. It feeds `tick_missed`. |
| `parallel` | fewer than `max_parallel` unfinished attempts | Starts. Each tick is its own execution, so the `(job_id, scheduled_for_utc)` uniqueness is untouched. |
| `parallel` | `max_parallel` unfinished attempts | `skipped_overlap` |
| any | the runner has no free slot (§3.4) | Central and Manual: the attempt stays `queued` until its claim deadline (the tick's minute for skip and parallel, `not_after` for queue), then `missed`. Local: `skipped_overlap`, as today when `localMaxRun` is reached. |

**Manual** requests follow the same table, per target. A Manual run under `queue` competes for the same single pending
place as the schedule. Its `not_after` is the request time plus `max_run_seconds` plus 300 s. Re-runs of failed targets
(`trigger_kind = rerun`) are Manual requests.

**Duplicates stay at 0.** Nothing in this section relaxes a uniqueness:

- `(job_id, scheduled_for_utc)` for schedule executions
- the idempotency key for Manual requests
- `(execution_id, runner_id)` for targets
- `(target_id, attempt_no)` for attempts

Queue and parallel change only *when* an existing attempt may be claimed, never how many attempts a tick creates. Retry
stays at 0.

### 3.3 Mechanics per mode

- **Central and Manual.** `execution_attempts.not_after timestamptz` is new. NULL means today's rule, the end of the
  tick's minute for schedules and none for Manual.
  - `dispatchOne` computes the outcome from the table, replacing the single `busy` flag. It counts unfinished and unknown
    attempts and the pending flag, under the job row lock it already holds.
  - `claimAttempt` accepts a queued attempt when `coalesce(not_after, minute end) > now`, its (job, runner) has no
    earlier unfinished attempt (queue) or fewer than `max_parallel` (parallel), and the runner has a free slot.
  - `reconcileAttempts` marks a queued attempt `missed` when `not_after` passes instead of applying the one-minute rule.
  - A partial index cannot span two tables. Migration **00022** adds `not_after`; migration **00023** (no-transaction)
    builds `execution_attempts (target_id) WHERE finished_at IS NULL` `CONCURRENTLY`. The predicate reads the small set of
    unfinished attempts and reaches their targets by primary key. An `execution_targets (job_id, runner_id)` index was
    planned and dropped before release: measured at 300 000 targets, no plan chooses it (load doc, "After B3"). Denormalizing `job_id`
    and `runner_id` onto attempts was rejected: it needs a backfill of the largest table inside a migration.
- **Local.** The runner state changes:
  - `localJobState.Running *localRun` becomes `Runs []localRun` (≤ `max_parallel`), plus `Pending *localPending {tick,
    event_id, not_after}` for `queue`.
  - A pending tick starts when the previous run ends, **only if the offline window is still valid at that moment** and
    `not_after` has not passed. Otherwise it is reported `missed`.
  - On `stop`, `pause` or expiry the pending tick is reported `missed` and dropped.
  - On restart, every run in flight is reported `unknown` and the job goes to hold, as today. A persisted pending tick is
    reported `missed`.
  - The report keeps `scheduled_for` = the tick and `started_at` = the real start. The server already accepts a start
    later than the tick inside the interval.
  - `localMaxRun` (8) becomes the configurable Local pool of §3.4, default 8.
- **Fan-out.** Each runner applies the policy to its own target. The center's sibling horizon is the formula in §2.2.

### 3.4 Runner slots (finding 1)

Today the runner already runs up to 8 Local runs at once (`localMaxRun`) and 1 Central run. The new model keeps exactly
those defaults:

| `runner.json` | Meaning | Default |
|---|---|---|
| `execution.central_slots` | Central and Manual attempts held at once | 1 (today) |
| `execution.local_slots` | Local runs at once | 8 (today's `localMaxRun`) |
| `execution.max_tasks` | One machine-wide semaphore shared by both pools | `central_slots + local_slots` |

A task start takes a token from its pool **and** from `max_tasks`. With the defaults nothing changes. An operator who
wants Central jobs to keep running beside a 3 h job raises `central_slots`. Only `central_slots` is advertised to the
center (profile `slots`, capability `slots/1`): Local runs hold no lease at the center and are not counted there.

- **Server side.** `claimAttempt` allows up to `slots` attempts with a lease per runner, replacing `NOT EXISTS other`.
  The count is serialized by the `FOR UPDATE` on the runner's `runner_bindings` row that the machine handler already
  takes. Note that this lock also serializes all of one runner's machine requests (heartbeat, claim, check, renew); with
  the batched check below this is one short transaction per poll.
- **Claim replay.** The claim request carries `held_attempt_ids` (the runner's attempt records; at most
  `min(central_slots, 16)` entries, each a valid UUID, otherwise `422 /held_attempt_ids`). The server replays a
  lost claim only for a `claimed`, not yet started attempt of the same generation that is **not** in that list, and
  claims at most one attempt per request.
- **Batched check.** New `POST /cronhub/runners/{runner_id}/attempts/check` with all held attempt ids answers each
  `{canceled, expires_at, ceiling_remaining_seconds}` in one transaction. Runs older than 10 minutes are polled every
  10 s instead of 2 s. Renewals stay per attempt (the fence is per attempt).
- **Runner side.** One record per attempt in `attempts/`, each with its own lease renewer and spool entry. The main loop
  never blocks on a run, so credential renewal and heartbeats continue.
- **Slot accounting.** An `unknown` attempt occupies a slot on both sides until it is reconciled. This is today's "an
  unknown attempt keeps blocking its runner", narrowed to one slot.
- **Capability.** A server that sees no `slots/1` assumes 1 and keeps today's claim rule, so old runners are unaffected.
- **Resources.** More than one Central slot, or a long run, under the current unit means tasks share the runner's
  cgroup (`MemoryMax=256M`, `TasksMax=64`). Managed scripts and root tasks always run in their own transient unit (§4.4), so
  they need nothing here. The shipped drop-in `catalog-concurrency.conf` (`MemoryMax=` and `TasksMax=` raised by the
  operator) is required **only** when catalog tasks
  run in parallel or long: `central_slots > 1`, or any catalog entry with `timeout_seconds` > 3 600. The runner reads
  its own cgroup limits at start and refuses that configuration without the drop-in. Since the runner hardening of
  2026-12-24 (L4) the unit itself sets `OOMPolicy=continue`, so one catalog task hitting the OOM killer no longer stops
  the runner on systemd ≥ 243; earlier the drop-in carried that line. systemd 239 (RHEL 8) ignores the key with a
  warning, and one OOM kill still stops the runner there (the README says so).
  `long_run/1` is **not** tied to the drop-in: it means the runner has slots, the claim-time ceiling and drain, which is
  all a long script run needs.

### 3.5 B3 implementation notes

- **Where the decision is made.** `overlapSkips` (one pure function, `backend/overlap.go`) is the table of §3.2. The
  scheduler (`dispatchOne`) and the Manual run (`POST /jobs/{id}/runs`, right after `ledger.Record`) both call it with the
  same per-(job, runner) counts (`overlapWith`/`overlapLateral`: unfinished attempts of the other targets, whether one is
  `unknown` or holds an expired lease not yet reconciled, whether one is `queued`), under the job row lock. A Manual run that finds the machine busy under `skip` now ends
  `skipped_overlap` instead of queueing behind the run in flight. That is a behaviour change from 0.5, stated in the API
  changelog.
- **Pending means queued.** Under `queue` an attempt that is `queued` (not yet claimed, for example waiting for a slot)
  is the pending one, so at most one `queued` attempt exists per (job, runner).
- **Claim.** `not_after` replaces the minute rule when set. The claim also needs: no `unknown` attempt of the (job,
  runner), and fewer than `max_parallel` other unfinished attempts that are leased or older than this one (for `skip` and
  `queue`, `max_parallel` is 1, so "no earlier unfinished attempt"). The predicates read other rows and are serialized by
  the runner's binding row lock, like the slot count; they sit in the outer query next to the status recheck. The
  ledger's own check at the `claimed` event (a (job, runner) never holds more leases than its revision's `max_parallel`,
  1 before B3) stays as a second line of defence.
- **Reconcile.** A queued attempt becomes `missed` at `not_after`, or at the end of its tick's minute when it has none
  (a Manual run without `not_after` never expires, as before), and also when an `unknown` attempt of its (job, runner)
  exists. `skipped_overlap` is not an incident kind; an expired pending run is `missed` and feeds `tick_missed`.
- **API.** `concurrency_policy` and `max_parallel` are written with a revision (422 `/concurrency_policy` or
  `/max_parallel`), inherited from the latest revision when omitted, kept by a rollback, and returned by jobs and
  revisions. The job editor has the two fields for Manual and Central jobs; Local jobs send `skip` until R2.
- **Cost.** The counts are read from the unfinished attempts (a per-statement `unf` CTE joined to targets by primary key),
  so the cost follows the work in flight, not the history of the (job, runner): the per-pair form through a
  (job, runner) index on targets walked every past target of the pair (about 33 000 at 300 000 targets in 9 pairs). Measurements
  and plans: docs/load/claim-plan-2026-12-24.md, "B3". `unf` of the claim is a CTE read only when a queued candidate
  reaches the predicate, so a poll with nothing queued pays nothing.
- **Claimed is not unknown.** A predecessor that is only `claimed` (the runner crashed before the start) is cancelled by
  reconcile when its lease ends, not made `unknown`. It therefore does not block: only `unknown` and a *started* attempt whose
  lease expired (not yet reconciled) do, so a pending `queue` run survives and is claimed after the cancel.
- **Local.** *(Superseded by §3.6, PR R2.)* B3 refused `queue` and `parallel` on a Local revision and reset an inherited
  pair to `skip`.
- **Mixed fleet during a rolling upgrade.** *(Superseded 2026-12-28: no 0.5 replicas exist; the replica-order rule still holds for future upgrades.)* A 0.5 replica's reconcile applies the one-minute rule and marks a `queue`
  pending attempt `missed` at the end of its tick's minute, ignoring `not_after`. Upgrade every replica before using
  `queue` on Central or Manual jobs.
- **Wording.** `missed` from an expired queue deadline feeds `tick_missed` ("Missed schedule ticks"), also for a Manual
  run: the incident says a run was never started, and its attempt shows `missed`.
- **Deferred.** Local: done in R2, §3.6.

### 3.6 R2 implementation notes (Local overlap)

R2 is the runner side of §3.3 "Local" and the server side that feeds it. Branch `feat/cronhub-scripts-r2`.

- **Runner state.** Per job: `Runs []localRun` (at most `max_parallel`, 1 for skip and queue) and `Pending *localPending
  {tick, event_id, not_after}`; the old one-run field `running` is read at load (one `unknown` report) and never written. A
  state file written by R2 is unreadable to an older runner (strict decoding), which then holds nothing and waits for
  offers: downgrade only from a drained state. `webkit-runner drain` counts `runs` and `running`; a pending tick is not work
  in flight.
- **Policy table on the runner.** A current tick that finds fewer runs than the limit starts (a missing pool token is
  `skipped_overlap`). At the limit: skip and a full parallel job record `skipped_overlap`; queue creates the pending
  tick when there is none (`not_after = tick + max_run_seconds + 300 s`) and records `skipped_overlap` otherwise, so the
  oldest pending tick is kept. A tick that is not the current minute is `missed` (no catch-up burst), as before.
- **Pending tick.** Looked at before any new tick, every second and at the end of every run (after the predecessor has given
  its pool token back). It starts when the job owns its schedule, the runner is not draining or suspended, the window is
  valid at that moment (`now < valid_until - 5 s`), `not_after` has not passed, a run place and a pool token (`local_slots`,
  `max_tasks`) are free. It waits for a token until `not_after`. It is dropped and reported `missed` (its own event id,
  no `started_at`) in every other case: stop, pause, hold, suspension, drain, the end of the window, the deadline, an
  unknown run, a restart. Its tick is already in `last_fired_tick`, so a release never lets the center tick it again.
  A started pending run reports `scheduled_for` = the tick and `started_at` = the real start.
- **Unknown blocks every policy.** A run that ends `unknown` in the process (cancelled by shutdown, or unconfirmed) puts
  the job in `hold`, like a restart with a run in flight: nothing starts and the pending tick is dropped until the center,
  once the attempt is resolved, answers `run`.
- **Stop and expiry.** Unchanged for runs in flight (stop waits for them, expiry never kills them). The pending tick never
  survives either.
- **Run limit (Local has no lease).** The kill deadline is `start + min(task timeout_seconds, grant max_run_seconds,
  execution.max_run_seconds)`, reported `timed_out`. There is no server ceiling to count down from for Local, so the
  "two deadlines" of §2.1 reduce to this one; the window limits starts only. A format 1 grant has no maximum: it is capped at 3600 s (and the task timeout).
- **Wire and digest.** Capability `local_overlap/1`, advertised with `local_schedule/1`. A catalog grant that needs the
  policy pair, or a maximum other than 3600 s, is snapshot format `cronhub-local-snapshot/3`: the format 1 string plus
  `max_run=<s>\nconcurrency=<policy>\nmax_parallel=<n>\n`, with members `max_run_seconds`, `concurrency_policy`, `max_parallel` in the
  grant (all three or none; the runner refuses a partial or out-of-range grant). A script snapshot (format 2 already carries
  `max_run`) with a policy other than skip is format `/4`: the format 2 string plus `concurrency=` and `max_parallel=`
  lines. Everything else keeps format 1 or 2 and its old digest, so a holder is not disturbed by the upgrade. Vectors are
  pinned on both sides (`backend/local_overlap_db_test.go`, `cmd/webkit-runner/local_overlap_linux_test.go`).
- **Capability gate (server).** Sync: a runner without `local_overlap/1` never receives a Local grant for a revision with a
  policy other than skip or, for a catalog revision, a maximum other than 3600 s (an owner that stops qualifying is told to
  `stop`). Revision write: such a target is `422 /target_ids/<i>`; the default `max_run_seconds` of a new Local job is 3600 as soon as one
  target lacks the capability. Behaviour change: a runner with only `long_run/1` no longer receives Local grants with a
  maximum other than 3600 s (before R2 it ran them under the catalog timeout, which ignored the revision's maximum).
- **Reports.** Unchanged semantics: `skipped_overlap` and `missed` are not-started outcomes recorded against the queued
  attempt; a started report may start well after its tick; a replay with the same `event_id` is a duplicate, another body
  under it is `409 local_report_refused`, and a start under a new event id does not revive a `missed` tick (an `unknown`
  one it does). The release cursor rule is unchanged.
- **Format change of an owned revision.** When the digest the center computes for the owner's revision differs from the stored one
  (a revision written before R2 with a maximum other than 3600 s moves from format 1 to 3), `decideLocal` answers `stop` and releases
  on the `stopped` holding, then offers the new snapshot: the two-phase handover, never an `offer` to a runner that still owns the old
  digest (that looped forever). A running process finishes first.
- **Format 1 cap.** A grant without `max_run_seconds` is capped at 3600 s on the runner, the value the sibling horizon assumes.
- **Shutdown and undelivered unknown.** A pending tick is dropped as `missed` when the scheduler context is cancelled; a `run` grant does
  not lift the hold while an `unknown` report of the job is still in the spool.
- **Sibling horizon.** `reconcileQuery` declares a Local queued sibling `missed` at `tick + offline_ttl_seconds + queue_wait +
  max_run_seconds + 300 s` (queue_wait = `max_run_seconds` under queue, else 0), the formula of §2.2.
- **UI.** The job editor offers the policy for Local jobs too (with the Local hint); the revision review and the job detail
  show it for every mode.
- **Not covered / lab.** A real clock jump during a pending tick (the runner suspends and drops it; covered by the unit rule,
  not by a lab run). Manual runs have no Local equivalent.

### 3.7 Scheduler clock skew (Central dispatch)

`dispatchOne` reads the minute from the database clock and records the ticks up to `date_trunc('minute', now + dispatchSkewTolerance)`, with `dispatchSkewTolerance` = 3 s. Webkit fires the dispatch job at each minute boundary + 250 ms by the **application** clock, so an application clock ahead of the database by more than 250 ms plus the queue-to-run delay would otherwise see the database still in the previous minute and record tick M one run later, after its minute, where `reconcileQuery` marks it `missed` (every Central tick, with `tick_missed` incidents). Rules:

- A tick may be recorded up to 3 s early. The shifted instant (now + tolerance) only selects the job, sets the cutoff and is the new cursor `checked_at`, so the next run does not select the job again until the following window (no re-dispatch loop). Every row and event of a tick is stamped at max(database now, tick): the real instant without skew, the tick itself for an early one (so `created_at` is never after `scheduled_for_utc`, and nothing is dated in the future of the database clock beyond the tick). And `(job_id, scheduled_for_utc, 'schedule')` keeps a repeat or a second replica idempotent.
- A Central tick first recorded in its last 3 s (a late dispatch run, a Webkit retry, a replica catch-up) is `missed`: the cutoff is the next minute, so the current minute is before it, which keeps the rule that a Central tick must be claimed within its minute. The early tick of the next minute is still recorded queued, and is not `skipped_overlap` behind the missed one (a missed attempt is finished).
- `claimQuery` offers a queued scheduled attempt only when `scheduled_for_utc<=clock_timestamp()`, whether or not it has a `not_after` (queue policy).
- The overlap decision of an early tick is made at record time, at most 3 s before the minute: a predecessor that ends inside that window still counts as running (skip policy gives `skipped_overlap`, as a predecessor ending a moment after the minute would).
- `reconcileQuery` does not resolve a non-Local queued attempt before `scheduled_for_utc<=clock_timestamp()`: an outcome (`cancelled`, `policy_denied`, `missed`) stamped before the tick is refused by `Ingest` and would abort the whole dispatch run. So a pause, supersede or archive inside the 3 s window is acted on once the tick is due: the queued attempt ends `cancelled` as `disallowed`, and it cannot be claimed meanwhile (the claim checks the same conditions). Publishing a new revision inside the window: a dispatch after the publish records M under the new revision, as before. What is new is limited to an early dispatch (database clock in [M-3 s, M)) followed by a publish before M: tick M was recorded for the old revision and is cancelled as `disallowed` once due, and the new revision starts at M+1.
- An operator cancel of an early tick is stamped at the tick (`cancelAttempt`), so it succeeds at once.
- Operations: keep application servers and PostgreSQL NTP-synced (skew in the milliseconds). Beyond the window the tolerance does not help; fix the clock.

Considered and rejected: letting reconcile tolerate a recording delay of up to a minute. It would also keep the tick from being `missed`, but the run would start up to a minute late (D1/D2 of docs/load/thresholds.md), and a genuinely late tick could not be told from a skewed one, so real scheduler outages would stop producing `missed`.

## 4. Root execution (D3)

### 4.1 Opt-in model: only the machine can grant root

New block in `runner.json`, root-owned like the rest of the file (`readTrustedFile`):

```json
"execution": {
  "central_slots": 2,
  "local_slots": 8,
  "max_run_seconds": 21600,
  "managed_scripts": true,
  "interpreters": { "bash": "/usr/bin/bash", "python3": "/usr/bin/python3" },
  "accounts": [
    { "name": "backup", "uid": 1901, "gid": 1901, "working_directory": "/var/lib/backup", "home": "/var/lib/backup",
      "read_write_paths": ["/var/backups/db"] }
  ],
  "limits": {
    "non_root": { "tasks_max": 256 },
    "root": { "memory_max": "50%", "tasks_max": 1024 }
  },
  "allow_root": {
    "scope_ids": ["<cronhub-group-uuid>"],
    "environments": ["prod"],
    "job_ids": [],
    "working_directory": "/root"
  }
}
```

Rules:

- **Root is enabled only by a present `allow_root` object.** Its `scope_ids` and `environments` must contain the
  runner's own binding scope and environment. If they do not, the runner refuses to start: a copied config must never
  grant root silently.
- **`job_ids`** is an optional per-machine allowlist. Empty means any job of the scope. When it is set, only those jobs
  may run as root on this machine. This is the strongest mitigation of §10 that stays within D3 and D4: it does not
  approve anything, it narrows the opt-in.
- **Accounts.** The revision names an account (`run_as`), never a UID. `root` is a reserved name that resolves to 0:0
  only through `allow_root`. Other names resolve through `accounts`, and UID 0 or GID 0 in `accounts` is refused.
- **Catalog entries** may have `uid: 0` only when `allow_root` is present. The same opt-in covers pre-placed tasks.
- **Writable paths of a non-root task unit** are exactly the account's `working_directory` and its optional
  `read_write_paths` (absolute, clean, at most 16), passed as `ReadWritePaths=`; everything else stays read-only under
  `ProtectSystem=strict`. Paths under `/tmp` or `/var/tmp` are refused, by the runner at config load and by the
  launcher per request: non-root units have `PrivateTmp=yes`, where such a path does not exist and the unit fails to
  spawn (`status=226/NAMESPACE`, lab finding 5). Root units get a writable file system (§4.4). `limits` sets `MemoryMax=`/`TasksMax=` per kind.
  `memory_max` there is a fixed machine cap (a size such as `4G`, or a percentage such as `50%`); without it the cap is
  80 % of the host's RAM, read at every start (§4.8). `tasks_max` defaults to 256 non-root and 1 024 root.
- **Account checks (runner hardening L2, 2026-12-24).** Two kinds:
  - **Configuration checks**, part of validation (runner start, launcher start requests, `drain`, `enroll`, `setup`):
    a writable path of an account (working directory or `read_write_paths`) may not be at, under or above a path
    whose write gives root: `/etc` (with `/etc/webkit-runner`), `/usr` (with `/usr/local/bin`), `/bin`, `/sbin`,
    `/lib*`, `/boot`, `/proc`, `/sys`, `/dev`, `/run/systemd`, `/run/dbus`, `/run/webkit-runner`, the launcher socket,
    `/var/lib/systemd`, `/var/lib/dpkg`, `/var/lib/rpm`, `/var/spool/cron`, the runner's `state_dir` (default
    `/var/lib/webkit-runner`), a configured interpreter, the root working directory, and the working directory and
    executable of a root catalog entry. `/` and `/run` itself are refused as their parents; another `/run/<app>` path
    is a warning. The list is not exhaustive. A failure here refuses the configuration, as every other validation
    rule does.
  - **Host checks**, which read `/etc/group`, `/etc/passwd`, `/etc/os-release` and the directory tree. They never run
    for `drain`, `enroll` or `setup`, so a host change cannot block an upgrade, a rollback or an enrollment. A failure
    disables only what it concerns:
    - at **runner start**, an account, a catalog entry or root scripts (`allow_root.working_directory`) are disabled
      with a log line; they are no longer advertised (an account leaves the heartbeat profile, root becomes false, a
      catalog entry leaves the task list), and an assignment or Local tick that still names them is refused before it
      starts. Every other account, entry, script and root task keeps running;
    - the **launcher**, on each start request, checks only the requested account, or for a root script only the root
      working directory, and answers `config_refused`. A root catalog entry's directory reaches the helper from the
      runner, which checked it;
    - such a refusal is reported `policy_denied` (or `failed` for a Central attempt already started) with a log line
      `not started: … (config_refused): <why>`, and with `reason: config_refused` when the server accepts it
      (migration 00030: the reason enum and the `attempt_results` CHECK name `config_refused` next to `kill_switch`,
      `draining` and `launcher_unavailable`; Central shows it on the attempt). A server without 00030 refuses the value
      with 422 `/reason` `not_in_enum`; the runner then delivers the same result once more without a reason and does not
      send `config_refused` again (a reason the server does know is still sent), so the log line stays the explanation
      there. The result is never lost and never retried in a loop. A refused attempt that was already started at the
      center ends `failed` and carries no reason;

    The host checks are:
    - **Groups.** An account, or a non-root catalog entry, may not hold a root-equivalent group: `root`, `disk`,
      `kmem`, `shadow`, `docker`, `lxd`, `incus-admin`, `libvirt`, `libvirtd`, `microk8s`, `sudo`, `wheel`. This
      covers the task's own (primary) group, supplementary groups in `/etc/group` (by the configured name and by the
      `/etc/passwd` names of the uid) and the passwd primary group. The task itself gets only its primary group
      (`setgroups` to none, `NoNewPrivileges=yes`), but other processes of the same uid hold the rest, and a task can
      reach them (M1, §4.7), so such an account is not a boundary. `adm` and `systemd-journal` read every log: refused
      as the primary group, a warning as a supplementary one (the task does not hold it; the effect is disclosure, not
      root). `staff` is refused only where `/usr/local` or `/usr/local/bin` is group-writable by it (Debian's old
      `root:staff 2775`, where root runs what is there), and `admin` only on Ubuntu, whose sudoers still grants it;
      elsewhere both are warnings.
    - **Writable paths where they resolve.** systemd follows links in `ReadWritePaths=`, so each writable path is
      resolved and the configuration check above is applied again to the target, together with the `/tmp`, `/var/tmp`
      and home refusals. A path that does not exist is left to the unit, which then fails to start.
    - **Root working directories** (`allow_root.working_directory` and the working directory of a root catalog entry):
      the path is resolved one component at a time (reading each link, as the kernel does), and every directory
      entered on the way must be owned by uid 0 and not group- or world-writable. That includes the directory that
      holds each link, however many links are chained, so a link in a user-owned directory is refused even when its
      target is safe. The runner checks at start and again before every start of a root catalog entry; the launcher
      checks a root script's directory at every start. A change in the instant between check and exec is not
      prevented. A missing directory is
      refused. Paths under `/home` and `/run/user` are refused outright; paths under `/root` are accepted without the
      check, because `ProtectHome=yes` hides `/root` from the runner and the launcher.


What **Webkit can change remotely**, through an approved revision only:

- which job or script runs
- `run_as`, chosen from the account names the machine advertises
- `max_run_seconds` within the machine cap
- the overlap policy
- the parameter values

What **Webkit cannot change**:

- whether root is allowed, and for which scope, environment or jobs
- the UID/GID mapping, working directories and home directories
- interpreter paths and the interpreter allowlist
- the slot counts and the machine run cap
- the kill switch
- the environment variables beyond the fixed set in §6.6

No server message can modify these. The heartbeat only **reports** them (§4.2).

### 4.2 Advertisement and server-side checks

The heartbeat gains `profile: {accounts: ["backup", "root"?], root: bool, interpreters: [...], slots, max_run_seconds,
managed_scripts: bool}` and the capabilities `run_as/1`, `managed_script/1`, `slots/1` and `long_run/1`. It is stored in
`runner_bindings.profile jsonb`.

Each catalog entry of the heartbeat (`tasks[]`) may carry `root: true` when the runner runs that entry as uid 0, and a
heartbeat that carries these marks adds the capability `catalog_root/1` (§4.3, "Root catalog entries"). Only `true` is
stored, in `runner_bindings.catalog`; like `profile.root` it is advisory.

Writing a revision whose `run_as` or interpreter a target does not advertise is `422 /run_as` or `422 /script`,
exactly like `local_schedule/1`. This check is for the user's benefit. **The runner is the enforcement point.** At
`start` it re-checks the opt-in and answers `policy_denied` for anything not allowed locally. That covers a profile that
changed after approval and a forged or stale advertisement.

### 4.3 Audit and labels

- **Revision audit.** The audit fields of `create_job`, `revise`, `approve` and `publish` gain `run_as` and
  `script_version_id`. A revision whose `run_as = root` is labelled in the UI ("chạy với quyền root" / "runs as root"),
  shown with a red badge in the diff, and listed under a filter `run_as=root` on `GET /cronhub/jobs`.
- **Machine audit.** `machine_start` and `machine_local_report` gain `run_as` and `script_digest`. The audit allowlist
  in `AuditActions()` adds these field names.
- **Incident** `root_new_digest` (**critical**, grouped notification per D7; subject: job and runner). It holds for 24 h
  after a root start whose key **(runner, code reference, `run_as`, `effective_args_digest`)** has never started
  before. The code reference is the script digest, or for a root catalog entry its reference (see "Root catalog
  entries" below).
  `effective_args_digest` is a column of `job_executions` (migration 00019, B1), **distinct from** the Manual
  idempotency `arguments_digest`: the SHA-256 of the canonical JSON of the revision `arguments` merged with the Manual
  values, computed when the execution is created (dispatch, Manual run, or the first Local report of the tick). The
  first starts are kept in `cronhub.root_first_starts (runner_id, code_ref, run_as, effective_args_digest)` (primary
  key; 00019), inserted `ON CONFLICT DO NOTHING` in the same transaction as the Central `start` event or the Local
  report, with `first_started_at` and `attempt_id`. The incident pass reads rows newer than 24 h by an index on
  `first_started_at`. New code, new arguments to known code, or known code switched to root all open it. It is grouped
  and notified by the CH12 path with no new delivery code. This is the only real-time signal for T1, and for a **Local**
  root run it arrives only with the report, which can be hours after the start (end of a long run, or reconnection).
  **Delivery.** The notification of a `root_new_digest` incident cannot be suppressed by a user action: it is announced
  whenever `notified_at IS NULL`, whatever the status (acknowledged, manually resolved, or resolved by the 24 h window
  before the first announcement), it is exempt from the 15 minute coalescing of the other kinds (digests opened in the
  same pass share one message, later ones are announced in the next pass), and a failed delivery keeps the round
  pending and is retried. Operators can still acknowledge and resolve it. The other critical kinds follow the same rule
  for a user action (acknowledge or manual resolve) but stay coalesced; an auto resolution before the round (the condition cleared, or an operator fixed
  the cause with a manual run that succeeds or a reconcile) is not announced for them.
  **Root catalog entries.** A catalog entry with `uid: 0` (allowed only with `allow_root`, §4.1) runs as root through
  the launcher, chosen by the machine's own catalog, not by the revision (`run_as = catalog`). The server learns it
  from the heartbeat:
  - **Advertisement.** Each `tasks[]` item carries `root: true` when the entry runs as uid 0; the runner sends the mark
    only for an entry it offers (a root entry is withheld while the launcher is down or deny-root is on, so it is
    neither offered nor marked). A heartbeat with the marks also carries the capability `catalog_root/1`. No profile
    member is added (runner-privilege.md §2.5). The server stores only `true` in `runner_bindings.catalog`, and only
    from a heartbeat that also carries `catalog_root/1`: a mark without the capability is dropped, so a target is
    either reported or unreported, never both. A runner without root entries stores exactly what it stored before.
    One reference appears once, root or not.
  - **Compatibility** *(superseded 2026-12-28: the runner no longer steps down; it always sends the full heartbeat)*. Machine bodies are decoded strictly, the task items too, so a server before the mark answers
    422 `unknown_field`. The runner has a heartbeat level above the full one (`protoRootCatalog`): it sends the marks
    and `catalog_root/1` there, and on that refusal repeats the heartbeat at the full level, with the profile and
    every other capability but without the marks and without `catalog_root/1`, then probes the top level again every
    10 minutes and after each credential renewal, like the other levels. A machine without root entries sends nothing
    the older server refuses (an extra capability name is stored and ignored), so it never steps down. An older
    runner talking to a new server sends no marks and no `catalog_root/1`: its entries are stored as before, nothing
    is labelled or recorded for them, and the approver is told (next item).
  - **Root withheld.** While the machine withholds root (deny-root, a refused root directory, an uncomputable root memory
    cap), a root entry leaves `tasks[]` and no mark is sent for it. The heartbeat then says why and names the entries
    (`profile.root_withheld`, `profile.root_withheld_tasks`, capability `root_withheld/1`) and the center raises
    `runner_root_withheld` while a root job targets the runner (in §4.4, after `runner_launcher_unavailable`).
  - **Approver.** The revision reads (`GET /cronhub/jobs/{id}/revisions` and `.../{revision}`) carry, for a catalog
    revision, `root_target_ids` (targets whose last heartbeat marked the entry) and `root_unreported_target_ids`
    (targets whose profile has the `root` member, true or false, but without `catalog_root/1`: a runner that does not
    mark, where the entry may still run as root). `profile.root` says whether root scripts are offered now, not whether
    the machine opted in: it is false while the root working directory is refused, and root catalog entries stay
    advertised then. Only a machine opted in to managed scripts or root sends the member, and every current runner sends
    `catalog_root/1` with it unless it stepped down for an older server. An older scripts-only machine is therefore
    listed too, since nothing it sends tells it apart. Both are null for a script revision. The approve and publish dialogs show the first with the root
    badge and a danger notice, the second as a warning. `GET /cronhub/catalog` gains `root`. The approve,
    `self_approve` and publish audit of a catalog revision record `root_target_ids` (an empty list is a recorded "none
    reported"). These read the bindings as they are at that moment, disabled and revoked bindings included (owner
    decision 2026-12-25: such a runner can come back with the same catalog); the dialog names their state next to the
    runner. The job detail page shows the same notice for its latest revision, and the revision history marks a catalog
    revision that has root targets with the root badge.
  - **First start and incident.** A Central `start` (and a Local report of a started tick) of a catalog revision whose
    entry the runner's stored catalog marks as root writes `root_first_starts` in the same transaction, with
    `code_ref` `catalog:<task_id>@<task_version>/<policy_id>@<policy_version>` (plus `#sha256:<hex>`, see "What
    digest means" below), `run_as` `root` and
    `effective_args_digest` the SHA-256 of `{}`. `root_new_digest` then opens and is notified exactly as for a script
    (critical, announced in every state, not coalesced). The `machine_start` and `machine_local_report` audit of such a
    start carry `run_as: root` and `code_ref`. For a Local tick, root is what the **report** says the run was (`run_as`,
    when the runner advertises `local_run_as/1`) OR what the catalog says at the report (below).
  - **What the Local report says (`local_run_as/1`, owner decision 2026-12-25).** A runner that advertises
    `local_run_as/1` (with `local_schedule/1`; a capability name an older server stores and ignores) sends `run_as` on
    the Local report of a **started** catalog tick: `root` when the entry it ran had uid 0, `catalog` otherwise. The
    runner decides it with the entry about to run, at the start. The server reads it only from a binding that
    advertises the capability (otherwise the member is dropped), validates it (`root` or `catalog`, only with an outcome
    that started, and only on this route: `422 /run_as`, `unknown_field` elsewhere), and counts a
    Local start as root when the report says `root` **OR** the catalog marks the entry at report time (owner decision
    2026-12-25). A report that says `root` records the first start even when the mark is gone at report time (entry
    version bumped, deny-root set, launcher down), which closes the report-time gap for an honest runner. A report that
    says `catalog` while the catalog still marks the entry never hides the start; the disagreement is written as the
    audit entry `machine_local_run_as_mismatch` (`run_as`, `catalog_root`) next to the `machine_local_report` entry. It
    stays advisory (a compromised runner can omit the mark and say `catalog`). Without `run_as` (an older runner, a server that refused
    it, a tick that did not start, a run recovered after a runner restart, whose in-memory marker is gone) the catalog
    mark at the report decides, as before. `run_as` is not part of the report fingerprint, so a replay of the same event
    is a duplicate whether or not the field, or the capability, is still there. The runner drops the field for good
    after one `422 unknown_field` on a report and repeats it without. The digest in the code reference of a Local
    start is that of the catalog **at report time** (the report does not carry a digest).
  - **What "digest" means for a catalog entry.** The code reference is the identity the machine operator promises to
    bump when an entry changes: the task key and version with the policy key and version. A new task version, a new
    policy reference, or an existing entry newly marked root on a runner is new code to the center and opens the
    incident. Since `catalog_digest/1` the runner also reports the SHA-256 of each entry's **executable file**
    (`tasks[].sha256`; follow-up 2, below), and the code reference of a root first start becomes
    `catalog:<task>@<ver>/<policy>@<ver>#sha256:<64 hex>`: a changed binary under the same versions is a new key and
    opens `root_new_digest`. The `#` cannot occur in an `ident` and the digest is validated lowercase hex, so the
    reference cannot be forged by an identifier and cannot be confused with a script reference (`sha256:<hex>`, no
    `catalog:` prefix) or with the colon-separated incident key (`root:<runner>:<code_ref>:<args>`). **A runner without
    `catalog_digest/1`, or an entry with no digest (file larger than 256 MiB, unreadable, replaced by a symlink), keeps
    today's code reference**: nothing is lost and nothing changes for it. The first heartbeat of a runner that starts
    digesting changes each root entry's reference once. That first digested reference is a **silent baseline** (owner
    decision 2026-12-25): when the same runner already started the bare reference as root, the digested key is
    recorded in `root_first_starts` with a NULL `attempt_id` (which the incident pass never joins, so the full and the
    incremental pass and the always-announce rule are untouched) and opens nothing. A brand-new entry, and a second
    digested reference of the same entry (a changed executable), keep their attempt and open `root_new_digest`. A step
    down and back up repeats known keys and alerts nothing. **The server must be upgraded before the runner fleet**: a
    runner that digests against a server without the baseline rule opens one incident per root entry at its first
    root start after digesting begins (not at the heartbeat). The digest covers the executable file only, not
    the scripts, libraries or arguments it loads or is given (the catalog's `args` are the machine's own). Catalog
    entries take no arguments from the center, so the arguments digest is that of the empty object, the value a
    script run without values would have.
  - **Executable digest on the wire (`catalog_digest/1`).** Each `tasks[]` item may carry `sha256`; a heartbeat that
    carries them adds `catalog_digest/1` (the runner sends the digest of every entry it could read, root or not). The
    server stores `sha256` in `runner_bindings.catalog` only from a heartbeat that also carries `catalog_digest/1`
    (stripped otherwise, like the root marks), validates its shape (`422 /tasks/<i>/sha256`) and uses it only in the
    code reference of a root entry. *(Step-down levels removed 2026-12-28; the sentences up to "steps down once per start" are history.)* The runner has a heartbeat level above `protoRootCatalog` (`protoCatalogDigest`):
    on `422 unknown_field` it repeats at the root level (marks and `catalog_root/1` kept, no digests, no
    `catalog_digest/1`), then at the full level on a second refusal, and probes the top level again every 10 minutes
    and after a credential renewal. Because the digest goes with every entry, a machine against a server that predates
    it steps down once per start and per probe (an extra 422), unlike the root mark. The runner hashes with
    `O_NOFOLLOW` on the open descriptor (stat, bound and bytes of one file), at most 256 MiB, and caches the digest by
    `(dev, inode, mtime, size, ctime)`; a file written within the last 2 s is not cached (the kernel's timestamp
    granularity can hide a second write), so a rewrite is always seen.
  - **Advisory.** The mark is what the runner says about itself, like `profile.root` (T1): the runner, not the server,
    holds `runner.json`, and a compromised runner (or one whose operator edits its code) can omit the mark and the
    capability, or send them falsely. The server never trusts it for enforcement and never refuses a start on it; it
    only labels, audits and alerts. The runner's own checks (`allow_root`, its `job_ids`, deny-root) stay the control.
  - **Follow-ups (owner decision 2026-12-25), done in one runner release:** (1) the Local report carries `run_as` for
    a started catalog tick behind `local_run_as/1` (above), so the report-time gap closes for an honest runner; (2) each
    catalog entry advertises the SHA-256 of its executable behind `catalog_digest/1`, folded into the `code_ref`, so a
    changed executable under the same version is new code to the center. Not done yet: the digest in the Local report (the
    Local code reference uses the catalog at report time), a later follow-up. Both are advisory, need no migration (the
    digest lives in `runner_bindings.catalog` jsonb, the reference in `root_first_starts.code_ref` text), and step down
    one level against an older server.
  - **Digest in the UI (owner decision D3).** `GET /cronhub/catalog` returns `sha256` per catalog entry per runner, as
    the runner reported it: read-only and advisory (it is what the runner says about itself, not a server check). The
    member is **absent** (never null) unless the runner advertises `catalog_digest/1` in its last heartbeat and the
    entry carries a digest of the stored shape (64 lowercase hex), so a runner that stepped down, or an entry the runner
    could not digest, shows nothing. No migration; the digest is read from `runner_bindings.catalog`. The runner detail
    dialog lists the runner's catalog entries with the first 12 characters of the digest (the full value as the title
    and through a copy button), labelled "reported by runner". **Fleet drift:** a task version
    entry (`task_id@task_version` with `policy_id@policy_version`; two policies of one task are different entries) that
    two or more runners report with different digests is marked "binary differs between runners" (with the hint that
    this is advisory and expected during a rollout), in the dialog and on the task options of the job form and of the
    settings picker. One pass over the scope's catalog computes it (a set of keys), so the per-row cost is one set lookup. An
    entry without a digest takes no part in the comparison: a fleet that reports only in part is never flagged for what
    is not known. The mark says that the binaries differ, not which one is right, and a compromised runner can report
    any value; the control stays the root-first-start incident above. Everything is rendered as text.

### 4.4 How managed scripts and root tasks are launched (finding 4)

| Option | For | Against |
|---|---|---|
| A. Widen the runner unit with a drop-in (full `CapabilityBoundingSet=`, `ProtectSystem=` off) | Simple. Same process tree as today. | The network-facing runner holds full root all the time. Every task shares the runner's 256 MiB and 64 tasks, and `OOMPolicy=stop` lets one task stop the runner. |
| **B. Transient unit per task + `webkit-runner task-exec` helper, started by `cronhub-task-launcher` (D10)** | Each task gets its own cgroup, limits and kill. The runner unit stays narrow and cannot reach the bus (`InaccessiblePaths=`). Output and exit status come back over a channel the runner controls. Works on every systemd ≥ 239 host, with no polkit. | A second, privileged service to ship and keep small. More code. A runner compromise can still ask the launcher for a root unit within the machine's opt-in, as under A. |

**Decision: B for every managed script and every root task.** Catalog non-root tasks keep today's `exec` inside the
unit (unchanged behaviour), subject to the drop-in rule of §3.4. *(Superseded in part by
[runner-privilege.md](runner-privilege.md): with the opt-in `execution.catalog_exec: "launcher"` every catalog entry
runs in a task unit through `launcher/2`, pinned to the entry by the launcher and the helper; Phase 1 sub-PR 1. The same
model is selected without that member when the runner lacks `CAP_SETUID`, after `webkit-runner setup --catalog-launcher`
installed the Phase 2 drop-in (an operator step until the Q11 gate passes); see runner-privilege.md §3.4 for what
still runs in process.)* B gives no security gain against a compromised runner,
which is root-equivalent once root or scripts are enabled. It is chosen for the per-task resource, OOM and kill
semantics. If the launcher is unavailable the runner neither claims nor fires script or root work (see "Launcher
unavailable" below); it never falls back to A.

**How it works.** Transient units do not inherit file descriptors, and passing descriptors through `StartTransientUnit`
is limited to standard streams on older systemd, so no descriptor is handed to systemd at all:

1. The runner listens on `/run/webkit-runner/exec.sock` (`RuntimeDirectory=webkit-runner`, mode 0700, root).
2. It asks the launcher (below) to start `cronhub-task-<attempt_uuid>.service`. The launcher builds the unit with `ExecStart=/usr/local/bin/webkit-runner task-exec
   --attempt <attempt_uuid>`, no `User=` or `Group=` (the unit starts as root by default; see "systemd 255" below), `BindsTo=` and `After=webkit-runner.service`, `CollectMode=inactive` (see step 7),
   `RuntimeMaxSec=<deadline + 60 s>` (a second deadline enforced by systemd if the runner dies), `KillMode=control-group`,
   `MemoryMax=`/`TasksMax=` from the machine's `execution.limits` (per account kind; `MemoryMax=` defaults to 80 % of the host's RAM and is lowered to the job's `memory_max`, §4.8), `NoNewPrivileges=yes` and a
   sandbox profile chosen **by the machine** for root versus non-root (root: full capabilities, writable file system,
   but `ProtectControlGroups=yes` still applies, because a root task has no business writing cgroupfs and this closes
   T23 for task units; typical root work such as package installs, service restarts through `systemctl` over the bus and
   file edits is unaffected; non-root: the current runner restrictions, the runner unit's bus hiding included (T25),
   plus `CAP_SETUID CAP_SETGID` for the helper's own drop and
   `CAP_WAKE_ALARM`, which keeps the helper's capability set from being a subset of the runner's (see "Not readable by
   the runner" below), and
   `ReadWritePaths=` from the account, §4.1). Two properties depend on the manager `Version`, which the launcher reads
   once at start: `Type=exec` on systemd ≥ 240 and `Type=simple` on 239, where a failing `ExecStart` is not a start-job
   failure and the runner's 30 s wait for the helper's connection detects it instead; and `OOMPolicy=continue` on
   systemd ≥ 243. The default `OOMPolicy=stop` stops the whole unit, helper included, on an OOM kill, so the runner
   would get no status (`unknown`) on 245 to 255. With `continue` the helper survives and reports `killed`, as it does
   on 239, which has no `OOMPolicy` (lab finding 3). `NoNewPrivileges=yes` holds for root units too, so setuid helpers such as
   `sudo` or `su` inside a script cannot change identity; a root script already has what it needs. The unit name and
   every property are built by the launcher only from the validated attempt UUID and its own reading of the machine
   configuration, never from server text and never from free text in the runner's request. **Identity comes from the
   launcher**: it resolves the account to a UID/GID (and supplementary-group-free drop) from its own reading of
   `runner.json` and `getpwnam`, and passes them as fixed `ExecStart=` arguments
   (`webkit-runner task-exec --attempt <uuid> --uid <n> --gid <n>`, `--uid 0 --gid 0` for root). The helper takes its
   identity only from these arguments.
3. The helper connects to the socket (it is still uid 0 at this point; the drop happens in step 5). The runner accepts
   only a peer with `SO_PEERCRED` uid 0 whose cgroup (read from `/proc/<pid>/cgroup`, parsed as described under "Caller
   authentication") is exactly that unit, and only once per attempt. Where the kernel offers `SO_PEERPIDFD`
   (Linux ≥ 6.5), the runner reads the cgroup through the pidfd so a reused PID cannot pass the check; otherwise it
   re-checks the cgroup after receiving the final status: the helper stays alive after sending it until the runner has
   read its cgroup again and closed the connection (bounded to 5 s, then it exits anyway), because the cgroup of an exited
   process no longer names the unit (lab finding V-1, kernel 4.18: 11 of 19 completed results on Rocky 8 as shipped were `unknown`; not yet re-verified on a
   real 4.18 kernel, VM re-verification pending). Every socket is opened with `SOCK_CLOEXEC`, and the protocol
   per connection is exactly: one request (runner to helper), at most one `kill` message (runner to helper), and one
   final status (helper to runner). Anything else closes the connection and fails the attempt.
4. Over the socket (`SCM_RIGHTS`) the runner sends the sealed memfd of the verified script, the write end of an output
   pipe, and the exec spec (interpreter path, fixed flags, working directory, environment). The spec carries no identity;
   any `uid`, `gid` or `groups` field in it is ignored, so a buggy runner cannot make the helper run as a different
   account from the one the launcher validated.
5. The helper places the memfd at fd 3 and the pipe at fd 1 and 2, opens `/dev/null` as stdin, drops to the UID/GID from its
   own `ExecStart=` arguments (`setgroups([])`, `setgid`, `setuid`; nothing for uid 0), sets umask 077, then **forks** the interpreter
   `<path> <flags> /dev/fd/3` and waits for it. After `execve` of a non-setuid binary the kernel resets the dumpable flag,
   so the unprivileged interpreter may open `/proc/self/fd/3`.
6. The helper sends `{exit_code | signal}` back over the socket and exits. The runner reads the output from the pipe
   into the existing `logCapture` (unchanged limits and redaction).
7. Kill (cancel, timeout, lease loss, kill switch) is primarily the `kill` message on the exec socket: the helper
   sends SIGKILL to the task's process group, waits, and returns the final status. This path does not depend on the bus
   or the launcher. If no final status arrives within 10 s, the runner asks the launcher to `stop` the unit
   (`KillMode=control-group` ends every process). If the helper vanishes without a report, the runner asks the launcher
   for `status`. `CollectMode=inactive` keeps a failed unit loaded, whereas `inactive-or-failed` collects it at once and
   loses `ExecMainStatus` (lab finding 4). The runner records `killed` for `Result=oom-kill` or `Result=signal`,
   `timed_out` for `Result=timeout` (`RuntimeMaxSec`), and `unknown` otherwise. It then asks for `stop`, which
   resets the failed unit (`ResetFailedUnit`). The sweep does the same for failed units, so none is left loaded. After a
   launcher `stop` or `kill`, which ends the helper too, the same rule applies (the lab prototype recorded `unknown` in P03
   because it did not read the unit).

**Runner death.** `BindsTo=` is not relied on. In the lab (systemd 239 to 255) it did stop bound task units even while
the runner was in `activating (auto-restart)` after a crash, but that is not documented behaviour. Three independent
mechanisms apply, and the lab shows each acting alone (P08, P09):

1. The helper keeps the exec socket open for the whole run. **EOF on that socket means the runner is gone**: the helper
   sends SIGKILL to the task's process group, waits for it and exits non-zero.
2. At start, **before any script or root claim or Local script tick**, the runner asks the launcher to `list`
   `cronhub-task-*` units, then `stop` each (the launcher waits until inactive, 30 s per unit, then `kill` with SIGKILL).
   Their attempts are then reported `unknown` from the attempt records, as today. **If the sweep fails** (launcher
   unreachable, a unit that does not stop), the runner behaves as in "Launcher unavailable" until a retry (every 30 s)
   succeeds. Catalog work proceeds meanwhile.
3. `RuntimeMaxSec` stops any unit that both mechanisms missed.

**Task launcher (D10).** systemd authorises `StartTransientUnit` and every other unit-management call by the caller's
uid. uid 0 is allowed whatever its capability set, from a full set down to `CAP_CHOWN` alone. A non-root uid is refused
even with `CAP_SYS_ADMIN`. (Lab 2026-12-24, P05: systemd 239 to 255, dbus-daemon and dbus-broker. Revision 3 assumed
the opposite.) A root process therefore holds the right as long as it can reach a bus endpoint, and reachability is the
only control:

- **The runner is denied the bus.** This ships now as hardening of the R1 unit, on every runner whether or not it opts
  in, because the root R1 runner can otherwise manage units today. `webkit-runner.service` has:
  - `InaccessiblePaths=/run/dbus` for the system bus;
  - `TemporaryFileSystem=/run/systemd:ro` for systemd's private socket, the varlink sockets (`io.systemd.sysext`,
    `io.systemd.ManagedOOM`, `io.systemd.Manager` on systemd ≥ 257) and `/run/systemd/system`;
  - `BindReadOnlyPaths=/run/systemd/journal -/run/systemd/userdb -/run/systemd/resolve` to bind back the journal
    directory and the optional user and resolver lookup directories, with every socket in them. That includes the
    journal's and resolved's varlink sockets (T25);
  - `SystemCallFilter=~ptrace process_vm_readv process_vm_writev pidfd_getfd setfsuid setfsgid setfsuid32 setfsgid32`
    with `SystemCallErrorNumber=EPERM`. The `setfs*` calls were added by the runner hardening (T25): access to
    `/proc/<pid>/root` is checked with the caller's fsuid and fsgid. Neither Go's `os/exec` (`setgroups`, `setgid`,
    `setuid` in the child) nor the helper's drop uses them; a catalog program that does gets `EPERM`.

  **Directories, not socket files.** Revision 4 masked the socket file `/run/systemd/private`. `systemctl
  daemon-reexec` unlinks and re-binds that socket, and a mount on an unlinked dentry is detached, so the runner could
  manage units again after a re-exec (review of cd9d737; reproduced on Ubuntu 24.04 and Rocky 8). The directory mounts
  survive `daemon-reexec` and `systemctl restart dbus` (lab P05R).
  - Every route fails, `/proc/1/root/...` included. The launcher flow is unaffected.
  - Journal logging (stdout, `logger`, `systemd-cat`) keeps working, and so do user and host lookups through files,
    DNS, `systemd-resolved` and `systemd-userdb`. An NSS module that needs the bus returns UNAVAIL.
  - Catalog tasks inherit the restriction:
    - they lose `systemctl` and every other bus or varlink client;
    - `/run/systemd/system` is hidden, so tools report "not booted with systemd";
    - ptrace-class tools fail with `EPERM` (runner README).
  - A host without `/run/dbus` cannot start the runner (`226/NAMESPACE`), which fails closed.
  - The hiding is a denylist on the runner's mount namespace. Its residual risks are T25.
- **Self-check (shipped with the hardening).** At start and every 30 s the runner tries to connect to
  `/run/dbus/system_bus_socket` and `/run/systemd/private`, and logs the cause if either connects.
  - **At start**, the namespace was just built, so the unit does not hide the endpoints (an override dropped the
    lines). The runner exits with **status 7**. The unit lists 7 in `RestartPreventExitStatus=` (with 3), because a
    restart cannot help, so it does not restart every 10 s.
  - **Later**, a hidden path came back into its namespace. The runner exits with **status 6**. Running tasks end as
    on any other exit, and `Restart=on-failure` starts it again in a freshly built namespace.

  A unit test ties both statuses to the unit's `RestartPreventExitStatus=`. A machine therefore never runs scripts,
  root or catalog tasks from a runner that can reach the bus at start. Later, the 30 s period bounds how long such a
  gap lasts; it does not prevent use within it.
- **The launcher is the only CronHub bus client.** A polkit rule cannot be scoped to the runner portably: systemd
  passes no unit name for transient units, `polkit.spawn` runs as the unprivileged `polkitd` user on RHEL 8/9 and
  Debian 12+, and polkit 0.105 on Ubuntu 20.04/22.04 and Debian 11 has no JavaScript rules. Giving the runner the bus
  back would undo the line above, so the right is exercised by a separate, minimal service:

- **systemd 255: no `User=` or `Group=` in any CronHub unit (found on Ubuntu 24.04.5, systemd 255.4, kernel 6.8, 2026-12-25).**
  The runner's in-process catalog uid drop failed there with `setresuid failed: Operation not permitted`. A bisect with
  transient units using the shipped sandbox showed `CapPrm 0x60` (no `CAP_SETUID`) with the full settings and `0xe0` once
  `User=root` was removed (`Group=root` alone does not matter). On systemd 255, `User=` (even `User=root`) with
  `NoNewPrivileges=yes` and any seccomp-based setting (`SystemCallFilter=`, `RestrictNamespaces=`, `LockPersonality=`,
  `RestrictSUIDSGID=`) drops `CAP_SETUID` (bit 7) from the permitted set, although `CapabilityBoundingSet=` still holds it; without
  the bounding set the permitted set is `0x1ffffffff7f`, so only that bit goes. The bisect measured systemd 255 only; the problem was not observed on Debian 12 (252), Ubuntu 22.04 (249) and RHEL 8/9
  (239, 252) in earlier container labs. Root is the default for a system service, so `webkit-runner.service` and
  `cronhub-task-launcher.service` set neither key, and `TestShippedUnitsSetNoUserOrGroup` fails if one comes back. The launcher
  never calls `setuid` or `setgid` (bounding set `CAP_WAKE_ALARM`); it drops the lines for consistency and so that nobody copies the
  trap. The transient task units set no `User=` either (the `task-exec` helper drops to the entry's uid itself, with `CAP_SETUID`
  and `CAP_SETGID` in the unit's bounding set, lab L8). The `setfsuid` filter (T25) and the bounding sets are unchanged. Verify on a
  host: `grep CapPrm /proc/$(systemctl show -p MainPID --value webkit-runner)/status` must show bit 7 (`...e0` with the shipped
  bounding set).
- **Units.** `cronhub-task-launcher.socket` (`ListenStream=/run/cronhub-task-launcher.sock`, `SocketMode=0600`, root)
  activates `cronhub-task-launcher.service`, which stays running once started. The service runs as root (the default; it sets no
  `User=` or `Group=`, see "systemd 255" below) with
  `CapabilityBoundingSet=CAP_WAKE_ALARM`. The bus checks the uid, and the launcher needs no capability (lab P14 starts
  and kills root and account units with an empty set). `CAP_WAKE_ALARM` is harmless and lies outside the runner's set,
  so it only serves to keep the launcher unreadable by the runner (next item). Its other settings are `NoNewPrivileges=yes`, `PrivateNetwork=yes`, `RestrictAddressFamilies=AF_UNIX`,
  `ProtectSystem=strict`, `ProtectHome=yes`, `ProtectControlGroups=yes`, `ProtectKernelTunables=yes`,
  `MemoryDenyWriteExecute=yes` and a `SystemCallFilter=@system-service`. The runner hardening (L3) added
  `PrivateDevices=yes` (systemd ≥ 209), `SystemCallArchitectures=native` (≥ 209), `ProtectHostname=yes` (≥ 242) and
  `ProtectKernelLogs=yes` (≥ 244). `PrivateDevices=` and `SystemCallArchitectures=` apply on every supported host,
  239 included. systemd 239 to 241 ignore both newer keys, and 242 and 243 ignore `ProtectKernelLogs=`, each with an
  "Unknown lvalue" warning. Not added: `ProtectClock=`, which removes `CAP_WAKE_ALARM` from the bounding set and would
  leave the launcher an empty set, a subset of the runner's (next item); `ProtectProc=`, which would hide the runner
  from the launcher (root without `CAP_SYS_PTRACE`) when it reads `/proc/<pid>/cgroup`; and `ProcSubset=pid`, which
  nothing the launcher reads needs and which is not proven on systemd 247 and 252 together with
  `ProtectKernelTunables=` and `ProtectKernelLogs=`. Its binary is `webkit-runner launcher` (same
  root-owned executable, separate subcommand with no network code path), so one package version ships both.
- **Not readable by the runner.** The kernel lets one process read another's `/proc/<pid>/root` or `/proc/<pid>/mem`,
  attach with `ptrace` (when Yama `ptrace_scope` is 0), or copy its descriptors with `pidfd_getfd`, under three
  conditions:
  - both have the same uid and gid;
  - the target is dumpable;
  - the target's permitted capabilities are a subset of the caller's.

  The runner holds `CAP_SETUID CAP_SETGID CAP_KILL`. A launcher with an empty set meets all three, and its mount
  namespace still contains the bus: the lab shows the runner starting units through
  `/proc/<launcher pid>/root/run/dbus/system_bus_socket`. `prctl(PR_SET_DUMPABLE, 0)` alone is not enough, because an
  `execve` as uid 0 makes the process dumpable again until the `prctl` runs. The review of cd9d737 pointed out this
  window; the lab reproduces it with a target that is readable for its first 6 s. The layers are:
  1. **Capability sets that are never a subset, from `exec` on.** The launcher unit has
     `CapabilityBoundingSet=CAP_WAKE_ALARM`, and non-root task units add `CAP_WAKE_ALARM` to `CAP_SETUID CAP_SETGID`.
     Their permitted sets therefore contain a capability the runner lacks from the first instruction. The lab shows
     the runner denied inside the 6 s window for such a target and allowed for an empty-set one. Root task units have
     full capabilities.
  2. `prctl(PR_SET_DUMPABLE, 0)` as the first action of `webkit-runner launcher` and of `webkit-runner task-exec`.
     After the helper's `execve` of the interpreter as the account, the uid differs in any case.
  3. The runner's `SystemCallFilter=` forbids `ptrace`, `process_vm_readv`, `process_vm_writev` and `pidfd_getfd`,
     and `setfsuid`/`setfsgid`. Opening `/proc/<pid>/root` or `/proc/<pid>/mem` cannot be filtered this way, which is
     why layer 1 carries the weight.
  4. Layer 1 holds for the helper only while it is uid 0. After the drop, the script and its children run as the
     account with no capabilities, and they are dumpable again after `execve`. The "same uid" condition is checked
     against the caller's fsuid, which a runner with `CAP_SETUID` can change. So a non-root task's processes are
     readable by the runner, and non-root task units therefore carry the runner unit's bus hiding too
     (`InaccessiblePaths=/run/dbus`, `TemporaryFileSystem=/run/systemd:ro`, the same `BindReadOnlyPaths=`). Root task
     units keep the bus: a root script may use it (owner decision), and their full capability set is not a subset of
     the runner's. **Residual:** a non-root process that a root script starts inside its unit (`runuser -u`,
     `setpriv`, or any root program that drops to another uid; setuid helpers such as `sudo` and `su` are already
     stopped by `NoNewPrivileges=yes`) has no capabilities, is dumpable after its `execve`, and still has the bus in
     the root unit's mount view. See T25.
- **Caller authentication.** The launcher accepts a connection only from a peer with `SO_PEERCRED` uid 0 whose cgroup
  is exactly `/system.slice/webkit-runner.service` (read through `SO_PEERPIDFD` where the kernel offers it, otherwise
  through `/proc/<pid>/cgroup` read twice, before and after the request, so a PID that exits and is reused in between
  fails the second read). Parsing is per hierarchy: on cgroup v2 and hybrid hosts the launcher (and the runner, for the
  exec socket) compares the `0::` line; on pure v1 hosts (RHEL 8 default) it compares the `name=systemd` line. Any other
  line is ignored, a missing expected line is a refusal, and the comparison is an exact string match. The peer PID race is thereby narrowed to a root process inside the runner's own cgroup, which
  is the runner.
- **Request schema `launcher/1`** (one JSON object per connection, at most 4 KiB, unknown fields refused, one reply;
  `launcher/2` adds the catalog start by key, runner-privilege.md §3.4):
  - `{"v":1,"op":"start","attempt_id":<uuid>,"kind":"script"|"catalog","job_id":<uuid>,"account":<name>,"deadline_seconds":<int>}`
  - `{"v":1,"op":"stop","attempt_id":<uuid>}`, `{"v":1,"op":"kill","attempt_id":<uuid>}`
  - `{"v":1,"op":"status","attempt_id":<uuid>}` (active state, `Result` and `ExecMainStatus`; a failed unit stays loaded until `stop` resets it)
  - `{"v":1,"op":"list"}` (names of loaded `cronhub-task-*` units)
- **Validation in the launcher, independent of the runner.** The launcher reads `runner.json` itself with the same
  trusted-file rules. `account` must be a configured account, or `root` only when `allow_root` is present and
  `/etc/webkit-runner/deny-root` is absent and, when `allow_root.job_ids` is set, `job_id` is in it; `kind: "script"` is
  refused when `deny-scripts` exists or `execution.managed_scripts` is not true. `kind` and `job_id` are asserted by the
  runner: these checks protect against runner bugs, not against a compromised runner (T21). `deadline_seconds` must be
  between 60 and the machine `max_run_seconds` + 60. The unit name is `cronhub-task-<attempt_id>.service` from the
  parsed UUID; every property comes from the launcher's own configuration. It never stops, kills or lists units with
  another name. Every request and its outcome is logged to the journal with the attempt id, kind and job id.
- **Configuration freshness.** The launcher re-reads and re-validates `runner.json` and the `deny-*` files on **every**
  request; it caches nothing. Removing `allow_root`, adding `deny-root` or changing an account takes effect at the next
  start without restarting the launcher, and a file that fails the trusted-file rules refuses the request.
- **Opt-in packaging.** `webkit-runner setup` installs and enables the socket when `runner.json` has
  `execution.managed_scripts: true`, an `allow_root` block, catalog entries or `catalog_exec: "launcher"` (runner-privilege.md
  3.3), and disables and removes it when none is present. `packaging/postinst` runs `setup` before it restarts anything.
  Without the launcher the runner advertises neither `managed_script/1` nor root, so revisions that need them cannot
  target it. **No polkit rule is shipped.** A D-Bus `AccessDenied` is never the expected result: the runner cannot
  connect at all. Already shipped with the hardening:
  - a unit test that the shipped `webkit-runner.service` has the directives above, with no `-` prefix and no empty
    assignment that resets a list (the packaged drop-in must not touch them);
  - the self-check and its tests.

  R4 adds lab tests that a process in the runner unit cannot connect to either socket:
  - directly, through `/proc/1/root`, through `/proc/<launcher pid>/root`, and through `/proc/<helper pid>/root`,
    each probed **while the target is starting** (the exec-to-`prctl` window) as well as later;
  - after `systemctl daemon-reexec` and after `systemctl restart dbus`.
- **Version and upgrade.** `v` is the `launcher/1` **schema** version, not the package version. Runner and launcher
  come from one package, but a package upgrade that keeps the schema keeps `v: 1`, so an old runner still draining keeps
  `stop`, `kill`, `status` and `list` against the new launcher. A schema change bumps `v`; the new launcher then accepts
  both the old and the new value for at least one release, so the draining runner's backup stop and status keep working.
  A `v` the launcher does not know is "launcher unavailable". Restarting the launcher does not touch running task units (they are separate units, held by the
  runner through the exec socket), so a launcher upgrade needs no drain. A runner upgrade still drains (§2.2).
- **Launcher unavailable** (socket missing, version mismatch, error, or a failed startup sweep): the runner stops
  advertising `managed_script/1` and root at the next heartbeat, does not claim script or root attempts (the claim
  filter excludes them for a runner that does not advertise them), and reports Local script and root ticks as
  `policy_denied` with `reason: launcher_unavailable`. Catalog work proceeds. The runner logs the cause and the
  heartbeat profile carries `launcher: false`. The incident `runner_launcher_unavailable` (warning) holds while a runner
  with `launcher: false` is a target of an active script or root revision. Kill of tasks already running does not
  depend on the launcher (step 7).

**Supported hosts** (all systemd ≥ 239; no polkit needed anywhere; the runner unit hides the bus on every host;
systemd 239 ignores the unit's `ProtectKernelLogs=`, which arrived in 244, with a warning). "Lab"
means the container lab of 2026-12-24 (PR #21): real systemd and dbus of each distro, but the host's kernel 6.8 and
cgroup v2, and SELinux not enforcing.

| Host | systemd | cgroup | Scripts and root |
|---|---|---|---|
| Ubuntu 20.04 | 245 | hybrid (v1 controllers) | Lab passed in v2 mode. **Needs a VM proof on hybrid** (limit enforcement through `MemoryLimit=`; peer parsing picks the `0::` line) |
| Ubuntu 22.04 | 249 | v2 | Yes (lab) |
| Ubuntu 24.04 | 255 | v2 | Yes (lab; `SO_PEERPIDFD` on 6.5+ kernels) |
| Debian 11 | 247 | v2 | Best effort: end of life, lab passed |
| Debian 12 | 252 | v2 | Yes (lab) |
| RHEL/Rocky/Alma 8 | 239 | v1 (default) | Lab passed on 239 in v2 mode (`Type=simple`, no `OOMPolicy`). **Needs a VM proof on v1** (limit enforcement, `name=systemd` peer parsing) **with SELinux enforcing** |
| RHEL/Rocky/Alma 9 | 252 | v2 | Lab passed (dbus-broker). **Needs a VM check with SELinux enforcing** |
| Other | ≥ 239 | any | Only after the same lab proof on that host; otherwise catalog only (D9) |
| systemd < 239 or no systemd (containers) | — | — | No scripts, no root (D9) |

**Remaining in-unit `exec` path (catalog tasks).** `Pdeathsig` fires when the *thread* that started the child exits, not
the process; Go may retire that thread. The start goroutine therefore uses `runtime.LockOSThread` until `Wait` returns;
`KillMode=control-group` stays the real guarantee.

**Lab-only proofs** (cannot run in CI). Status after the container lab of 2026-12-24 (PR #21,
`docs/lab/launcher-lab-2026-12-24.md`) and the bus-denial run with the product unit
(`docs/lab/runner-dbus-deny-2026-12-24.md`). The lab used a prototype of the launcher and helper and a runner
simulation, so the R4 report repeats the proofs with the real binaries:

*Done in the container lab:*
- systemd 239 to 255 accept every transient property used (P01), with two caveats: `Type=exec` needs ≥ 240, and
  `OOMPolicy` is unknown on 239;
- launcher start, stop, kill, status and list with every property on 239 to 255 (P02, P03);
- peer checks: another root process, another cgroup, an exited peer, with and without `SO_PEERPIDFD` (P04, P13);
- launcher refusals and config freshness, 21 cases (P11);
- launcher down or restarted, kill through the exec socket, no claims until the sweep succeeds (P12);
- sh, bash and python3 on `/dev/fd/3` after the drop; a foreign uid in the spec ignored (P06);
- v2 limit enforcement (P07);
- `RuntimeMaxSec` alone (P08);
- runner SIGKILL: EOF kill, `BindsTo=`, and the sweep each alone (P09);
- `ProtectControlGroups=` (P10);
- exit, signal, OOM and timeout statuses, with the OOM caveat that `OOMPolicy=continue` resolves (P07);
- **bus denial**:
  - the runner unit is *not* denied by uid or capability (P05 fails as designed in revision 3);
  - with `InaccessiblePaths=` every route is closed and the launcher flow still works (P05B, seven distros);
  - with the product unit after the review of cd9d737 (P05R, Ubuntu 24.04 and Rocky 8):
    - every endpoint stays closed at start, after `systemctl daemon-reexec` and after `systemctl restart dbus`;
    - a control unit with the cd9d737 file mask is reopened by the re-exec;
    - journal, user, host and DNS lookups keep working;
    - the seccomp filter returns `EPERM`;
    - a launcher with `CAP_WAKE_ALARM` and a race target with `CAP_WAKE_ALARM` are not readable, even inside the
      exec-to-`prctl` window;
  - the real `webkit-runner` binary passes its bus check in the product unit and refuses to run with the lines removed (lab: status 6; status 7 since
    the split of start-time and periodic statuses)
    (P17);
  - the README dry-run command works (P18);
  - a host without `/run/dbus` fails closed (P15).

*Remaining (VM or real host):*
- cgroup v1 (RHEL 8) and hybrid (Ubuntu 20.04): `MemoryMax=`/`TasksMax=` enforcement through `MemoryLimit=`, all
  launcher ops, and peer parsing (`name=systemd` on v1, `0::` on hybrid; so far only unit-tested on sample files);
- SELinux enforcing on RHEL 8/9: launcher, helper, memfd exec, and connect denial;
- distribution kernels (RHEL 8's 4.18 lacks `SO_PEERPIDFD`, so the double-read path runs for real);
- a real PID reuse (not reproducible; the pidfd path avoids it by construction);
- with the real R4 binaries: the launcher and helper capability sets and `prctl` (connect through `/proc/<pid>/root`
  denied while starting and later), and `CollectMode=inactive` with `ResetFailedUnit`.

The container deployment supports scripts and root only with a documented host-side profile and is out of scope for the
pilot.

### 4.5 Kill switch on the machine

`/etc/webkit-runner/deny-root` and `/etc/webkit-runner/deny-scripts` (any content). The runner checks them:

- before every start, Central or Local;
- on a **local 2-second ticker of its own**, independent of the Central check poll and of the network, so it also
  covers Local runs and an offline machine;
- **fail closed**: the switch is on whenever the file exists, whatever its owner or mode, and also when `stat` fails with
  anything other than "not found".

When a switch is on:

- no matching task starts: Central `policy_denied`, Local `policy_denied`;
- matching running tasks are killed through the exec socket (launcher `stop` as backup, §4.4 step 7) and reported **`failed` with `reason: kill_switch`** on both paths.
  `cancelled` is not used: it means a controller cancel and is not a Local outcome. The result and Local report bodies
  gain an optional `reason` (enum: `kill_switch`, `draining`, `launcher_unavailable`, and `config_refused` since migration 00030);
- the heartbeat advertises `root: false` / `managed_scripts: false`.

Removing `allow_root` from `runner.json` needs a restart. The files are the immediate switch, and they work offline.

### 4.6 Implementation notes (PRs R3 and R4)

R3 and R4 are one branch (`feat/cronhub-scripts-r3r4`), two commits. Runner code in `cmd/webkit-runner` (still standard
library only); server in `backend` (migration 00026). Lab with the real binaries: `docs/lab/r3r4-lab-2026-12-24.md`.

- **Configuration.** `execution.managed_scripts`, `interpreters`, `accounts`, `limits`, `allow_root` as 4.1, validated
  by one function that the runner (at start) and the launcher (per request) both call. Account paths under `/tmp`,
  `/var/tmp` are refused (4.1), and also under `/home`, `/root`, `/run/user`, which `ProtectHome=yes` hides from a
  non-root task unit (the same failure, found while writing the lab). A catalog entry may be `uid: 0, gid: 0` only with
  `allow_root`; it runs through the launcher as `kind: catalog`. The account's uid and gid are the numbers in
  `runner.json` (no `getpwnam`), read by the launcher itself.
- **Output.** The revision field `capture_output` of 6.6 is not on the wire yet, so script output is kept only when the
  machine sets `execution.capture_script_output` (default false). Head and tail capture applies to every capture of a
  run whose limit is above 3 600 s, catalog tasks included.
- **Claim fields.** The claim reply carries `job_id` (every claim) and `scheduled_for` (schedule ticks) to a
  `managed_script/1` runner: the launcher's `allow_root.job_ids` check needs the job, and the script gets
  `CRONHUB_SCHEDULED_FOR`. A Local run gets `CRONHUB_JOB_ID` and `CRONHUB_SCHEDULED_FOR` only (its execution and attempt
  are created by the report). Without `job_id` (an older server) a script or root claim is `policy_denied`.
- **D-Bus.** A minimal client in `dbus_linux.go` (no new dependency) on the private socket `/run/systemd/private`, one
  connection per request, `JobRemoved` read from the signals systemd sends to every direct connection. systemd's sd-bus
  server does not dispatch bytes that arrive in the same read as `BEGIN` until the socket is readable again (systemd 255
  dropped about 19 of 20 calls written right after `BEGIN` in the lab), so the client's first message is a
  `Peer.Ping`, repeated every 100 ms until one is answered.
- **Exec socket.** `SOCK_SEQPACKET`, so the request, the kill message and the status keep their boundaries and the
  descriptors travel with the request. The helper decodes the spec without identity members.
- **Swap.** Superseded by §4.8 (owner decision 2026-12-24, Q5). The lab finding stands (a 300 MiB allocation under
  `MemoryMax=64M` completed on a host with swap), but the owner chose to allow swap: task units no longer get
  `MemorySwapMax=0`, so a task over `MemoryMax=` is pushed to swap before it is killed. On v1 and hybrid hosts
  `MemoryLimit=` is set as before and never limited swap.
- **Not started.** When the launcher cannot be reached at all (connection refused), nothing started: a Local tick is
  reported `policy_denied` with reason `launcher_unavailable`; a Central attempt, already started at the center, ends
  `failed`. A launcher that stops in the middle of a start request can still create the unit; such an orphan (a task unit
  of no running task) is stopped by the next launcher check, every 30 s, not only by the startup sweep.
- **Reason.** Accepted combinations: `kill_switch` with `failed` or `policy_denied`; `launcher_unavailable` and `config_refused`
  with `policy_denied`; `draining` on a Local report with `skipped_overlap` or `missed`. Stored in
  `attempt_results.reason` and shown on the execution detail. A server that does not know the field answers 422
  `unknown_field`; the runner then reports without it. A server that knows it but not the value `config_refused`
  (before 00030) answers 422 `/reason` `not_in_enum`; the runner then reports without a reason and remembers that this
  value is refused. The reason has no part in incident derivation: `policy_denied` attempts count as before.
- **Incident `runner_launcher_unavailable`** (warning): an enabled binding whose profile has `launcher: false` and that is
  a target of the active revision of a live script job. **Catalog targets (runner-privilege.md §2.5, Q6; server part of
  Phase 1 done, no migration):** also an enabled binding whose capabilities contain `catalog_launcher/1` (catalog model
  `launcher`) but not `task_launcher/1` (launcher not reachable), while it is a target of the active revision of a live
  catalog job. Capability names only, no profile member; the same incident and subject key as above. A runner without
  `catalog_launcher/1` (in-process, the Phase 1 default) never raises it.
- **Incident `runner_root_withheld`** (warning; owner decision F1, 2026-12-25; migration 00031): an enabled binding that
  does not offer root while an **active (published) root job targets it, Central or Local**. Before it, such a job showed
  only `policy_denied` in the history, and a Local schedule simply stopped. A root job is a script revision with
  `run_as = root`, or a catalog revision whose entry is root (uid 0). Subject: the runner; severity, grouped
  notification and suppression exactly as `runner_launcher_unavailable` (not one of the kinds a user action cannot
  suppress; those stay `root_new_digest`, `attempt_failed`, `attempt_unknown` and `local_offline_expired`). It resolves by
  itself when the runner offers root again, the last root job is archived or retargeted, or the binding is disabled or
  revoked; a later episode opens a new incident. It is wired into the full derivation (the oracle) and the incremental one
  alike (one shared raw branch, `incidentRootWithheldBranch`, and a test compares the two over every case below).
  - **Why the runner withholds root (three causes).** A runner that opted in to root (`allow_root`) and whose launcher
    works can still offer none: `memory_cap_unknown` (the launcher cannot compute the root memory cap and `runner.json`
    sets none, see the memory cap above), `deny_root` (the deny-root kill switch) and `root_dir_refused` (the host checks
    refused the root working directory, §4.7). With several at once the runner reports `deny_root`, then
    `memory_cap_unknown`, then `root_dir_refused` (one ordered list, `rootWithheldOrder`). The rule: a cause that blocks
    every root job ranks above one that blocks fewer, so the reported cause always blocks every job the incident cites.
    `deny_root` and `memory_cap_unknown` block root scripts and root catalog entries alike; `root_dir_refused` affects
    root scripts only (root catalog entries stay advertised). The cause shown changes as they are cleared. A launcher that is down is not a cause here:
    `profile.launcher` false says it and `runner_launcher_unavailable` has it. A machine that never opted in to root
    reports nothing either.
  - **Heartbeat.** A new top level (`protoRootWithheld`, above the digest level) carries the capability `root_withheld/1`
    (always, so "no reason" is distinguishable from "not told") and, only while root is withheld, `profile.root_withheld`
    (the cause) and `profile.root_withheld_tasks` (the root catalog entries the machine would run: a withheld entry
    leaves `tasks[]`, so this is the only way the center sees that a catalog job targets one; at most 128, none for an
    entry the host checks refused; an entry also listed in `tasks[]` is refused, 422 `/profile/root_withheld_tasks/<i>` `duplicate`, so
    the two lists are disjoint and a withheld entry can never be approved against a stored catalog that advertises it). *(History: the step-down was removed 2026-12-28.)* A server before this release refuses the profile member (strict decoding, 422
    `unknown_field`) and the runner steps down one level, to the digest level, keeping the digests, marks and profile; it
    probes the top level every 10 minutes like the other levels. A runner that does not withhold root sends no member, so
    the same old server accepts the top level and the runner stays there. The server validates `root_withheld` always
    (422 `/profile/root_withheld` `not_in_enum`) and stores both members **only from a heartbeat that carries
    `root_withheld/1`**, like the root marks and digests, so a stepped-down heartbeat never leaves a stale reason. A
    reason together with `profile.root` true is contradictory and does not raise the incident.
    **A new reason needs a new capability.** The value is a closed enum: a server that sees a reason it does not know
    answers 422 `/profile/root_withheld` `not_in_enum`, not `unknown_field`, so the runner does not step down. A future
    reason must therefore ship under `root_withheld/2`, which the runner sends only to a server that advertises it, never
    as a new value under `root_withheld/1`.
  - **Which entries are named.** Only the root catalog entries the heartbeat leaves out (not usable now) and that the host
    checks did not refuse. A refused root directory withholds root *scripts* only: a root catalog entry stays advertised
    and usable, so it is not named and a catalog job on it raises nothing. Both ways to know (reported reason and fallback)
    exclude `profile.launcher` false, so `runner_launcher_unavailable` and this incident never both fire for one runner.
  - **Fallback (no reason reported).** A runner whose heartbeat has no `profile.root_withheld` is judged by
    `profile.root` false (an explicit false, not a missing profile) with `profile.launcher` not false, **for root script
    jobs only**. The cause depends on the runner (owner decision G1 2026-12-25): a runner with `root_withheld/1` that
    sends no reason says the admin turned root off, cause `root_off`; a runner before the capability cannot say, cause
    `not_reported`. A reported reason always takes precedence, so one runner never fires twice. It is safe, not noisy, because (1) a root script revision can only be written while the target
    advertises `profile.root` true (`run_as_not_offered`), so a later `root: false` is a withdrawal of something the
    owner published, and no root job can exist against a machine that never offered root; (2) a launcher that is down
    (`launcher: false`) is excluded, so one cause does not raise two incidents; (3) a missing profile (a heartbeat of a
    runner before profiles) says nothing. It cannot see root catalog entries: a runner before the capability drops a
    withheld entry from its catalog without a trace, so a root catalog job on such a runner raises nothing until the
    runner is upgraded (the cost of the fallback is a missed incident, never a false one). The same holds for a runner with
    the capability and `root_off`: only a reported reason names catalog entries, so a catalog-only root job on a runner
    that turned root off without a reason raises nothing.
  - **Detail.** `incident.detail.cause` is the cause (`memory_cap_unknown`, `deny_root`, `root_dir_refused`,
    `root_off`, or `not_reported`); a change of cause refreshes the same incident. The incident list and detail show the kind and the
    cause in both languages.
- **Security review of R3/R4 (fixes).**
  - `task_launcher/1`: advertised whenever the launcher works, whatever `managed_scripts`, the interpreters or
    `deny-scripts` say; the center then sends `job_id` (and `scheduled_for`) in every claim. Before, only
    `managed_script/1` did, so a machine with `allow_root` and a uid 0 catalog entry but no managed scripts (or with
    `deny-scripts` on) could not run that entry centrally.
  - Non-root task units also get `RestrictNamespaces=yes`, `LockPersonality=yes`, `RestrictRealtime=yes`,
    `RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6`, the runner's ptrace-class `SystemCallFilter=` (EPERM),
    `RestrictSUIDSGID=yes` (systemd 242 or later) and `ProtectKernelLogs=yes` (244 or later). Every task unit has
    `TimeoutStopSec=5s`. *(Superseded by the runner hardening of 2026-12-24:)* the bus hiding was not repeated here
    because systemd refuses unit management to a non-root uid; but the unit's mount view is reachable by the runner
    (§4.4, "Not readable by the runner", layer 4), so non-root task units now carry it as well.
  - The launcher serves up to 128 requests at once and lets more wait in the accept queue; it never closes one unread.
    A request that fails in transport (for example a launcher restart in the middle of it) still marks the launcher
    unavailable, but the runner checks it again at once instead of after 30 s.
  - Peer cgroup parsing takes the `0::` line only on v2 and hybrid hosts; on a pure v1 host (whose kernel still prints
    `0::/`) it takes `name=systemd` (unit-tested on a RHEL 8 sample; VM proof open).
  - `launcher/1` member names are matched exactly and once each (`encoding/json` alone is case-insensitive and keeps
    the last duplicate); an exec request above 128 KiB, 128 environment entries or 64 arguments is `policy_denied`
    before anything starts; the D-Bus authentication reply is bounded.
  - Without `SO_PEERPIDFD`, the exec socket's second cgroup read happens after the final status (step 3), so the
    descriptors are sent after one read; a reused PID would have to be a uid 0 process in the task unit's own cgroup.
  - The helper waits (bounded, 5 s) after its final status until the runner closes the connection, so the second read
    still sees it in its unit. The runner closes as soon as it has handled the status: right after the second read on
    the status path, and right after the kill grace on the kill path (cancel, timeout, kill switch, shutdown), neither
    waiting for the output grace. Normally that is milliseconds; if the runner never closes, the 5 s bound ends the wait.
    The helper's exit still ends its unit, so a descendant that left the task's group is killed with the unit at that
    point (`KillMode=control-group`), not up to the output grace later. The launcher's second read is taken while the
    runner is still waiting for the reply, so it has no such ordering problem; the runner never rechecks a peer
    anywhere else.
  - **Not re-verified on a real 4.18 kernel.** The fix is proven by unit tests that model the ordering (the recheck
    reads another cgroup once the helper has exited). VM re-verification on Rocky 8 and Ubuntu 20.04 is pending, as the
    lab is torn down.
- **Deferred.** The VM proofs of 4.4 (cgroup v1 and hybrid, SELinux enforcing, a distribution kernel without
  `SO_PEERPIDFD`); the revision field `capture_output`; accepting a second schema version in the launcher (only `v: 1`
  exists).

### 4.7 Runner hardening of 2026-12-24 and isolation limits

An internal design review found T25 wider than written (§10). The owner approved an interim reduction; the definitive
fix, a runner without `CAP_SETUID`/`CAP_SETGID`, is tracked in the ADR [runner-privilege.md](runner-privilege.md), accepted
2026-12-24. The interim changes:

- Non-root task units get the runner unit's bus hiding (§4.4 step 2 and layer 4). Root task units do not.
- The runner's `SystemCallFilter=` also denies `setfsuid`, `setfsgid`, `setfsuid32` and `setfsgid32` (§4.4).
- The launcher unit gains `PrivateDevices=`, `ProtectKernelLogs=`, `ProtectHostname=` and
  `SystemCallArchitectures=native` (L3, §4.4 "Units").
- `webkit-runner.service` sets `OOMPolicy=continue` (L4, §3.4).
- Account and root-directory checks at configuration load (L2, §4.1).

Functional regression check, lab-observed on 2026-12-24 (container lab, `lab/r3r4` proofs R01 to R04 and R08 with the
real binary and the shipped units, plus proof H01 of the task units' bus view; evidence in
`docs/lab/results/runner-hardening-2026-12-24/`): Ubuntu 24.04 (systemd 255) and Rocky 8 (systemd 239) both pass. The launcher and the runner start, an account script and a root script run, an OOM-killed
account script is reported. A non-root script sees no `/run/dbus/system_bus_socket`, still has the journal, `logger`
and `getent`, and `systemctl is-system-running` reports `offline`. A root script sees the bus. On 239 the only
messages are "Unknown lvalue" for `ProtectKernelLogs`, `ProtectHostname` and `OOMPolicy`. Not covered: cgroup v1 and
hybrid hosts, SELinux enforcing, and the other supported distributions.

**Consequences for non-root scripts.** They now live with the same trade-off the owner accepted for the runner and its
catalog tasks:
- no `systemctl`, `busctl`, `loginctl`, `hostnamectl`, `timedatectl` or any other D-Bus or varlink client, read-only
  queries such as `systemctl is-active` included ("Failed to connect to bus" or "System has not been booted with
  systemd");
- `/run/systemd/system` is hidden, so tools that test it report "not booted with systemd";
- journal logging (stdout, `logger`, `systemd-cat`) and user and host lookups (files, DNS, `systemd-resolved`,
  `systemd-userdb`) keep working; an NSS module that needs the bus returns UNAVAIL;
- a host without `/run/dbus` cannot start a non-root task unit (`226/NAMESPACE`); the runner itself already does not
  start there.

A non-root script that needs the bus must run as root (with the machine's opt-in) or be rewritten. Most of what a
non-root script would ask the bus for (restart a unit, change the host) is refused to a non-root uid anyway; what is
lost is mostly read-only status queries.

**Isolation limits that stay.**

- **M1, same-account isolation.** Tasks that run as the same account are not isolated from each other, nor from any
  other process of that uid on the host. They share `/proc` visibility (command lines, and the environment of
  processes they may read, including `CRONHUB_PARAM_*` values), can send each other signals, and can reach each
  other's `PrivateTmp` through `/proc/<pid>/root/tmp`. On hosts with Yama `ptrace_scope=0` they can also read and write
  each other's memory through `/proc/<pid>/mem`, which the units' `SystemCallFilter=` cannot stop (it filters the
  `ptrace` family of calls, not opening that file). **The account is the isolation unit**: use one account per trust
  domain (one per team, data set or sensitivity level), not one shared account for every script.
- **L1, a task can signal its own helper.** The helper of a non-root task drops to the account's uid and gid itself
  (step 5) before it forks the interpreter, so the script runs as the same uid as its helper and can send it signals.
  It cannot read the helper's descriptors (the helper is non-dumpable after the drop) and cannot open the exec socket
  (`/run/webkit-runner` is root 0700, and the runner checks uid 0 and the unit's cgroup at connect). Ending or
  stopping the helper therefore only produces a non-success result for its own attempt: `failed` or `unknown`, or
  `killed` when the unit's result is a signal (step 7). A task can never forge a `succeeded`: that needs the helper's
  final status on the connection the runner accepted.
- **I2, deny-root does not contain a running malicious root script.** `/etc/webkit-runner/deny-root` stops new root
  starts and kills running root task units within two seconds (§4.5). A root script that is already running has full
  capabilities and a writable file system for that time; it can have installed persistence (a unit, a cron entry, a
  modified binary) before the kill, and the switch cannot undo that. The kill switch limits the blast radius in time;
  it is not containment. The controls against a malicious root script are those before it starts (§4.1 `job_ids`, the
  approval flow, T1).

### 4.8 Memory policy of task units (owner decision 2026-12-24, Q5 of runner-privilege.md)

The 1 GiB/4 GiB defaults and `MemorySwapMax=0` of §4.4 are replaced, for every managed script and root task (and for
catalog tasks once they run through the launcher):

- **Machine cap.** `MemoryMax=` is 80 % of the host's RAM, computed by the launcher at every start from `MemTotal` of
  `/proc/meminfo` (a resized VM is followed without a restart). `execution.limits.non_root.memory_max` and
  `execution.limits.root.memory_max` in `runner.json` replace it with a fixed value: a size as before (`1073741824`,
  `512M`, `4G`, `2T`, powers of 1024) or, new and backward compatible (no new member), a percentage of the RAM such as
  `50%` (1 to 100). If `MemTotal` cannot be read (it always can with `/proc` mounted) the launcher logs it and uses the
  sysinfo(2) is used; if both fail, a fixed byte value in `runner.json` still applies and anything that needs the RAM
  (the default, a percentage) refuses the start with the launcher error `memory_cap_unknown` and a log line: there is no
  silent fixed fallback. A default or percentage cap below 64 MiB is refused the same way; a fixed byte value below
  64 MiB is kept (refusing it would stop a runner that works today) and the runner logs a warning at start.
  The runner reports `memory_cap_unknown` like the other host-configuration refusals: nothing started, `policy_denied`
  with reason `config_refused` and the log line `not started: … (config_refused): <why>` (a Central attempt already
  started ends `failed` with that log). The launcher's `features` reply also reports an uncomputable cap
  up front: it adds the member `memory_cap_unknown` to `features` (a string in the existing list, not a new field,
  because the runner decodes replies strictly and an older runner ignores an unknown list member; an absent member, as
  from an older launcher, means "fine or unknown" and the runner behaves as before). The launcher decides with the same
  rule as a start, for the non-root class and, with `allow_root`, the root class. While the member is present and
  `runner.json` does not set a fixed byte `memory_max` for those classes, the runner treats the launcher as unable to run
  managed starts: it drops `task_launcher/1`, `managed_script/1` and `memory_max/1` from the heartbeat (`catalog_launcher/1` stays, as
  for a launcher that is down: it describes the model, and the `runner_launcher_unavailable` incident needs it without
  `task_launcher/1`), refuses such starts, and logs one line at the change saying how to fix it. In-process catalog entries and
  scripts that do not use the launcher are not affected. A `features` call that gets no answer keeps the last report. The next
  `features` refresh (the normal probe) brings the
  capabilities back once the cap is computable.

  **Only the root class uncomputable.** The launcher names the class that failed. When the non-root class fails (alone
  or together with root) it sends `memory_cap_unknown` alone, with the meaning above. When only the root class fails
  (`allow_root` set, a computable or fixed non-root cap, none for root) it sends `memory_cap_unknown` and
  `memory_cap_unknown_root`: an older runner does not know the second string and stays conservative (withdraws all
  launcher work, as before); a newer runner reads the second string as "non-root is fine" and narrows. A newer runner
  that sees `memory_cap_unknown_root` alone (a future launcher) narrows as well; `memory_cap_unknown` without it means
  everything. In the narrowed state `task_launcher/1`, `managed_script/1`, `memory_max/1` and `catalog_launcher/1` stay,
  non-root managed scripts and non-root launcher catalog entries run as usual, and the `runner_launcher_unavailable`
  incident does not fire (the launcher works). Root work is withheld: the profile sends `root: false`, root catalog
  entries are left out of `tasks[]` (as with deny-root or a launcher that is down), and a root start that still arrives
  (a claim made before the heartbeat took effect) is refused as `policy_denied` with reason `config_refused` and the
  log line `not started: … (config_refused): the launcher cannot compute the memory cap of the root class … set
  execution.limits.root.memory_max`. The runner logs one line at the change (and one when it recovers), naming the
  fix. Running root tasks are not stopped. The next probe restores root work once the cap is computable.
  While a root job targets the runner, the center raises `runner_root_withheld` with cause `memory_cap_unknown` (§4.4).
- **Swap is allowed.** `MemorySwapMax=` is not set on any host, so a task over `MemoryMax=` is pushed to swap before it
  is killed. On cgroup v1 and hybrid hosts (Rocky 8, Ubuntu 20.04) `MemoryLimit=` is set to the same value next to
  `MemoryMax=`; it bounds resident memory only and never limited swap, so nothing changes there.
- **Per-job limit.** A revision may carry `memory_max` (bytes, 64 MiB to 1 TiB, script revisions only; null is the machine
  default). It is optional, approved with the revision like every other field, inherited by a revise that does not name
  it (null clears it; a rollback keeps the source value) and shown in the approve dialog, the job page, the revision
  history diff and the job editor (which takes `4G`, `512M`). The unit gets `min(memory_max, machine cap)`: the
  launcher decides, from its own configuration and the value in the start request, so a runner (or a request) can lower
  its cap and never raise it. A request outside 64 MiB to 1 TiB, or for a catalog task, is `bad_request`.
- **No cap check at the center.** The ADR said the center checks the value against the advertised cap, but a server
  refuses a heartbeat profile member it does not know (runner-privilege.md §2.5), so no `memory_cap` member is added.
  The center validates only the absolute bounds (422 `/memory_max`); a job that asks for more than a machine allows
  runs at that machine's cap. The runner log shows the clamp only through the unit's `MemoryMax`.
- **Wire and old runners.** Claims and Local grants are decoded strictly by the runners, so a runner that does not know
  `memory_max` would refuse the claim (or, if it ignored it, run without the limit). A new capability `memory_max/1`,
  advertised by every runner that has this change, gates the field: a revision with a limit is never offered (claim,
  start, Central dispatch, script fetch, Local sync) to a runner without it, naming such a runner as a target is 422
  `/memory_max`, and a runner that drops the capability later gets the same treatment as one that drops
  `managed_script/1` (a started attempt drains).
  The runner advertises `memory_max/1` only after the launcher confirmed it: at every probe it sends the launcher op
  `features`, and an older launcher (one that the upgrade did not restart; the package's postinst now runs
  `systemctl try-restart cronhub-task-launcher.service`, which needs no drain because task units outlive the launcher)
  answers `unknown_op`, so the capability is withdrawn (and the heartbeat sent) until it is restarted. Only the reply to
  `features` carries the new reply member, so a runner that does not ask never meets a reply shape it cannot decode. A revision without a limit keeps exactly the older claim and grant shape.
- **Local grants.** The grant of a script snapshot carries `memory_max` and the snapshot digest covers it: a line
  `memory_max=<bytes>` after `max_run=` in format 2 and after the policy pair in format 4, present only when a limit is set, so the
  digest of every other snapshot is unchanged. `effective_args_digest` is about argument values only (like
  `max_run_seconds`) and does not change.
- **Storage.** Migration 00029: `job_revisions.memory_max BIGINT NULL`, CHECK between 64 MiB and 1 TiB and CHECK
  `task_kind = 'script'` when set (both `NOT VALID`: every old row is NULL).
- **Not covered.** Catalog tasks that do not run through the launcher keep sharing the runner's cgroup; a per-job limit
  on a catalog revision is refused until they do. With `execution.catalog_exec: "launcher"` (runner-privilege.md §3.4,
  Phase 1 sub-PR 1) catalog units get the machine cap of this section (80 % of RAM or the fixed `execution.limits`
  value, swap allowed), still without a per-job value. Several concurrent jobs can together exceed RAM: each is capped at
  80 %, not their sum.

## 5. Self-approval by approvers (D4, revised 2026-12-23)

### 5.1 The rule

**No new permission.** The existing `cronhub:approve` decides who may approve any revision, including one's own. Its
default role is `owner`, and super admin has it because Webkit gives super admins every permission.

| Actor (the author of the revision) | Approve own revision |
|---|---|
| Holds `cronhub:approve` on the job's scope (default: `owner`; super admin) | Allowed, unless §5.4 applies. Recorded as `approval_kind = self`. |
| Lacks `cronhub:approve` (default: `editor`, `viewer`) | Cannot approve anything, so **`403`** from the existing permission check at the route and again in the transaction. Another user with `cronhub:approve` must approve. |
| Any token, machine or MCP actor | Refused. `humanChange` already requires a user session. |

Why: a workspace often has a single owner. Under the old rule, a revision written by that owner could never be
approved, because nobody else held `cronhub:approve`.

Publishing is unchanged. It needs `cronhub:publish` (default `owner`), and the author may publish once the revision is
approved. A single owner can therefore draft, approve and publish alone. That is the owner's decision, and §10 T1 states
its consequence.

**The stable code `self_action_forbidden` (409) becomes unreachable.** Every caller of `approve` or `reject` already
holds `cronhub:approve`, so nobody can be refused for being the author, unless §5.4 applies (it has its own code). The
code is not deleted:

- `apierr.Register` keeps it and the OpenAPI keeps it, marked *deprecated, no longer returned since 0.6.0*, so older
  clients that switch on it still compile.
- `governance.ErrSelfApproval` and the author comparison in `transition` are removed.
- A test asserts that the code is never produced.

Rejecting one's own revision is also allowed under the same permission. It is harmless.

### 5.2 Checks and schema

- **Same transaction.** The `cronhub:approve` check already runs as `Human.RequireInTx` inside the approve transaction,
  with an elevated session (`humanChange`, finding 9). A grant revoked between drafting and approving therefore fails
  there with `403`, and nothing is written. No second check is needed. The approve handler computes `approval_kind =
  self` when `decided_by` equals the revision author, inside the transaction, after locking the revision.
- **Step-up.** Every human write already requires an elevated session. This is unchanged and not relaxed.
- **Schema** (migration 00019):
  - drop the column check created by 00006 line 74. It is `CHECK (decided_by <> revision_author)`, which names two
    columns, so PostgreSQL names it `<table>_check`, not `<table>_<column>_check`: the name is
    **`job_approvals_check`** (the earlier draft of this ADR said `job_approvals_decided_by_check`, which does not
    exist and made migration 00019 fail). The statement is `ALTER TABLE cronhub.job_approvals DROP CONSTRAINT
    job_approvals_check` (no `IF EXISTS`, no dynamic SQL, which the plugin SQL rules forbid). A migration test asserts
    the name in `pg_constraint` before and its absence after.
  - add `approval_kind text NOT NULL DEFAULT 'independent' CHECK (approval_kind IN ('independent','self'))`
  - add `CHECK ((approval_kind = 'self') = (decided_by = revision_author))`
  - add `script_author_approved boolean NOT NULL DEFAULT false` (§6.4)

  The database therefore guarantees that the label is true.
- **Publish** copies `approval_kind` into its audit entry, so the publish record alone shows when one person did
  everything.

### 5.3 Visibility

- **Audit.** The `approve` and `publish` audit fields gain `approval_kind`. When the kind is `self`, a separate action,
  `cronhub.self_approve` ("Tự duyệt phiên bản công việc" / "Self-approve job revision"), is written instead of
  `cronhub.approve`, so SIEM rules can match on the action name.
- **API.** Revisions, history and the job detail return `approval_kind`. `GET /cronhub/jobs` gets the filter
  `approval_kind=self`.
- **UI.** The revision history shows a "tự duyệt" / "self-approved" badge. The approve dialog tells the author that they
  are approving their own revision, and whether it runs as root.
- **MCP.** The new read-only revision summary (§8) returns `approval_kind` and `script_author_approved`.
- **No incident and no notification** for any self-approval (D7). The first root start of the new code still opens
  `root_new_digest` (§4.3).

### 5.4 Optional second-person approval (workspace setting)

D4 stays the default. `cronhub.scope_settings.self_approval` (migration 00036) lets a workspace ask for more:
`allowed` (default, everything above), `forbidden_privileged` (a script revision, or a catalog revision with a
`root_target_ids` entry; the unreported state of earlier releases no longer exists) or `forbidden`
(every revision). The approver must then have written neither the revision nor, for a script revision, the pinned script
version, whether or not that version is new to the job (stricter than the `script_author_approved` label of §6.4).

- Approve and publish check it in their transaction, on the settings row they hold `FOR SHARE`, and answer
  `409 independent_approval_required`. A new code rather than `self_action_forbidden`: the refused publisher need not be
  the author. Publish judges the stored approval by the current setting, so tightening covers approved, unpublished
  revisions. A rollback creates a new revision that needs its own approval. Published jobs are not stopped.
- A job published before the tightening keeps running and can still be started manually with new arguments. After
  tightening, review the published revisions with `approval_kind = self`, and also those with
  `script_author_approved = true`, which are stored as `independent`.
- It is changed like the other settings (`cronhub:manage`); the audit entry has the old and new value.
- Residual: a holder of `cronhub:manage` can loosen it, approve, and tighten it again. The audit trail shows it; nothing
  prevents it. The root state of a catalog entry is the runner's claim and is not re-checked after publication.
- Residual window *(superseded 2026-12-28: the runner never steps down)*: a current runner that stepped down for a server older than the slots protocol sends an empty profile
  `{}` and probes the newer levels only every 10 minutes (and after a credential renewal). Shortly after that server is
  upgraded, the runner's root catalog entries are neither marked nor listed as unreported.

## 6. Managed scripts (D5)

### 6.1 Data model (migration 00018)

`cronhub.scripts` holds one row per script:

- `id`, `scope_id`, `slug` (unique per scope), `name`, `description`
- `version` (row version for ETag and If-Match)
- `created_by`, `created_at`, `create_reason`
- `archived_by`, `archived_at`, `archive_reason`, with the same three-or-none CHECK as `jobs`

Scripts belong to a scope, not to an environment. The digest that ran in staging is the digest approved for production.

`cronhub.script_versions` is insert-only **by convention, not by privilege**: an isolated plugin may not issue `GRANT`
or `REVOKE` (Webkit `docs/guides/plugin-security-rules.md`, rule `sql/forbidden`), and its role owns its tables. What
protects a version is: (1) `CHECK (sha256 = sha256(content))`, so content and digest cannot diverge; (2) the composite
foreign key from `job_revisions` with `ON UPDATE NO ACTION ON DELETE NO ACTION`, so a **referenced** version can be
neither deleted nor have its id or digest changed; (3) for unreferenced versions, only the Go code (no update or delete
statement exists) and the audit chain. A database-level attacker is out of scope per D8. Columns:

| Column | Constraint |
|---|---|
| `id`, `script_id`, `version_number` | `UNIQUE (script_id, version_number)`, `UNIQUE (id, sha256)` for the composite FK below |
| `content bytea` | `octet_length(content) BETWEEN 1 AND 262144` (256 KiB). Valid UTF-8 without NUL, checked in Go. Lines end in LF, and CR LF is refused with 422 rather than silently rewritten, so the digest is of exactly what the author saw. To stop code from being hidden from an approver (Trojan Source), the check is by Unicode category and refuses with `422 /content` and the line number: every control (Cc, so CR, ESC, DEL and C1) except TAB and LF, every format character (Cf: bidirectional controls, zero-width characters, tags U+E0001–E007F, the BOM, the soft hyphen), line and paragraph separators (Zl, Zp), private use, surrogates and unassigned code points, plus the blank-looking but non-Cf U+034F, U+115F, U+1160, U+17B4, U+17B5, U+180B–180F, U+2800, U+3164, U+FE00–FE0F, U+FFA0 and U+E0100–E01EF. Letters, combining marks (Mn, so Vietnamese diacritics) and visible whitespace (Zs: U+00A0, U+2000–200A, U+3000) are accepted; the editor should render that whitespace distinctly. The same check applies to the script `name` and `description` and to a parameter `description`, `default`, enum values and `pattern`, each with its own pointer.
| `sha256 bytea` | `CHECK (sha256 = sha256(content))`, so PostgreSQL itself guarantees the digest |
| `interpreter text` | `CHECK (interpreter IN ('bash','sh','python3'))`. The set is closed and grows only by migration. |
| `parameters jsonb` | The contract of §6.3, validated in Go, at most 32 entries |
| `parent_version_id`, `created_by`, `created_at`, `reason` | — |
| `revoked_by`, `revoked_at`, `revoke_reason` | Kill of a known-bad version (§6.7). The only mutable fields, on a separate table `script_version_revocations` so the version row stays insert-only. |

Quota: at most 500 scripts and 20 000 versions per scope, and 512 MiB of content per scope. These are checked in the
write transaction against the per-scope counters of `cronhub.script_quota` (`script_count`, `version_count`,
`script_bytes`, migration **00021**, B5), upserted under the row lock of the scope's counter row. `scope_settings` is not
used, because its row does not exist until a manager saves settings. A refused write is `409 script_quota_exceeded`.

`cronhub.job_revisions` gets new columns (migration 00019). Older migrations are not edited:

- `task_kind text NOT NULL DEFAULT 'catalog' CHECK (task_kind IN ('catalog','script'))`
- `script_version_id uuid` and `script_digest bytea`, with `FOREIGN KEY (script_version_id, script_digest) REFERENCES
  cronhub.script_versions (id, sha256) MATCH FULL`. With the default `MATCH SIMPLE`, a row with one of the two columns
  NULL would skip the check; `MATCH FULL` refuses a half-NULL pair, and the CHECKs below require both for scripts.
- `run_as text NOT NULL DEFAULT 'catalog'`, where `catalog` means "the account of the catalog entry", today's behaviour
- `arguments jsonb NOT NULL DEFAULT '{}'`
- `max_run_seconds integer NOT NULL DEFAULT 3600`
- `concurrency_policy`, `max_parallel`
- `catalog_id` and `catalog_version` become nullable, with `CHECK ((task_kind='catalog') = (catalog_id IS NOT NULL AND
  catalog_version IS NOT NULL))` and `CHECK ((task_kind='script') = (script_version_id IS NOT NULL AND script_digest IS
  NOT NULL))`. The policy
  reference stays required for both kinds.

`cronhub.job_executions` gets `arguments jsonb` (Manual overrides, §6.3), `arguments_digest` (of the Manual values,
part of the idempotency fingerprint) and `effective_args_digest` (of the merged effective arguments, §4.3). All three
and `cronhub.root_first_starts` are in migration 00019 (B1), so B6 does not depend on B3's migrations.

### 6.2 Authoring API

All writes use `humanChange` with Idempotency-Key, `TransactionalReplay`, an elevated session, `Audit.InTx` and
problem+json:

| Route | Permission | Notes |
|---|---|---|
| `POST /cronhub/scripts` | `cronhub:write` | Creates the script and version 1. Body: slug, name, description, interpreter, `content` (string), parameters, reason. Answers `Mutation` + ETag. |
| `POST /cronhub/scripts/{id}/versions` | `cronhub:write` | If-Match `"v<script version>"`. Creates the next version with `parent_version_id`. A version whose content digest, interpreter **and** parameters contract are all identical to the latest version is `409 script_version_unchanged` (the digest covers content only, so a change of interpreter or contract alone is a new version). |
| `POST /cronhub/scripts/{id}/archive` | `cronhub:write` | No new revision may reference the script. Published revisions keep running. |
| `POST /cronhub/scripts/{id}/versions/{version}/revoke` | `cronhub:manage` | §6.7 |
| `GET /cronhub/scripts`, `GET /cronhub/scripts/{id}` | `cronhub:read` | Keyset list (`page_size`, `page_token`, `include_total`, filters `q`, `interpreter`, `archived`), ETag and 304 on detail. Metadata only. |
| `GET /cronhub/scripts/{id}/versions` | `cronhub:read` | Metadata (number, digest, size, interpreter, author, parameters contract) |
| `GET /cronhub/scripts/{id}/versions/{version}` | `cronhub:read`; `content` only with `cronhub:write` **or** `cronhub:approve` on the exact scope | Without either, the same body without `content`. Immutable: `Cache-Control: private, max-age=0`, strong ETag of the digest, with a distinct ETag for the view without `content`. |
| `GET /cronhub/scripts/{id}/versions/{version}/diff?against=` | `cronhub:write` or `cronhub:approve` | Unified diff computed server-side, bounded to 256 KiB input. 403 otherwise. |

**No new permission (D5).** Authoring is part of `cronhub:write` (default `owner`, `editor`), so the manifest's
permission set does not change. Source is visible to `cronhub:write` and `cronhub:approve` holders, who author and
review it. Read-only users (`viewer`) see names, versions, digests and the parameter contract, never the code. The
permission check for `content` and `diff` is the exact-scope `Authz.Check` used elsewhere, done before the row is read.
Plan line 11 ("no command on the UI") is overridden by D5 for these users only; catalog tasks still show no command.

**Secret guard.** On write, content is checked in two tiers; the blocking tier also covers the script `name` and `description` and a parameter `default`, enum value, `description` and `pattern` (`422 script_contains_secret` with a `pointer`). **Blocking** (`422 script_contains_secret`, line number,
no value): literal credentials with a recognizable shape: `Bearer`/`Basic` followed by a token, `wkmt_`/`wken_` tokens,
PEM `PRIVATE KEY` blocks, AWS-style access keys. **Warning**: `password=`-like assignments, which in scripts are mostly
legitimate (`PASSWORD=$(cat /etc/…)`); the write succeeds only with `acknowledge_secret_warning: true`, which is
recorded in the audit entry. This is a guard, not a scanner. Scripts read secrets from machine-local files only.

### 6.3 Parameters contract

Each entry is `{name, type, required, default, manual, description}`:

- `name` matches `^[a-z][a-z0-9_]{0,31}$`
- `type` ∈ `string | integer | boolean | enum`
- `enum` has 1–64 values of at most 128 bytes each
- `string` has `max_length` ≤ 1 024 and an optional RE2 `pattern`, anchored by the server
- `integer` has `min` and `max`

Value sources:

- **Revision values.** `arguments` in the revision fixes values for scheduled runs. The values are approved and part of
  the Local snapshot digest.
- **Manual values.** Only parameters marked `manual: true` may be supplied in `POST /cronhub/jobs/{id}/runs` as
  `arguments`. They are validated against the contract of the **published** script version. An invalid value is `422
  /arguments/<name>`. The values are stored on the execution, included in the idempotency fingerprint (same key, other
  values gives `422 idempotency_key_reused`), and audited.
- **Root restriction.** When the revision runs as root, a `manual: true` parameter must be `enum`, `integer` or
  `boolean`, or a `string` whose values must match **both** its own `pattern` and the fixed safe set
  `^[A-Za-z0-9._:/@+-]{1,256}$` (no whitespace, quotes, `$`, backtick, `;`, `|`, `&`, `<`, `>`, `*`, `?`). A pattern
  alone is not enough because an author can write a permissive one. Otherwise the revision is refused with `422
  /parameters/<i>`. The UI explains why. As built (B6, §6.9), the set applies to **every string a root script can
  receive**: revision values, defaults, Manual values, and every value of an `enum` parameter
  (`/parameters/<i>/values/<j>`), since any of them can be chosen.

**Delivery.** Values reach the script as environment variables `CRONHUB_PARAM_<NAME>`, never as argv, which other users
can read in `/proc/*/cmdline`, and never by string interpolation. The editor shows a quoting reminder.

Parameters are not for secrets. A value that matches the secret guard is refused. An integer `default` is limited to ±2^53 (it travels as a JSON number decoded as a double); a larger default is refused. `min` and `max` are exact 64-bit integers.

**Diff cost.** The server diff is bounded: Myers search capped at an edit distance of 500 (beyond it the changed middle is shown as one replaced block, still a correct diff), and at most 4 diffs run at once per process and 1 per actor; the others get `429 rate_limited` with `Retry-After`.

### 6.4 Approval: the revision flow, unchanged in shape

A script version needs no separate approval state. It becomes runnable only when a **job revision** that pins it
(`script_version_id`, `script_digest`, `run_as`, `arguments`, `max_run_seconds`) is approved and published through the
existing flow: draft, submit, approve, publish, with rollback creating a new revision. Changing a script means creating
a new script version and then a new revision for each job that should use it. Each job's approver sees:

- the script diff against the version of the active revision
- the `run_as` badge
- the interpreter
- the parameter contract diff

**Introduced-author case.** Under revised D4, approving one's own work is allowed to anyone with `cronhub:approve`. That
includes a script version one wrote that another person's revision introduces, meaning a version different from the
one in the job's active revision. It is not refused. It is labelled: `approval_kind = self` covers only the revision
author, so this case is recorded separately as `script_author_approved = true` on the approval row (computed in the
transaction). It is a label and an audit field only; per D7 it raises no incident or notification.

Rollback re-pins the old version and digest and goes through approval again, as today.

### 6.5 Distribution to runners

- **Claim and grant.** The Central claim answer and the Local grant snapshot carry `script: {version_id, sha256,
  interpreter, size}`, plus `run_as`, `arguments` and `max_run_seconds`. For Local, these fields are part of the
  canonical snapshot that `localDigest` and `localDigestOf` hash, so **the grant digest covers the script digest**.
  Changing one byte of the script changes the grant.
- **Fetch.** `POST /cronhub/runners/{runner_id}/scripts/{script_version_id}` is a new route with
  `MachineOnly("cronhub:runner")` and `MachineIntent` like the other machine routes. Body: the bare machine envelope
  (`protocol_version`, `runner_id`, `scope_id`, `environment`). The answer is JSON with the content as a string (valid
  UTF-8 by construction), `sha256`, `interpreter`, `size` and `parameters` (as built in B6, §6.9; the octet-stream
  form first sketched here was dropped so the reply stays a strict JSON machine message).
- **Fetch authorization.** The version must be referenced by a revision that has a target attempt claimed by this runner
  and still unfinished, or that is the job's active revision with this runner in `target_ids`. Anything else is `404
  not_found`, so a runner cannot enumerate or read another job's scripts. A revoked version is `409 script_revoked`.
  Fetches are not audited (heartbeat class) but are counted.
- **Verification.** The runner hashes what it received and compares it with the digest from the claim or grant. A
  mismatch is discarded and answered with `policy_denied` for that attempt. The digest arrives over mTLS from the same
  authenticated server. That protects against corruption, a bad cache or a race. It does not protect against a server
  that is itself compromised, see §10.
- **Signatures: not built (D8).** The database and the TLS terminator are trusted for the pilot. A signature by a key
  held outside the database would protect against a database-only attacker and a terminator that can forge both sides;
  it stays a documented residual risk (§10 T3, T4) and local-mode Q6 stays open for after the pilot.

### 6.6 Runner cache and execution

- **Cache.** `<state_dir>/scripts/<sha256-hex>`, root 0600 in the 0700 state directory, at most 64 MiB. The runner
  evicts least-recently-used entries that are referenced by no held Local grant and no attempt record, and drops
  entries unused for 30 days. The content is **re-hashed at every execution**, so a tampered cache file is caught, never
  run.
- **Execution.**
  - The runner reads the verified bytes into a `memfd_create` file and applies `F_SEAL_WRITE|F_SEAL_GROW|F_SEAL_SHRINK|
    F_SEAL_SEAL`. It hands the memfd to the `task-exec` helper inside the task's transient unit (§4.4), which runs
    `<interpreter path> <fixed flags> /dev/fd/3`.
  - Fixed flags: bash `--noprofile --norc`, sh none, python3 `-I -B`.
  - Nothing is written to disk and the content cannot change between verification and execution. There is no temp-file
    fallback: if memfd, sealing or the helper path is unavailable the attempt is `policy_denied`.
  - Lab proofs are listed in §4.4.
- **Shebang.** The shebang line is ignored. The interpreter comes from the approved version, and the UI warns when the
  two differ.
- **Interpreter path.** It must be in the machine's `interpreters` map and pass `trustedExecutable` (root-owned,
  protected directories, not setuid). Otherwise the result is `policy_denied`.
- **Identity.** UID and GID come from `run_as` through the machine's accounts, with empty supplementary groups, as
  today. Root goes through §4.4.
- **Working directory and home.** They come from the account entry, never from the server.
- **Environment.** Sanitized:

  ```text
  PATH=/usr/sbin:/usr/bin:/sbin:/bin
  LANG=C.UTF-8
  HOME=<account home>
  CRONHUB_JOB_ID=…
  CRONHUB_EXECUTION_ID=…
  CRONHUB_ATTEMPT_ID=…
  CRONHUB_SCHEDULED_FOR=…
  CRONHUB_PARAM_*=…
  ```

  Nothing is inherited from the runner.
- **Input and limits.** stdin is `/dev/null` and umask is 077. Output capture, the 16–64 KiB limit and redaction are
  **unchanged**, opt-in per revision through the new field `capture_output` (default false, as for catalog tasks). One
  change in what is kept when the limit is hit: for runs that may last more than an hour, the capture keeps the **first
  and the last half** of the limit with a `[… truncated …]` marker, because the end of a long run is where a failure is
  explained. Size, redaction and the truncated flag are unchanged.
- **Local.** The runner fetches and caches the script **before** it persists and acknowledges the snapshot. A runner
  that cannot fetch does not hold the grant, so ownership never starts without the code on disk. That is the
  "cached before the offline window" requirement. If the cache entry is lost later, the run reports `policy_denied`
  offline and fetches again at the next sync.

### 6.7 Revoking a script version

`POST /cronhub/scripts/{id}/versions/{version}/revoke` requires `cronhub:manage`, an elevated session, a reason and an
audit record, and it is irreversible. It is **not** an approval, so the owner's "no extra approval" rule is untouched.
It is an emergency brake available to every manager.

Effects:

- New claims and fetches of the version are refused.
- Running Central attempts get `lease_revoked`, which kills them.
- Held Local grants receive `stop` at the next sync.
- Publishing a revision that pins the version is refused with `409 script_revoked`.

Offline Local runners keep running the version until their window expires. This is the existing promise that a
revocation does not take effect at once while a machine is offline (local-mode §2.4), and the UI states it.

### 6.8 Backward compatibility

- Existing revisions are `task_kind = catalog` and `run_as = catalog` with today's limits and `skip`. Their behaviour is
  identical.
- Catalog tasks stay supported indefinitely. Managed scripts are an addition.
- A target that lacks `managed_script/1`, `run_as/1` or `slots/1` is refused for revisions that need them (422). Old
  runners keep running catalog revisions.
- Upgrade order: server first, then runners. This is the same rule as renewal and Local mode.
- A new runner sends extra heartbeat fields, which an old server rejects, so it advertises them only after
  `execution.managed_scripts` is set.
- `scope_settings` catalog and policy joins in `dispatchOne`, `reconcileAttempts`, `claimAttempt`, `machineAttempt`
  and `localSync` gain `OR r.task_kind = 'script'` for the catalog half. The policy half stays.
- `b.catalog @>` checks become "catalog entry trusted" for catalog revisions, or "`managed_script/1` advertised and the
  interpreter advertised" for script revisions.
- **App rollback.** *(Superseded 2026-12-28: rollback to 0.5.x is not supported; there is no 0.5 deployment.)* 0.5.0 code reads `catalog_id` as a non-null string and does not know `approval_kind`. It works on
  the 00018–00023 schema **as long as no script revision exists** (all new columns have defaults, and a self-approved
  row breaks no 0.5 query). Once the first script revision is written, rollback to 0.5 is not supported; the procedure
  is roll forward. B1 ships a runbook query (`SELECT count(*) FROM cronhub.job_revisions WHERE task_kind='script'`)
  and the upgrade notes state the rule. Making 0.5.x tolerant was rejected: it would be a release of old code just to
  support a downgrade window.

**Rollback runbook (shipped by B1; superseded 2026-12-28, no 0.5 deployment to roll back to).** Before rolling the app back to 0.5.x, run:

```sql
SELECT count(*) FROM cronhub.job_revisions WHERE task_kind = 'script';
```

- `0`: roll back. 0.5 code works on the 00018–00019 schema (every new column has a default, `catalog_id` is still
  non-NULL for every row, and the 0.5 approve insert is accepted with the default `approval_kind = 'independent'`).
- more than `0`: do **not** roll back; roll forward. A script revision has a NULL `catalog_id`, which 0.5 code cannot
  scan.

goose runs 00019's Down first, then 00018's. Both refuse on purpose and delete nothing:

- 00019 Down: a script revision exists (`catalog_id` would become NULL under `SET NOT NULL`, SQLSTATE 23502), or a
  self-approval exists (the restored `job_approvals_check` forbids it, 23514).
- 00018 Down: any script exists (`ADD CONSTRAINT ... CHECK (false)` on `cronhub.scripts` fails on a non-empty table,
  23514), so script content is never dropped silently.

The Down sections are for a fresh database and for tests, not for production rollback.

Notes for later PRs: `job_revisions.catalog_id` is now nullable, so the revision JSON carries `catalog_id: null` for a
script revision; B5 must record that in the OpenAPI `x-changelog`. There is no index on `job_revisions
(script_version_id)` yet; B6 adds it (own `NO TRANSACTION` file, `CONCURRENTLY`) when it starts querying by version.
`root_first_starts.attempt_id` has no foreign key, so the row outlives attempt retention. The three new
`job_executions` CHECKs are `NOT VALID` to avoid a table scan under lock; a later `VALIDATE CONSTRAINT` is optional.

B1 deliberately keeps the schema default `max_run_seconds = 3600` (existing and 0.5-written revisions keep the one-hour
limit). The `min(21600, max_run_cap_seconds)` default for a **new** revision is applied by the application in B2. The
per-scope script quota counter (`script_bytes`, §6.1) is part of B5, not B1.

### 6.9 Implementation notes (PR B6)

B6 builds the server side of §4.3 and §6.3-6.7. The runner side (R3) is not part of it; the wire below is what R3
implements.

- **Revision write.** `POST /cronhub/jobs` and `POST /cronhub/jobs/{id}/revisions` take `task_kind` (`catalog` default,
  `script`), `script_version_id`, `run_as` and `arguments`. A script revision has no `catalog_id`/`catalog_version`
  (422 when given) and keeps the policy reference. The version must be of the caller's scope (422
  `/script_version_id` otherwise), not revoked (409 `script_revoked`) and its script not archived (409
  `script_archived`, the script row is share-locked against a concurrent archive). The digest is the server's. `run_as`
  is a POSIX-style name (`^[a-z_][a-z0-9_-]{0,31}$`, never `catalog`); `run_as` on a catalog revision is refused, the
  catalog account stays the machine's (catalog `run_as` and the `task_id@version` code reference of §4.3 are not built).
  Per target: no `managed_script/1` is 422 `/target_ids/<i>`, an interpreter missing from `profile.interpreters` is 422
  `/script_version_id`, an account missing from `profile.accounts` (root: `profile.root` not true) is 422 `/run_as` with
  field code `run_as_not_offered`. A stored revision whose targets no longer qualify is 409 at approve, publish, run
  and rollback, like the other target rules. Rollback re-pins the source revision's version, digest, account and
  arguments, refused for a revoked version or an archived script.
- **Arguments.** Each value matches its parameter (`/arguments/<name>`), integers keep 64 bits (decoded with
  `UseNumber`), unknown names and `null` are refused, strings pass the text rules and the blocking secret tier. A
  required parameter needs a revision value or a default, except a `manual` parameter of a Manual job. **Root:** every
  string a root script can receive (revision values, the non-manual defaults it falls back to, Manual values) must also
  match `^[A-Za-z0-9._:/@+-]{1,256}$`; a Manual string default is checked by `RootErrors` (`/parameters/<i>/default`), a
  non-manual default by `/parameters/<i>`, and every value of an enum parameter by `/parameters/<i>/values/<j>` (a
  revision or Manual enum value is checked again at `/arguments/<name>`). This is stricter than §6.3 (which names Manual values only): an approved
  value still reaches a root shell, so the same set applies.
- **Effective arguments.** `effective = defaults ← revision values ← Manual values`, each value canonical (string,
  int64, bool). `effective_args_digest` is the SHA-256 of `json.Marshal` of that map (keys sorted, no whitespace, integers
  in base 10), set when the execution is created: the Central tick (`dispatchOne`), the Manual run, the first Local
  report of a tick. A Manual run also stores `arguments` (the Manual values) and `arguments_digest` (same rule). Catalog
  executions keep all three NULL (no extra write on the catalog hot path).
- **Manual run.** `POST /cronhub/jobs/{id}/runs` takes `arguments` (Manual values, `manual: true` parameters only). The
  values are part of the receipt fingerprint, so the same Idempotency-Key with other values is 422
  `idempotency_key_reused`; a replay that reaches the ledger compares `arguments_digest` too. The audit entry of `run`
  carries `arguments`, `arguments_digest`, `run_as`, `script_version_id` and `script_digest`.
- **Gate for older runners.** `managed_script/1` is the capability (not `scripts/1`). The eligibility SQL used by
  `claimAttempt`, `machineAttempt`, `dispatchOne` and `reconcileAttempts` is one fragment, `taskOfferedSQL`: a catalog
  revision needs its catalog entry, a script revision needs `managed_script/1`, `profile.root` for root and a version that
  is not revoked. The settings half (`settingsMatchSQL`) drops the catalog pair for script revisions. A runner that
  stops advertising the capability is never offered the revision again; its queued attempts end `policy_denied`.
- **Heartbeat profile.** Accepts `accounts` (at most 32 distinct names, `root` and `catalog` refused: root is
  `root: true` only), `root`, `interpreters` (distinct, of `bash`, `sh`, `python3`), `managed_scripts` and `launcher`,
  stored in `runner_bindings.profile`. A 0.6 runner from before R3 sends none of them and is unaffected.
- **Revoke effects (§6.7).** Claims, dispatch, Local eligibility and the fetch refuse a revoked version; `machineAttempt`
  treats it as not allowed even after the start (`notRevokedSQL`), so check answers `canceled` and renew
  `lease_revoked`; approve, publish, run and rollback answer 409 `script_revoked`; a held Local grant gets `stop` at the
  next sync. Offline Local runners keep running until their window ends (UI copy states it).
- **Fetch authorization** (`fetchScriptSQL`, one statement): the version is in the runner's scope and is pinned by (a)
  the active revision of a live job of the runner's scope and environment that lists the runner in `target_ids`, (b) the
  revision of an unfinished attempt of the runner (a run drains after the job moved on or was archived), or (c) the
  revision of a Local assignment the runner has not stopped and whose window has not expired (`valid_until` in the
  future). Everything else, including a missing version, another
  runner's job, another scope and an approved-but-unpublished revision, is the same 404 body. The revoked flag is read
  after that, so 409 `script_revoked` only reaches a runner that may read the version. An archived script is served
  (its published revisions keep running). A refused fetch is logged (`cronhub: script fetch refused`, with the
  allowlisted keys `actor` = runner and `target_id` = version; other keys would be `[FILTERED]` by the Webkit log
  allowlist); fetches are not audited and the plugin API has no metrics registry, so there is no counter yet. The
  body is the strict envelope: any other machine-message member is 422 `unknown_field`. **Follow-up:** no per-runner
  rate limit on fetch yet (a fetch costs one indexed query and at most 256 KiB; the runner caches by digest). Add one
  with the fetch counter if the load run shows abuse or cost.
- **NULL safety.** Every eligibility fragment (`taskOfferedSQL`, `scriptOfferedSQL`, `settingsMatchSQL`) and the
  `allowed`/`ready` columns are `coalesce(..., false)`, and the profile is tested with `@>`: profile keys are optional
  (a heartbeat without a profile clears it to `{}`), and a NULL scanned into a Go bool would roll back a whole
  dispatch pass (stopping Central dispatch for every job behind it) or answer 500 to check and start.
- **Executions created elsewhere.** Every path that creates a script execution must call `stampExecution` (today:
  dispatch, Manual run, Local report). A future rerun path must do the same; as a guard, the claim delivery fills a
  missing `effective_args_digest` from exactly the values it delivers and never changes a stamped one.
- **Root first starts and the incident.** `machineAttempt` inserts into `root_first_starts` (`code_ref` =
  `sha256:<hex>`, `run_as`, `effective_args_digest`, `first_started_at` = the server instant, `attempt_id`)
  `ON CONFLICT DO NOTHING` in the transaction of the first accepted start of a root script; `localReport` does the same
  for a started Local tick, at the report instant (the incident window counts from when the center learned of it).
  `root_new_digest` is derived in the incident pass from rows of the last 24 h: one incident per key (subject
  `root:<runner>:<code_ref>:<args digest>`, type `assignment`, label `job / runner`), critical, notified by the CH12
  grouped rounds, resolved automatically 24 h after the start; a manual resolution is a floor, like the failure kinds.
  Migration **00024** widens the incident kind CHECKs; **00025** builds `job_revisions (script_version_id)` (partial,
  `CONCURRENTLY`, no transaction).
- **Audit.** `create_job`, `revise`, `rollback`, `approve` (and `self_approve`), `publish` and `run` gain `run_as`,
  `script_version_id` and `script_digest` for script revisions; `machine_start` and `machine_local_report` gain `run_as`
  and `script_digest`.
- **Reads.** Revisions gain `task_kind`, `script_version_id`, `script_digest`, `run_as`, `arguments` and `script`
  (script id, slug, name, version number, interpreter, parameters, archived, revoked; never content). Jobs gain the same
  flat fields and the filters `task_kind` and `run_as`. Runners gain `capabilities` and `profile`. The execution detail
  gains `task_kind`, `script` (metadata), `arguments` (Manual values) and `effective_args_digest`. Arguments are visible
  with `cronhub:read`: they are not secrets (the guard refuses secret-shaped values) and §8 lists them on the execution
  detail; MCP still never returns them.

**Wire contract for R3** (all fields below are sent only to a runner that advertises `managed_script/1`; a catalog
claim or grant keeps exactly its older shape, so absence of `task_kind` means catalog):

```text
claim reply (script revision): the usual fields without task_id/task_version, plus
  "task_kind": "script",
  "script": {"version_id": <uuid>, "sha256": <64 hex>, "interpreter": "bash"|"sh"|"python3", "size": <bytes>},
  "run_as": <account name or "root">,
  "arguments": {<name>: <string|integer|boolean>, ...}      // effective values of this execution
  (+ max_run_seconds and ceiling_remaining_seconds for long_run/1 runners, as before)

Local grant (offer|run|pause|hold of a script revision): the usual snapshot without task_id/task_version, plus
  task_kind, script, run_as, arguments (effective values of a scheduled run: defaults ← revision values) and
  "max_run_seconds": <int>.
  digest = hex(SHA-256(
    "cronhub-local-snapshot/2\njob=<job>\nrevision=<revision>\ndialect=<dialect>\nrules=<rules_version>\n" +
    "schedule=<schedule>\ntimezone=<timezone>\nscript=<version_id>@sha256:<sha256>\ninterpreter=<interpreter>\n" +
    "run_as=<run_as>\narguments=<canonical JSON of arguments>\npolicy=<policy_id>@<policy_version>\n" +
    "ttl=<offline_ttl_seconds>\nmax_run=<max_run_seconds>\n"))
  canonical JSON = keys sorted, no whitespace, integers in base 10 (Go encoding/json of map[string]any)
  catalog grants keep "cronhub-local-snapshot/1" and their digest unchanged.

fetch: POST /cronhub/runners/{runner_id}/scripts/{version_id}, body {protocol_version:1, runner_id, scope_id,
  environment}; 200 {protocol_version, script_version_id, sha256, interpreter, size, parameters, content}, 404 not_found
  (not readable or missing), 409 script_revoked. Verify SHA-256(content) == the claim/grant sha256 before caching or
  running; a mismatch is policy_denied for the attempt.

environment of the script: CRONHUB_PARAM_<NAME in upper case> per argument; string as is, integer in base 10,
  boolean "true"/"false"; never argv, never interpolated. A parameter without any value has no variable.

heartbeat profile (new optional fields): accounts [names, never root], root bool, interpreters [bash|sh|python3],
  managed_scripts bool, launcher bool. Advertise managed_script/1 (and root: true) only while the launcher works.
```

## 7. API and OpenAPI

Plugin 0.6.0. A single `x-changelog` entry lists:

- the new routes (§6.2, §6.5)
- the new revision fields (`task_kind`, `script_version_id`, `script_digest`, `run_as`, `arguments`,
  `max_run_seconds`, `concurrency_policy`, `max_parallel`, `capture_output`)
- `approval_kind`
- the settings field `max_run_cap_seconds`
- the heartbeat `profile`
- `not_after` and `queue_position` on attempts
- the new codes
- migrations 00018–00023 (00021 is `script_quota`), with "00001–00017 are unchanged"
- no new permission; `self_action_forbidden` marked deprecated (no longer returned, §5.1)
- the batched check route and the result/report `reason` field

New stable codes, registered with `apierr.Register` and returned as problem+json with English messages:

| Code | Status | Meaning |
|---|---|---|
| `script_contains_secret` | 422 | Content or parameter looks like a secret |
| `script_version_unchanged` | 409 | Same digest as the latest version |
| `script_revoked` | 409 | Version revoked (publish, fetch, claim; also a second revoke) |
| `script_quota_exceeded` | 409 | The scope reached 500 scripts, 20 000 versions or 512 MiB of content (B5) |
| `script_archived` | 409 | New revision references an archived script |
| `run_as_not_offered` | 422 (pointer `/run_as`) | A target does not advertise the account |

`lease_limit_reached` and the other existing codes keep their meanings. `self_action_forbidden` stays registered but is no longer returned.

`x-permissions` and the manifest permission list do not change. The usual sync steps follow: `make plugin-sync`,
generated clients and a diff review.

## 8. UI and MCP

- **Scripts tab.** A list with keyset pagination, an editor and a viewer.
  - The editor is a code editor loaded lazily, so it does not count against the 152 KB start budget. It has a
    parameters form and an interpreter select, and a save opens a reason dialog.
  - The viewer shows a version with its digest and a side-by-side diff between any two versions, for `write`/`approve`
    holders; read-only users see the metadata page only.
- **Job revision editor.** Choose "catalog task" or "script", then the version, `run_as` (only accounts that every
  target advertises), arguments, max run time and overlap policy.
- **Approve dialog.** Shows the script diff against the active revision, the root badge and the self-approval notice
  (§5.3).
- **Execution detail.** Shows the script version, digest, `run_as` and Manual arguments (metadata only; the code is
  reached through the script page with its own permission).
- **Manual run dialog.** Renders typed inputs from the contract, with enums as selects.
- All of the above in vi/en, keyboard-tested, following the existing `ActionDialog`/`ChangePreview` components.
- **MCP.** Read-only additions: `cronhub.list_scripts` (metadata: name, latest version, digest, interpreter, archived)
  and `cronhub.get_revision_summary` (task kind, script digest, `run_as`, `approval_kind`, `script_author_approved`,
  overlap policy). **No script
  content through MCP.** It is an exfiltration and prompt-injection surface, and no operation needs it. They use the
  same exact-scope `cronhub:read` check as the CH12 tools.
- **Inventory independence.** Nothing here reads Inventory. The CH12 test that publishes no services stays the guard.

## 9. Retention

| Data | Retention |
|---|---|
| Script versions | Never deleted while any revision references them. Revisions are permanent, so in practice versions are permanent, which is the traceability the ledger needs: attempt → revision → digest → content. Archived scripts with no referencing revision may be purged by a later job; not in scope. |
| Runner cache | §6.6 |
| `attempt_lease_renewals` | 24 h after the attempt finished (§2.5) |
| Execution ledger (`job_executions`, `execution_targets`, `execution_attempts`, `execution_events`, `attempt_results`, `attempt_log_chunks`, `online_claims`) | 30 days after the newest finish of the execution, fixed. Only finished executions: one unfinished attempt, or a target without an attempt, keeps the whole execution; the parent of a rerun waits for the rerun. Deleted by the `cronhub.archive_reconcile` job in batches of at most 1 500 attempts (`ledger_retention.go`, migration 00035); an execution larger than a batch is cut into slices of targets. An `unknown` attempt keeps its execution until it is reconciled. Audit records are not touched. |
| Logs, audit, mutation receipts | Unchanged |

## 10. Threat model (combined change)

| # | STRIDE | Threat | Mitigation in this design | Residual |
|---|---|---|---|---|
| T1 | E | **A single owner** (any holder of `cronhub:approve` + `cronhub:publish`, including a compromised owner account or a super admin) writes a root script, self-approves and publishes it to opted-in machines. | Only machines with `allow_root` for that scope and environment run it. `job_ids` narrows further. Each step needs an elevated session. The audit action is the distinct `cronhub.self_approve`, with `approval_kind` labels, badge and filter. When the code first starts as root on a machine, the critical `root_new_digest` incident and notification fire. There are the machine kill switch and version revoke. Optional, off by default: the workspace setting `self_approval` requires a second person for scripts and root, or for every revision (§5.4). | **Accepted by D3, D4 and D7: root on every opted-in machine until someone reacts.** There is **no real-time alert on the self-approval or the publish itself**; the first signal is `root_new_digest` at the first root start, which may already be the harmful run, and for a Local root run only when its report arrives, possibly hours later. Detection otherwise is audit review. Every owner is a one-person publisher. Recommend: few owners per workspace, `job_ids` set on production machines, audit forwarding to a SIEM rule on `cronhub.self_approve`, and `root_new_digest` routed to an external on-call (plan §3.3). Root catalog entries are covered by the same signal (badge, `root_new_digest`, §4.3) **only as far as the runner reports them**: the `tasks[].root` mark is the machine's own claim, so a compromised runner can hide a root entry, and a runner too old to send `catalog_root/1` reports none (the approver sees it as unreported). The catalog digest is the task and policy reference, not a content hash: a changed executable under the same version raises nothing. |
| T2 | E | An editor (write, no approve) and an owner collude, or an owner approves a script version they wrote inside an editor's revision. | Same as T1. The script-author case is labelled `script_author_approved` (label and audit only, D7). | Inherent |
| T3 | T | A database-write attacker or rogue DBA changes a script or revision. | `CHECK (sha256 = sha256(content))` and the `MATCH FULL` composite FK (referenced versions cannot change). No GRANT-based immutability is possible in an isolated plugin (§6.1). The audit chain is in core. | **Accepted for the pilot (D8):** an attacker with arbitrary SQL can insert a consistent row. Signatures by an external key would fix it. |
| T4 | T | Bastion, TLS terminator or man in the middle swaps the script in transit. | mTLS end to end (CH05). Digest from the claim or grant, verified on the runner. | **Accepted for the pilot (D8)**, same as today for grants: a terminator trusted for both sides can forge both. |
| T5 | T | A local non-root user tampers with the cached script. | The cache is root 0600 in the 0700 state directory, re-hashed at every execution, and run from a sealed memfd (no TOCTOU). | Local root is out of scope. |
| T6 | E | Parameter injection through Manual run into a root shell. | Typed contract, `manual` opt-in per parameter, no free string for root, env delivery (no argv, no interpolation), audit of values. | A script that `eval`s its parameters. The review UI flags `eval` and unquoted `$CRONHUB_PARAM_` (lint warning, not a block). |
| T7 | I | Script content discloses infrastructure details or secrets. | Secret guard on write. Content is not available through MCP, not in logs, and not to read-only users: it needs `cronhub:write` or `cronhub:approve` on the exact scope (D5). | Authors and approvers can read code; that is D5. |
| T8 | S | A runner fetches another job's script. | Fetch is authorized by a referencing claimed or targeted revision of that runner and scope, otherwise 404. | — |
| T9 | E | A forged heartbeat profile makes the center believe root is allowed. | The profile is advisory. The runner re-checks its local opt-in at each start (`policy_denied`). | — |
| T10 | E | A runner process compromise. | Unchanged boundary: the runner already supervises tasks as root. With root enabled it is root-equivalent (§4.4). Hardening: no inbound ports, egress only to Webkit. | Unchanged |
| T11 | D | Long or parallel runs exhaust machine resources. | Transient units with `MemoryMax`/`TasksMax`, their own OOM scope and `OOMPolicy=continue` (systemd ≥ 243) for every script and root task; `MemoryMax` is 80 % of the host's RAM by default, or the administrator's fixed cap, lowered by the job's `memory_max` and never raised (§4.8); swap is allowed; pools and the shared `max_tasks` semaphore; run cap; the catalog drop-in with `OOMPolicy=continue` required for catalog concurrency. One unit is capped at 80 %, not the sum of several: `max_tasks` and the per-job limit stay the controls for concurrent jobs. | Catalog tasks without the drop-in keep today's single-slot behaviour. |
| T12 | D | Renewal and check load: 1 000 runners × slots, about 1.5 renewals per minute per run, each running `Machines.RequireInTx` (once per request since §2.3, single gate) under the binding row lock. | Batched check (one per runner, 10 s after the first 10 min), time-budgeted sweep, CH14 re-run (§11.3). | To be measured |
| T13 | R | A self-approval or root run cannot be traced afterwards. | `approval_kind` (DB-checked) and `script_author_approved` on the approval row, copied to publish audit. Audit fields `run_as`, `script_digest`, `effective_args_digest`; `root_first_starts`. Execution → revision → digest. | Root catalog entries leave the same trail (§4.3): `root_target_ids` in the approve and publish audit, `run_as: root` and `code_ref` (`catalog:<task>@<version>/<policy>@<version>`) on `machine_start` and `machine_local_report`, and `root_first_starts`. That trail is **advisory**: it rests on the runner's `tasks[].root` mark, which a compromised runner can omit, and a runner without `catalog_root/1` leaves none (listed as unreported to the approver). A changed executable under the same task version is traced only for a runner with `catalog_digest/1` (code_ref `#sha256:`); for one without it the machine's own catalog is the record of content. A Local run is decided by the report's `run_as` when the runner has `local_run_as/1`. |
| T14 | T/E | A revoked script version keeps running offline. | Window-limited (≤ 4 h start validity), `stop` at the next sync, plus the machine kill switch (local ticker, works offline). | Documented, as for every offline revocation |
| T17 | E | A local non-root process connects to the exec or launcher socket, or impersonates the helper or the runner. | Both sockets root-only (0700 directory, 0600 socket); exec peer must be uid 0 in the exact `cronhub-task-<uuid>.service` cgroup, launcher peer uid 0 in `webkit-runner.service`; `SO_PEERPIDFD` or a double read against PID reuse; one connection per attempt. | Local root is out of scope. |
| T18 | E | The runner manages units itself, or unit-management rights leak beyond CronHub. | systemd grants unit management to every uid 0 caller whatever its capabilities, so the control is reachability. The runner unit hides `/run/dbus` and all of `/run/systemd` except the journal sockets, at directory level so that `daemon-reexec` and a dbus restart do not undo it. This is shipped with R1 on every runner and tested by a unit-file test and lab P05B/P05R. The runner checks at start and every 30 s and exits (status 6) if it can connect. The launcher is the only CronHub bus client; it and the non-root task helpers hold `CAP_WAKE_ALARM` so the runner cannot read them (the script below a helper can be read, so non-root task units hide the bus too, T25), and it acts only on `cronhub-task-<uuid>` units for the authenticated runner. No polkit rule is shipped. Other root services keep the rights every root process already had. | T25 **After Phase 3 (sub-PR 3D, not yet released):** the runner is the user `webkit-runner` with no capability, so systemd refuses its unit-management calls by authorisation; the hiding and the self-check stay as defence in depth (runner-privilege.md section 5). |
| T26 | S | On kernels without `SO_PEERPIDFD` (before Linux 6.5) a PID is reused between the peer check and the use of the connection, so a foreign peer passes as the helper or the runner. Every supported host except Ubuntu 24.04 (6.8) is affected: RHEL, Rocky and Alma 8 (4.18) and 9 (5.14), Ubuntu 20.04 (5.4) and 22.04 (5.15), Debian 11 (5.10) and 12 (6.1). | The cgroup is read twice (exec socket: at accept and after the final status; launcher: at accept and after the request) and the peer must be uid 0 in exactly the expected unit; a peer in the unit must already be that unit's own process. The helper stays alive until the second read so that the check can succeed (§4.4 step 3). On 6.5 and later the pidfd path closes the window. | **Open below Linux 6.5.** The VM lab (V6, `docs/lab/vm-lab-2026-12-24.md`) reused a PID (launcher stalled) and the launcher accepted a foreign peer 16/16 (Ubuntu 20.04) and 11/11 (Rocky 8): the reused PID stayed inside the runner's cgroup, so the double read does not refuse it. Residual: a uid 0 process that is inside the expected cgroup at both reads. For the exec socket that is only the helper and its children; for the launcher it is the runner. Accepted for the pilot; a kernel with `SO_PEERPIDFD` (6.5 or later) closes it. **After Phase 3 (3D, not yet released):** the launcher side is effectively closed (the only process with the runner uid in the runner cgroup is the runner); the exec side stays open below Linux 6.5 (runner-privilege.md section 5). |
| T25 | E | A compromised or misbehaving runner reaches a unit-management plane around the hiding. | All of `/run/systemd` is hidden, which closes systemd's private socket and its uid 0 varlink planes too (`io.systemd.sysext` and `io.systemd.ManagedOOM` today, `io.systemd.Manager` on systemd ≥ 257), except those in the bound-back directories (residual b). The launcher and the non-root task helpers are never a capability subset of the runner and are non-dumpable. Non-root task units hide the bus exactly as the runner unit does (runner hardening 2026-12-24, §4.7), so a script process the runner can read no longer holds the bus in its view. PID 1 and full-capability root processes, root task units included, cannot be read through `/proc/<pid>/root` (lab: denied). The runner's seccomp filter forbids ptrace-class calls and `setfsuid`/`setfsgid`. The README tells operators not to run root services with an empty capability set that see the bus. | **Open, and wider than first written (design review 2026-12-24).** (a) The runner runs as uid 0 with `CAP_SETUID CAP_SETGID CAP_KILL`, which it needs for the catalog uid drop. The kernel checks access to `/proc/<pid>/root` with the caller's fsuid and fsgid, not only its uid, and those capabilities let the runner take any uid and gid. The "same uid" condition of §4.4 therefore holds for any target the runner chooses, and the readable set is every dumpable process whose permitted capabilities are a subset of the runner's, of **any** uid: on a typical host that is every ordinary non-root process (other services' workers, logged-in users' processes), plus root processes with a subset set (lab: ALLOWED for a root service with `CapabilityBoundingSet=` empty). Every such process whose mount view still contains `/run/dbus` reopens the host bus around the runner's own `InaccessiblePaths=/run/dbus`. Opening that path cannot be filtered by seccomp. The interim hardening removes CronHub's own non-root task units from that set and denies `setfsuid`/`setfsgid`, which removes the direct way to change the file-access identity only; with `CAP_SETUID` the runner can still switch its effective uid (for example to open a directory descriptor of the target's root and switch back), so the non-CronHub processes above stay reachable. Inside CronHub, a non-root process started by a root script in its root task unit (`runuser -u`, `setpriv`) is also still reachable and sees the bus (§4.4 layer 4). **Definitive fix:** the ADR [runner-privilege.md](runner-privilege.md) (accepted 2026-12-24) moves the catalog uid drop into launcher-started units, so the runner no longer holds `CAP_SETUID`/`CAP_SETGID`. (b) The bound-back directories keep their varlink sockets. In `/run/systemd/journal`, `io.systemd.journal` accepts `Synchronize`, `Rotate`, `FlushToVar` and `RelinquishVar` from uid 0. `RelinquishVar` moves logging to `/run` and is a log-integrity and anti-forensics risk; the others are nuisance or disk churn. In `/run/systemd/resolve`, `io.systemd.Resolve.Monitor` lets uid 0 watch the host's DNS queries. Future option: bind back only the `socket`, `stdout` and `dev-log` files of the journal (and the resolver's `stub-resolv.conf`) instead of the directories. The trade-off is that a file bind is detached when journald or resolved re-creates the file, as the private socket was, so logging or lookups would break until the runner restarts. That would need its own detection. (c) Other root-reachable control sockets outside `/run/dbus` and `/run/systemd` are not hidden, for example Docker (`/run/docker.sock`), Podman (`/run/podman/podman.sock`), containerd (`/run/containerd/containerd.sock`), libvirt (`/run/libvirt/libvirt-sock`) and snapd (`/run/snapd.socket`). On a machine with root or scripts enabled this adds nothing to T10. On a catalog-only machine it is the remaining path from a runner compromise to root. Options after the pilot: an allowlist for (c) (`TemporaryFileSystem=/run:ro` with `BindPaths=` for the journal, launcher and runtime sockets; untested); `PrivatePIDs=` for (a) (systemd ≥ 257, not on the supported hosts); and the runner without setuid capabilities above. A non-root runner must not hold `CAP_SETUID` either, because it could `setuid(0)` and be root again. **After Phase 3 (3D, not yet released):** residuals (a) and (b) are closed and no host secret is readable by the runner; (c) is closed unless the user is added to a socket's group, which the package never does and `setup --runner-user` refuses (runner-privilege.md section 5). |
| T20 | E | Launcher compromise (memory bug, malicious request). | Tiny code path, no network (`PrivateNetwork=yes`, `AF_UNIX` only), strict JSON schema ≤ 4 KiB, syscall filter, `ProtectSystem=strict`, installed only on opted-in machines. | A launcher compromise gives uid 0 with bus access, that is full control of the machine's units (root-equivalent). |
| T21 | E | Confused deputy: a compromised or buggy runner asks for root outside the opt-in, or for another unit. | The launcher re-checks `allow_root` (including `job_ids`), `deny-root`/`deny-scripts`, the account and the deadline from its own reading of `runner.json`, re-read per request; it resolves the UID/GID itself and the helper ignores any identity in the runner's spec. `kind` and `job_id` are runner-asserted, so the `deny-scripts` and `job_ids` checks stop runner bugs, not a compromised runner; unit names come only from a parsed UUID with the fixed prefix; no free-text property. | A compromised runner may start root units **within** the opt-in (T10). With `catalog_exec: "launcher"` a `launcher/2` catalog unit is pinned: the launcher and the helper take the entry's identity, executable, arguments, directory and environment from `runner.json`, so the runner can run configured entries only, as configured, at times it chooses (runner-privilege.md §3.4). `launcher/1` `kind: "catalog"` (root entries on in-process machines) still lets the runner name the executable; the launcher refuses it on a machine in the launcher model. |
| T22 | T | Request injection into unit properties. | Properties are never taken from the request; the only request fields are a UUID, an account name looked up in local config, an integer range and an op enum. `launcher/2` adds the catalog key: four names of the config's ID shape (never starting with `-`), looked up in the launcher's own `runner.json` and passed to the helper as separate `ExecStart=` arguments, never as properties. | — |
| T23 | S | A root process moves itself into `webkit-runner.service`'s cgroup to pass the peer check. | Writing to another unit's `cgroup.procs` needs write access to cgroupfs, which `ProtectControlGroups=yes` removes for the runner, the launcher and every task unit, root units included (§4.4 step 2); the README recommends it for other services. | An unsandboxed root process can do it, but it could already call the bus itself, so it gains nothing. |
| T19 | D | A hung job under the 6 h default holds its slot and skips its own ticks. | Editor copy recommends a lower `max_run_seconds` for short jobs; `skipped_overlap` and `timed_out` are visible; cancel releases it. | Up to 6 h of skipped ticks per (job, runner) with the default (D9). |
| T24 | S/D | A runner credential sends another runner's ids to lock that runner's binding (stalling its claims and renewals), to probe which bindings exist, or to have a refused script fetch logged in the other runner's name. | The binding lookup is keyed by the caller's runner id (the `machine` actor), so a foreign or unknown runner, scope or environment is the same 404 without any lock or work; `Machines.RequireInTx` stays the single final gate (§2.3). | — |
| T15 | E | `owner` (or a custom role with approve + publish) granted broadly, so many people can publish alone. | IAM binding changes are audited by core. The CronHub settings page shows "N people can approve and publish alone here". | Organizational |
| T16 | D | A queued or parallel policy amplifies a misbehaving job. | Pending ≤ 1, parallel ≤ 8, an unknown run blocks everything, retry is 0. | — |

## 11. Tests and acceptance

### 11.1 New rows for the acceptance matrix ([cronhub-acceptance.md](../plans/cronhub-acceptance.md) style)

| Scope | Scenario | Pass condition and evidence |
|---|---|---|
| Long runs | A 3 h fake task (fake clock), Central and Local. The credential renews at hour 2. A runner restart at hour 1. Publish and pause during the run. | It finishes `succeeded` when undisturbed. The renewal keeps it alive. A re-enrollment kills it (`unknown`). A restart gives `unknown` within 2 min with no second start. A runner SIGKILL with auto-restart stops the transient unit (socket EOF, and the startup sweep before the first claim). Publish and pause drain. Cancel and archive kill. The lease never goes beyond claim + `max_run_seconds` + 120 s. |
| Overlap | The same fixture under skip, queue and parallel(3), with ticks every minute and 5-minute runs, plus Manual requests and a fan-out of 3 with one slow machine. | Ledger counts match the table in §3.2 exactly. 0 duplicates per `(job, scheduled_for_utc)` and per idempotency key. At most 1 pending. Never more than N running. Nothing starts after an unknown run. Siblings are independent. Local pending is dropped at stop and expiry and reported `missed`. |
| Slots | A runner with 2 slots and a 3 h job plus a 1-minute job. | The short job keeps its schedule while the long one runs. An unknown run holds exactly one slot. |
| Root | A machine without `allow_root`, with it for another scope, with it and `job_ids`, and with `deny-root` present. A forged profile. | Only the allowed combination starts, as UID 0 in a transient unit. Every other combination gets `policy_denied`, with a start counter of 0. The kill switch stops a running root task (`failed`, `reason: kill_switch`) on Central and Local, offline too, and a `deny-root` with odd owner or mode still counts. `root_new_digest` (critical, notified) opens for new code, new arguments and for known code switched to root, and not for a repeat. A process in the runner unit cannot connect to the system bus or `/run/systemd/private`: directly, through `/proc/1/root`, `/proc/<launcher pid>/root` or `/proc/<helper pid>/root` (also while those start), or after `systemctl daemon-reexec` or `systemctl restart dbus`. Root starts go through the launcher, which refuses root without `allow_root` or with `deny-root` even when the runner asks. |
| Launcher | Launcher absent, stopped, version-mismatched; a startup sweep that fails; malformed, oversized and out-of-range requests; a request from another root process; a launcher restart during a 3 h run. An OOM kill, a SIGKILLed helper and a `RuntimeMaxSec` timeout on systemd 239 and ≥ 243. An account path under `/tmp`. An override that removes the bus line from the runner unit. | Absent or failing: no script or root claims, Local script ticks `policy_denied` (`launcher_unavailable`), `runner_launcher_unavailable` open, catalog work unaffected. Bad requests and foreign peers refused and logged. A launcher restart leaves running tasks untouched; kill still works through the exec socket. A runner spec carrying a foreign `uid`/`gid` still runs as the launcher-resolved account; `kind: "script"` under `deny-scripts` and a `job_id` outside `allow_root.job_ids` are refused; removing `allow_root` takes effect on the next start without a launcher restart; an old runner with `v: 1` keeps stop/status after a package upgrade. OOM reports `killed` on every version (`OOMPolicy=continue` where it exists). A helper killed without a report gives `killed`/`timed_out` from the failed unit's `Result`, and the unit is reset afterwards. A `/tmp` or `/var/tmp` account path is refused at config load and by the launcher. With the bus lines removed, the runner's self-check connects, logs the cause and exits with status 6 at start, and within 30 s if a path reappears later. The launcher runs with `CapabilityBoundingSet=CAP_WAKE_ALARM` and is not dumpable. |
| Self-approval | An owner approves and publishes their own revision. An editor tries to approve their own. Approve is revoked between draft and approve. A super admin. A token. The script-author case. A single-owner workspace. | Allowed with `self` / 403 / 403 with nothing written / allowed / 403 / allowed with `script_author_approved`. The single owner can publish alone. `self_action_forbidden` is never returned. The audit action is `cronhub.self_approve`. **No incident and no notification** is produced by any self-approval. The DB CHECK refuses a wrong label. |
| Managed scripts | Create, version, diff, approve and run. A tampered cache. A transit mismatch. Fetch of another job's script. A revoked version during a run. A secret in the content (blocking and warning tiers). A Manual parameter out of contract, and a root string parameter outside the safe set. An old runner as target. A viewer opening a version. A revision with a half-NULL script reference. | A digest mismatch is never executed (`policy_denied`). Cross-job fetch is 404. Revoke kills Central and stops Local at the next sync. 422 codes as in §7. An old runner is refused at revision write. The viewer gets metadata without `content`, and 403 on diff. The half-NULL row is refused by the DB. Nothing is written to disk outside the cache. |
| Drain and upgrade *(the `attempt.json` and non-empty `attempts/` parts are superseded 2026-12-28)* | `drain --wait` with a 3 h run in flight; package upgrade during a run; restart with `attempt.json` from 0.5; downgrade attempt with a non-empty `attempts/`. | No new start during drain (`skipped_overlap`, `reason: draining`). The run finishes and reports. Post-install does not restart while runs are in flight. The old `attempt.json` is moved into `attempts/` and resolved. The runbook blocks the downgrade. |
| Rolling upgrade *(the 0.5 runner and 0.5 rollback cases are superseded 2026-12-28)* | Server 0.6 with 0.5 runners, then mixed runners, then a rollback of the app on the 00018–00023 schema with and without a script revision. | Catalog jobs are unaffected in every combination. Long, script and root revisions target only capable runners (`long_run/1`, `managed_script/1`, `run_as/1`). App rollback works with no script revision; with one, the runbook query blocks it and the procedure is roll forward (§6.8). |

### 11.2 Unit and DB tests per PR

PostgreSQL tests use the existing `testdb` harness with two connection pools: concurrent claims for slots, the queue
predecessor race, concurrent self-approval and revocation, and the digest CHECK. Runner tests use the fake clock and the
fake systemd bus. Lab-only items are the list at the end of §4.4. They are listed as **unverified in CI** in every PR report.

### 11.3 CH14 re-run implications

The CH14 numbers measured on `feat/cronhub-ch14-load` remain valid for 0.5.0 only. After PRs B2–B4 the load run must add
a **long-run profile**:

- 1 000 fake runners, 2 slots each
- 30 % of slots busy with 3 h runs
- 1.5 renewals per minute per busy slot, about 900 renewals/min
- one batched check per runner every 10 s once its runs are older than 10 min (about 6 000/min instead of about
  30 000/min with per-attempt 2 s polls)
- queue and parallel jobs mixed in

Measure:

- admin UI p95 with this background (same thresholds as plan §5)
- DB growth of `attempt_lease_renewals` with and without the sweep
- the time of the incident pass with `root_new_digest`
- the time per pass of the renewal sweep against its 2 s budget, and contention on the `runner_bindings` row lock
- claim latency with the slot predicate

Pass criteria are unchanged: 0 duplicates, 0 wrong targets, 0 out-of-scope operations.

## 12. Implementation breakdown

**S** = Sonnet implements, **A** = Opus reviews (and writes where marked). Order respects dependencies. Each PR ships
its own migration (where any), its OpenAPI `x-changelog` lines and its tests. Every PR starts after CH14 has merged.

| PR | Model | After | Scope |
|---|---|---|---|
| B1 | S, A review | CH14 | Migrations **00018** (scripts, versions, revocations) and **00019** (revision columns with `MATCH FULL` FK, `approval_kind`, `script_author_approved`, drop of `job_approvals_check` (the auto-name of the 00006 column CHECK), execution argument digests, `root_first_starts`, runner profile, settings `max_run_cap_seconds` default 21 600). Rollback runbook query. No Go types for the new fields: governance types come with B4/B5 and ledger types with B2/B6, where behaviour uses them. |
| B2 | S, **A writes the lease part** | B1 | Long runs: `MaxAttemptCeiling`, per-revision ceiling + grace, `ceiling_remaining_seconds`, generation lineage (§2.3), drain semantics (§2.4), renewal sweep with time budget + **00020** index. Long revisions accepted only for `long_run/1` targets. |
| R1 | S, A review | B2 | Runner: pools and `max_tasks` (§3.4), `attempts/` with migration of `attempt.json`, non-blocking loop, `held_attempt_ids`, batched check, ceiling handling, asynchronous drain and `drain --wait`, package post-install rule, `LockOSThread`, catalog drop-in check, capabilities `slots/1` and `long_run/1`. Server: slot predicate, claim replay, batched check route. **Status: implemented on `feat/cronhub-scripts-r1` (2026-12-24), awaiting review and merge; notes and deferred items in §2.7.** |
| B3 | S, A review | R1 | Overlap policy Central and Manual: `not_after` (**00022**), indexes (**00023**, no-transaction, `CONCURRENTLY`), `dispatchOne`, claim, reconcile. **Status: implemented on `feat/cronhub-scripts-b3` (2026-12-24), awaiting review and merge; notes in §3.5.** |
| R2 | S, A review | B3 | Overlap policy Local: `Runs`/`Pending` state, sibling horizon formula, stop/expiry handling. **Status: implemented on `feat/cronhub-scripts-r2` (2026-12-24), awaiting review; notes in §3.6.** |
| B4 | S, A review | B1 | Self-approval: remove the author check and `ErrSelfApproval`, `approval_kind`/`script_author_approved`, deprecate `self_action_forbidden`, audit action `cronhub.self_approve`. No incident, no manifest change. |
| B5 | S, A review | B1 | Scripts authoring API under `cronhub:write`, content/diff permission split, two-tier secret guard, diff, keyset lists, OpenAPI |
| B6 | S, **A writes the fetch authz** | B5, R1 | Machine fetch route, claim and grant script fields, Local digest extension, revoke, `effective_args_digest` and `root_first_starts` writes, `root_new_digest` (critical, notified). Migrations **00024** (incident kind) and **00025** (index). **Status: implemented on `feat/cronhub-scripts-b6` (2026-12-24), awaiting review; notes and the R3 wire contract in §6.9.** |
| R3 | **A writes, S tests** | B6 | Runner: `execution` config (account paths under `/tmp` and `/var/tmp` refused), accounts/run_as, interpreter allowlist, cache, memfd, env sanitising, kill-switch files on the local ticker, `reason` field, head+tail capture. **Status: implemented with R4 on `feat/cronhub-scripts-r3r4` (2026-12-24), awaiting review; notes in §4.6.** |
| R4 | **A writes, S tests** | R3 | `cronhub-task-launcher` (socket + service units, `launcher/1` schema, peer check, own config validation, journal log), `task-exec` helper + exec socket with kill message (§4.4), runner-death handling (socket EOF, startup sweep through the launcher), launcher-unavailable gating + `runner_launcher_unavailable` incident, `setup` packaging. Launcher with `CapabilityBoundingSet=CAP_WAKE_ALARM`, non-root task units with `CAP_WAKE_ALARM` added, and `PR_SET_DUMPABLE 0` in both launcher and helper. Version-aware properties: `Type=exec`/`simple`, `OOMPolicy=continue` on ≥ 243, `CollectMode=inactive` plus `ResetFailedUnit`. Status from failed units. Bus-denial lab tests (connect failure on every route, also while targets start, after `daemon-reexec` and after a dbus restart) instead of `AccessDenied` tests; the unit-file test and the self-check ship with the hardening. Remaining lab proofs of §4.4 on VMs (v1/hybrid, SELinux) and report, README. **Status: implemented on `feat/cronhub-scripts-r3r4` (2026-12-24); container lab with the real binaries done, VM proofs open (§4.6).** |
| F1 | S, A review | B5, B4 | UI: scripts tab, editor/diff (write/approve only), revision editor fields, approve dialog notices, Manual typed inputs, badges, publish-dialog copy (drain, Local ~12 h, publish clears pause) |
| M1 | S | B5 | MCP `list_scripts`, `get_revision_summary`. B4 deliberately adds no MCP tool: a new `mcp_tools` manifest entry changes the capability approval hash and would put CronHub in `pending_approval`, so the summary (fields: task kind, script digest, `run_as`, `approval_kind`, `script_author_approved`, overlap policy) ships here with the other manifest change. |
| L1 | S + A review | all | CH14 long-run profile re-run, acceptance rows of §11.1, lab proofs of §4.4, independent security review of B4/B6/R1/R3/R4 (a reviewer who is not the author, plan §4) |

The runner-unit hiding of §4.4 is not part of R3 or R4. That covers `InaccessiblePaths=/run/dbus`,
`TemporaryFileSystem=/run/systemd:ro` with the journal bound back, the ptrace-class `SystemCallFilter=`, the periodic
self-check (exit status 7 at start, 6 later) and their tests. They ship first as a hardening change to R1 (branch
`sec/cronhub-runner-dbus-deny`), because the root R1 runner can manage units today.

Migration numbers follow merge order. 00017 belongs to F7 (`00017_incident_state.sql`, incremental incidents), which merges first: B1 00018–00019, B2 00020, B5 00021, B3 00022–00023. The critical path is B1 → B2 → R1 → B6 → R3 → R4. B4 and B5 can run in parallel with B2 and R1. At most three agents
work at once (plan §4).

## 13. Open questions for the owner

None. The last one (hosts without polkit) is decided by D9 and D10: no polkit is used at all.

## 14. Review resolution (independent review of 9211110..18ae26f)

| Finding | Resolution |
|---|---|
| P0-1 root launch | §4.4: transient unit + `task-exec` helper; memfd and output pipe over a root-only socket with peer-cgroup check; exit status over the socket, `ExecMainStatus` fallback, `CollectMode`; `RuntimeMaxSec`; systemd ≥ 239; polkit rule shipped only with scripts/root; `AccessDenied` test; lab-only list |
| P1-1 FK bypass | `MATCH FULL` plus both-non-null CHECK (§6.1) |
| P1-2 GRANT forbidden | Immutability rewritten: CHECK + NO ACTION FK for referenced versions, Go + audit otherwise (§6.1) |
| P1-3 Local regression | Pools `central_slots` 1 / `local_slots` 8 + shared `max_tasks`; only Central counted at the center (§3.4) |
| P1-4 numbering | B1 00018–00019, B2 00020, B5 00021, B3 00022–00023 (§12) |
| P1-5 two-table index | `attempts(target_id) WHERE finished_at IS NULL`; the planned `targets(job_id, runner_id)` was measured and dropped before release; denormalization rejected (§3.3) |
| P1-6 drain | Asynchronous drain, `drain --wait`, post-install rule, state migration, downgrade only when drained (§2.2) |
| P1-7 shared cgroup | Transient units for every script and root task; catalog concurrency needs the drop-in with `OOMPolicy=continue` (§3.4, §4.4) |
| P1-8 owner decisions | D5–D8 in §0 and applied throughout |
| P2-1 digest keying | `(digest, run_as, arguments_digest)`, critical + notification (§4.3) |
| P2-2 two deadlines | `ceiling_remaining_seconds`; kill at the earlier deadline (§2.1) |
| P2-3 claim replay | `held_attempt_ids`, one claim per request, binding row lock (§3.4) |
| P2-4 drain completeness | Queued attempts stay strict; catalog/policy change listed as revoke; publish clears pause (§2.4) |
| P2-5 kill switch | `failed` + `reason: kill_switch`, local ticker, fail closed (§4.5) |
| P2-6 load | Batched check, 10 s after 10 min, time-budgeted sweep, row-lock note (§3.4, §2.5, §11.3) |
| P2-7 root strings | Pattern ∩ fixed safe charset (§6.3) |
| P2-8 rollback | No app rollback after the first script revision; roll forward; runbook query (§6.8) |
| P2-9 PR ordering | `long_run/1` gate; drain moved into R1 (§2.1, §12) |
| P2-10 machine cap | 21 600 default (D6) |
| P2-11 Pdeathsig | `LockOSThread` for the in-unit path; units for the rest (§4.4) |
| Nits | NOT NULL `max_parallel` (no `coalesce`); exact constraint name + test; no `x-permissions` change; unit name/properties from UUID and machine config only; head+tail capture; two-tier secret guard; Local ~12 h UI copy |

### Re-review of d13f62e

| Finding | Resolution |
|---|---|
| Owner: polkit / Q1 | *(Superseded by D10, see the next table.)* D9: scripts and root only where the rule is tied to the runner process; no `CAP_SYS_ADMIN` fallback; Q1 removed (§0, §4.4, §13) |
| Owner: 6 h revision default | New revisions default to 21 600; hung-job consequence in editor copy and T19 (§2.1, §10) |
| P1-A polkit scoping | *(Superseded by D10, see the next table.)* Rule gated by `polkit.spawn` of `polkit-check` (runner cgroup and executable), unit/verb checks where passed, self-probe gating, lab test with another root service (§4.4, T18) |
| P1-B runner crash | Helper kills on socket EOF; startup sweep stops `cronhub-task-*` before any claim or tick; `RuntimeMaxSec`; lab and §11.1 rows (§4.4, §2.2) |
| P2-A drop-in coupling | Drop-in only for catalog parallel or long; `long_run/1` independent; `OOMPolicy` checked on systemd ≥ 243 only (§3.4) |
| P2-B writable paths | Account `working_directory` + `read_write_paths` as `ReadWritePaths=`; `limits` in the §4.1 example |
| P2-C socket hygiene | `SOCK_CLOEXEC`, one request + one status per connection, `SO_PEERPIDFD` where available (§4.4) |
| P2-D effective args | `effective_args_digest` on executions + `root_first_starts` table, both in 00019 (B1); Local delay noted in T1 (§4.3, §6.1) |
| P2-E lab matrix | cgroup v1/hybrid enforcement and systemd 239 transient properties added (§4.4) |
| Nits | MCP lists `script_author_approved`; `held_attempt_ids` bounded and validated; drain runbook (exit 0, `systemctl start`, Local ticks missed); `NoNewPrivileges` line for root units |

### Re-review of bd9d262

| Finding | Resolution |
|---|---|
| P1-C polkit unusable on the fleet | Polkit design removed; D10 dedicated `cronhub-task-launcher` with caller check, `launcher/1` schema, own config validation, opt-in packaging, supported-host table for every target OS (§0, §4.4) |
| Threat rows | T17 extended, T18 rewritten, T20 launcher compromise, T21 confused deputy, T22 request injection, T23 cgroup-move hole with `ProtectControlGroups` (§10) |
| Crash and restart | Startup sweep through launcher `list` + `stop`; launcher down → no script/root claims or Local script ticks, catalog proceeds, log + `runner_launcher_unavailable` (§4.4) |
| Packaging, upgrade, drain | `setup` installs the launcher only with the opt-in; one package, version on every request; launcher restart needs no drain, runner upgrade still drains (§4.4) |
| Lab proofs | *(The `AccessDenied` part is superseded by revision 4, see the last table.)* Launcher on 239 and v1/hybrid; `AccessDenied` for the runner and unchanged for other root services; peer and request refusals; launcher-down behaviour (§4.4) |
| P2 kill independent of the bus | `kill` message on the exec socket is primary; launcher `stop` after 10 s is the backup; protocol allows one kill message (§4.4 steps 3 and 7, §4.5) |
| P2 sweep failure | Same gating as launcher unavailable until a 30 s retry succeeds; catalog proceeds (§4.4 "Runner death") |
| P2 polkit.spawn text | Removed |
| Nit default | New revisions default to `min(21 600, max_run_cap_seconds)` (§0 D9, §2.1) |
| Nit PID race | Launcher peer check via `SO_PEERPIDFD` or a double read; race limited to a root process inside the runner's cgroup (§4.4) |

### Re-review of 595ee02

| Finding | Resolution |
|---|---|
| P2 start fields | `launcher/1` start carries `kind` and `job_id`; the launcher checks `deny-scripts`/`managed_scripts` and `allow_root.job_ids` itself; T21 states they are runner-asserted (§4.4, §10) |
| P2 identity | Launcher resolves UID/GID and passes them as `ExecStart=` arguments; helper drops only to those and ignores identity in the runner's spec; peer check stays uid 0 before the drop; §11.1 Launcher row (§4.4 steps 2–5) |
| P2 `v` meaning | `v` is the schema version; package upgrades keep `v: 1`, and a schema bump keeps the old value accepted for one release so a draining runner keeps stop/status (§4.4) |
| P2 cgroup parsing | `0::` line on v2/hybrid, `name=systemd` line on v1; exact match, missing line refused; v1 lab row extended (§4.4) |
| Nit config freshness | Launcher re-reads `runner.json` and `deny-*` per request, no cache; removing `allow_root` needs no restart (§4.4) |
| Nit root `ProtectControlGroups` | Applies to root units too; T23 and the root profile say so (§4.4 step 2, §10) |

### Container lab of 2026-12-24 (PR #21) and bus denial

| Finding | Resolution |
|---|---|
| D10 premise false: the bus authorises by uid 0, not `CAP_SYS_ADMIN` | D10 rationale rewritten. Runner unit ships `InaccessiblePaths=/run/dbus /run/systemd/private` now (R1 hardening; *superseded by the directory-level hiding of the next table*). Runner self-check. Launcher is the only bus client (§0, §4.4) |
| `AccessDenied` test would fail | R4 tests are a unit-file test, connect failure on every route, and the self-check (§4.4, §11.1, §12) |
| Launcher capability | *(Superseded by the next table: `CAP_WAKE_ALARM`.)* Empty `CapabilityBoundingSet=` (P14); non-dumpable, because an empty set would reopen the bus to the runner through `/proc/<pid>/root` (measured); helper non-dumpable too (§4.4) |
| Denylist residual | New T25: subset-capability root processes, other `/run` sockets; future allowlist, `PrivatePIDs=` or non-root runner (§10) |
| `BindsTo=` stopped tasks during auto-restart | Reworded to "not relied on"; EOF kill, sweep and `RuntimeMaxSec` stay (§4.4) |
| OOM status lost on 245 to 255 | `OOMPolicy=continue` on ≥ 243 (§4.4 step 2, T11) |
| `CollectMode=inactive-or-failed` loses `ExecMainStatus` | `CollectMode=inactive`, status read from the failed unit, then `ResetFailedUnit` (§4.4 step 7) |
| `ReadWritePaths` under `/tmp` with `PrivateTmp` | Refused at config load and by the launcher (§4.1) |
| `Type=exec` needs ≥ 240 | `Type=simple` on 239; the helper-connect timeout detects a failed start (§4.4 step 2) |
| v1/hybrid not reproducible in containers | Supported-host table and lab list mark VM proofs as remaining, plus SELinux enforcing; Debian 11 best effort (§4.4) |

### Review of cd9d737 (bus denial)

| Finding | Resolution |
|---|---|
| P0-1 file mask detached by `daemon-reexec` | `InaccessiblePaths=/run/dbus` + `TemporaryFileSystem=/run/systemd:ro` + `BindReadOnlyPaths=` journal (userdb, resolve optional). Lab: closed at start, after `daemon-reexec` and after `systemctl restart dbus`; the cd9d737 control reopens. Periodic self-check (30 s, exit 6) with tests. Unit test asserts the directives and rejects `-` prefixes and resetting empty assignments (§4.4) |
| P1-1 exec-to-`prctl` race | Launcher and non-root task units hold `CAP_WAKE_ALARM` so they are never a capability subset of the runner; `PR_SET_DUMPABLE 0` stays as second layer; runner `SystemCallFilter=~ptrace process_vm_readv process_vm_writev pidfd_getfd` with `SystemCallErrorNumber=EPERM`. Lab race test probes during a 6 s dumpable window (§4.4, R4) |
| P2-1 other planes | T25 lists systemd varlink planes (closed by the directory mount) and Docker, Podman, containerd, libvirt and snapd sockets (open) |
| P2-2 NSS wording | "files, DNS, resolved, userdb; a bus-backed NSS module returns UNAVAIL"; DNS tested in the lab (§4.4, README) |
| P2-3/P2-4 README upgrade | `test -d /run/dbus` before installing; a grep pre-check for bus clients and wrappers, with its limits; a `systemd-run` dry run (lab P18) |
| Nits | Lab note marks the `CAP_SYS_ADMIN` sentence historical; supported-host note on `ProtectKernelLogs=` on 239 |

### Internal design review of the runner sandbox (2026-12-24)

| Finding | Resolution |
|---|---|
| T25 wider than written: `CAP_SETUID`/`CAP_SETGID` and the fsuid-based `/proc/<pid>/root` check make every dumpable subset-capability process of any uid a way to the bus | T25 rewritten (§10). Interim: non-root task units hide the bus like the runner unit (unit tests compare the transient properties with `webkit-runner.service` word for word, and assert root units do not get them); runner denies `setfsuid`/`setfsgid` (unit-file test). Definitive fix: ADR [runner-privilege.md](runner-privilege.md), accepted 2026-12-24 (§4.7) |
| L1 helper signalled by its own task | Documented: only `failed` or `unknown`, never a forged success (§4.7) |
| L2 account validation | Root-equivalent groups refused, log-reading supplementary groups warned; writable paths over root-owned trees, state, interpreters and root paths refused; a root working directory writable by non-root refused (§4.1, unit tests) |
| L3 launcher unit | `PrivateDevices=`, `ProtectKernelLogs=`, `ProtectHostname=`, `SystemCallArchitectures=native`; `ProtectClock=`, `ProtectProc=`, `ProcSubset=` left out with reasons (§4.4) |
| L4 OOM policy | `OOMPolicy=continue` in `webkit-runner.service`; the drop-in no longer repeats it (§3.4) |
| M1 same-account isolation, I2 deny-root | Documented as limits; one account per trust domain (§4.7) |
| Opus review of 24bb9ca: one host-check failure stopped everything | Host checks split from validation. At runner start they disable only the account, catalog entry or root scripts concerned (not advertised, refused before start with a `config_refused` log line); the launcher checks only the requested account or root directory per start request (`config_refused`); `drain`, `enroll` and `setup` never run them. The reason value is runner-only until the server accepts it (§4.1) |
| Root directory link gap | The path is resolved one component at a time and every directory entered, including each link's holder, is checked; re-checked before each root catalog start (§4.1, unit tests with chained links) |
| Low-risk groups and paths | `staff` and `admin` refused only where they give root on the host; `/run/<app>` a warning; writable paths checked where they resolve (§4.1) |
| Children of root task units | Documented as a T25 residual (§4.4 layer 4) |

### Re-review of 3b69f3c

| Finding | Resolution |
|---|---|
| Journal and resolver varlink sockets stay reachable | T25 residual (b): `io.systemd.journal` (`RelinquishVar` and others, uid 0) and `io.systemd.Resolve.Monitor`; future option to bind only the journal's `socket`/`stdout`/`dev-log` files, with its detach trade-off. Unit comment, README and §4.4 no longer say "only the journal sockets" |
| Restart loop on a start-time detection | Start-time detection exits 7 (in `RestartPreventExitStatus=3 7`, not restarted); periodic detection exits 6 (restarted). Unit test ties both to the unit; README and §4.4 updated |
