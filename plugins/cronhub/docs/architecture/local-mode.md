# ADR: Local (offline) mode

**Status:** Accepted (section 4 confirmed 2026-12-23) · **Plan:** [plugin-cronhub.md](../plans/plugin-cronhub.md) (line numbers below refer to it),
[cronhub-acceptance.md](../plans/cronhub-acceptance.md), [CH00](CH00.md) §2 and §5 · **Scope:** semantics of `mode=local`
for the pilot (Linux runner, local catalog). Decisions the plan leaves open are listed in the last section, each with the
safest option chosen.

## 1. What Local mode is

A Local job is a schedule that the **runner** fires on its own machine. The plan keeps it so that a lost connection to the
center does not stop an approved schedule, but only for a bounded time (line 7: "the approved Local schedule continues
within the allowed limit"; line 31: the owner is "the machine that received the exact revision effective for that
interval"; the center "computes the expected schedule for comparison" and "does not create work for a machine that lost
its network"). Central and Manual are unchanged.

## 2. Decisions

### 2.1 One owner per schedule (lines 37, 40; acceptance "Local, Central, Manual")

- The owner is an **assignment** `(job, runner)` with a half-open interval `[effective_from, valid_until)`
  (`schedule_assignments`, already in the ledger). At most one unreleased assignment per `(job, runner)`; a job is
  either Central-owned (no unreleased assignment, the center ticks) or Local-owned (at least one, the center never ticks).
- The center ticks a job only if its active revision is `central` **and** no unreleased assignment exists (already the
  rule in `dispatchOne` and `RecordOnlineTick`, re-checked under the job row lock). A Local runner fires only ticks inside
  its assignment interval. The two conditions are disjoint by construction, so a Central tick and a Local run of the same
  minute cannot both be authorized.
- Ownership is per machine (line 40, "change owner machine by machine"): in a fan-out job one runner can already be Local
  while another is still waiting for the handover. A runner that does not advertise the capability `local_schedule/1`
  in its heartbeat is refused as a Local target when the revision is written (line 40: "a machine that does not
  understand the policy version must reject the new configuration"; rolling upgrade, acceptance row "Rolling upgrade").

### 2.2 What the runner caches (lines 31, 37, 38)

- Only an **approved, published revision snapshot**: job, revision id, cron expression, IANA time zone, catalog and policy
  reference (`task_id@version`, `policy_id@version`; never a command, line 11), `offline_ttl_seconds`, `effective_from`,
  `valid_until`, a SHA-256 digest of the canonical snapshot. The runner persists the snapshot **before** it acknowledges
  it, and it refuses a snapshot whose digest does not match, whose dialect or rules version it does not know, or whose
  task and policy are not in its own catalog (the local catalog stays the only thing that can execute, line 11).
- The runner never receives a script, argument or environment from the center.
  *Superseded by [managed-scripts.md](managed-scripts.md) §6.5: a script revision's snapshot carries the script digest,
  `run_as`, typed arguments, `max_run_seconds` and, when the revision has one, `memory_max` (only to a runner that advertises `memory_max/1`; managed-scripts.md §4.8), and the runner caches the script before it holds the grant.*

### 2.3 Offline validity and expiry (line 38; CH00 §2: 4 hours, off by default)

- Offline is **off by default**: a Local revision is accepted only when the workspace settings set
  `offline_max_seconds` > 0 (an operator with `cronhub:manage` opts in, per workspace, line 38 "off by default for
  sensitive tasks") and the revision carries its own `offline_ttl_seconds` between 300 s and that maximum, itself capped
  at 14 400 s (the plan's 4 hours, "for a low-risk task"). The value is part of the revision, so the approver sees it and
  it is immutable.
- A runner process sends its first `local_sync` only after its first accepted heartbeat: the center learns the catalog and `local_schedule/1` from the heartbeat, and a sync would otherwise set `last_seen_at` before them.
- `valid_until = last confirmation + offline_ttl_seconds`. Every successful sync of a runner that holds the exact snapshot
  is a confirmation and moves `valid_until` forward **while the assignment is still valid**. After `valid_until` the
  runner **stops accepting new ticks** (line 38: "past the limit it stops taking new runs"); it does not kill a running
  process (line 39: "expiry does not mean the running work ended"). A restart never extends it (line 38): the runner
  derives its expiry from a duration, not from the process start.
- Past expiry the old assignment is not extended retroactively. The next confirmation closes it at `valid_until` and
  opens a new one from the confirmation time, so the ticks in between belong to nobody and are never reported as run
  (stop criterion "ran after the offline expiry", CH00 §6). A **new** assignment is refused while an attempt of the same
  job and runner is unfinished or `unknown` (line 40 and line 48: no overlap while the previous run is unresolved).
- Clock safety (line 38: abnormal clock or lost durable state means reconciliation): the sync answer carries the server
  time. If the runner's clock differs from it by more than 60 s, or has moved backwards since the last evaluation, the
  runner suspends Local scheduling and reports the reason; it resumes only after a sync with a normal clock. The runner's
  last evaluated instant is persisted with every fired tick, every sync and at least once a minute, so a backward jump
  of more than a minute (the persistence granularity, plus 2 s of tolerance) is detected after a restart; a smaller one
  cannot re-fire a tick anyway, because the last handled tick is persisted and only later ticks are considered. The runner
  also stops a minute before its own computed expiry (safety margin), and the server accepts reports for ticks up to 2
  minutes ahead of its own clock (skew tolerance), clamping the event time.
- A restart with a run in flight turns it into an `unknown` report and puts the job in **hold**: nothing fires until the
  center answers `run` again. That answer comes only after the unknown attempt is resolved (line 48), so a tick fired
  before the first sync (which the center would refuse while the attempt is unresolved and so never record) cannot happen.
- If the durable local state is missing or unreadable after a restart, the runner holds nothing: it does not schedule
  until the center offers the snapshot again, and it reports nothing for the lost window as run.

### 2.4 Pause, disable and revoke (line 39: two marks, request at the center, confirmation at each machine)

- A pause is first a **request** (`pause_requested_at`, already implemented) and becomes effective per machine when the
  runner **acknowledges** it in its next sync (`pause_acked_at` on its assignment). The UI shows which machines have not
  yet acknowledged. Nothing promises an immediate effect while a machine is offline; work that must be revocable at once
  uses Central with an online check (line 39).
- A paused runner starts no new tick, keeps its snapshot and ownership, and does not kill a running process (the existing
  Central rule: a pause never interrupts a running attempt). Resume lifts it on the next sync; ticks inside the pause are
  skipped, never replayed (existing `resume` rule).
- Disabling or archiving the job, or publishing another revision, makes the runner **release** the schedule (see 2.6).
  Disabling or revoking a runner's credential cannot be acknowledged by that runner; its grant simply runs out at
  `valid_until` and the assignment stays unreleased until the owner confirms stopping (open question Q2).

### 2.5 Reporting, late results and reconciliation (lines 52-62)

- The execution of a Local tick is the existing ledger row `(job_id, scheduled_for_utc)`; the runner reports it with
  `POST .../local/report` carrying the job, revision, tick, start and finish instants, status and the redacted output
  under a stable `event_id`. If the center created an expectation first or another runner of the fan-out reported first,
  the report maps to the same execution (line 54).
- The server records the same state machine as Central (queued, claimed, running, final) in one transaction, so history
  is kept. A report is **idempotent per `event_id`**: a replay changes nothing and writes no audit record; a different body
  for the same event id is a conflict (line 60).
- A report is accepted if its tick lies in an assignment interval of that runner, **whatever the time of arrival**: results
  spooled while offline and delivered after the expiry are valid. A tick outside every interval (the runner kept running
  after expiry, an unexpected owner) is refused with `local_report_refused` and kept in the runner's `rejected/` audit
  copy, which is the signal for the stop criteria.
- `unknown` is reported by the runner when it finds, after a restart, a run that started and has no durable result. A late
  result for the same attempt with a new event id resolves it (line 62), and the operator reconcile route still works.
  The runner reports `missed` for ticks it could not start (line 47) and `skipped_overlap` when the previous run was still
  going (line 48); there is **no catch-up burst** (line 47: misfire defaults to `skip`; `run_latest` is not enabled).

In a fan-out job the first runner to report a tick creates the execution with a `queued` attempt for every other owner of
that minute. The online one-minute rule (`missed` once the minute passed) does **not** apply to those attempts: a sibling
that was offline reports later, inside its own window, and resolves its attempt (dedupe by `event_id`). A sibling attempt
becomes `missed` only when the revision's `offline_ttl_seconds` have passed since the tick, the horizon after which a
runner can no longer hold valid unreported work for that tick.

*The sibling horizon above is superseded by [managed-scripts.md](managed-scripts.md) §2.2 (tick + TTL + queue wait + max run +
5 min).* **Known limitation (follow-up).** The horizon above is also the acceptance limit of a real report: a fan-out sibling
whose report arrives later than tick + `offline_ttl_seconds` (a very long run, or a network outage longer than the
validity) is refused, and its attempt stays `missed`. So not every tick is eventually reported; such a tick keeps the
`missed` record and is not repaired automatically. Allowing a late report to resolve a `missed` attempt is a follow-up.

### 2.6 Switching mode without a double run (lines 37, 40, 48)

Central to Local, per runner:

1. Publishing the Local revision stops the center's ticks for the job at once (the active revision is no longer
   `central`). The cursor moves to the publish instant, so nothing is replayed.
2. The center **offers** the snapshot to a runner only when no attempt of the job on that runner is unfinished or
   `unknown` (the old owner has no work left, line 37: "only after the old owner is confirmed stopped and has no running
   or uncertain attempt").
3. The runner persists the snapshot and **acknowledges** it in the next sync (the digest in its holdings). Only then the
   center records the assignment with `effective_from` = its own clock at the acknowledgement. The runner fires only
   ticks at or after `effective_from`.

Local to Central (or to a new Local revision), per runner:

1. The runner sees in its next sync that its snapshot is no longer the active one. It stops starting ticks **at once**
   (before it acknowledges anything), waits for its running process to end, then acknowledges **stopped** and reports
   the last tick it handled (`last_fired_tick`). It keeps the snapshot until the center answers `stop` to that holding.
2. The center releases the assignment only if no attempt is unfinished or `unknown` (the existing `Assign` rule). The
   runner's clock is trusted up to 60 s, so a fast runner fires the label of the next minute before the server reaches
   it: `stopped_at` is therefore the later of the acknowledgement and the last fired tick (the tick stays inside the
   interval and its report is accepted), and the schedule cursor moves to the latest of its own value, the last fired
   tick and one minute ahead of the server clock (a runner that lost its state cannot say, so the margin applies). The
   Central scheduler resumes after that label, so a tick the runner fired is never ticked a second time; the minute or
   so in between belongs to nobody (the cost of single ownership).
3. Until every runner has released, the center does not tick the job (single owner, "no stop confirmation, no handover").

A runner that fires a tick before it learned of the change still holds a valid assignment for it; its report is accepted
because the interval is closed only at the acknowledgement. This is what the single-owner test checks.

### 2.7 Time semantics (lines 43-46)

The runner uses the same dialect and rules version as the center: five minute-level fields, IANA zone, day-of-month OR
day-of-week when both are restricted, nonexistent local times skipped, the first of a repeated local time taken. The
runner cannot import the plugin's `backend/calendar` (it builds on its own, without modules), so it carries a port of the
parser and the preview, with the embedded tz data of the same version, and both implementations are checked against one
shared fixture file (line 23: "otherwise use a shared fixture set and compare the two implementations"). The grant
states dialect, rules version and tz data version; a runner that does not know the dialect or rules version refuses the
grant. Implementation note: the runner evaluates zones with the tz database embedded in its own Go toolchain, not the
center's archive, so the tz data version is informational; the cross-check test compares both over the DST changes of
several zones, and a rule change between the two databases is the only way they can disagree (the server also refuses a
report whose tick is not on its own calendar, so the worst case is a refused report, never a wrong authorization).

## 3. Failure matrix

| Situation | Center | Runner |
| --- | --- | --- |
| Link lost before a tick, assignment valid | Nothing to do, no work is created for the machine | Runs the tick, spools the result durably |
| Link lost past `valid_until` | Ticks inside no interval are never expected | Stops new ticks, running process continues, spool kept |
| Link back after expiry | Closes the old interval at `valid_until`, opens a new one after the confirmation | Resumes from the new `effective_from`, skips the gap |
| Duplicate delivery of a result | No new event, audit or notification | Removes the spool entry on any success |
| Result for a tick outside the interval | Refused `local_report_refused` | Keeps `rejected/` copy |
| Restart with a run in flight | Receives `unknown`, answers `hold` until it is resolved | Reports `unknown`, never starts the task again, fires nothing until `run` |
| Release while the runner clock is fast (up to 60 s) | Interval and cursor end after the runner's last fired tick and one minute past now | Stops at the stop grant, reports the last tick with `stopped` |
| Clock jump or skew over 60 s | Reports accepted only inside 2 minutes of skew | Suspends scheduling until a normal sync |
| Fan-out sibling reports late | Its queued attempt resolves with its report; `missed` only after `offline_ttl_seconds` | Reports from its spool as usual |
| Spool full | Not involved | Stops starting runs (cannot keep the evidence) |

## 4. Decisions confirmed by the product owner (2026-12-23)

The plan does not fix these; the safe choice below was implemented, and the product owner confirmed each chosen option
as written.

- **Q1 Sensitive tasks.** The plan says offline is off for sensitive tasks but defines no classification. Chosen: a
  workspace-level opt-in (`offline_max_seconds`, default 0 = off). Needs the data owner to name which catalog tasks may be
  Local.
- **Q2 Stop confirmation of an unreachable runner.** A revoked, disabled or lost runner cannot acknowledge stopping, so its
  assignment stays unreleased and the center never takes the job back (safe). An operator route that records a signed stop
  confirmation (plan line 37, "record, UTC, who confirmed") is not built.
- **Q3 Expectation and missed detection at the center.** The center does not create expected executions for Local ticks and
  cannot say a Local run is missing; the calendar is the comparison (line 31). A "reported vs expected" comparison and an
  alert need a decision on the grace period.
- **Q4 Cancel of a Local run.** A run in flight is reported after the fact, so the center cannot cancel it; only pause
  prevents the next tick.
- *(Q5 and Q7 superseded by [managed-scripts.md](managed-scripts.md) §2 and §3: per-revision `max_run_seconds` up to 6 h;
  skip/queue/parallel for Local.)*
- **Q5 Offline maximum duration per job** and the 1 hour attempt ceiling (shared with Central lease renewal) are
  constants, not per-job settings.
- **Q6 Snapshot signing.** The snapshot is integrity-checked by its digest over the authenticated mTLS channel; a signature
  by a plugin key (so a compromised Bastion cannot forge it) needs the CH05 identity decision.
- *(Q7 for `queue` and `parallel` superseded by [managed-scripts.md](managed-scripts.md) §3.6 (PR R2); `run_latest` is still not offered.)*
- **Q7 `run_latest` and `queue` concurrency** are not offered for Local; `forbid` is the only policy.
