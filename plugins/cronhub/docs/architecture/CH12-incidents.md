# ADR: Incidents, grouped alerts and the Home overview (CH12)

**Status:** Accepted · **Plan:** [plugin-cronhub.md](../plans/plugin-cronhub.md) line 82 (incidents table), line 97 (incident reads are
scoped), line 110 (Inventory optional), line 115 (notify with grouping and recovery), line 135 (CH12) ·
[cronhub-ui.md](../plans/cronhub-ui.md) (CH12: Home and incident list) · Extends [CH12.md](CH12.md) (datasets and MCP summaries).

## 1. What an incident is

A record per **scope, kind and subject**, derived by the `cronhub.incidents` job (every minute) from what the ledger and the
machine state say right now. Nothing writes an incident from a request path, so the state is a function of the database and one
injected instant (tests use a fake clock) and a missed run of the job loses nothing.

| Kind | Severity | Subject | Holds while |
|---|---|---|---|
| `attempt_failed` | critical | job | some (job, runner) has a `failed` or `timed_out` attempt in the last 24 h after its last success |
| `attempt_unknown` | critical | job | an attempt is `unknown` (unreconciled; plan line 61); `occurrences` is the number of unknown attempts |
| `tick_missed` | warning | job | some (job, runner) has a `missed` attempt in the last 24 h after its last success |
| `runner_offline` | warning | runner | an enabled bound runner has not been seen for 5 minutes (the dataset says 90 s; an incident needs a calmer limit) |
| `runner_reenroll_required` | warning | runner | the binding is revoked while an active, unarchived job still targets the runner |
| `local_offline_expired` | critical | job and runner | an unreleased Local assignment is past `valid_until` (plan line 38) |
| `pause_unacknowledged` | warning | job and runner | a pause was requested more than 5 minutes ago and the Local owner has not confirmed it |

Not derived: **drift**. The plan names it, but the tables hold no drift result (observations are stored, not compared), so there is
nothing to derive it from yet. `policy_denied` and `skipped_*` are policy outcomes, not incidents.

## 2. Lifecycle

`open → acknowledged → resolved`, or `open → resolved`.

- **Dedupe key** `(scope_id, kind, subject_key)` is a partial unique index over the unresolved rows. While the condition holds the
  row moves `last_seen_at` and `occurrences` **only when something changed** (a new failing attempt, more unknown attempts, a new
  label or detail); a pass that sees the same thing rewrites nothing. So `last_seen_at` means "last change", not "last pass".
  Occurrences of event kinds count each failing attempt once (`last_event_at`), and an episode starts after the last success, so a
  new incident never inherits an old one's failures. `attempt_failed` and `tick_missed` are derived **independently** (each from
  its own class of attempt after the last success), so a failed, missed, failed sequence keeps both records and never resolves
  one while opening the other.
- **List order** is `first_seen_at DESC, id DESC`. It is immutable, so a keyset cursor stays valid while the job refreshes
  incidents (ordering by `last_seen_at` made page 2 vanish after a pass). `last_seen_at` is still returned and filterable. A keyset walk is a snapshot of the order, not of the data: an incident opened after page 1 was read has a newer `first_seen_at` and appears *ahead of* the cursor, so a client that wants it re-reads page 1. The MCP `list_incidents` tool uses the same order.
- **Auto-resolve**: when the condition clears, the next pass resolves the row (`resolution=auto`). A later detection opens a **new**
  row, so every episode keeps its own first/last seen and count. A failure with no recurrence clears itself after 24 h.
- **Human**: `POST /incidents/{id}/acknowledge` (open only) and `/resolve` (open or acknowledged). `cronhub:manage`, elevated
  session, `Idempotency-Key`, `If-Match "v<n>"`, audit in the same transaction (`humanChange` with `TransactionalReplay`). The
  `version` moves only with the lifecycle, so the ETag a client read stays valid while `last_seen_at` and `occurrences` advance.
- A **manually resolved** condition that still holds is not reopened. State kinds (runner, assignment, unknown attempt) reopen once
  the one-hour hold has passed. Event kinds reopen only for an attempt newer than the resolution (`greatest(last_event_at,
  resolved_at)` of the latest resolved incident of the same subject) and count only those events, so old failures that are still
  in the 24 h window are neither re-counted nor re-announced.
- **Clock**: the derivation and a human resolution both use the database clock (`clock_timestamp()`; tests inject a fake clock), so
  the hold cutoff and `resolved_at` come from one source.
- `GET /incidents/{id}` carries the ETag `"v<n>"` for `If-Match` but is `Cache-Control: no-store` and never answers `304`:
  `last_seen_at` and `occurrences` change without the version, so a version validator would serve them stale.
- Reads are scope-checked on every route; an id of another scope is 404, exactly like a missing one.

Why `cronhub:manage` and not a new permission: a new permission changes the manifest's approved set and the role defaults for every
deployment. Acknowledging is an operational decision of the same weight as reconciling an unknown attempt (`manage`).

## 3. Alerts

Webkit at the pinned commit gives plugins `Deps.Notify.Send(ctx, tx, Notification)` (capability `notify`, a `NotificationType`
declared by the plugin, relative link only) and `Deps.Directory` (capability `core_read: group_members_public`). Both are used; no
core change is needed.

- One notification per **(scope, kind)**, not per incident and not per recipient: it counts the incidents opened since the last
  one and names up to three. The plan (line 115 and CH12) asks for *grouped* alerts, so grouping by (scope, kind) is deliberate;
  1 000 runners going offline are one message per recipient. The plan's *recovery* notice is not implemented (a message when a
  group clears); it is a follow-up, not part of CH12.
- Rate limit: at most one **round** per (scope, kind) per 15 minutes (`incident_notify_state`). Incidents opened inside the window
  wait and are counted in the next round. An open incident is announced; a warning that was acknowledged or resolved before its turn is not. A **critical**
  incident that a user acknowledged or manually resolved before its turn is still announced (an operator action never
  suppresses a critical notification), and `root_new_digest` is announced in every state, including an automatic
  resolution, and is exempt from this rate limit (each new digest goes out on the next pass; digests of one pass share a
  message). Residual: for the other critical kinds an *auto* resolution (the condition cleared, or an operator fixed the
  cause, e.g. a manual run that succeeds or a reconcile) before the round is not announced. Migration 00028 marks the
  historical rows that match this rule as announced, so the upgrade sends no wave of old notifications.
- A **round** is claimed in its own short transaction: the unannounced open incidents are marked `notified_at`, and the count,
  severity and up to three labels are frozen in the state row. The message is then delivered to the eligible recipients in
  user-id order; each batch is one transaction that sends and records `delivered_through` (the last recipient handled) together.
  A failing send rolls the batch back and the next pass retries it; a round that is split over several passes never sends twice to
  the same person, because the progress is committed with the sends.
- **Core limits**: `core_api.notify_send` refuses an inactive or deleted recipient with `22023` and a plugin over `notify_per_minute`
  (default 120, shared by all of the plugin's sends) with `54000`; either would abort a whole transaction. Each send runs in a
  savepoint. `22023` skips that recipient for good (the number skipped is logged per batch). A pass sends at most 60 notifications over all groups, well below the default,
  so a group with more readers continues on the next pass; if the host's limit is lower anyway, `54000` ends the pass cleanly (the
  sends already made are committed, the round resumes next pass, only an info log, no error).
- **Locking**: permission checks run before any lock. The state row is taken `FOR UPDATE SKIP LOCKED` and incidents are claimed by
  id with `SKIP LOCKED`, so the announcement never waits for rows the derivation is writing (and the derivation only waits for the
  short claim): no deadlock between the two jobs, and two replicas do not both deliver one round.
- Groups still cooling down are not selected (the 200-group window is spent only on groups that can send or are mid-round).
- **Recipients** are the members of the workspace group (scope id = group id; at most 500 members are read, in the directory's page order, then sorted by user id; a member who joins mid-round with an id below the progress mark, or beyond the 500 read, is not in that round) who hold `cronhub:read`
  on that scope **at send time** (`Authz.Check` with that user as actor). A revoked member gets nothing; a notification carries only
  the kind, a count and up to three subject names the recipient may already read.
- Without the `notify` or group-member approvals, or without `Deps.Notify`, the plugin stays in-app (incident list and Home) and
  does nothing else; `Init` never fails for it.

Gap in core at this commit: there is no API for "users holding permission P on scope S", so a user who holds a role on the scope
without being a member of the group is not notified (they still see the incident in the app). Role bindings are not readable by
plugins and this ADR does not ask for them.

## 4. Home overview

`GET /cronhub/overview?scope_id=` returns, for that scope only: open incidents by severity and the acknowledged count, the five
latest unresolved incidents, enabled runners online/offline/unknown (90 s, as the dataset) and disabled, and the five latest failed
attempts of the last 24 h. The Home tab (route `/cronhub/dashboard`, label "Home") links each counter to the matching list and
reads the next 24 hours from the existing `GET /cronhub/calendar`; the old counters stay as "Totals".

## 5. MCP

`list_incidents` and `get_incident` (read-only, `cronhub:read` on the exact `scope_id` of the call, strict input, 50 rows at most).
They mirror the dataset authorization (permission check on the exact group, then a query pinned to that group) but read the table
directly because incidents are rows, not aggregates. They return the same fields as the list without `detail`, `scope_id` or
`version`. The host limitation in [CH12.md](CH12.md) applies unchanged: a scope-bound token cannot list contributed tools.

## 6. Inventory on and off (plan lines 110 and 135)

The plan says CronHub must not depend on Inventory: no `plugin_read`, no FK, "turning Inventory off still works", and a link is
optional and shown only when permitted. CronHub therefore declares `requires: []`, no `plugin_read` and no required service, and
the incident code never looks a service up. A test asserts the manifest and runs the same flow with the host publishing no
services and with a services registry that must not be queried. If a link to an Inventory resource is added later it must be an
optional stored reference rendered only after a permission check, and the same test is the guard.

## 7. Limits and the incremental pass (CH14 F7)

The first version read every attempt finished in the last 24 h on each pass (CTE `fin`). At 1 000 runners and 502 800 attempts per
day that was a sequential scan of `execution_attempts` and a hash join to `execution_targets`: 2.1-3.5 s per pass (threshold I3 is
1 s). The pass is now **incremental**, with exactly the same result.

**Why not a `finished_at` watermark.** The rule is "a failure counts until the next success of the same job and runner", and
`finished_at` is not commit order: a Local runner that was offline reports a result hours or days later with the time the work ended
(only clamped to be after its tick and not in the future), and results of different attempts commit in any order. A scan "from the
last watermark minus a lookback" can therefore miss an attempt for any lookback we could choose, and a missed success keeps an
incident open, a missed failure opens none. The incremental state is written **by the result path, in the transaction that
finishes the attempt**, so it is commit-consistent by construction and needs no overlap bound.

**State** (migration 00017, derived data only; dropping the tables loses nothing):

| Table | Holds | Written by |
|---|---|---|
| `incident_events` | one row per failing attempt (`failed`, `timed_out`, `missed`) finished in the last 25 h that no later success of its (job, runner) has ended: attempt, scope, env, job, runner, kind, execution, runner name, `finished_at` | `ledger.Ingest` via `MirrorFinished`, same transaction as the attempt update |
| `incident_pair_state` | the newest success of each (job, runner) finished in the last 25 h | the same statement; it only moves forward (`greatest`) |
| `incident_pass_lock.reconciled_at` | when the pass last rebuilt both tables from the attempts | the pass |

A success deletes the events it ends (everything of that pair with `finished_at <=` the success: the last success only moves forward,
so those failures can never count again) and a failure older than the last success is not recorded. So the event table holds only
failures that can still matter, which is a handful of rows at 500 000 attempts, not 7 % of the attempts. Every pass prunes rows older
than 25 h (the 24 h lookback plus an hour, so a slightly lagging pass clock never meets pruned state).

**Derivation.** `incidentReconcileSQL` is the old statement with `fin`/`ok`/`ev` replaced by one `ev` CTE over the two tables: the
events finished in (now - 24 h, now] and newer than the pair's last success. Everything after `ev` (floors, raw, grouped, conds, the
resolve/refresh/open CTEs) is textually identical to the full derivation, and a unit test compares the two texts. The full
derivation is kept as `incidentFullReconcileSQL`: the oracle of the equivalence test and the reference the reconciliation repairs
against (the job itself never runs it). Pass lock, HA single owner, notification rounds, manual-resolve hold, floors and keyset paging
are unchanged. `attempt_unknown` still reads the `unknown` attempts through `attempts_by_status` (tens of rows) and the state kinds
are unchanged.

**Reconciliation.** A pass first runs `incidentRebuildSQL` (in a savepoint, inside the pass transaction) when any of these holds: the state was never rebuilt;
the last rebuild is `incidentReconcileEvery` (1 h) old or in the future (a clock step); or **this process is younger than 15 minutes**
(every pass of a process's first 15 minutes, counted from `Init`, i.e. after a deploy or pod restart, rebuilds, because a replica of an older build, still running during a rolling upgrade or
started again after a rollback, finishes attempts without mirroring them, and a stored `reconciled_at` of a few minutes ago says nothing
about that). The statement re-derives both tables from `execution_attempts` for the last 25 h and inserts what is missing, fixes what
differs and removes what no attempt backs. It is safe next to the result path (one snapshot; an event commits with its attempt; a pair row
is changed only if it still holds the value the snapshot saw). Rows it had to change inside the window are counted as drift: a Warn log
(`reason=state_drift`, `count`) and `incidentStats.Repaired`; the first (building) reconciliation reports none.

A rebuild that fails (statement or lock timeout) is undone alone: the pass logs a Warn (`reason=reconcile_failed`, `err`), does not retry for
five minutes (process and database), and derives from the state it has, so incidents never freeze behind a rebuild that cannot finish.

**Choice of the 15-minute window.** The window only has to cover the overlap of a rolling upgrade or restart with a replica of an older build (minutes).
Everything beyond it is bounded by the guard below and by the hourly reconciliation, so a longer window would only cost: a rebuilding pass reads the window once
(about 1.4-2.0 s at 500 000 attempts per day), which is above the I3 limit of 1 s, so for the first 15 minutes after each deploy or restart the pass is slower than I3.
Steady state is unaffected.

**Guard against a vanished event.** The one thing the state tables must not do is end a live failure for no reason. A non-rebuilding pass therefore
checks what it auto-resolved: an `attempt_failed` or `tick_missed` incident whose newest event (the attempt in its detail) is still inside the 24 h window and
for which the state has no success of that event's own (job, runner) at or after it. A success of another runner of the job does not end it. Only a success
of that pair or the window ends such an event, so this means the state lacks something the attempts have (an old replica finished it). The pass then undoes
its derivation, rebuilds, and derives again, so the incident stays open as an all-old fleet would keep it
(`TestIncidentOldReplicaFailureIsNotResolvedByTheNewBuild`, `...NotEndedByAnotherRunnersSuccess`). The guarantee is limited to that: it looks at the newest event of the
incident, and an incident that has several pairs resolves only when all its events are gone, so the newest event's pair is the one that has to have a success. The reverse
error, an old replica finishing a *success* that the state lacks, keeps an incident open a little too long (it never closes one wrongly); the young-process rebuild and
the hourly reconciliation bound it. Drift is expected only from such replicas, manual SQL on `execution_attempts`, or a restore; its extent is bounded by the first minutes
of a process and then by one reconciliation interval. Every state writer takes row locks in the order events, then pair rows (the result
path deletes the events a success ends before it upserts the pair; the prune and the rebuild touch events first), so none deadlock with another.

**Equivalence.** `TestIncidentIncrementalPassEqualsFullDerivation` runs randomized attempt streams (a fixed list of seeds by default, so a run is reproducible; `CRONHUB_EQUIV_SEED=<n>` replays one,
`CRONHUB_EQUIV_RANDOM=1` draws a fresh seed, which is how `-count=N` explores more) (two scopes, jobs x runners; failed,
timed_out, missed, succeeded, cancelled, skipped, unknown; `finished_at` anywhere in the last 26 h, i.e. late and out-of-order commits,
ties at the same instant, unknown attempts that finish later; clock steps up to 30 h so windows expire and holds lapse; manual resolve
and acknowledge between passes). At every step it runs the full derivation and the incremental pass from the same database state, one in
a rolled-back transaction and the other committed (chosen at random, so the history continues from either), and asserts equal pass
counters and an identical incidents table (every column except the random id and `notified_at`). It also asserts that a rebuild
changes nothing (the result path kept the state exact) and that a repeated pass changes nothing. `TestIncidentReconciliationRepairsDrift`
deletes, invents and moves state rows and checks that the reconciling pass equals the oracle. Domain of the equivalence: a `finished_at` is
not later than the instant of the pass that reads it (ingest clamps to the clock, and the pass uses the database clock); a success a
few milliseconds ahead of the pass clock (replica clock skew) ends its pair's failures one pass earlier than the oracle would, which
is the right answer a moment sooner.

**Measured** (1 000 runners, 100 jobs, 497 683 attempts finished in 24 h, PostgreSQL 16, one throwaway database; `incident-bench`):

| | before (full) | after (incremental) |
|---|---|---|
| steady-state pass p50 / p95 / max | 2.57 s / 3.52 s / 3.52 s (n=10) | 0.01 s / 0.02 s / 0.02 s (n=30) |
| EXPLAIN ANALYZE execution | 2 131 ms, seq scan of `execution_attempts` | 3.6 ms, no scan of `execution_attempts` |
| reconciliation, first / hourly p50 / p95 | - | 1.7 s / 1.4 s / 2.0 s (n=30) |

I3 (<= 1 s, no sequential scan of `execution_attempts`) holds for the pass; the hourly reconciliation does read the window once, so a
reconciling pass costs about what the old pass did, once an hour. Cost of the result path: two extra statements per finished attempt (an index range delete of the events a success
ends, and primary-key lookups plus one upsert); they are skipped for statuses that feed no state (cancelled, skipped, policy denied).

**Rolling upgrade and rollback.** A replica of the previous build keeps working on the new schema (it ignores the tables and scans the
window as before) but does not mirror what it finishes. The new build copes with it: every pass of its first 15 minutes rebuilds the state, the guard
above never lets an unmirrored failure be resolved, and the hourly rebuild follows. After a rollback and a new upgrade the new process again rebuilds on
each pass for its first 15 minutes, whatever `reconciled_at` says; setting it to NULL forces one rebuild on a running process.

The bench numbers above were measured locally on a throwaway database seeded by `incident-bench` (the jobs and runners inserted by SQL, `-runs 30` after,
the default 10 before); they are in `docs/load/results/2026-12-23-incidents-f7/`. They were not re-run in the full `scripts/load.sh incidents` stack.

One replica runs a pass at a time (a row lock on `incident_pass_lock`; the plugin's database role cannot call advisory-lock functions, which
the E2E run showed). Migration 00016 (`attempts_recent_finish`, built `CONCURRENTLY` in its own no-transaction file, with the Up dropping the index
`CONCURRENTLY IF EXISTS` first because a failed concurrent build leaves an INVALID index that `IF NOT EXISTS` would skip forever) is no longer
used by the pass; the reconciliation's scan prefers a sequential scan at this volume, and the index still serves the Home overview. It is kept (an
index drop is not part of this change).
