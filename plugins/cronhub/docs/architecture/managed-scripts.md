# ADR: Long runs, overlap policy, root execution, admin self-approval and managed scripts

**Status:** Proposed (2026-12-23), design and security review; owner decisions D1–D5 below are binding · **Base:**
CronHub `e4513b6` (plugin 0.5.0, migrations 00001–00016), Webkit pin `725e3a87eda6` in `go.mod`, Webkit standard
`origin/master@1bef858` (AGENTS.md, docs/ai/RULES.md) · **Plan:** [plugin-cronhub.md](../plans/plugin-cronhub.md),
[cronhub-acceptance.md](../plans/cronhub-acceptance.md) · **Extends or supersedes:** [CH00](CH00.md) §2 (catalog only, no
remote script, concurrency `forbid` only, "no self-approval even for super admin"), [CH05](CH05.md) §4 (no self-approval),
[CH13](CH13.md), [local-mode.md](local-mode.md) §2.2, §2.5, §4 Q5 and Q7, [CH12-incidents.md](CH12-incidents.md) §1.
**Scope:** documentation only. No code, migration or OpenAPI change lands with this ADR; §12 splits the work into PRs,
to start after CH14.

The CH14 load work runs in parallel on `feat/cronhub-ch14-load`. Nothing here changes what that branch measures.
§11.3 lists what must be measured again once this ADR is built.

## 0. Owner decisions (binding, 2026-12-23)

| # | Decision | Earlier rule it replaces |
|---|---|---|
| D1 | Tasks may run 2–3 h. Raise the per-run maximum to a **6 h cap**, with a per-job value inside the cap. | `ledger.MaxAttemptDuration = 1h`, runner `maxTaskTimeout = 1h`, local-mode Q5 |
| D2 | Overlap policy per job: **skip** (default, today's behaviour), **queue** (at most 1 pending run, started when the previous one finishes), **parallel** (at most N). | CH00 §2 and plan line 48 ("`allow` not enabled for the pilot"); local-mode Q7 |
| D3 | Root execution is allowed **only when the machine opts in beforehand** in its local `runner.json`. There is no extra approval step for root: the normal revision flow applies. | runner `task.validate`: "UID and GID must identify a non-root task account" |
| D4 | Every revision needs an approver who is **not its author, except an admin**. An admin may approve and then publish their own revision without a second person. This covers every revision, including managed scripts and root jobs. | CH05 §4 and CH00 §2 ("no self-approval, even for a super admin"); `job_approvals.decided_by <> revision_author` |
| D5 | Scripts are stored, versioned, diffed and approved **in CronHub** and delivered to runners. Operators no longer place them on machines by hand. | CH00 §2 and plan line 11 ("only a versioned local catalog, no free remote script"); local-mode §2.2 ("never receives a script") |

D3 and D4 together bring back the risk that CH00 and CH05 were written to close. The threat model (§10) states this
plainly: **one admin account with an elevated session can publish a root script, alone, to every machine that opted
in to root in that scope.** The mitigations in this ADR keep the owner's decisions. They make that action visible and
limited to opted-in machines, and the machine owner can switch it off. They do not prevent it.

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
   40 s, so a 6 h run writes about 540 rows. The table has no retention today (§2.5).
6. **Fan-out Local siblings become `missed` at `tick + offline_ttl_seconds`** (local-mode §2.5, known limitation). With
   3 h runs and a 1 h TTL, a healthy sibling would be refused routinely (§3.3).
7. **The approval table forbids self-approval at the schema level.** `job_approvals.decided_by` has
   `CHECK (decided_by <> revision_author)`. The Go transition also refuses with `ErrSelfApproval`, answered as `409
   self_action_forbidden`. D4 needs a new migration and a new permission (§5).
8. **The Webkit permission model has no scope "admin" role.** The default roles are `super_admin`, `owner`, `auditor`,
   `editor` and `viewer` (`go/module/module.go`). `Permission.DefaultRoles` may name a module-defined role, and **"super
   admin always has all" permissions**. §5.1 uses both facts.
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
| Per-run maximum | 1 h constant | New revision field `max_run_seconds`, 60–21 600. Default 3 600, so existing revisions keep the 1 h behaviour. |
| Platform cap | 1 h | `ledger.MaxAttemptCeiling = 6h` (constant). The workspace setting `max_run_cap_seconds` (default 3 600, at most 21 600, `cronhub:manage`) limits what a revision may ask for, the same pattern as `offline_max_seconds`. |
| Lease lifetime ceiling | claim + 1 h | claim + `max_run_seconds` + 120 s. The 120 s grace covers the runner's own timeout kill (SIGKILL to the group plus `WaitDelay`) and its result report. Without it the lease would end on the very second the local timer fires, and the result would arrive as `unknown`. |
| Machine cap | catalog `timeout_seconds` ≤ 3 600 | New `runner.json` field `execution.max_run_seconds` (default 3 600, at most 21 600). Catalog `timeout_seconds` ≤ 21 600. The runner enforces `min(revision, catalog or script, machine cap)` and advertises its cap in the heartbeat profile (§4.2). A revision whose `max_run_seconds` exceeds a target's advertised cap is refused with `422 /max_run_seconds`, the same mechanism as `local_schedule/1`. |

The approver sees `max_run_seconds`, and it is immutable in the revision. `lease_limit_reached` keeps its meaning: the
run used up its own maximum.

The total lease lifetime **does** rise with the run, up to 6 h 2 min. A cap shorter than the run would kill the run at
the cap (`lease_limit_reached` leads to SIGKILL), which defeats D1. Safety still comes from the short term, not from the
ceiling. A dead runner loses its lease within 2 minutes, and the next `reconcileAttempts` pass records `unknown`.

### 2.2 Interaction matrix

| Situation | Behaviour (new) | Why it stays safe |
|---|---|---|
| Runner process crash or restart mid-run (Central) | `KillMode=control-group` kills the task (§4.4 keeps root tasks bound to the runner). The lease runs out within ≤ 2 min and the attempt becomes `unknown`. On restart the runner reports `unknown` from its attempt record. | No resurrection; same as today. A 3 h run lost at 2 h 50 min is `unknown`, not `failed`. The operator reconciles (CH12 `attempt_unknown`, critical). |
| Runner upgrade | New `webkit-runner drain` (§12, PR R3). It stops claiming and starting work, waits for in-flight runs up to their deadlines, then exits 0. The unit gets `ExecReload` for it. | Without drain, every upgrade turns in-flight long runs into `unknown`. The runbook requires a drain before an upgrade. |
| Network loss mid-run (Central) | Renewals fail. The runner retries inside the lease and kills the task when the lease runs out (existing rule). | The center never thinks a run holds a lease it cannot renew. Long Central jobs on flaky links should be Local (§2.2 last row). |
| Local run longer than `offline_ttl_seconds` | Expiry stops new starts and never kills a running process (local-mode §2.3). The run finishes and its report is spooled. | Unchanged rule. Offline TTL (5 min–4 h) limits when a run may **start**, never how long it may last. |
| Local report of a long run arriving late | Accepted when its tick lies in an assignment interval of that runner, whatever the arrival time (unchanged). | — |
| Local fan-out sibling horizon | `tick + offline_ttl_seconds + queue_wait + max_run_seconds + 300 s`, where `queue_wait = max_run_seconds` under `queue` and 0 otherwise (§3.3). Replaces `tick + offline_ttl_seconds` in `reconcileAttempts`. | A sibling can still hold valid unreported work until then. Before that horizon it cannot be declared missed. |
| Handover (Local→Central/new revision) during a long run | Unchanged two-phase rule. The runner stops starting ticks at once, waits for the in-flight run, then acknowledges `stopped`. **A handover can now take up to 6 h**, plus up to 6 h for a run started from the queue before the stop arrived. Under `queue`, the pending tick is reported `missed` at stop and never started (§3.3). | The single-owner rule holds. The cost is a longer release, and the owners view (`GET /jobs/{id}/owners`, state `releasing`) gains `running_until` (start + `max_run_seconds`) so operators see the worst case. |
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

### 2.4 Pause and revision change during a run (fixes finding 3)

**Decision: drain, do not kill.** A running attempt stays authorized after a pause or after the publication of another
revision. It is also authorized when the runner binding changes to another catalog, as long as the attempt's own task
was trusted at claim. It continues to its own `max_run_seconds`.

The things that revoke a running attempt (`lease_revoked`, then SIGKILL, then `unknown`) are:

- an explicit `cancel`
- archiving the job
- revoking or disabling the runner, or re-enrolling it
- **revoking the script version** (§6.7)
- the machine's own kill switch (§4.5)

| Option | For | Against |
|---|---|---|
| Drain (chosen) | Matches local-mode §2.4 and the `resumeJob` comment. A schedule edit never kills a 3 h job. Central and Local behave the same. | A revision published to fix a harmful script does not stop the old one. The operator must also press cancel, and the UI publish dialog shows "N runs of the previous revision are still running" with a cancel link. |
| Revoke (today's code) | Publishing is also a kill. | A destructive side effect of a routine edit. Local cannot do it anyway, so the two modes differ. |

### 2.5 Renewal ledger retention (finding 5)

The `cronhub.archive_reconcile` obligation job gets a bounded sweep. It deletes `attempt_lease_renewals` rows of
attempts finished more than 24 h ago, at most 5 000 rows a pass, and uses `SKIP LOCKED`. The replay of a renewal only
matters while the attempt runs. After it finishes, a stale renewer gets `lease_lost` whatever the ledger holds, so the
rows have no further use.

Migration 00020 adds a partial index for the sweep, built `CONCURRENTLY` in its own no-transaction file, as 00016 does.

## 3. Overlap policy (D2)

### 3.1 Revision fields

`concurrency_policy` ∈ `skip | queue | parallel` (default `skip`). `max_parallel` is 2–8 and is used only by
`parallel`, checked with `CHECK ((concurrency_policy='parallel') = (max_parallel >= 2))`. Both fields are part of the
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
  - A partial index on `(job_id, runner_id) WHERE finished_at IS NULL` on the target/attempt pair keeps these checks
    cheap. It is built `CONCURRENTLY` in its own file.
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
  - `localMaxRun` (8) becomes the machine slot count (§3.4).
- **Fan-out.** Each runner applies the policy to its own target. The center's sibling horizon is the formula in §2.2.

### 3.4 Runner slots (finding 1)

`runner.json` gets `execution.slots`, 1–16, default 1. The runner advertises it in the heartbeat profile, stored in
`runner_bindings.profile`.

- **Server side.** `claimAttempt` allows up to `slots` attempts with a lease per runner, replacing `NOT EXISTS other`.
  The slot count is machine-asserted, so it is a scheduling hint at the center. The runner never runs more than its own
  configured slots.
- **Runner side.** `attempt.json` becomes `attempts/<attempt_id>.json`, one record per slot, each with its own lease
  renewer, check poll and spool entry. The main loop never blocks on a run, so credential renewal and heartbeats
  continue.
- **Slot accounting.** An `unknown` attempt occupies a slot on both sides until it is reconciled. This is today's "an
  unknown attempt keeps blocking its runner", narrowed to one slot.
- **Capability.** The runner advertises `slots/1` in its capabilities. A server that sees no `slots/1` capability
  assumes 1 and keeps today's claim rule, so old runners are unaffected.

## 4. Root execution (D3)

### 4.1 Opt-in model: only the machine can grant root

New block in `runner.json`, root-owned like the rest of the file (`readTrustedFile`):

```json
"execution": {
  "slots": 2,
  "max_run_seconds": 10800,
  "managed_scripts": true,
  "interpreters": { "bash": "/usr/bin/bash", "python3": "/usr/bin/python3" },
  "accounts": [
    { "name": "backup", "uid": 1901, "gid": 1901, "working_directory": "/var/lib/backup", "home": "/var/lib/backup" }
  ],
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
- the slot count and the machine run cap
- the kill switch
- the environment variables beyond the fixed set in §6.6

No server message can modify these. The heartbeat only **reports** them (§4.2).

### 4.2 Advertisement and server-side checks

The heartbeat gains `profile: {accounts: ["backup", "root"?], root: bool, interpreters: [...], slots, max_run_seconds,
managed_scripts: bool}` and the capabilities `run_as/1`, `managed_script/1` and `slots/1`. It is stored in
`runner_bindings.profile jsonb`.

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
- **Incident** `root_new_digest` (warning; subject: job and runner). It holds for 24 h after a script digest or catalog
  entry runs as root **for the first time on that runner**. It is derived from the ledger like the other kinds, so it is
  grouped and notified by the CH12 path with no new delivery code.

### 4.4 How root tasks are launched (finding 4)

| Option | For | Against |
|---|---|---|
| A. Widen the runner unit with a drop-in (`CapabilityBoundingSet=` full, `ProtectSystem=` off) when root is used | Simple. Same process tree as today. | The network-facing runner process holds full root all the time. Every task shares the runner's 256 MiB and 64 tasks. |
| **B. Transient unit per task through systemd** (`StartTransientUnit` on the system bus: `cronhub-<attempt_id>.service`, `BindsTo=`/`PartOf=webkit-runner.service`, per-task `MemoryMax`, `TasksMax`, `User=`/`Group=`, and a sandbox profile chosen by the machine for root versus non-root) | Each task gets its own cgroup and limits. The runner unit stays narrow for non-root tasks. `BindsTo` keeps "runner stops, task dies", so the unknown semantics hold. Kill is `StopUnit`/`KillUnit`. | Needs the D-Bus socket and lab proof under `ProtectSystem=strict`. More code. A runner compromise can still ask systemd for a root unit, as it can under A. |

**Decision: B for root tasks; non-root tasks keep `exec` under the unit, B is optional for them later.**

B gives no security gain against a compromised runner: with root enabled, the runner is root-equivalent either way. It
is chosen because of the per-task resource and kill semantics that 3 h root runs need. The runner falls back to
refusing root, with `policy_denied`, when the bus is unavailable. It never falls back to option A.

The container deployment supports root tasks only with a documented host-side profile and is out of scope for the
pilot.

### 4.5 Kill switch on the machine

The runner checks `/etc/webkit-runner/deny-root` (root-owned, any content) before every root start and on every
`check` poll of a running root task. When the file exists:

- no root task starts: the attempt gets `policy_denied`, and Local reports `policy_denied`
- running root tasks are stopped and reported `cancelled`
- the heartbeat advertises `root: false`

The same applies to `/etc/webkit-runner/deny-scripts` for managed scripts. Removing `allow_root` from `runner.json`
needs a restart. The file is the immediate switch, and it works offline.

## 5. Admin self-approval (D4)

### 5.1 Who is an "admin"

The new permission `cronhub:self_approve` has description vi "Tự duyệt phiên bản của mình", en "Approve own
revisions". It is scope-assignable, so it is not `GlobalOnly`.

**DefaultRoles: `cronhub_admin`.** This is a module-defined role that `Permission.DefaultRoles` may name (finding 8),
and **no one is bound to it by default**. It is deliberately not given to `owner`. That role already holds approve and
publish in every workspace, so adding self-approval there would turn every workspace owner into a one-person publisher
on the day of the upgrade.

The platform admin, `super_admin`, has the permission implicitly because Webkit gives super admins every permission.
CronHub does **not** add an `actor.Super` special case on top of that. The rule is one permission check, so the audit
trail explains every self-approval by the same grant.

An organization makes a person an admin by binding `cronhub_admin` (or a custom role containing the permission) on a
workspace or system-wide, through the normal Webkit IAM flow. That flow has its own audit and step-up.

| Actor | Approve own revision |
|---|---|
| Author with `cronhub:approve` only | Refused, **`409 self_action_forbidden`** (unchanged code) |
| Author with `cronhub:approve` + `cronhub:self_approve` on that scope | Allowed, recorded as `approval_kind = self_admin` |
| Super admin | Allowed (implicit permission), same record |
| Any token, machine or MCP actor | Refused. `humanChange` already requires a user session. |

### 5.2 Rules

- **Same transaction.** In `transitionJob` for `approve`, when the actor is the revision author or the author of a
  script version that the revision introduces (§6.4), the handler calls `Human.RequireInTx` a second time with
  `HumanIntent{Permission: "cronhub:self_approve", Scope, RequireElevated: true}`. This runs after the regular
  `cronhub:approve` check and inside the same transaction as the insert and the audit.
- **Revocation mid-flow.** If the grant was revoked between drafting and approving, the second check fails, and the
  answer is the existing `409 self_action_forbidden`, not `403`. The client therefore sees one stable code for "you
  cannot approve your own revision". The revision stays submitted, and another approver can still approve it.
- **Step-up.** Every human write already requires an elevated session (finding 9). Self-approval needs no extra
  ceremony beyond D4 and is not given less.
- **Publish.** The rules are unchanged: anyone with `cronhub:publish` may publish an approved revision, the author
  included. A self-approved revision is published like any other. The publish audit copies `approval_kind`, so the
  publish record alone shows that one person did both.
- **Rejection** of one's own revision stays refused for everyone. Withdrawing a draft needs no second person, so there
  is nothing to self-reject.
- **Schema** (migration 00018):
  - drop the `decided_by <> revision_author` check on `job_approvals`
  - add `approval_kind text NOT NULL DEFAULT 'independent' CHECK (approval_kind IN ('independent','self_admin'))`
  - add `CHECK (approval_kind = 'self_admin' OR decided_by <> revision_author)`

  The introduced-script-author half (§6.4) is enforced in Go. A CHECK cannot see other rows, so the column records the
  decision, and a test asserts it.
- **Governance domain.** `transition` takes `SelfApproval bool`, set by the handler only after the permission check.
  `ErrSelfApproval` stays the refusal when it is false.

### 5.3 Visibility

- **Audit.** The `approve` and `publish` audit fields gain `approval_kind`. The audit label stays "Duyệt phiên bản công
  việc" / "Approve job revision". A separate action, `cronhub.self_approve` ("Tự duyệt phiên bản công việc" /
  "Self-approve job revision"), is written instead of `cronhub.approve` when the kind is `self_admin`, so SIEM rules can
  match on the action name.
- **API.** Revisions, history and the job detail return `approval_kind`. `GET /cronhub/jobs` gets the filter
  `approval_kind=self_admin`.
- **UI.** The revision history shows a "tự duyệt (admin)" / "self-approved (admin)" badge. The approve dialog tells an
  admin author that they are approving their own revision, and whether it runs as root.
- **MCP.** `list_incidents` and `get_incident` show the incident below. The new read-only revision summary (§8) returns
  `approval_kind`.
- **Incident** `root_self_approved` (critical; subject: job). It holds for 24 h after the publication of a self-approved
  revision with `run_as = root`, or with a script version introduced by that revision. It is grouped and notified by the
  CH12 path. A self-approved non-root revision is audited and badged but raises no incident, so the signal is not
  diluted.

## 6. Managed scripts (D5)

### 6.1 Data model (migration 00017)

`cronhub.scripts` holds one row per script:

- `id`, `scope_id`, `slug` (unique per scope), `name`, `description`
- `version` (row version for ETag and If-Match)
- `created_by`, `created_at`, `create_reason`
- `archived_by`, `archived_at`, `archive_reason`, with the same three-or-none CHECK as `jobs`

Scripts belong to a scope, not to an environment. The digest that ran in staging is the digest approved for production.

`cronhub.script_versions` is insert-only. The plugin role gets no UPDATE or DELETE grant on it. Columns:

| Column | Constraint |
|---|---|
| `id`, `script_id`, `version_number` | `UNIQUE (script_id, version_number)`, `UNIQUE (id, sha256)` for the composite FK below |
| `content bytea` | `octet_length(content) BETWEEN 1 AND 262144` (256 KiB). Valid UTF-8 without NUL, checked in Go. Lines end in LF, and CR LF is refused with 422 rather than silently rewritten, so the digest is of exactly what the author saw. |
| `sha256 bytea` | `CHECK (sha256 = sha256(content))`, so PostgreSQL itself guarantees the digest |
| `interpreter text` | `CHECK (interpreter IN ('bash','sh','python3'))`. The set is closed and grows only by migration. |
| `parameters jsonb` | The contract of §6.3, validated in Go, at most 32 entries |
| `parent_version_id`, `created_by`, `created_at`, `reason` | — |
| `revoked_by`, `revoked_at`, `revoke_reason` | Kill of a known-bad version (§6.7). The only mutable fields, on a separate table `script_version_revocations` so the version row stays insert-only. |

Quota: at most 500 scripts and 20 000 versions per scope, and 512 MiB of content per scope. These are checked in the
write transaction under a row lock on `scope_settings` (`script_bytes`).

`cronhub.job_revisions` gets new columns (migration 00018). Older migrations are not edited:

- `task_kind text NOT NULL DEFAULT 'catalog' CHECK (task_kind IN ('catalog','script'))`
- `script_version_id uuid` and `script_digest bytea`, with `FOREIGN KEY (script_version_id, script_digest) REFERENCES
  cronhub.script_versions (id, sha256)`. The digest pinned in the revision is therefore provably the one stored.
- `run_as text NOT NULL DEFAULT 'catalog'`, where `catalog` means "the account of the catalog entry", today's behaviour
- `arguments jsonb NOT NULL DEFAULT '{}'`
- `max_run_seconds integer NOT NULL DEFAULT 3600`
- `concurrency_policy`, `max_parallel`
- `catalog_id` and `catalog_version` become nullable, with `CHECK ((task_kind='catalog') = (catalog_id IS NOT NULL AND
  catalog_version IS NOT NULL))` and `CHECK ((task_kind='script') = (script_version_id IS NOT NULL))`. The policy
  reference stays required for both kinds.

`cronhub.job_executions` gets `arguments jsonb` (Manual overrides, §6.3) and `arguments_digest`, which becomes part of
the request fingerprint.

### 6.2 Authoring API

All writes use `humanChange` with Idempotency-Key, `TransactionalReplay`, an elevated session, `Audit.InTx` and
problem+json:

| Route | Permission | Notes |
|---|---|---|
| `POST /cronhub/scripts` | `cronhub:scripts` (new) | Creates the script and version 1. Body: slug, name, description, interpreter, `content` (string), parameters, reason. Answers `Mutation` + ETag. |
| `POST /cronhub/scripts/{id}/versions` | `cronhub:scripts` | If-Match `"v<script version>"`. Creates the next version with `parent_version_id`. An identical digest to the latest version is `409 script_version_unchanged`. |
| `POST /cronhub/scripts/{id}/archive` | `cronhub:scripts` | No new revision may reference the script. Published revisions keep running. |
| `POST /cronhub/scripts/{id}/versions/{version}/revoke` | `cronhub:manage` | §6.7 |
| `GET /cronhub/scripts`, `GET /cronhub/scripts/{id}` | `cronhub:read` | Keyset list (`page_size`, `page_token`, `include_total`, filters `q`, `interpreter`, `archived`), ETag and 304 on detail. Metadata only. |
| `GET /cronhub/scripts/{id}/versions`, `.../versions/{version}` | `cronhub:read` | Detail includes `content` and `sha256`. Immutable: `Cache-Control: private, max-age=0` with a strong ETag of the digest. |
| `GET /cronhub/scripts/{id}/versions/{version}/diff?against=` | `cronhub:read` | Unified diff computed server-side, bounded to 256 KiB input. The UI also diffs locally. |

`cronhub:scripts` defaults to `owner` and `editor`, like `cronhub:write`. Authoring code is a capability that an
organization may want to give separately from editing schedules. That is why it is a new permission, unlike the CH12
choice for incidents: a new permission changes the manifest's approved set once, and the gain here is real.

**Content is readable with `cronhub:read`.** Approvers and operators must be able to see what runs. The trade-off: plan
line 11 said commands are never shown in the UI. D5 overrides it for managed scripts, and catalog tasks still show no
command.

**Secret guard.** On write, content is checked against the runner's default redaction patterns (`password=`, `Bearer
…`, `wkmt_`/`wken_` tokens). A match is `422 script_contains_secret` with the line number and no value. This is a guard,
not a scanner. Scripts read secrets from machine-local files only.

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
- **Root restriction.** When the revision runs as root, a `manual: true` parameter must be `enum`, `integer`, `boolean`
  or a `string` with a `pattern`. A free string into a root shell is refused at revision write with `422
  /parameters/<i>`. The UI explains why.

**Delivery.** Values reach the script as environment variables `CRONHUB_PARAM_<NAME>`, never as argv, which other users
can read in `/proc/*/cmdline`, and never by string interpolation. The editor shows a quoting reminder.

Parameters are not for secrets. A value that matches the secret guard is refused.

### 6.4 Approval: the revision flow, unchanged in shape

A script version needs no separate approval state. It becomes runnable only when a **job revision** that pins it
(`script_version_id`, `script_digest`, `run_as`, `arguments`, `max_run_seconds`) is approved and published through the
existing flow: draft, submit, approve, publish, with rollback creating a new revision. Changing a script means creating
a new script version and then a new revision for each job that should use it. Each job's approver sees:

- the script diff against the version of the active revision
- the `run_as` badge
- the interpreter
- the parameter contract diff

**Introduced-author rule.** The approver must not be the revision author, and also not the author of any script version
that the revision introduces, meaning a version different from the one in the job's active revision. The admin
exception of §5 applies to both. Without this rule, person A writes a malicious version, person B bumps the revision in
good faith, and A approves it: A would have approved their own code. A non-admin in A's position gets `409
self_action_forbidden` (the existing code); the detail text names the reason.

Rollback re-pins the old version and digest and goes through approval again, as today.

### 6.5 Distribution to runners

- **Claim and grant.** The Central claim answer and the Local grant snapshot carry `script: {version_id, sha256,
  interpreter, size}`, plus `run_as`, `arguments` and `max_run_seconds`. For Local, these fields are part of the
  canonical snapshot that `localDigest` and `localDigestOf` hash, so **the grant digest covers the script digest**.
  Changing one byte of the script changes the grant.
- **Fetch.** `POST /cronhub/runners/{runner_id}/scripts/fetch` is a new route with `MachineOnly("cronhub:runner")` and
  `MachineIntent` like the other machine routes. Body: binding, `script_version_id`, `sha256`. The answer is
  `application/octet-stream` with `X-Content-SHA256`, at most 256 KiB.
- **Fetch authorization.** The version must be referenced by a revision that has a target attempt claimed by this runner
  and still unfinished, or that is the job's active revision with this runner in `target_ids`. Anything else is `404
  not_found`, so a runner cannot enumerate or read another job's scripts. A revoked version is `409 script_revoked`.
  Fetches are not audited (heartbeat class) but are counted.
- **Verification.** The runner hashes what it received and compares it with the digest from the claim or grant. A
  mismatch is discarded and answered with `policy_denied` for that attempt. The digest arrives over mTLS from the same
  authenticated server. That protects against corruption, a bad cache or a race. It does not protect against a server
  that is itself compromised, see §10.
- **Signatures** (optional, not in the first PRs). An approver-independent signature by a plugin key held outside the
  database would protect against a database-only attacker. It needs the key-custody decision CH05 left open
  (local-mode Q6). The data model leaves room for a `signatures` table keyed by `(script_version_id, key_id)`.

### 6.6 Runner cache and execution

- **Cache.** `<state_dir>/scripts/<sha256-hex>`, root 0600 in the 0700 state directory, at most 64 MiB. The runner
  evicts least-recently-used entries that are referenced by no held Local grant and no attempt record, and drops
  entries unused for 30 days. The content is **re-hashed at every execution**, so a tampered cache file is caught, never
  run.
- **Execution.**
  - The runner reads the verified bytes into a `memfd_create` file and applies `F_SEAL_WRITE|F_SEAL_GROW|F_SEAL_SHRINK|
    F_SEAL_SEAL`. It passes the file as fd 3 and runs `<interpreter path> <fixed flags> /dev/fd/3`.
  - Fixed flags: bash `--noprofile --norc`, sh none, python3 `-I -B`.
  - Nothing is written to disk and the content cannot change between verification and execution. There is no temp-file
    fallback: if memfd or sealing is unavailable the attempt is `policy_denied`.
  - Lab proof is required that each interpreter reads `/dev/fd/3` correctly after the UID switch.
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
  **unchanged**, opt-in per revision through the new field `capture_output` (default false, as for catalog tasks).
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
- migrations 00017–00020, with "00001–00016 are unchanged"
- the new permissions `cronhub:scripts` and `cronhub:self_approve` and the role `cronhub_admin`

New stable codes, registered with `apierr.Register` and returned as problem+json with English messages:

| Code | Status | Meaning |
|---|---|---|
| `script_contains_secret` | 422 | Content or parameter looks like a secret |
| `script_version_unchanged` | 409 | Same digest as the latest version |
| `script_revoked` | 409 | Version revoked (publish, fetch, claim) |
| `script_archived` | 409 | New revision references an archived script |
| `run_as_not_offered` | 422 (pointer `/run_as`) | A target does not advertise the account |

`self_action_forbidden` (409), `lease_limit_reached` and the rest keep their meanings.

The OpenAPI also declares `x-permissions` for the two new permissions. The usual sync steps follow: `make plugin-sync`,
generated clients and a diff review.

## 8. UI and MCP

- **Scripts tab.** A list with keyset pagination, an editor and a viewer.
  - The editor is a code editor loaded lazily, so it does not count against the 152 KB start budget. It has a
    parameters form and an interpreter select, and a save opens a reason dialog.
  - The viewer shows a version with its digest and a side-by-side diff between any two versions.
- **Job revision editor.** Choose "catalog task" or "script", then the version, `run_as` (only accounts that every
  target advertises), arguments, max run time and overlap policy.
- **Approve dialog.** Shows the script diff against the active revision, the root badge and the self-approval notice
  (§5.3).
- **Execution detail.** Shows the script version, digest, `run_as` and Manual arguments.
- **Manual run dialog.** Renders typed inputs from the contract, with enums as selects.
- All of the above in vi/en, keyboard-tested, following the existing `ActionDialog`/`ChangePreview` components.
- **MCP.** Read-only additions: `cronhub.list_scripts` (metadata: name, latest version, digest, interpreter, archived)
  and `cronhub.get_revision_summary` (task kind, script digest, `run_as`, `approval_kind`, overlap policy). **No script
  content through MCP.** It is an exfiltration and prompt-injection surface, and no operation needs it. They use the
  same exact-scope `cronhub:read` check as the CH12 tools.
- **Inventory independence.** Nothing here reads Inventory. The CH12 test that publishes no services stays the guard.

## 9. Retention

| Data | Retention |
|---|---|
| Script versions | Never deleted while any revision references them. Revisions are permanent, so in practice versions are permanent, which is the traceability the ledger needs: attempt → revision → digest → content. Archived scripts with no referencing revision may be purged by a later job; not in scope. |
| Runner cache | §6.6 |
| `attempt_lease_renewals` | 24 h after the attempt finished (§2.5) |
| Logs, audit, mutation receipts | Unchanged |

## 10. Threat model (combined change)

| # | STRIDE | Threat | Mitigation in this design | Residual |
|---|---|---|---|---|
| T1 | E | **Compromised admin, or an admin acting alone, with `self_approve` and `publish`** writes a root script, self-approves and publishes it to opted-in machines. | Only machines with `allow_root` for that scope and environment run it. `job_ids` narrows further. The `root_self_approved` critical incident and notification follow, plus `root_new_digest` per runner. The audit action is the distinct `cronhub.self_approve`. Each step needs an elevated session. `cronhub_admin` is unbound by default. There are the machine kill switch and version revoke. | **Accepted by D3 and D4: root on every opted-in machine until someone reacts.** Detection, not prevention. Recommend: bind `cronhub_admin` to few people, set `job_ids` on production machines, and route the incident to an external on-call (plan §3.3 "monitoring outside Webkit"). |
| T2 | E | Two colluding non-admin users (author + approver) publish a root script. | Same as T1, minus the self-approval incident. The introduced-author rule stops one person from using an innocent co-author. | Inherent to any two-person rule |
| T3 | T | A database-write attacker or rogue DBA changes a script or revision. | `CHECK (sha256 = sha256(content))`, insert-only grants, and the digest pinned in the revision by composite FK. The audit chain is in core. | An attacker with arbitrary SQL can insert a consistent row. Optional signatures (§6.5) are the fix, deferred. |
| T4 | T | Bastion, TLS terminator or man in the middle swaps the script in transit. | mTLS end to end (CH05). Digest from the claim or grant, verified on the runner. | Same as today for grants: a terminator that is trusted for both sides can forge both. Signatures fix it. |
| T5 | T | A local non-root user tampers with the cached script. | The cache is root 0600 in the 0700 state directory, re-hashed at every execution, and run from a sealed memfd (no TOCTOU). | Local root is out of scope. |
| T6 | E | Parameter injection through Manual run into a root shell. | Typed contract, `manual` opt-in per parameter, no free string for root, env delivery (no argv, no interpolation), audit of values. | A script that `eval`s its parameters. The review UI flags `eval` and unquoted `$CRONHUB_PARAM_` (lint warning, not a block). |
| T7 | I | Script content discloses infrastructure details or secrets. | Secret guard on write. Content is not available through MCP and not in logs. Read needs `cronhub:read` on the exact scope. | Reviewers can read code; that is D5. Owner may restrict (Q2). |
| T8 | S | A runner fetches another job's script. | Fetch is authorized by a referencing claimed or targeted revision of that runner and scope, otherwise 404. | — |
| T9 | E | A forged heartbeat profile makes the center believe root is allowed. | The profile is advisory. The runner re-checks its local opt-in at each start (`policy_denied`). | — |
| T10 | E | A runner process compromise. | Unchanged boundary: the runner already supervises tasks as root. With root enabled it is root-equivalent (§4.4). Hardening: no inbound ports, egress only to Webkit. | Unchanged |
| T11 | D | Long or parallel runs exhaust machine resources. | Per-task transient units with `MemoryMax`/`TasksMax` (root), machine slots, run cap. | Non-root tasks share the unit limits until B covers them too. |
| T12 | D | Renewal load: 1 000 runners × slots, about 1.5 renewals per minute each, each running `Machines.RequireInTx`. | CH14 re-run (§11.3), retention sweep. | To be measured |
| T13 | R | A self-approval or root run cannot be traced afterwards. | `approval_kind` on the approval and publish rows. Audit fields `run_as`, `script_digest` and `approval_kind`. Execution → revision → digest. | — |
| T14 | T/E | A revoked script version keeps running offline. | Window-limited (≤ 4 h start validity), `stop` at the next sync, plus the machine kill switch. | Documented, as for every offline revocation |
| T15 | E | `cronhub_admin` granted broadly by accident. | It is not in any default role. IAM binding changes are audited by core. The admin role shows in the CronHub settings page as "N people can self-approve here". | Organizational |
| T16 | D | A queued or parallel policy amplifies a misbehaving job. | Pending ≤ 1, parallel ≤ 8, an unknown run blocks everything, retry is 0. | — |

## 11. Tests and acceptance

### 11.1 New rows for the acceptance matrix ([cronhub-acceptance.md](../plans/cronhub-acceptance.md) style)

| Scope | Scenario | Pass condition and evidence |
|---|---|---|
| Long runs | A 3 h fake task (fake clock), Central and Local. The credential renews at hour 2. A runner restart at hour 1. Publish and pause during the run. | It finishes `succeeded` when undisturbed. The renewal keeps it alive. A re-enrollment kills it (`unknown`). A restart gives `unknown` within 2 min with no second start. Publish and pause drain. Cancel and archive kill. The lease never goes beyond claim + `max_run_seconds` + 120 s. |
| Overlap | The same fixture under skip, queue and parallel(3), with ticks every minute and 5-minute runs, plus Manual requests and a fan-out of 3 with one slow machine. | Ledger counts match the table in §3.2 exactly. 0 duplicates per `(job, scheduled_for_utc)` and per idempotency key. At most 1 pending. Never more than N running. Nothing starts after an unknown run. Siblings are independent. Local pending is dropped at stop and expiry and reported `missed`. |
| Slots | A runner with 2 slots and a 3 h job plus a 1-minute job. | The short job keeps its schedule while the long one runs. An unknown run holds exactly one slot. |
| Root | A machine without `allow_root`, with it for another scope, with it and `job_ids`, and with `deny-root` present. A forged profile. | Only the allowed combination starts, as UID 0 in a transient unit. Every other combination gets `policy_denied`, with a start counter of 0. The kill switch stops a running root task (`cancelled`). `root_new_digest` opens. |
| Self-approval | A non-admin author approves their own revision. An admin does. The admin grant is revoked between draft and approve. A super admin. A token. The introduced-author case. | `409 self_action_forbidden` / allowed with `self_admin` / 409 / allowed / 403 / 409 respectively. The audit action is `cronhub.self_approve`. The `root_self_approved` incident opens for a root revision. |
| Managed scripts | Create, version, diff, approve and run. A tampered cache. A transit mismatch. Fetch of another job's script. A revoked version during a run. A secret in the content. A Manual parameter out of contract. An old runner as target. | A digest mismatch is never executed (`policy_denied`). Cross-job fetch is 404. Revoke kills Central and stops Local at the next sync. 422 codes as in §7. An old runner is refused at revision write. Nothing is written to disk outside the cache. |
| Rolling upgrade | Server 0.6 with 0.5 runners, then mixed runners, then a rollback of the app on the 00017–00020 schema. | Catalog jobs are unaffected in every combination. Script and root revisions target only capable runners. A rollback of the app keeps the ledger. Rollback is blocked if script revisions are active (§12, PR B1 adds a guard). |

### 11.2 Unit and DB tests per PR

PostgreSQL tests use the existing `testdb` harness with two connection pools: concurrent claims for slots, the queue
predecessor race, concurrent self-approval and revocation, and the digest CHECK. Runner tests use the fake clock and the
fake systemd bus. Lab-only items are memfd under the UID switch per interpreter, transient units under
`ProtectSystem=strict`, and D-Bus access from the unit. They are listed as **unverified in CI** in every PR report.

### 11.3 CH14 re-run implications

The CH14 numbers measured on `feat/cronhub-ch14-load` remain valid for 0.5.0 only. After PRs B2–B4 the load run must add
a **long-run profile**:

- 1 000 fake runners, 2 slots each
- 30 % of slots busy with 3 h runs
- 1.5 renewals per minute per busy slot, about 900 renewals/min
- check polls every 2 s per busy slot (this is the larger load: about 30 000/min; consider raising `checkInterval` to
  10 s for runs longer than 10 min, which is a runner-only change)
- queue and parallel jobs mixed in

Measure:

- admin UI p95 with this background (same thresholds as plan §5)
- DB growth of `attempt_lease_renewals` with and without the sweep
- the time of the incident pass with the new kinds
- claim latency with the slot predicate

Pass criteria are unchanged: 0 duplicates, 0 wrong targets, 0 out-of-scope operations.

## 12. Implementation breakdown

**S** = Sonnet implements, **A** = Opus reviews (and writes where marked). Order respects dependencies. Each PR ships
its own migration (where any), its OpenAPI `x-changelog` lines and its tests. Every PR starts after CH14 has merged.

| PR | Model | After | Scope |
|---|---|---|---|
| B1 | S, A review | CH14 | Migration 00017 (scripts, versions, revocations) + 00018 (revision columns, `approval_kind`, runner profile, settings `max_run_cap_seconds`). Governance and ledger types, no behaviour change. Rollback guard. |
| B2 | S, **A writes the lease part** | B1 | Long runs: `MaxAttemptCeiling`, per-revision ceiling + grace, generation lineage (§2.3), drain semantics (§2.4), renewal sweep + 00020 index, runner caps to 21 600 s |
| R1 | S, A review | B2 | Runner slots: `attempts/` directory, non-blocking loop, `slots/1` capability. Server claim predicate (§3.4). |
| B3 | S, A review | R1 | Overlap policy Central and Manual: `not_after` (00019, index file CONCURRENTLY), `dispatchOne`, claim, reconcile |
| R2 | S, A review | B3 | Overlap policy Local: `Runs`/`Pending` state, sibling horizon formula, stop/expiry handling |
| B4 | S, A review | B1 | Admin self-approval: permission + `cronhub_admin` role, second `RequireInTx`, introduced-author rule, audit action, incident `root_self_approved` |
| B5 | S, A review | B1 | Scripts authoring API + secret guard + diff + keyset lists + OpenAPI |
| B6 | S, **A writes the fetch authz** | B5, R1 | Machine fetch route, claim and grant script fields, Local digest extension, revoke |
| R3 | **A writes, S tests** | B6 | Runner: `execution` config, accounts/run_as, interpreter allowlist, cache, memfd execution, env sanitising, kill-switch files, `drain` command |
| R4 | **A writes, S tests** | R3 | Root launch through a transient systemd unit, lab proof script, README and unit drop-in docs |
| F1 | S, A review | B5, B4 | UI: scripts tab, editor/diff, revision editor fields, approve dialog notices, Manual typed inputs, badges |
| M1 | S | B5 | MCP `list_scripts`, `get_revision_summary` |
| L1 | S + A review | all | CH14 long-run profile re-run, acceptance rows of §11.1, independent security review of B4/B6/R3/R4 (a reviewer who is not the author, plan §4) |

The critical path is B1 → B2 → R1 → B6 → R3 → R4. B4 and B5 can run in parallel with B2 and R1. At most three agents
work at once (plan §4).

## 13. Open questions for the owner (only what this ADR cannot decide)

1. **Who gets `cronhub_admin`?** This ADR binds it to nobody by default (super admin has it implicitly). Should
   workspace `owner` receive it by default instead? That makes every owner a one-person publisher.
2. **Script content visibility.** Should viewers (`cronhub:read` only) see script source, or only those with
   `write`/`approve`/`scripts`?
3. **Default `max_run_cap_seconds`.** It is 3 600 (opt in per workspace up to 6 h). Should it be 21 600 everywhere at
   once?
4. **Signatures (T3/T4).** Fund a plugin signing key outside the database now, or accept the database and TLS
   terminator as trusted for the pilot?
