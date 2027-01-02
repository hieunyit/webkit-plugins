# CronHub

**English** · [Tiếng Việt](README.vi.md)

CronHub is a Webkit plugin for governed scheduled and manual jobs executed by
Linux runners. Its API-backed dashboard shows scoped runner, job, revision,
settings, execution, and log state. The backend also retains the observations
and status endpoints.

Guides, decisions and lab evidence: [documentation index](docs/README.md). Paged at night during the pilot: the
[on-call guide](docs/pilot/oncall.md).

## Control plane

Users with the relevant Webkit permissions can manage runner bindings, scope
catalog/policy settings, and job revisions. A job is created or revised against
an advertised task and policy version, submitted for review, approved by a
separate reviewer, then published. Published jobs may be paused and resumed, manually run,
or rolled back to a prior published revision (rollback creates a new revision
that follows approval and publication). Operators can inspect execution
attempts and logs, or cancel attempts. Changes require reasons, elevated
authorization, audit records, idempotency keys, and version preconditions.

Useful API resources are `/api/v1/cronhub/dashboard`, `runners`, `catalog`,
`settings`, `jobs`, and `runs`, each scoped with `scope_id`. Revision history is
under `/api/v1/cronhub/jobs/{id}/revisions`; attempt output is under
`/api/v1/cronhub/attempts/{id}/logs`. Write routes cover runner binding,
re-enrollment, disable/revoke, settings, job creation/revision, approval,
publish, rollback, pause, resume, run, and attempt cancellation. See
[the OpenAPI contract](api/cronhub.openapi.yaml) for request shapes and
permissions.

Incidents (CH12, [ADR](docs/architecture/CH12-incidents.md)): the `cronhub.incidents` job derives, every minute, `attempt_failed`,
`attempt_unknown`, `tick_missed`, `runner_offline`, `runner_reenroll_required`, `local_offline_expired`, `pause_unacknowledged`, `runner_root_withheld` (warning: an enabled runner offers no root work, with the cause in `detail.cause`, while an active root script or root catalog job targets it; migration 00031) and `runner_launcher_unavailable` (warning: an enabled runner reports `profile.launcher: false` while it is a target of an active script or root revision, or advertises `catalog_launcher/1` without `task_launcher/1` while it is a target of an active catalog revision) incidents from the ledger and the machine state. `GET /cronhub/incidents` (keyset-paginated, filters
`status`, `severity`, `kind`, `env`, `job_id`, `runner_id`, `last_seen_at_after/before`, `q`) and `GET /cronhub/incidents/{id}` (ETag
`"v<n>"`, no-store, never 304) need `cronhub:read` on the exact `scope_id`; an incident of another workspace is `404`. An incident is deduplicated by
workspace, kind and subject, resolves itself when its condition clears (a later detection opens a new one), and a person can
`POST /incidents/{id}/acknowledge` or `/resolve` (`cronhub:manage`, elevated session, `Idempotency-Key`, `If-Match`, audited).
`GET /cronhub/overview` feeds the Home tab. With the `notify` and `group_members_public` approvals the plugin sends one in-app
notification per workspace member who holds `cronhub:read` at that moment, per (workspace, kind), at most every 15 minutes, with a
count; without them incidents stay in the app. Read-only MCP tools `list_incidents`, `get_incident`, `list_scripts` and `get_revision_summary` check `cronhub:read` on the
exact `scope_id`. CronHub does not depend on Inventory (no `requires`, no `plugin_read`), so it works with Inventory on or off.

Every error is `application/problem+json` with a stable `code`
(`validation_failed`, `permission_denied`, `not_found`, `etag_mismatch`,
`if_match_required`, `invalid_state_transition`, `unavailable`, ...). A `422
validation_failed` lists `errors[]` entries with a JSON `pointer` for a body
field (for example `/schedule`) or a `parameter` for a query parameter (for
example `scope_id`). An Authz denial is `403`; an Authz infrastructure failure
is `503`. A holder of `cronhub:approve` may approve their own revision
(recorded as `approval_kind: self`, audit action `cronhub.self_approve`) unless the workspace requires a second person
(below). The runner protocol reads only the status code of an error.

A workspace can require a second person with the setting `self_approval` (Settings tab, or `PATCH /cronhub/settings`
with `cronhub:manage`, an elevated session, `If-Match`, `Idempotency-Key` and a reason):

| `self_approval` | An independent approver is needed for |
|---|---|
| `allowed` (default) | nothing: authors may approve their own revision |
| `forbidden_privileged` | a managed script; a catalog entry that a target marks as root, or that targets a machine opted in to managed scripts or root whose runner is too old to mark entries |
| `forbidden` | every revision |

Independent means the approver wrote neither the revision nor, for a script revision, the script version it pins. The
server checks at approve and again at publish (`409 independent_approval_required`), so tightening also covers approved
revisions that are not published yet; create a new revision (or roll back again) and have someone else approve it.
Published jobs keep running: a job published before the tightening can still be started manually, with new
arguments. After tightening, review the jobs whose published revision has `approval_kind: self`
(`GET /cronhub/jobs?approval_kind=self` filters on the latest revision only), and also those with
`script_author_approved: true`, which are stored as `independent`. The audit entry of a settings change records
`previous_self_approval` and `self_approval`. Limits: whoever may change the settings can loosen it again (visible in the audit trail, not
prevented). "Runs as root" for a catalog entry is what the runner reports, checked when approving and publishing; an
entry that turns root on the machine after publication is not re-checked (`root_new_digest` still fires).

`jobs`, `runs`, `runners` and `catalog` are keyset-paginated: `page_size`
(default 50, maximum 200), `page_token` and optional `include_total=true`; the
response is `{items, next_page_token, total_size?}` and `next_page_token` is
absent on the last page. Each list has one stable order (jobs and runs newest
first, runners by name, catalog by runner and task) and the token is bound to
`scope_id`, so a tampered token or one replayed for another scope is `400
invalid_request`. A request without paging parameters returns the first page,
so callers that need every row must follow `next_page_token`. The dashboard
counters are still computed per request over the scope's attempts.

List filters (all optional, all inside the caller's `scope_id`, and bound into
the page token, so a token replayed with other filters is `400`):
`jobs` takes `latest_state`, `mode`, `env` and `q` (slug substring); `runs`
takes `status`, `trigger_kind`, `runner_id`, `job_id`, `created_at_after`
(inclusive) and `created_at_before` (exclusive); `runners` takes `enabled`,
`revoked`, `env` and `q` (name substring). Enum and UUID filters accept a comma
list. A bad value is `422 validation_failed` with `errors[].parameter`; an
unsupported parameter is `400`.

`GET /jobs/{id}` and `GET /executions/{id}` read one record (`scope_id`
required, `404` outside the scope). `ETag` is the standard strong `"v<n>"`;
send it back as `If-Match` (`"v3"`) on job writes and answer `If-None-Match`
with `304`. The job version is the job's `version`; the execution ETag is only
a change token, cancel uses the attempt `version` from `attempts[]`. The job
detail has no count of machines still to acknowledge a pause: the schema does
not record per-machine acknowledgements.

Log download: `GET /attempts/{id}/logs/download` streams the stored (already redacted) output as a `text/plain`
attachment (`attempt-<id>.log`, `no-store`). It needs `cronhub:download` and `cronhub:logs` on the exact workspace,
checked on every request (no long-lived URL survives a revoked permission), and each download is audited as
`cronhub.download_log` in the same transaction as the read: if the audit fails nothing is sent. `cronhub:download`
is granted to the owner and editor default roles and not to viewer (`plugin-cronhub.md` line 98, `cronhub-ui.md` line 37).
The UI shows the button only with both permissions and fetches it through the shell client's `downloadBlob`.

Pause and resume (`POST /jobs/{id}/pause` and `/resume`, `cronhub:manage`, elevated session, `If-Match`, audited as
`cronhub.pause` and `cronhub.resume`) are a central request: scheduling and machine claims stop while paused, and
publishing a new revision also clears a pause. Resume keeps the single-owner guarantees
([plugin-cronhub.md](docs/plans/plugin-cronhub.md) lines 39-48 and 62):

- Ticks that fell inside the pause are skipped, never replayed: the schedule cursor moves to the resume instant and the
  scheduler starts at the next minute. A pause is a deliberate stop, not a misfire, so no execution or `missed` record
  is created for it; the audit chain records who paused and resumed and why.
- Attempts are not touched. Queued attempts that the pause cancelled stay cancelled, a running attempt keeps its lease
  (pause and publish drain, they do not kill: a started attempt runs to its own `max_run_seconds`; cancel, archive, a
  workspace catalog or policy change, re-enroll, revoke and disable still stop it),
  and an unknown attempt stays unknown until an operator reconciles it, so the runner it holds still blocks new ticks
  (`skipped_overlap`). Ownership rows and the active revision are not changed.
- Only a paused job resumes (409 `invalid_state_transition` otherwise); a stale version is 412, a missing `If-Match`
  428. Whoever holds `cronhub:manage` may resume, including the person who paused (there is no second-person rule in
  the plan for operational controls); machine identities cannot.

The revision history `GET /jobs/{id}/revisions` uses the same `page_size`, `page_token`
and `include_total` (newest revision first); its token is bound to the scope and
the job. The old `limit`, `before` and `next_before` are gone.

## Runner enrollment and task catalog

A user who holds `cronhub:manage` on the workspace first registers a runner by
name and environment (no service account, role or role binding: the core
manages the runner's identity, and the credential carries `cronhub:runner`
itself). The response contains a short-lived, one-time enrollment token. Use it
on the runner host with the enrollment command in the [Linux runner guide](cmd/webkit-runner/README.md).
The runner generates its private key locally and stores credentials in its
protected persistent state directory. Delete the enrollment token after use.
To recover from a lost enrollment/renewal response or revoked credentials, an
administrator re-enrolls the binding and issues a fresh token; stop the runner
before enrolling again.

Every runner request is authorized in two steps: the Webkit host
authenticates the credential and client certificate before the plugin sees the
request, and CronHub calls `Machines.RequireInTx` once, as the final gate of its
transaction, after its writes and under row locks held until commit. A runner's
credential only reaches its own binding; another runner's ids answer like unknown
ones (see `docs/architecture/managed-scripts.md` §2.3).

Task execution is constrained by a local runner catalog. Each configured entry
pins a task ID/version and policy ID/version to a locally installed executable,
arguments, working directory, uid/gid, timeout, and output-capture choice. The
server dispatches only catalog references; it does not provide commands or
install executables. Heartbeats advertise catalog IDs and versions, and scope
settings and published revisions must be compatible with an enabled runner.
The bundled `report-v1` program is a harmless fixed-output lifecycle smoke
example. It does not represent a production task catalog. Captured output is
disabled by default and should be enabled only for output safe for authorized
log readers.

### One-line install endpoints (server side)

The server embeds the four runner packages (deb and rpm, amd64 and arm64) and the installer template, and serves them for
the one-line install described in [the design](docs/architecture/runner-oneline-install.md). Routes, under `/api/v1`:

| Route | Auth | Content |
| --- | --- | --- |
| `GET /cronhub/install.sh` | public | the installer, rendered with the package version and the SHA-256 of the four packages |
| `GET /cronhub/install/ca.pem` | public | exactly one certificate, the CA of the setting `cronhub.install_ca_pem`, re-encoded as canonical PEM |
| `GET /cronhub/install/packages/{name}` | public | one of the four package names (no other name), with ETag and Range, streamed |
| `GET /cronhub/install/info?scope_id=` | `cronhub:manage` on that workspace | `available`, `public`, `runner_version`, `origin`, `ca_sha256` for the register dialog; 404 for a deleted workspace |

The public routes are on by default. The plugin-wide settings (`PATCH /api/v1/plugins/cronhub/settings`, or Admin > Plugins) are `cronhub.install_public` (false
turns the three public routes off: 404), `cronhub.install_origin` (a bare `https://host[:port]`, where Webkit itself ends TLS; empty
means the UI uses the page origin) and `cronhub.install_ca_pem` (one CA certificate for a self-signed or private-CA server; text around it
and CRLF are ignored, a chain is reduced to its one self-signed CA, anything else is refused). There is no size, rate or duration cap
on a download; each write of a package has an idle deadline of about 30 s, so a reader that stops reading is dropped and does not hold
one of the plugin's 64 request slots.

Build: `scripts/build-runner-packages.sh VERSION plugins/cronhub/backend/runnerdist` builds the packages and copies the installer
template and `SHA256SUMS` next to them (VERSION is the `version` of `plugin.yaml`). Only `backend/runnerdist/.keep` is committed;
the rest is ignored by git and embedded with `go:embed`. **The build that embeds them must see untracked files**: the staging of
`scripts/lib/stage-webkit.sh` copies the plugin directory with `tar`, so it does; a build from `git archive` or from a released Go module
zip drops them. Then the server still starts and serves everything else, and `info` answers `available: false` (the register dialog
falls back to the token-only dialog). The four packages are about 27 MB in total.

## Local Compose check

From the repository root, start the isolated Webkit integration stack:

```sh
./scripts/compose-test.sh --keep
```

It clones the selected Webkit branch to a temporary directory, stages the
CronHub plugin there, builds Webkit, and starts Webkit, PostgreSQL, Redis, and
Mailpit with an empty database. It checks host health, anonymous API rejection,
and SPA routing; it does not enroll a runner or run a job. It serves HTTPS with
a throwaway CA; open `https://localhost:28443/cronhub/jobs` (trust the server CA it
prints, or accept the warning). It builds the runner packages into a temporary
directory and copies them into the staged plugin (needs `go`; nothing lands in the worktree), so the demo
serves the one-line install, and it checks that `ca.pem`, `install.sh` and a
package are served and consistent. Create a local test administrator and
receive the invite in Mailpit with:

```sh
./scripts/create-test-admin.sh admin@example.test "CronHub Test Admin"
```

Open `http://localhost:28025` to follow the invite. The helper obtains the
retained temporary Webkit path from the compose script. It also (re)sets the
plugin settings `cronhub.install_ca_pem` (the demo server CA) and
`cronhub.install_origin` (the demo origin) in the demo database; a real deployment sets them with
`PATCH /plugins/cronhub/settings` from an elevated admin session.

To install a runner from the demo: sign in, open Runners, press **Register runner**,
and paste the command of the dialog (pinned to the demo CA) as root on a Linux host
that can reach the demo origin (`WEBKIT_TEST_PUBLIC_HOST`/`WEBKIT_TEST_BIND` open it
to another machine). The script prints these steps at the end. The script prints the
exact cleanup command; it removes the test database volume. The stack uses
development-only keys and settings and is not a production deployment recipe.

Build and run backend tests from this directory with:

```sh
go test -race -p 1 ./backend/...
```

For runner build, install, enrollment, hardening, and recovery instructions,
see [cmd/webkit-runner/README.md](cmd/webkit-runner/README.md).

## Frontend

The UI follows the Webkit frontend standard (`web/AGENTS.md`, `docs/ai/frontend/*`) and the CronHub UI plan.
Source is `frontend/src`; `frontend/api/schema.d.ts` and `schema.zod.ts` are generated from
`api/cronhub.openapi.yaml` with Webkit's `gen-api` and must not be edited by hand.

- Workspace scope: the shell's scope is the core scope reference `cronhub.cronhub_group:<id>` (what `/me/permissions?scope=`
  and the permission cache use, as for any plugin scope type); the CronHub API takes the plain id as `scope_id`.
  `frontend/src/lib/scope.ts` is the only place that converts. Roles bound only to a workspace therefore work: routes and
  the menu entry are open to every signed-in user (no system-wide `cronhub:read` exists to test before a workspace is
  chosen), the workspace list comes from `GET /cronhub/scopes` (the workspaces the caller can read; core's group
  listing needs its own permission), and the page checks `cronhub:read` on the selected workspace: waiting state, a
  403 state, or a retryable error if permissions could not be loaded. A bare workspace uuid is not a scope. The API enforces every
  permission regardless.
- Routes (pages are lazy; per-workspace `cronhub:read` is checked by the page): `/cronhub` (redirects to the dashboard), `/cronhub/dashboard`,
  `/cronhub/incidents`, `/cronhub/jobs`, `/cronhub/jobs/:jobId`, `/cronhub/scripts`, `/cronhub/scripts/:scriptId`, `/cronhub/executions`, `/cronhub/executions/:executionId`,
  `/cronhub/runners`, `/cronhub/settings`.
- Lists use `ListPage`/`DataTable` with filters, search, `page_size` and `page_token` in the URL (keyset pagination).
  Jobs filter by revision state, distribution, environment and name; executions by status, trigger, runner, job and
  created-at window; runners by enabled, revoked, environment and name. Changing a filter drops `page_token`, and a
  `422` with `errors[].parameter` is shown against the matching filter.
- Detail pages read one record: `GET /jobs/{id}` (created time, pause reason) and `GET /executions/{id}` (`revision_number` of the revision it ran, targets and
  attempts; cancel sends the attempt's own `version` as `If-Match`). A `404` shows "not found" without a retry. The
  number of machines still to acknowledge a pause is not shown: the API has no such data.
- Scripts tab (managed scripts, ADR section 8): the list and the script page show metadata (slug, interpreter, version,
  SHA-256, size, parameters contract) to every reader. The source of a version and the side-by-side diff are asked from the
  API for every user, and shown only when it answers with `content` (`cronhub:write` or `cronhub:approve`); a metadata-only
  answer is a normal state, and the diff request is not made without one of those permissions. The editor is a plain
  monospaced textarea (no extra bundle). A password-style line (422 `script_contains_secret`, tier `warning`) shows the
  lines and needs an explicit acknowledgement before the same content is sent again with `acknowledge_secret_warning`; the
  blocking tier and the hidden-character 422 (with its line number) only show where to fix the text. Space-like characters
  (U+00A0, U+3000, U+2000-200A, ...) are drawn as `U+XXXX` markers in the viewer, the diff and the editor notice. A `429`
  from the diff endpoint (4 concurrent per process, 1 per actor) shows a busy message with a retry button.
  Script jobs (B6, commit e024536, PR #18): the job revision editor takes task kind "script" with a script and version
  picker (revoked versions disabled), `run_as` limited to the accounts every target offers (root with a red warning), and
  typed arguments from the parameters contract. The approve dialog shows the interpreter, digest and account of the
  revision, the side-by-side diff against the active version (or the full source of a new script; both only for holders of
  `cronhub:write` or `cronhub:approve`), and the contract and argument changes. The Manual-run dialog takes typed inputs for
  the manual parameters, sent as `arguments`.
- Writes go through `useCronHubMutation`: scope, `If-Match` (standard strong ETag `"v3"` through `versionIfMatch`),
  an `Idempotency-Key` reused for retries of the same payload, and distinct messages for
  403/404/409/412/415/422/428 by problem `code`. Forms use `FormDialog` + zod; a 412 keeps local edits
  (`useConflict412`); state-changing actions ask for a per-dialog reason and a `ConfirmDialog`.
- Permissions: approve `cronhub:approve`, cancel `cronhub:cancel`, publish/rollback `cronhub:publish`, run
  `cronhub:run`, write `cronhub:write`, logs `cronhub:logs`, log download `cronhub:download` (needs `logs` too), runner admin/pause/resume/settings/reconcile
  `cronhub:manage`. While
  permissions load, actions stay hidden and no "denied" state is shown. The API remains the authority.
- A central job's time zone is sent only for central jobs. Timestamps use the active locale and name their zone.
- Enrollment tokens are shown once in a dialog, kept in component state only, and cleared on close, scope change
  and unmount. Runner registration asks only for a name, an environment and a reason; the runner detail shows who registered it (`enrolled_by`, shown as the user id).
- Tests run inside a Webkit checkout, not standalone: `scripts/test-webkit-host.sh` syncs the
  plugin into Webkit and runs `npm test --prefix web -- cronhub` (vitest) next to lint, typecheck, build,
  `check:i18n` and `check:budget`.

## Data retention

The execution ledger is kept for a fixed 30 days (not configurable), the same period as the log archives. The
`cronhub.archive_reconcile` job (every 5 minutes, one run at a time across replicas by the Webkit job lease) deletes an
execution when it is older than 30 days and **finished**: every target has an attempt, every attempt has `finished_at`
set (a terminal status), and the newest finish is more than 30 days ago. Everything that hangs off it goes with it, child
first in one short transaction per batch: lease renewals, online claims, attempt results, attempt log chunks, execution
events, attempts, targets, the execution. A batch is capped by attempts (1 500, the real cost of a delete), not by
executions, because a fan-out execution can hold thousands of attempts and a statement over 10 s is cancelled by the
database; an execution larger than that is cut into slices of whole targets over several transactions. A pass keeps taking
batches for up to 10 seconds, so the drain follows the database speed: about 9 000 attempts per pass, 2.6 million a day,
about 1.8 times the growth of 1 000 runners ticking every minute (measured on a 2 CPU container with full child rows; see the
pilot runbook). A backlog after the upgrade drains over several 5 minute passes. `FOR UPDATE SKIP LOCKED` keeps two sweepers from conflicting.

- Unfinished work is never deleted however old it is: an execution with a queued, claimed, running, cancel-requested or
  unknown attempt, or a target with no attempt yet, stays whole. An `unknown` attempt stays until someone reconciles it,
  so its age is not bounded by the 30 days. A parent of a rerun stays until its rerun is deleted.
- Audit records are not touched (Webkit's policy). Log archives keep their own 30 day expiry (logstore); incident state
  keeps 25 h; resolved incidents and root first-start records are kept.
- After the 30 days an execution id in an old incident's detail, in a bookmark or in an audit entry no longer resolves: the
  execution page and the log routes answer 404, the history and dashboard lists simply no longer show the run. The daily executions dataset (`cronhub.execution_daily`) covers at most 30 days, the retention: a request for 31 days is
  `out_of_range` (it was 31 days before).
- A Local report of a tick older than 30 days (a replay of one already deleted, or a first report that arrives that late)
  is answered `duplicate` so the runner clears its spool, and is dropped: no execution, no attempt, no `root_first_starts`
  row, so a root run in it opens no `root_new_digest` incident. What remains is one audit entry
  `machine_local_report_expired` (job, revision, event id, tick time, outcome, the `run_as` the runner reported and, from
  the revision, the root mark or script digest; never the report body) and one warning log line with the key `reason`.
- Migration 00035 adds two indexes (`CONCURRENTLY`) for the age scan and the rerun reference.

## Current limitations

- Task source is the runner-local versioned catalog only, as the pilot plan specifies. Inline script, Git, and bundle sources are out of scope for the pilot and need a separate ADR.
- Job modes: Manual, Central and Local (offline, see [the ADR](docs/architecture/local-mode.md)). Local is off per workspace until an operator sets `offline_max_seconds` in the settings.
- Upgrade notes: **fresh installs only** (no deployments before 2026-12-28); upgrade notes start from this version and describe only what still applies to future upgrades. Roll out in this order: migrations and every server replica first, runners after (a replica that has not been upgraded does not know a new column or setting). Upgrade each runner through a drain (`webkit-runner drain --wait`, install, `systemctl start webkit-runner`; see the runner README), because a plain restart turns every run in flight into `unknown`. A change to the capability approval hash (`capabilities` or `limits` in `plugin.yaml`) leaves CronHub `pending_approval` until a super admin re-approves it in Admin > Plugins (see the notes below). A Manual run follows the job's overlap policy: under the default `skip`, a Manual run requested while the job still runs on that machine is recorded `skipped_overlap`. The Down sections of migrations 00018 and 00019 refuse to run while scripts, script revisions or self-approvals exist; they are for fresh databases and tests, not for production rollback.
- Claim plan (migrations 00032-00034, 00037): the claim statement reads the runner's own open attempts (`runner_id = $1` through the partial index `attempts_open_by_runner`; the target's runner is always checked). `execution_attempts.runner_id` is NOT NULL since 00037, which assumes a database whose attempts all carry it. Report: `docs/load/report-2026-12-29-claim-plan.md`.
- Upgrade notes (MCP script tools, M1): `plugin.yaml` lists the read-only MCP tools `cronhub.list_scripts` and `cronhub.get_revision_summary` (metadata and governance labels only; never script content or arguments) in `capabilities.mcp_tools`. **This changes the capability approval hash: after the upgrade CronHub is `pending_approval` and stays disabled until a super admin re-approves its capabilities in Admin > Plugins.** Schedule that approval with the deploy; the plugin's jobs, runner API and data are unaffected once it is approved. There is no migration; rolling back to an earlier build needs another approval for the same reason. While it is `pending_approval` the runner API and jobs are gated too, so runners cannot renew their 120 s leases: an attempt still running at deploy time ends `unknown` (and blocks its runner until reconciled) if approval takes longer than its lease. Approve right after the rollout, or deploy when no long run is in flight, and reconcile any `unknown` attempts afterwards.
- Upgrade notes (job workers, CH14 rerun4): `plugin.yaml` adds `limits.job_workers: 3` (standard-tier default 2; Webkit clamps it to the core ceiling `jobs.concurrency`, default 4, so a deployment with `jobs.concurrency` below 3 gets that lower value). Reason: `cronhub.dispatch` and `cronhub.incidents` run every minute and `cronhub.archive_reconcile` every 5 minutes, so three jobs can be due together and a Webkit job worker at its cap skips one and acks it, which then waits for the next redispatch. **`limits` is part of the capability approval hash: after the upgrade CronHub is `pending_approval` and stays disabled until a super admin re-approves it in Admin > Plugins** (or the deploy's approval snapshot carries the new hash). Schedule that approval with the deploy, as for the M1 note above; the same runner-lease caution applies while it is pending. No migration, no API change; rolling back needs another approval. The root fix (a cap-skipped job must not be acked) belongs to Webkit core.
- Upgrade notes (plugin DB pool, CH14 E1): `plugin.yaml` adds `limits.db_pool: 8` (standard-tier default 4; the Webkit ceiling `plugins.max_db_pool` defaults to 8, so no core change is needed, and a deployment that lowered the ceiling gets the lower value). The host transaction gate (`backend/txgate.go`) admits pool-1 transactions per replica, so the default pool of 4 gave 3 slots and the synchronized 5-minute burst at 1 000 hosts queued at the gate until the Webkit concurrency cap of 64 answered 503. With 8 there are 7 slots per replica and 16 plugin connections for two replicas (plan the PostgreSQL `max_connections` budget for them: 8 per Webkit pod, up to `plugins.max_pods`; with `plugins.provisioning: external` the role script from `server migrate --plugin-sql` has a `CONNECTION LIMIT` of pool x `plugins.max_pods` + 2, so 82 instead of 42 at 10 pods). **`limits` is part of the capability approval hash: after the upgrade CronHub is `pending_approval` and stays disabled until a super admin re-approves it in Admin > Plugins** (or the deploy's approval snapshot carries the new hash); while it is pending the plugin is gated and serves nothing. **Approval does not resize a running pool:** Webkit recomputes the limits (`ApplyApproval`) only at startup and builds the pool once, and CronHub's gate sizes from the live pool, so after approving in Admin > Plugins the running pods keep pool 4 and 3 gate slots (Admin shows `db_pool` 4) until restarted. After the approval, restart the Webkit replicas one at a time (rolling), then check `webkit_plugin_db_pool_max{plugin="cronhub"}` is 8 on every replica. The exception is a deploy whose approval snapshot (`approval_mode: git`, the committed `plugins.capabilities.json` embedded in the build) already carries the new hash: Webkit approves it in its prepare step before it computes the limits and builds the pool, so the pods start at 8 and need no restart. **Order with `plugins.provisioning: external`:** at migrate time Webkit sizes the role from the manifest value 8 whatever the approval state, and `server migrate` fails (`CONNECTION LIMIT 42, want at least 82`) while the role is still at 42, so run `server migrate --plugin-sql`, have the DBA run the regenerated role script, then `server migrate`, deploy, approve, rolling restart. The connection budget grows by 4 per Webkit pod (4 to 8); `serve` refuses to start when the planned budget (`db.expected_replicas` x connections per pod + `db.reserved_conns`) exceeds 100 % of `max_connections` or of the app role limit, see the `db connection budget` startup log line. Schedule the approval with the deploy, as for the notes above; the same runner-lease caution applies. No migration, no API change; rolling back to a build without `db_pool` needs another approval.
- Upgrade notes (one-line install endpoints): `plugin.yaml` adds `capabilities.public_routes` (three anonymous `GET` downloads under `/cronhub/install`, each with a reason) and `capabilities.settings` (`cronhub.install_public`, `cronhub.install_origin` and `cronhub.install_ca_pem`, listed one by one). **This changes the capability approval hash: after the upgrade CronHub is `pending_approval` and stays disabled until a super admin re-approves it once in Admin > Plugins** (or the deploy's approval snapshot carries the new hash). While it is pending, every CronHub route is gated, the runner API included, so runners cannot renew their 120 s leases: apply the runner-lease caution of the notes above (approve right after the rollout, or deploy when no long run is in flight, and reconcile any `unknown` attempts afterwards). No migration; rolling back to a build without these capabilities needs another approval. Any later public route or setting needs one more. The public downloads are on by default; `cronhub.install_public=false` turns them off.
- Operator setting (CH14 E4, pilot): set Webkit `plugins.breaker.cooldown: 1m` (env `WEBKIT_PLUGINS_BREAKER_COOLDOWN=1m`). The Webkit defaults are `plugins.breaker.threshold` 20 failures in `plugins.breaker.window` 1m, first `cooldown` 5m doubling up to `max_cooldown` 1h, `reset_after` 30m, `max_recoveries` 5, `auto_recover` true. In the CH14 re-run 5 a host stall of 10-20 s tripped the breaker and every runner request was refused for the full 5 minutes (D2 63-98 % in the two disturbed runs); a 1-minute first cooldown shortens that outage and the breaker still doubles on a repeated trip. This is a Webkit core setting, not a plugin manifest field, and it needs no plugin approval.
- Upgrade notes (script jobs, B6): migrations 00024 (incident kind `root_new_digest`, a short table lock on `cronhub.incidents` and `cronhub.incident_notify_state`) and 00025 (partial index on `job_revisions (script_version_id)`, built `CONCURRENTLY`). No manifest change. Script revisions only target runners that advertise `managed_script/1` with the interpreter and the account in their heartbeat profile (R3); until runners do, script jobs cannot be written and nothing changes for catalog jobs. The Local grant of a script revision uses the snapshot format `cronhub-local-snapshot/2`; catalog grants keep format 1, so held grants are not re-offered on upgrade. The wire contract R3 implements is in the ADR, section 6.9.
- Machine protocol (R3 and R4, migration 00026): the result body and the Local report body take an optional `reason` (`kill_switch` with `failed` or `policy_denied`, `launcher_unavailable` with `policy_denied`, `config_refused` with `policy_denied` (migration 00030: the runner's host checks refused an account, a catalog entry or a root directory), `draining` only on the Local report with `skipped_overlap` or `missed`; anything else is 422 `/reason`). It is stored in `attempt_results.reason` and shown as `reason` on the attempts of the execution detail. Every claim reply carries `job_id` (and `scheduled_for`, the tick, for a scheduled run); the launcher checks `allow_root.job_ids` against it. Server first, runners after: migration 00026 only widens two CHECKs and adds a nullable column.
- Result reason `config_refused` (migration 00030): `attempt_results_reason_check` is replaced by the same CHECK with `config_refused` added (`NOT VALID`, no table scan), and the reason enum of the result and Local report bodies and of the execution detail gains the value. The runner sends `config_refused` with `policy_denied`. Down clears the reason of rows that carry it (status and log stay). The execution detail shows the reason of each attempt.
- Upgrade notes (catalog launcher, server part of runner-privilege.md Phase 1): no migration. The heartbeat accepts and stores the advisory capability `catalog_launcher/1` (the runner will advertise it whenever its catalog model is `launcher`, up or down; `task_launcher/1` keeps meaning "launcher reachable"). It is shown in `capabilities` of the runner list and detail; nothing is offered or refused on it. The incident `runner_launcher_unavailable` now also covers catalog targets: an enabled runner with `catalog_launcher/1` and without `task_launcher/1` that is a target of the active revision of a live catalog job. A runner without `catalog_launcher/1` (in-process, the default) raises nothing. No heartbeat profile member is added. Upgrade the server before runners advertise it.
- Upgrade notes (root catalog entries, T13): no migration. The heartbeat's catalog items may carry `root: true` (an entry that runs as uid 0) and the runner then adds `catalog_root/1`; revision reads gain `root_target_ids`, the catalog list gains `root`, and a Central start or Local report of a marked entry writes `root_first_starts` (code reference `catalog:<task>@<version>/<policy>@<version>`) and opens `root_new_digest` like a root script. Upgrade the server first: a server that refuses the heartbeat gets the same body again and the runner logs it; a runner that does not send `catalog_root/1` is refused at the heartbeat (protocol floor) and has nothing stored. The mark is advisory (the runner's own claim, ADR section 4.3).
- Protocol floor (no migration, no deployments exist): `POST /cronhub/runners/{runner_id}/heartbeat` answers 422 with code `runner_protocol_too_old`, and records nothing (no catalog, capability, profile or last-seen update), to a heartbeat that has no profile or lacks `slots/1`, `long_run/1`, `cancel_signal/1`, `catalog_root/1`, `catalog_digest/1` or `root_withheld/1` (and `local_overlap/1` or `local_run_as/1` next to `local_schedule/1`). Every runner of this release sends all of them; the runner logs the refusal with its code. Upgrade the server first, then the runners. The server logs the refusal at most once a second. `local_sync` applies the same floor to the capabilities stored by the last accepted heartbeat: below it (a binding that never sent an accepted heartbeat stores none) it answers the same 422 and records nothing, so an old Local runner cannot look online through `last_seen_at`. The current runner syncs only after an accepted heartbeat.
- Authorization review fixes (migrations 00027 and 00028): `root_new_digest` (and a user acknowledge or manual resolve of any critical incident) no longer suppresses the notification; `root_new_digest` is announced in every state and is not coalesced to one message per 15 minutes. 00027 builds one small partial index `CONCURRENTLY` on `cronhub.incidents` (no transaction, additive). 00028 marks the existing acknowledged or manually resolved critical incidents and every non-open `root_new_digest` as already announced, so the upgrade sends no wave of old notifications. Re-enrolling a runner now also clears its stored capabilities and profile until the new machine's heartbeat. The script fetch route serves a runner that is only a target of the active revision (not yet holding a claim) only when the claim would offer it the revision (`managed_script/1`, `profile.root` for a root script, job not paused). No API shape or manifest change.
- A task attempt holds a 120 s lease that the runner renews; the lease never passes the claim + the revision's `max_run_seconds` (60-21600, the workspace `max_run_cap_seconds` caps it) + 120 s. A lost lease ends as `unknown`. An `unknown` attempt blocks its runner (nothing new is claimed and nothing is retried) until an authorized user reconciles it: `POST /cronhub/attempts/{id}/reconcile` (`cronhub:manage`, recently elevated session) records the evidence and the decision (`succeeded`, `failed`, `timed_out` or `cancelled`; only `cancelled` for an attempt that never started), keeps the history and releases the runner. The Executions list and the execution detail page offer it.
- One active catalog/policy entry per scope; changing settings affects all jobs in that scope.
- Central ticks must be claimed within the scheduled minute; otherwise they are recorded as missed.
- Clock skew (Central scheduling): the scheduler reads the minute from the database clock, while Webkit runs the dispatch job at each minute boundary plus 250 ms by the application server's clock. Keep the application servers and PostgreSQL NTP-synced. To tolerate a small skew, dispatch records minute M as soon as the database clock is within 3 s of M (`dispatchSkewTolerance`); the tick is never claimable or offered before M by the database clock (`scheduled_for_utc<=clock_timestamp()` in the claim). An application clock more than about 3 s ahead of the database still records ticks a run late and they end `missed` (`tick_missed` incidents); fix the clock, do not raise the window. A Central tick first recorded in its last 3 s (a late dispatch run, a Webkit retry, a replica catch-up) is recorded `missed` (before the tolerance it was queued for its remaining seconds and then missed). An application clock behind the database only delays the dispatch (ticks are recorded late, as before). No migration; upgrade replicas in any order. An old replica never records a tick early and has no claim gate, so a runner it serves can see an early tick (recorded by a new replica) as claimable and is answered 409 for up to 3 s, because the claim event would precede the tick and the ledger refuses it; the runner retries on its next poll and nothing starts early. A pause, supersede or publish inside the 3 s window cancels that minute's tick as `disallowed` once it is due.
- Lists are paginated (page_size up to 200) but an execution detail returns all its targets in one response, and pause acknowledgement per machine is not recorded, so the UI cannot show pending acknowledgements yet.
- Free-text search (`q`) is a substring match without a trigram index, fine for the pilot's per-scope sizes.
- The Discovery (observations) tab and draft preview UI from CH04/CH10 were removed with the demo frontend; backend observations remain. Deferred.
- Incidents (CH12): drift is not derived (no drift result is stored yet); a user holding a role on a workspace without being a member of its group sees incidents but is not notified, because plugins cannot list role holders; acknowledge and resolve need `cronhub:manage` (no separate permission); the derivation is incremental (the result path keeps two small state tables of the last 25 hours, rebuilt from the attempts once an hour; a process rebuilds them on every pass of its first 15 minutes, so a replica of an older build running next to it is tolerated, see the ADR section 7). The Home tab is a CronHub tab, not a Webkit home widget: the pinned SDK has no dashboard-widget extension.
- Deviations from the plan that are not built yet:
  - The Calendar tab is a read-only agenda of the upcoming runs of published central and local jobs (`GET /cronhub/calendar`, window of at most 31 days, computed in each job's own time zone); it is a preview, not a record of what ran. Maintenance windows do not exist in the product yet, so nothing is overlaid. The execution timeline on the detail page is built from the fields the API already returns (planned instant, creation, attempt start and finish), not from a state-transition log.
  - No count of machines still pending acknowledgement of a pause or disable, because the API has no per-machine acknowledgement data.
  - Registering, re-enrolling, revoking and disabling a runner need `cronhub:manage` on the workspace and nothing else; the UI shows the 403 message when the caller lacks it.
- Runner enrollment requires Webkit core machine authorization (`machine_tx`, hieunyit/webkit PR #89). `go.mod` pins the Webkit release `v1.1.0` (it has PR #219, core-managed runner identity, and `module.GroupScope` with `scope.deleted`, PR #223), and `plugin.yaml` asks for `webkit_compat: ">=1.1.0 <2.0.0"`; it includes per-job leases (`module.JobHandler.Lease`, PR #183), the two-transaction machine request (PR #184, migration `202612291000`) and `module.NoReplayStore()` (#175). The harness checks out the same tag.
- The UI-to-runner end-to-end suite (`scripts/e2e.sh`, `e2e/`) runs a real runner container against a TLS/mTLS Compose stack; the plain `compose-test.sh` stack still has no runner.
- The one-line install E2E (`E2E_INSTALL=1 scripts/e2e.sh`, `e2e/tests/08-one-line-install.spec.ts`, CI job `install-e2e`) registers runners in the UI and pastes the dialog's own command, as root, into systemd containers (Ubuntu 24.04, Rocky 9; `docker-compose.install-e2e.yml`, **privileged**). It checks: install, Phase 3 and Online; a smoke job; a re-run exits 0; Re-enroll with `--reenroll`; a wrong pin stops before `install.sh` with nothing installed; and a command minted before its workspace was deleted fails at enroll with the listed causes. It needs `go` (it builds the packages) and Docker that allows privileged containers.
- Upgrade notes (ledger retention, migration 00035): two indexes built `CONCURRENTLY` on `job_executions` (no transaction, additive). Server first; no runner change, no API change, no `plugin.yaml` change (no new approval). The first passes after the upgrade delete everything older than 30 days in batches, so expect extra write load on `cronhub.*` for the first hours on a long-lived database. The `cronhub.execution_daily` dataset now accepts at most 30 days (it was 31): a client that asks for 31 gets `out_of_range`. Rolling back to a build without the sweep is safe: the rows already deleted are gone, nothing else changes.
- Upgrade notes (second-person approval, migration 00036): adds `scope_settings.self_approval` with the default
  `allowed`, so nothing changes until a workspace picks another value. No `plugin.yaml` change (no new approval) and no
  runner change. Upgrade **every replica** before setting `forbidden_privileged` or `forbidden`: a replica of an earlier
  build does not check it, and for the same reason rolling the application back stops the enforcement (the column stays).
- Upgrade notes (Webkit core pin `v1.0.0` to `edd1355`, core-managed runner identity): registering a runner no longer needs a service account, a role or a role binding; the caller needs `cronhub:manage` on the workspace (an elevated session only when the deployment turns `policies.step_up` on). `plugin.yaml` is unchanged (`cronhub:runner` stays declared as scoped; nobody holds it, the credential implies it) and so is the credential exchange reply. CronHub migration `00038` drops `runner_bindings.service_account_id` and adds `runner_bindings.enrolled_by` (display only: the runner keeps running when that user is disabled). Run `webkit migrate` before the new binary (core migrations `202612291600` and `202612291601`). Breaking: `POST /cronhub/runners` rejects `service_account_id`. Runners enrolled under the old identity keep authenticating (the core no longer checks their service account), so they need no re-enroll. A runner id stays bound to its first workspace, environment and protocol. CronHub never deletes a workspace itself (core deletes the group) and core publishes no event for it, so CronHub cannot revoke the runners of a deleted workspace. Runners renew their credential every 12 hours for as long as they run, so they do not stop by expiry: only a revoke (by a manager of that scope or a global admin) or disabling the plugin stops them. A core fix is planned. (Superseded by the workspace-deletion note below once the pinned core publishes `scope.deleted`.) Migration `00038` Down is lossy: credentials enrolled after the upgrade have no service account, so an old binary cannot serve them.
- Upgrade notes (Webkit core pin `cab6066` to `v1.0.0`): no `plugin.yaml` or capability change (no new approval) and no CronHub migration. Webkit adds core migrations `202612291400`-`202612291402` (jobs and event deliveries: `unregistered_since`, wake-up trigger) and `202612291500` (`core_api.audit_append` refuses `changes` above 1 MiB): run `webkit migrate` before the new binary (Helm does it in its hook). A replica that claims a job its build does not register now puts it back instead of spending an attempt. With the chart's PrometheusRule enabled, `WebkitAuditPluginPending` warns when more than 2 000 plugin audit entries (all plugins) stay queued for 10 minutes; CronHub's audited writes are refused at `plugins.audit_max_pending` (default 10 000 per plugin, not new). In production a `WEBKIT_KEYS_PAGE_TOKEN` under 32 bytes now refuses the start even with `config.strict=false`. The other 1.0.0 changes are in the core's `docs/guides/upgrading.md`; which of them a deployment still needs depends on the core commit it runs.
- Upgrade notes (workspace deletion, Webkit core `scope.deleted`): deleting an IAM group now keeps the data, stops the work and hides the workspace. The core revokes the group-backed runner credentials in the deletion transaction and publishes `scope.deleted` (payload `{"module":"iam","kind":"group","id":...}`); CronHub's scope provider declares `GroupScope()` and subscribes to the event (`cronhub.scope_deleted`, at-least-once, once per cluster, unordered). The handler is one set-based `UPDATE`: every job of that workspace that is neither paused nor archived gets the same pause an admin sets (`pause_requested_at`, reason `workspace deleted`, requested by the nil uuid as the system marker, `version` +1) and one audit entry `cronhub.scope_deleted` (actor `system`, `paused_jobs` count) is written; a repeated delivery matches no row and writes nothing, and a job a person paused keeps that pause. A paused job is not scheduled, a queued attempt of it is not offered and is cancelled by the next reconcile, and a claimed attempt that has not started is never started; a run already started drains (managed-scripts.md 2.4) but can no longer reach the server because its credential is gone. **Central jobs stop at once. A Local-mode runner does not:** its credential is revoked, but it keeps firing the snapshot it already holds, offline, until that snapshot's `valid_until` (at most `offline_ttl_seconds` of the revision), and what it runs is spooled and can never be reported, so those runs leave no record on the server. An admin who needs an immediate stop on Local-mode hosts must stop the runner service on those hosts (`systemctl stop webkit-runner`). Only the core's own event pauses jobs (events from a plugin, `Source` not empty, are ignored, and the statement also requires that the group no longer exists). Every admin write to the deleted workspace (create, revise, approve, publish, run, resume, runner and settings changes) answers 404; reads of the kept data stay for holders of system-wide roles (since Webkit `a4c308a` the role bindings on the deleted workspace are deleted with it). A deleted workspace derives no incidents (offline runners, unacknowledged pauses, missed ticks and so on), and its open incidents resolve at the next pass; runner bindings are not touched by CronHub (the core revokes the credentials). History, logs and audit stay and age out with the 30-day retention. The scope provider no longer lists or resolves a scope id that only `cronhub.runners` know (the former historic-scope fallback is removed): a deleted workspace is gone from Get, List, the workspace picker and `GET /cronhub/scopes`, and CronHub reads only live groups from `core_api.groups_public` (the plugin needs the `groups_public` read it already declares). No migration. **`plugin.yaml` adds `capabilities.events_subscribe: ["scope.deleted"]` and `users_public` to `capabilities.core_read` (the runner list shows who registered a runner by name: `GET /cronhub/runners` items gain `enrolled_by_name`, null when the user no longer exists; `enrolled_by` keeps the id). Both are part of one release, so one re-approval covers them, and they change the capability approval hash: after the deploy CronHub is `pending_approval` and stays disabled until a super admin re-approves it in Admin > Plugins** (or the deploy's approval snapshot carries the new hash); while it is pending the runner API and jobs are gated, so schedule the approval with the deploy and apply the same runner-lease caution as in the notes above. Rolling back to a build without the subscription needs another approval. The Webkit pin must include the core change that adds `module.GroupScope` and the event, otherwise the build does not compile.
- Upgrade notes (Webkit core pin `b202fa5` to `a4c308a`): no `plugin.yaml` or capability change (no new approval) and no CronHub migration. With the chart's PrometheusRule enabled, the new alert `WebkitPluginPendingApproval` (warning) fires when a compiled plugin has waited 15 minutes for approval of new capabilities, so a later manifest change that leaves CronHub `pending_approval` is reported instead of being found by users; approve it with the deploy as in the notes above. The repository that builds the production image must run `webkit-plugin check` on the committed tree: it fails when `plugins.capabilities.json` does not match the manifests (a capability was added and nobody ran `sync`, or the file was edited by hand), a mismatch that would otherwise show up only after the deploy as CronHub in `pending_approval` with its old capabilities. Deleting a workspace now also deletes, in the same transaction, the role bindings on it (Webkit 2c8849f; each audited as `role_binding.deleted`, cause `group_deleted`): users whose CronHub role was bound only to that workspace can no longer read its kept data, which stays readable to holders of system-wide roles. The host idempotency store no longer keeps a 499 for replay (Webkit 148591e); CronHub's routes use transactional replay or are machine routes and were not affected.
- Upgrade notes (Webkit core pin `a4c308a` to the release `v1.1.0`): no CronHub migration, and Webkit adds no core migration either. `plugin.yaml` now asks for `webkit_compat: ">=1.1.0 <2.0.0"`: a host older than 1.1.0 marks CronHub `failed` (`incompatible`) instead of running it without `module.GroupScope` and `scope.deleted`. The capabilities are the same, but `webkit_compat` is part of the approval hash, so **this change needs a new approval**: run `webkit-plugin sync` in the host repository and commit its `plugins.capabilities.json` (code owner review) with the deploy, or CronHub comes up `pending_approval`, which is gated: its routes, jobs and event handlers stop until a super admin approves it in System › Plugins (the host's `WebkitPluginPendingApproval` alert fires after 15 minutes on v1.1.0, 5 minutes from the next Webkit release). The web packages `@hieunyit/webkit-*` are 1.1.0, and the frontend's peer ranges follow (`^1.1.0`).
