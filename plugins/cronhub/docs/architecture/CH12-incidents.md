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
  wait and are counted in the next round. An incident that was acknowledged or resolved before its turn is never announced.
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

## 7. Limits

Each pass reads attempts finished in the last 24 h once (partial index `attempts_recent_finish`, built `CONCURRENTLY` by migration
00016, a no-transaction file of its own, so an upgrade does not lock `execution_attempts`; the Up drops the index `CONCURRENTLY IF EXISTS` before creating it, because a failed concurrent build leaves an INVALID index that `IF NOT EXISTS` would skip forever) plus every `unknown` attempt, bound
runners and Local assignments. One replica runs a pass at a time (a row lock on `incident_pass_lock`; the plugin's database role cannot call advisory-lock functions, which the E2E run showed). At the scale of the plan's pilot this
is one statement per minute; if the 24 h window grows beyond a few hundred thousand attempts the derivation should move to an
incremental cursor.

**CH14 load-test item.** The 24 h scan is bounded but not incremental: the episode rule (a failure counts until the next success of
the same job and runner) needs the last success in the window, so a plain `finished_at` watermark is not equivalent. Measure the
pass at the pilot size and, if it is slow, add a per-pair summary table updated by the result path instead of widening the scan.
