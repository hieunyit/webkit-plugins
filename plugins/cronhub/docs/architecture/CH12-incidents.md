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
| `attempt_failed` | critical | job | the latest finished attempt of some (job, runner) in the last 24 h is `failed` or `timed_out` |
| `attempt_unknown` | critical | job | an attempt is `unknown` (unreconciled; plan line 61) |
| `tick_missed` | warning | job | the latest finished attempt of some (job, runner) in the last 24 h is `missed` |
| `runner_offline` | warning | runner | an enabled bound runner has not been seen for 5 minutes (the dataset says 90 s; an incident needs a calmer limit) |
| `runner_reenroll_required` | warning | runner | the binding is revoked while an active, unarchived job still targets the runner |
| `local_offline_expired` | critical | job and runner | an unreleased Local assignment is past `valid_until` (plan line 38) |
| `pause_unacknowledged` | warning | job and runner | a pause was requested more than 5 minutes ago and the Local owner has not confirmed it |

Not derived: **drift**. The plan names it, but the tables hold no drift result (observations are stored, not compared), so there is
nothing to derive it from yet. `policy_denied` and `skipped_*` are policy outcomes, not incidents.

## 2. Lifecycle

`open → acknowledged → resolved`, or `open → resolved`.

- **Dedupe key** `(scope_id, kind, subject_key)` is a partial unique index over the unresolved rows. While the condition holds the
  row only moves `last_seen_at` and `occurrences`. Occurrences of event kinds count each failing attempt once (`last_event_at`),
  and an episode starts after the last success, so a new incident never inherits an old one's failures.
- **Auto-resolve**: when the condition clears, the next pass resolves the row (`resolution=auto`). A later detection opens a **new**
  row, so every episode keeps its own first/last seen and count. A failure with no recurrence clears itself after 24 h.
- **Human**: `POST /incidents/{id}/acknowledge` (open only) and `/resolve` (open or acknowledged). `cronhub:manage`, elevated
  session, `Idempotency-Key`, `If-Match "v<n>"`, audit in the same transaction (`humanChange` with `TransactionalReplay`). The
  `version` moves only with the lifecycle, so the ETag a client read stays valid while `last_seen_at` and `occurrences` advance.
- A **manually resolved** condition that still holds is not reopened for one hour unless a newer failing attempt arrives.
- Reads are scope-checked on every route; an id of another scope is 404, exactly like a missing one.

Why `cronhub:manage` and not a new permission: a new permission changes the manifest's approved set and the role defaults for every
deployment. Acknowledging is an operational decision of the same weight as reconciling an unknown attempt (`manage`).

## 3. Alerts

Webkit at the pinned commit gives plugins `Deps.Notify.Send(ctx, tx, Notification)` (capability `notify`, a `NotificationType`
declared by the plugin, relative link only) and `Deps.Directory` (capability `core_read: group_members_public`). Both are used; no
core change is needed.

- One notification per **(scope, kind)**, not per incident: it counts the incidents opened since the last one and names up to three.
  1 000 runners going offline are one message per recipient.
- Rate limit: at most one per (scope, kind) per 15 minutes (`incident_notify_state`). Incidents opened inside the window wait and
  are counted in the next message. An incident that was acknowledged or resolved before its turn is never announced.
- The message and the `notified_at` marks are written in **one transaction**: a failing send rolls both back and the next pass
  retries, so there are no duplicates and no lost alerts.
- **Recipients** are the members of the workspace group (scope id = group id) who hold `cronhub:read` on that scope **at send time**
  (`Authz.Check` with that user as actor). A revoked member gets nothing; a notification carries only the kind, a count and up to
  three subject names the recipient may already read. At most 500 recipients per message.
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

Each pass reads attempts finished in the last 24 h (partial index `attempts_recent_finish`) plus every `unknown` attempt, bound
runners and Local assignments. One replica runs a pass at a time (a row lock on `incident_pass_lock`; the plugin's database role cannot call advisory-lock functions, which the E2E run showed). At the scale of the plan's pilot this
is one statement per minute; if the 24 h window grows beyond a few hundred thousand attempts the derivation should move to an
incremental cursor.
