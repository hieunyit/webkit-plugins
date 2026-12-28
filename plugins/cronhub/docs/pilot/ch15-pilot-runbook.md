# CronHub CH15 pilot: operator runbook

**English** · [Tiếng Việt](ch15-pilot-runbook.vi.md)

**Status: draft for owner review.** Audience: the operators who roll out and run the CronHub pilot. Date: 2026-12-25.
Base: CronHub `origin/master` `96a6df1` (plugin 0.6.0, `limits.job_workers: 3`).

Technical statements come from files of this repository, linked in place. Pilot decisions are the owner's and are labelled
**owner decision 2026-12-24/25**: the 300-host cap and poll 5 s, the R3 acceptance, the waves and the 85 % stop line, Local
off, 2 replicas, Rocky evidence for RHEL and Alma, and the infrastructure defaults of section 2 (approval, database, backups,
distribution, measurement, NTP). The merge of Webkit PR #178 (G1) is a coordinator statement, not in this repository. Where
neither says, the text is marked **to confirm** and collected in section 10. Nothing here is a measurement of the pilot
itself: the numbers are lab numbers from [report-2026-12-25-rerun4.md](../load/report-2026-12-25-rerun4.md) and
[report-2026-12-25-recheck-c20e969.md](../load/report-2026-12-25-recheck-c20e969.md) and gates from
[thresholds.md](../load/thresholds.md).

**On call?** Start with the one-page [on-call guide](oncall.md).

Sources: [plugin README](../../README.md) · [runner README](../../cmd/webkit-runner/README.md) ·
[managed-scripts.md](../architecture/managed-scripts.md) · [runner-privilege.md](../architecture/runner-privilege.md) ·
[local-mode.md](../architecture/local-mode.md) · [CH12-incidents.md](../architecture/CH12-incidents.md) ·
[thresholds.md](../load/thresholds.md) · [rerun4 report](../load/report-2026-12-25-rerun4.md) ·
labs: [r3r4](../lab/r3r4-lab-2026-12-24.md), [launcher](../lab/launcher-lab-2026-12-24.md),
[vm](../lab/vm-lab-2026-12-24.md), [bus denial](../lab/runner-dbus-deny-2026-12-24.md).

## 1. Purpose, scope and go/no-go preconditions

**Purpose.** Run CronHub on a real fleet of at most **300 hosts at `poll_seconds: 5`**, in four waves, and collect the data
that decides whether to go towards 1 000 hosts (section 9).

**In scope.** Central and Manual jobs on the runner-local catalog; managed scripts and root tasks only on machines that opt in
(section 4); incidents and notifications of CH12. Distributions: Ubuntu 20.04, 22.04, 24.04; Debian 11, 12; RHEL, Rocky and
Alma 8 and 9 (systemd 239 or later; see 4.1 for what was proven where).

**Out of scope.** More than 300 hosts; `poll_seconds` other than 5; Local (offline) jobs: **Local mode is NOT enabled in the pilot, which is Central only** (owner decision 2026-12-25; how to keep
it off is in 4.7); container runners (catalog tasks only, no launcher).

### 1.1 Go/no-go: the pilot is BLOCKED until all of these hold

| # | Precondition | Evidence required before wave 1 |
|---|---|---|
| G1 | The Webkit job-queue fix, **Webkit PR #178**, is merged: done, Webkit master `c20e9696dc9c`. It makes a worker that claims a job by id wait for the row lock (`FOR UPDATE` without `SKIP LOCKED`, re-checked after the wait), and moves `redis_published_at` of an entry the worker cannot claim back to now - redispatch + 1 s (only ever earlier), so it is republished after about 1 s plus one dispatcher poll instead of 60 s. | Merge reference `c20e9696dc9c` (owner/coordinator statement; the PR is not in this repository). |
| G2 | The plugin is pinned to Webkit `c20e969` or later (`go.mod`; the harness checks out the same commit). **Met:** pinned to `c20e9696dc9c` by plugin PR #49 (merge `bcbbb18`). | A plugin commit on `master` with the new pin, and its build. |
| G3 | A re-run at **300 hosts, poll 5 s** shows **D2 at 99.5 % or above** (the `thresholds.md` gate; D2 is the share of Central attempts of fast hosts claimed inside their own minute; rerun4 measured 52.25 % and 96.04 % at 300). | A result directory and report in the style of the rerun4 report, with the `core.jobs` dump so that late `cronhub.dispatch` starts can be counted. **Met:** [report-2026-12-25-recheck-c20e969.md](../load/report-2026-12-25-recheck-c20e969.md): D2 **100.00 %** at 300 hosts (1091/1091) and 100 hosts, 0 late job starts. |
| G4 | The deploy approval is scheduled (section 2.2): a super admin re-approves manually in Admin > Plugins right after the deploy (owner decision 2026-12-25; git-mode approval snapshots are not used in the pilot). | Named approver and time window. |
| G5 | NTP is confirmed on every application server and on PostgreSQL, offset under 100 ms (section 2.5). | `chronyc tracking` or `timedatectl timesync-status` output per host. |
| G6 | **One full PostgreSQL backup is taken and one restore test succeeded** (owner decision 2026-12-25, section 2.6). | Backup identifier, restore date and result. |
| G7 | The pre-pilot checklist of 1.2 is complete. | The filled checklist. |

Two notes on G3:

- The D2 value is the [thresholds.md](../load/thresholds.md) gate, >= 99.5 %, for G3 and for the waves (HA drill: H6; the earlier "99 %" was
  approximate). The 300-host re-check on `c20e969` measured 100.00 % (G3 met).
- Rerun4 did not clear every gate at 300 hosts: R3 failed against the 60 % gate and D2 failed. The owner has accepted R3 of
  **73-79 % at 300 hosts** for the pilot, with monitoring (section 5). That acceptance covers R3 only. Every other gate in
  thresholds.md still applies.

### 1.2 Pre-pilot checklist (operator verification, no owner decision needed)

| # | Check | How | Recorded value |
|---|---|---|---|
| P1 | Production PostgreSQL CPU count, RAM and `max_connections` | `nproc`, `free -g` on the DB host; `SHOW max_connections;`. Compare with the lab DB: **12 CPUs / 6 GB, `max_connections` 200** (rerun4 section 2; the lab host was 16 vCPU / 31 GB and also ran the load generator) | |
| P2 | R3 measurement method | R3 is the **10-minute mean** of the CPU of **all postgres processes together** as a percentage of one core (100 % = one core), taken from the **DB host's own CPU monitoring**; the lab used the docker-stats mean, the same unit | |
| P3 | Production `jobs.concurrency` is 3 or more | Webkit core configuration (the plugin's `job_workers: 3` is clamped to it) | |
| P4 | Webkit plugin tier and limits | Expect the `standard` tier with the manifest's `limits.db_pool: 8` (CH14 E1, effective 8 only when `plugins.max_db_pool` is 8 or more; default 8): DB pool 8 (7 gate slots per replica), concurrency 64, rate limit 500 req/s, burst 1 000 ([thresholds.md](../load/thresholds.md)). In Admin > Plugins the CronHub limits must show `db_pool` 8 and `webkit_plugin_db_pool_max{plugin="cronhub"}` 8 on every replica; with 4 either the replica was not restarted since the approval (approval does not resize a running pool, 2.2), or the plugin is still pending approval, or the ceiling `plugins.max_db_pool` is lower. Record any other value | |
| P5 | `notify` and `group_members_public` approvals granted to CronHub | Admin > Plugins (without them incidents stay in the app and nobody is notified) | |
| P6 | 2 Webkit replicas are running | owner decision 2026-12-25 | |
| P7 | `pg_stat_statements` is enabled | `SELECT count(*) FROM pg_stat_statements;` | |
| P8 | The monitoring role of Appendix A is created and its queries run | operator step with a DB superuser, see Appendix A | |
| P9 | Runner binary, `runner.json` and kill-switch files are ready in the organisation's configuration-management tool (4.2) | | |
| P10 | Ubuntu 24.04 hosts (systemd 255) run a runner build whose units set no `User=` or `Group=` | On systemd 255, `User=` (even `User=root`) with `NoNewPrivileges=yes` and seccomp drops `CAP_SETUID`, so the catalog uid drop fails (`setresuid failed: Operation not permitted`). A host with an older unit must replace `/etc/systemd/system/webkit-runner.service` with this release's copy (postinst does not install it), run `systemctl daemon-reload` and restart through a drain (6.3); the launcher units follow from `webkit-runner setup`, which postinst runs. This check applies only to hosts that are **not** flipped (`in_process`); flipped hosts have `CapPrm` and `CapEff` 0, so check P11 there. Verify: `grep CapPrm /proc/$(systemctl show -p MainPID --value webkit-runner)/status` must have bit 7 set (`...e0` with the shipped bounding set; `...60` is the bug). See the runner README "systemd 255 note" | |
| P11 | Phase 2 default flip took effect on every flipped host (Ubuntu 20.04/22.04/24.04, Debian 11/12, Rocky 8/9, systemd 239 or later, not a container, `catalog_exec` not pinned to `in_process`) | `test -f /etc/systemd/system/webkit-runner.service.d/10-catalog-launcher.conf` (the drop-in is present) and `grep CapEff /proc/$(systemctl show -p MainPID --value webkit-runner)/status`: `cap_setuid` (bit 7) must be clear (with the drop-in the value is `0000000000000000`). The runner log at start says `catalog model: launcher (...)`. Three other outcomes are expected: (a) postinst **skipped** the host (other distro, container, `in_process` pin, systemd below 239): no drop-in, CapPrm as in P10, and the postinst output names the reason; the runner logs `catalog model: in_process` only when the host has catalog entries; (b) the flip **ran but a check refused it** (postinst prints "flip did not happen"; for example a host with no catalog entries and no managed-script or root opt-in has no launcher, so nothing is switched): no drop-in, capabilities unchanged, and the message repeats on every upgrade; this is expected and not an error; (c) the drop-in is installed but the runner was **not restarted** (attempts in flight): it takes effect at the next start, so drain and restart it (README "Phase 2 switch") | |
| P12 | Webkit `plugins.breaker.cooldown` is `1m` (CH14 E4, owner decision 2026-12-25) | Webkit core configuration, env `WEBKIT_PLUGINS_BREAKER_COOLDOWN=1m`. Webkit defaults, for the record: `plugins.breaker.threshold` 20 failures, `window` 1m, `cooldown` 5m (doubling), `max_cooldown` 1h, `reset_after` 30m. Only `cooldown` is changed for the pilot. Why: a host or database stall of 10-20 s trips the breaker and, with the default, refuses every runner request for 5 minutes (rerun5 section 7) | |
| P13 | **Phase 3 hosts** (only after the Phase 3 release, not cut yet; skip on a Phase 2 host): the runner is the user `webkit-runner` with no capability | `MAIN=$(systemctl show -p MainPID --value webkit-runner)`; `ps -o user= -p $MAIN` must print `webkit-runner`; `grep -E 'CapEff|CapPrm|CapBnd|Groups' /proc/$MAIN/status` must show all three capability sets `0000000000000000` and `Groups:` empty or only the `webkit-runner` gid (the primary group that `initgroups` adds; any other gid fails); `stat -c '%a %U:%G' /run/webkit-runner` must print `2750 webkit-runner:root`; `test -f /etc/systemd/system/webkit-runner.service.d/20-runner-user.conf`. The runner log at start says `catalog model: launcher (...)`, and the fleet view shows `catalog_launcher/1` (no `in_process` runner with catalog entries outside a container; containers keep `in_process` and are not counted). Expected exceptions: postinst printed "runner-user flip skipped" (the Phase 2 drop-in absent or installed by that same run, so Phase 3 comes at the next upgrade; a system container or the image; a host without catalog entries, or one on an unlisted distribution or systemd below 239 that was flipped to Phase 2 by hand) or "did not happen": the host stays on Phase 2 with P11, and `webkit-runner setup --runner-user --check` names the failing check. With `/proc` mounted `hidepid=2,gid=<webkit-runner gid>` the launcher needs `cronhub-task-launcher.service.d/20-runner-group.conf` (installed by `setup --runner-user`); a runner log line `launcher_peer_refused` means it is missing or the launcher was not restarted. Rollback: `webkit-runner setup --runner-user --undo`, which leaves `/etc/webkit-runner/runner-user.disabled`: later upgrades then print "runner-user flip skipped: the operator rolled Phase 3 back" and keep the host on Phase 2 until `webkit-runner setup --runner-user` is run (it removes the file). | |

If the production PostgreSQL has **fewer CPUs or less RAM than the lab DB** (P1), wave 1 stays at 10 hosts and R3 is measured
and compared with the estimate of 3.3 before wave 2 (owner decision 2026-12-25).

### 1.3 Operator write actions are done in the UI (owner decision 2026-12-25)

CronHub write routes go through `humanChange` (`backend/control.go`): the caller must be a **user** with a session (an actor that
is not a user, or has no session, gets `permission_denied`), and the host authorization (`RequireInTx` with
`RequireElevated: true`, Webkit `go/internal/core/auth/human_tx.go`) accepts only a **logged-in browser (cookie) session** that
has done **step-up (elevated) authentication**, with CSRF protection; a non-elevated session gets a re-authentication error.
**API tokens are refused.** So reconcile, disable, revoke, re-enroll, incident acknowledge/resolve and script-version revoke are
done **in the CronHub UI**, by a user who holds `cronhub:manage` and has just re-authenticated. The API descriptions in section 6
are for reference only.

## 2. Server prerequisites

### 2.1 Webkit pin and plugin build

- Webkit core: the commit pinned in `go.mod` after G2. Machine authorization needs `machine_tx` (Webkit PR #89), already in
  the pinned lineage ([README](../../README.md) "Current limitations").
- Server first, runners after, in every upgrade: the runner protocol is additive and a runner steps down by itself against an
  older server ([runner README](../../cmd/webkit-runner/README.md) "Upgrade notes"). **Upgrade every replica** of the server
  before any runner or any new feature (several README upgrade notes depend on it).
- The Webkit server runs **2 replicas** (owner decision 2026-12-25), because HA (H1-H4) was proven only with 2 replicas at 300
  hosts (rerun4, `ha300`). One replica was not measured and is not used in the pilot.

### 2.2 Plugin approval and re-approval

`limits.job_workers: 3` and `limits.db_pool: 8` (CH14 E1) are part of the capability approval hash ([README](../../README.md) job-workers and DB-pool notes, [plugin.yaml](../../plugin.yaml)).
So is every change to the manifest capabilities (the M1 note: MCP tools).

- After the deploy CronHub is **`pending_approval`** and stays disabled until a **super admin re-approves it in Admin >
  Plugins**. Owner decision 2026-12-25: the pilot re-approves **manually, right after the deploy**; the approval-snapshot path
  of the README (a deploy snapshot that carries the new hash) is **not used in the pilot**.
- Deploy when **no long run is in flight** (owner decision). While pending, the runner API and jobs are gated: **runners cannot
  renew their 120 s leases**, and an attempt still running at deploy time ends `unknown` and blocks its runner until reconciled
  if approval takes longer than the lease.
- **E1 operator step:** the build that adds `limits.db_pool: 8` changes the approval hash, so this deploy needs the same manual approval. **Approving does not resize a running pool:** Webkit recomputes the limits (`ApplyApproval`) only at startup and builds the pool once, and the CronHub gate sizes from the live pool, so the running pods stay at DB pool 4 and 3 gate slots (Admin shows `db_pool` 4) until restarted. After the approval, **restart the Webkit replicas one at a time (rolling)**, then confirm `webkit_plugin_db_pool_max{plugin="cronhub"}` is 8 on every replica before the first 5-minute burst. (A deploy whose approval snapshot already carries the new hash would start the pods at 8 with no restart, but the pilot does not use snapshots, G4.) The lab started its pods at pool 8, so it did not exercise this path.
- **Order with `plugins.provisioning: external`:** at migrate time Webkit sizes the plugin role from the manifest value 8 whatever the approval state, and `server migrate` fails (`CONNECTION LIMIT 42, want at least 82`) while the role is still at 42. Run, in this order: `server migrate --plugin-sql` (regenerates the script), the DBA runs the regenerated role script (`CONNECTION LIMIT` pool x `plugins.max_pods` + 2: 82 for pool 8 and 10 pods, was 42), `server migrate`, deploy, approve, rolling restart.
- **Connection budget:** it grows by 4 per Webkit pod (pool 4 to 8; 8 for CronHub per pod; lab: 43 of 200 at 1 000 hosts). `serve` refuses to start when the planned budget (`db.expected_replicas` x connections per pod + `db.reserved_conns`, against `max_connections` or the app role limit) exceeds 100 %; the startup log line `db connection budget` shows the plan.
- Therefore: deploy in a window with no long run, approve immediately, then reconcile any `unknown` attempt (6.1). Plan the same
  approval for every rollback of the plugin (6.7).

### 2.3 Job workers

- `jobs.concurrency` (Webkit core) must be **3 or more**. Webkit clamps `job_workers` to this ceiling (default 4), so a lower
  value silently gives the plugin fewer workers. `cronhub.dispatch` and `cronhub.incidents` run every minute and
  `cronhub.archive_reconcile` every 5 minutes; with fewer than 3 workers a due job can be skipped and acked, and waits for the
  next redispatch.
- `job_workers: 3` removes the cap-triggered skips only. The `SKIP LOCKED` / confirm race is the Webkit queue bug that PR #178
  addresses (rerun4 section 7). It is the reason for G1-G3.

### 2.4 Database sizing and pool

What the repository gives:

| Item | Value | Source |
|---|---|---|
| Plugin tier | `standard`: concurrency 64 per replica, rate limit 500 req/s, burst 1 000; DB pool 4 by tier, **8 by the manifest** (`limits.db_pool: 8`, CH14 E1: 7 gate slots per replica, 16 plugin connections for 2 replicas) | [thresholds.md](../load/thresholds.md) intro, [plugin.yaml](../../plugin.yaml) |
| Pilot request rate | about 84-87 req/s at 300 hosts, poll 5 s (poll is shortened by up to 20 %, so about 11 % more claims than a fixed poll) | rerun4 section 6; runner README "Burst smoothing" |
| DB cost at 300 hosts | 0.72-0.77 cores (8.6-8.8 ms per request); R3 docker-stats mean **73-79 %** | rerun4 sections 3, 6 |
| Connections | with pool 4: 33 backends at 1 000 hosts (about 21 core pool, 8 CronHub pool, 4 listeners); with `db_pool: 8` (E1): 43 of 200 at 1 000 hosts, 35-42 at 300 (2 replicas); gate: <= 80 % of `max_connections` | [db-profile](../load/db-profile-2026-12-24.md), [E1 report](../load/report-2026-12-27-e1-dbpool.md), R3 |
| Lab DB | PostgreSQL 16, 12 CPUs / 6 GB, `max_connections` 200, `pg_stat_statements` on | rerun4 section 2 |

Rules for the pilot:

- Lab cost at 300 hosts is 0.72-0.77 cores of PostgreSQL CPU on a lab DB of 12 CPUs / 6 GB. Record the production DB CPU, RAM and
  `max_connections` (checklist P1). If production is weaker than the lab DB, wave 1 stays at 10 hosts and R3 is measured before
  continuing (owner decision 2026-12-25). The lab is one host that also runs the load generator, so these are **not production
  sizing** ([thresholds.md](../load/thresholds.md)).
- R3 is measured from the DB host's CPU monitoring (P2); production queries are in Appendix A.
- Enable `pg_stat_statements` on the pilot database: gates R5 and R6 and the diagnosis in section 7 (playbook 6) use it.
- Keep PostgreSQL logging of `deadlock detected` and lock timeouts visible (gate R4).
- Migrations: the 0.6 migrations are additive. 00020, 00023, 00025 and 00027 build indexes `CONCURRENTLY` (no transaction).
  00024 (and 00026) take a short table lock on `cronhub.incidents` and `cronhub.incident_notify_state` to re-add their CHECK
  constraints. Apply migrations outside a burst minute.
  With `plugins.provisioning: external` the plugin role script comes first (2.2, order).

### 2.5 Clock (NTP)

- Application servers **and** PostgreSQL must be NTP-synced. The scheduler reads the minute from the database clock; Webkit
  runs `cronhub.dispatch` at the minute plus 250 ms by the application server's clock. Dispatch tolerates **3 s** of skew
  (`dispatchSkewTolerance`, #40). An application clock more than about 3 s ahead of the database records ticks late and they
  end `missed` (`tick_missed`). Fix the clock; do not raise the window ([README](../../README.md) "Clock skew").
- **Accepted offset (owner decision 2026-12-25): under 100 ms**, on every application server and on PostgreSQL, checked with
  `chronyc tracking` or `timedatectl timesync-status`.
- Runner hosts: credential renewal tolerates a runner clock up to 1 h ahead of the server (a 401 with a warning naming clock
  skew; the runner keeps its credential). Local mode suspends scheduling if the clock differs by more than one minute. Keep
  NTP on runner hosts too ([runner README](../../cmd/webkit-runner/README.md) "Credential renewal").

### 2.6 Backups

**Owner decision 2026-12-25 and go/no-go G6:** before the pilot take **one full PostgreSQL backup** (the database that holds the
`cronhub` schema and the Webkit core audit chain) and run **one successful restore test**. Take a backup again before each
wave's deploy. The rollback rules in thresholds.md B3 ("0 data loss in ledger, audit and logs") were **not measured**: the
rollback drill was not run in rerun4. Treat the application rollback of 6.7 as untested.

## 3. Fleet rollout waves

Waves: **10, 50, 150, 300 hosts**, all at `poll_seconds: 5`. Pick the first 10 to include every distro family of section 4 and
at least one cgroup v1 host (RHEL/Rocky 8, Ubuntu 20.04) if the fleet has one.

### 3.1 Gates used

From [thresholds.md](../load/thresholds.md), unchanged. The owner decided that 300-host runs use the **100-host gates**; there
are no pilot-specific thresholds. Latencies are client-side in the lab. In production, take claim and heartbeat percentiles from the existing Webkit access-log or edge monitoring (CronHub supplies no latency query); D2 and dispatch lag come from Appendix A.

| Gate | Value | Notes |
|---|---|---|
| C1-C6 | no tolerance: no duplicate run, no double lease owner, no wrong target; a dropped attempt ends `unknown`, never `succeeded` | check with the Executions list and incidents |
| D2 | >= 99.5 % of Central attempts claimed inside their own minute; the rest are `missed` / `skipped_overlap`, never lost | production: Appendix A Q1 (note there: production also counts attempts on stopped or draining hosts) |
| D1 | tick to last claim of a non-slow host p95 <= 30 s at 100-300 hosts | rerun4: 18.6-21.5 s at 300 |
| D3 | a dropped attempt reads `unknown` within 120 s lease + 90 s | |
| D4 | client timeouts (8 s) = 0 | |
| D5 | HTTP 5xx = 0 in normal and burst; 429 = 0 at poll 5 | rerun4 at 300: 0 |
| D6 | 401/403 = 0 outside designed probes; 0 UI requests failing for lack of a DB slot | |
| Latency | claim and heartbeat p95 <= 250 ms normal, <= 1 000 ms burst, <= 2 000 ms recovery; start/renew/check and result <= 300 ms normal | rerun4 at 300: <= 79 ms |
| R1 | Webkit replica CPU mean <= 50 % of one core at the 100-host gate (1 000 hosts: <= 150 % mean, <= 300 % p95) | rerun4: R1 passed at every size (1 000 hosts: mean 88-93 %) |
| R2 | Webkit replica RSS <= 1 GiB; growth from end of warm-up <= 25 % | rerun4 at 1 000 hosts: <= 114 MiB; growth was NOT MEASURED |
| D7 | rejections by code are listed; an unexplained code fails the run | list `lease_revoked`, `conflict`, `not_found`, rate-limit codes from the Webkit access log |
| H1-H6 | HA drill with 2 replicas: C1-C6 hold, the survivor takes over within 30 s, single owner of the scheduler and incident pass, leases renewed on replica A are accepted on B, in-flight attempts end by their host or `unknown` within lease + 90 s; per kill at most one minute of Central ticks lost, all recorded `missed` (H6, owner decision 2026-12-25) | run once in wave 4 (3.2) |
| R3 | DB CPU mean <= 60 % (100-host gate). **Accepted for the pilot at 300 hosts: 73-79 %** (above 79 %: investigate and add no hosts; **85 %: stop the rollout immediately**) | monitor, section 5; expected values per wave in 3.3 |
| R3 connections | <= 80 % of `max_connections` | |
| R4 | no replica restart not requested, no `deadlock detected`, no lock timeout | |
| R5 | request-path statements (machine API, UI and API routes): top 8 by total time, mean <= 50 ms; background job statements (retention batches, incident-pass prune) and sampler/collector statements excluded; a statement text shared with a request stays counted (owner decision 2026-12-27) | |
| R6 | retention (`cronhub.archive_reconcile`): each pass <= 10.5 s (10 s budget plus one batch), no failed, cancelled or retried pass (`core.jobs` attempt > 1), both over the whole observation, and attempts older than 30 days falling (or gone) between the start and end of the window; not measured when there is no old history (owner decision 2026-12-27) | `core.jobs` durations and status; count of `cronhub.execution_attempts` with `finished_at` older than 30 days at the start and end |
| I1, I3, I4 | incident pass p95 <= 5 s, no seq scan on `execution_attempts`, dispatch p95 <= 10 s | rerun4 at 1 000 hosts: pass |

### 3.2 Wave table

Observation times (24 h / 24 h / 48 h / 72 h) and the R3 stop line (85 %) are **owner decisions of 2026-12-25**, approved; the
repository itself fixes metrics and thresholds, not soak durations.

| Wave | Hosts | Entry criteria | Observe (owner-approved) | Exit criteria |
|---|---|---|---|---|
| 0 | 0 | G1-G7 met; backups taken; one super admin on call for approval; kill-switch and drain commands rehearsed on one host | - | - |
| 1 | 10 | Wave 0. Mixed distros. Catalog tasks only at first; opt in scripts or root on at most 2 hosts | 24 h, including at least one 5-minute synchronized tick window and one runner credential renewal (24 h credential, renewal from 11 h left) | All gates of 3.1 hold; R3 <= 60 %; 0 open `attempt_unknown` older than 15 min; 0 `runner_offline` not explained; every `tick_missed` explained (clock, deploy, planned stop) |
| 2 | 50 | Wave 1 exit; no open critical incident | 24 h | Same; R3 <= 60 %; D2 >= 99.5 %; claim p95 normal <= 250 ms |
| 3 | 150 | Wave 2 exit; DB headroom confirmed (section 2.4) | 48 h, including one planned drain and upgrade of a subset (6.3) and one replica restart | Same; R3 compared with the estimate of 3.3 (60 % is the gate; the pilot accepts 73-79 % only at 300); D5 = 0, D6 = 0 |
| 4 | 300 | Wave 3 exit; owner informed that R3 will be 73-79 % | 72 h, including the HA drill (kill one replica, [thresholds.md](../load/thresholds.md) H1-H6; the pilot has 2 replicas) | Same, with R3 **<= 79 %** (owner acceptance, rerun4 measured 73 and 79 %), no latency or error symptoms, D2 >= 99.5 % (G3 repeated on real traffic) outside the HA drill; during the drill H6 applies |

**R3 rule (owner decision 2026-12-25), one rule everywhere in this document:**

| DB CPU (R3) | Action |
|---|---|
| up to 60 % | normal through wave 3 |
| 73-79 % at 300 hosts | accepted, monitored |
| above 79 % | investigate (playbook 6) and **add no hosts** |
| **85 % reached** (the 10-minute mean, evaluated continuously) | **stop the rollout immediately** |

Also stop adding hosts and open the section 7 playbooks if any of: D5 > 0 or D6 > 0 in a normal or burst minute; D2 below
99.5 % over a wave; any C1-C6 breach.

**Taking hosts out of a wave:** never stop the service (that turns runs in flight into `unknown`). Drain the host (6.3), then
disable its binding (6.5). Disable revokes the runner's credential immediately: from then on the server refuses every request from that runner. CronHub does not cancel running attempts at that moment, but the runner can no longer renew their leases. Within one lease (about 2 minutes) it kills each running task, and the attempt ends `unknown` and must be reconciled. Disable therefore interrupts running work, as the confirmation dialog in the UI also says. Always drain the host first (6.3) and disable only a stopped, drained runner. Bringing it back needs Re-enroll (6.5). Neither deletes data.

### 3.3 Expected R3 per wave (estimate, not a measurement)

Method. Rerun4 measured the docker-stats mean of PostgreSQL CPU (100 % = one core) at two sizes: **100 hosts: 39 %** (29.5 req/s,
12.9 ms of DB CPU per request, 0.38 cores) and **300 hosts: 73 % (`run300`) and 79 % (`ha300`)** (84.2-87.3 req/s, 8.6-8.8 ms per
request, 0.72-0.77 cores). The request rate is proportional to hosts (about 0.28-0.30 req/s per host at poll 5 s). The cost per
request falls with size, so two estimates are given: interpolate the per-request cost linearly between 100 and 300 hosts and
multiply by the request rate, and interpolate R3 linearly between the two measured points. Below 100 hosts the per-request cost is
held at the 100-host value (12.9 ms). That is a **lower bound**, not a ceiling: the cost per request rises at small sizes and the fixed background (dispatch, incident pass, UI polling) is not in the request-rate product, so the 10- and 50-host values are **floors**.

| Hosts | Estimated R3 (docker-stats mean, % of one core) | Basis |
|---|---|---|
| 10 | at least about 4 % (floor; idle background not measured) | 0.295 req/s per host x 10 x 12.9 ms |
| 50 | at least about 19 % (floor) | 0.295 x 50 x 12.9 ms |
| 150 | **47-51 %** | linear in R3: 39 + 0.25 x (73 to 79 - 39) = 47.5 to 49; request-rate method: 43 req/s x 11.8 ms = 51 |
| 300 | 73-79 % (measured) | rerun4 `run300`, `ha300` |

Use: at each wave compare the observed R3 with the estimate. From wave 3 on, an observed value more than 10 percentage points above the
estimate is a finding to explain before the next wave (waves 1 and 2 are exempt from this rule because their values are floors; production DB, other load on the DB host, poll interval). The estimate
has two measured points only; it is not a gate and it is replaced by the first real measurement (wave 1 on a DB weaker than the lab,
checklist P1).

## 4. Host install per distro family

### 4.1 What was proven where

| Family | Versions | Evidence | Open |
|---|---|---|---|
| Ubuntu | 20.04 (systemd 245, cgroup hybrid, kernel 5.4), 22.04 (249), 24.04 (255, kernel 6.8) | container lab 19/19 each ([r3r4](../lab/r3r4-lab-2026-12-24.md)); VM lab on 20.04 (hybrid); VM lab on 22.04.5 (cgroup v2, apt): fresh install, upgrade, rollback, reboot, renewal and mixed-version stand-in PASS, real backend NOT-RUN ([Dec 29 lab](../lab/phase3-vm-lab-2026-12-29-rocky9-jammy.md)) | 24.04 not in a VM; 22.04 has no SELinux (AppArmor: no denials seen, no CronHub profile); 20.04 is cgroup hybrid: memory limit does not bound swap (4.6) |
| Debian | 11 (247), 12 (252) | container lab 19/19 each | no VM guest run for Debian 11 or 12 |
| Rocky | 8 (systemd 239, cgroup v1, SELinux enforcing, kernel 4.18), 9 (252, dbus-broker) | container lab 19/19; VM lab on Rocky 8 after the PR #29 fix: 18/19 (R13 fails its coverage criterion only; 0 allowed) ([vm](../lab/vm-lab-2026-12-24.md)); VM lab on Rocky 8.10 with SELinux enforcing: runner-user flip, runs, labels and no CronHub AVC PASS ([Dec 28 lab](../lab/phase3-vm-lab-2026-12-28.md)); VM lab on Rocky 9.9 with SELinux enforcing and cgroup v2: the same proofs PASS, plus reboot and mixed-version stand-in ([Dec 29 lab](../lab/phase3-vm-lab-2026-12-29-rocky9-jammy.md)) | SELinux only the targeted policy with default booleans (dontaudit off in the lab), an unconfined service domain (the product ships no SELinux module); Rocky 9 real backend NOT-RUN in a VM |
| RHEL, Alma | 8, 9 | **not tested directly**; the docs treat them with Rocky ([managed-scripts.md](../architecture/managed-scripts.md) host table) | Owner decision 2026-12-25: **Rocky lab results are accepted as evidence for RHEL and Alma.** Caveat: only Rocky 8.10 and Rocky 9.9 were lab-tested in a VM with SELinux enforcing (targeted, default booleans); Debian 11 had no VM run |

All hosts need systemd 239 or later and `/run/dbus` (the unit does not start without it, `status=226/NAMESPACE`). A host
without systemd (a container) runs catalog tasks only.

### 4.2 Common steps (all families)

**Distribution (owner decision 2026-12-25):** the runner binary, `runner.json` and the kill-switch files are rolled out with the
organisation's existing configuration-management tool. Files and what the runner README says about them:

| File | Owner and mode |
|---|---|
| `/usr/local/bin/webkit-runner` | root-owned, protected from changes by other users (with its parent directories); no mode is given |
| `/etc/systemd/system/webkit-runner.service` | same (a copied unit overrides the packaged one and must carry the bus-hiding lines, or the runner exits 7) |
| `/etc/webkit-runner/runner.json` | same |
| `/var/lib/webkit-runner` (state directory) | root-owned, mode `0700`, created before enrollment, persistent |
| `/usr/local/libexec/cronhub/report-v1` (smoke task) | root-owned, mode `0755` |
| `/etc/webkit-runner/deny-scripts`, `/etc/webkit-runner/deny-root` | **any content, owner or mode** (a file that cannot be checked counts as present); manage them as present or absent files in the tool |
| the enrollment token file, for example `/run/webkit-runner.enrollment` | root-only; never managed by the tool; deleted after enrollment |

A deb and an rpm can be built but are neither signed nor published
([runner README](../../cmd/webkit-runner/README.md) "Packages", which also lists what was not tested); the manual steps below are the README's
install by hand. On
RHEL, Rocky and Alma `sudo` has no `/usr/local/bin` in its `secure_path`, so every command below uses the full path
`/usr/local/bin/webkit-runner`.

1. **Pre-checks.** `test -d /run/dbus` must succeed; if not, install the distribution's dbus package first. Search
   catalog executables and the scripts they call for bus clients (the `grep -lE` of the runner README "Upgrade notes",
   "Bus hidden"). Dry-run each catalog executable once in the new sandbox with the `systemd-run` command given there.
2. **Binary and files.** Install `/usr/local/bin/webkit-runner`, the unit
   `/etc/systemd/system/webkit-runner.service`, and `/etc/webkit-runner/runner.json`, all root-owned and protected, with
   their parent directories. Build: `CGO_ENABLED=0 go build -trimpath -o /tmp/webkit-runner ./cmd/webkit-runner` from the
   plugin directory ([runner README](../../cmd/webkit-runner/README.md) "Build and configure"). Create the state directory:
   `sudo install -d -m 0700 /var/lib/webkit-runner`. On Debian and Ubuntu also add the `needrestart` rule (6.3).
3. **Binding and token.** In CronHub, bind a runner name and environment to a dedicated Webkit service account; the response
   holds a short-lived one-time enrollment token. Put the token in a root-only file (or standard input), never in
   arguments.
4. **Enroll and start.**
   ```sh
   sudo systemctl daemon-reload
   sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json
   sudo /usr/local/bin/webkit-runner setup --catalog-launcher --config /etc/webkit-runner/runner.json
   sudo /usr/local/bin/webkit-runner enroll --token-file /run/webkit-runner.enrollment
   sudo systemctl enable --now webkit-runner.service
   ```
   With catalog entries outside a container the first `setup` exits 9 (expected) and the second command is required:
   without it the runner refuses to start (exit status 8). Otherwise `setup` exits 0; skip the second command.
   Remove the token file afterwards.
5. **Verify.** The runner shows `online` in the Runners list within a heartbeat (15 s); its capabilities and profile are on
   the runner record. Run the harmless `report.health` smoke job (catalog `report-v1`, installed root-owned `0755` at
   `/usr/local/libexec/cronhub/report-v1`) before real jobs.

### 4.3 `runner.json` essentials

Template: [runner.example.json](../../cmd/webkit-runner/runner.example.json) (note: its `poll_seconds` is 2; **the pilot
sets 5**, the accepted range is 1-30).

| Key | Pilot value / rule |
|---|---|
| `server`, `runner_id`, `scope_id`, `environment` | the HTTPS origin, the runner UUID, the CronHub group UUID and the environment of the binding; `allow_root` must name this scope and environment or the runner refuses to start |
| `state_dir` | `/var/lib/webkit-runner`, persistent |
| `poll_seconds` | **5** |
| `execution.central_slots` | default 1 (1-16). More than one, or a catalog task above 3 600 s, needs the drop-in [catalog-concurrency.conf](../../cmd/webkit-runner/packaging/catalog-concurrency.conf) |
| `execution.max_run_seconds` | default and maximum 21 600 |
| `tasks[]` (catalog) | `id`, `version`, `policy_id`, `policy_version`, `executable` (canonical, root-owned, under protected directories), `working_directory`, `uid`, `gid`, `timeout_seconds`, `capture_output` (off by default) |
| `execution.managed_scripts` + `interpreters` | opt-in only; canonical, root-owned interpreter paths |
| `execution.accounts[]` | name, uid, gid, `working_directory`, `home`, `read_write_paths` (<= 16); never root. **One account per trust domain** |
| `execution.limits` | `non_root` / `root`: `tasks_max` (defaults 256 / 1 024), `memory_max` (size or `%`); leave `memory_max` out to follow the 80 % default (4.6) |
| `execution.allow_root` | `scope_ids`, `environments`, `job_ids`, `working_directory` (default `/root`). Absent means no root |
| `execution.capture_script_output` | default false |
| `local_schedule` | **absent or `false`** (default off); see 4.7 |

Host checks refuse dangerous accounts and paths **per identity** and disable only the thing that fails, with a log line
(`runner configuration: account "x" is disabled on this machine: ...`): root-equivalent groups (`root`, `disk`, `kmem`,
`shadow`, `docker`, `lxd`, `incus-admin`, `libvirt`, `libvirtd`, `microk8s`, `sudo`, `wheel`), `adm` and `systemd-journal` as
primary group, `staff` where `/usr/local` is group-writable by it (old Debian), `admin` on Ubuntu, writable paths over
root-owned trees (`/etc`, `/usr`, `/var`, `/run`, `/tmp`, `/var/tmp`, `/home`, ...), and a root working directory that is not
root-owned all the way up. Groups that come only from LDAP or SSSD are **not seen**: check them by hand
([runner README](../../cmd/webkit-runner/README.md) "Opt in").

### 4.4 Launcher: catalog entries, scripts or root

- Hosts with no catalog entries, no opt-in and `catalog_exec` not `launcher`: no launcher.
- Hosts with catalog entries, `managed_scripts` or `allow_root`. Never use a bare restart on a
  host where the runner **is running** (it turns runs in flight into `unknown`): either nothing is in flight, or drain. On
  a host that is **not yet running**, run the same commands without the `drain` line:
  ```sh
  sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json
  sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json
  sudo systemctl try-restart cronhub-task-launcher.service
  sudo /usr/local/bin/webkit-runner setup --catalog-launcher --no-restart --config /etc/webkit-runner/runner.json
  sudo systemctl start webkit-runner
  ```
  With catalog entries on a host that is not a container and has not switched yet, the first `setup` **exits 9**
  (expected): the `setup --catalog-launcher` line then makes the switch, and without it the runner fails to start (exit
  status 8). Skip that line when the first `setup` exits 0: a container, no catalog entries (scripts or root only), or a
  host already switched.
  `setup` installs and enables `cronhub-task-launcher.socket` (and its service) only when the file needs it, and removes
  them when it no longer does; it also loads and validates the file (an invalid file fails here, before the runner is started).
  Run it again after every change of those settings and after every runner upgrade (it picks up new unit lines).
- Non-root task units **hide D-Bus**: scripts and catalog tasks cannot use `systemctl`, `busctl`, `loginctl` or any bus
  client ("Failed to connect to bus" is expected). A script that needs the bus must run as root. Tell script authors before
  wave 1.
- Root: needs `allow_root` on the machine, runs through `cronhub-task-launcher`, and the first start of new code or new
  arguments as root raises the **critical `root_new_digest`** incident, which is always notified (#36).

### 4.5 Kill switches (install on day one)

`/etc/webkit-runner/deny-scripts` and `/etc/webkit-runner/deny-root`: any content, owner or mode (a file that cannot be
checked counts as present). Within 2 seconds and without the network: running scripts or root tasks are killed
(`failed`, reason `kill_switch`), nothing matching starts (`policy_denied`), the heartbeat reports `managed_scripts: false` or
`root: false`. Remove the file to switch back. Removing `allow_root` from `runner.json` takes effect in the launcher at once and in the runner only after a restart (through a drain, 6.7). Limit: the
switch does not contain a root script already running; for up to 2 s it has full root (T1/T10 residual).

### 4.6 Memory policy of task units (#39) and cgroup v1

- Default `MemoryMax=` of a task unit is **80 % of host RAM**, read at every start. Swap is **allowed** (`MemorySwapMax=` is
  not set), so the limit bounds resident memory and a task over it is pushed to swap before it is killed.
- A job's `memory_max` (script revisions only, 64 MiB to 1 TiB) can lower the unit's limit, never raise it. It needs the
  runner capability **`memory_max/1`**, which a runner advertises **only after the launcher confirmed it** (the `features`
  probe). The package `postinst` runs `systemctl try-restart cronhub-task-launcher.service` on every upgrade for this reason.
  Until the launcher runs the new binary the center sends no limited revision to that runner.
- On **cgroup v1 or hybrid** (Rocky/RHEL 8, Ubuntu 20.04) swap is **not bounded** (VM lab: 300 MiB survived a 64M limit with
  swap on). To make a limit hard, disable swap on that host or set a lower cap. The runner does not report this to the center.
- **Catalog tasks are task units on a host that uses the launcher for them** (`catalog_exec: "launcher"`, or switched by
  `setup --catalog-launcher`, 4.4): each runs in its own `cronhub-task-<uuid>.service` with the same machine cap (the 80 %
  default or `execution.limits`) and swap policy as scripts. Only where the runner still runs them itself (`in_process`,
  for example a container runner) are they inside `webkit-runner.service`, bound by its `MemoryMax=256M` and `TasksMax=64`
  (or the drop-in `catalog-concurrency.conf`). A per-job `memory_max` applies to script revisions only.
- Several concurrent tasks are each capped at 80 %, not their sum. `execution.max_tasks` and the per-job limit are the controls.

### 4.7 Keeping Local mode off (pilot is Central only)

Per [runner README](../../cmd/webkit-runner/README.md) "Local (offline) schedules" and [README](../../README.md) "Current limitations":

- On every pilot host leave `local_schedule` out of `runner.json` (or `false`; default off). Then the runner does not take Local
  grants.
- On the server leave the workspace `offline_max_seconds` unset: Local is off per workspace until an operator sets it above 0.
  Do not set it during the pilot.
- A runner without the `local_schedule/1` capability is refused as a Local target, so no Local job can be written for it. Check
  the Runners list and the job list (mode `local`: `GET /cronhub/jobs?mode=local`) shows none.

## 5. Monitoring during the pilot

### 5.1 Metrics and gates

| Watch | Source | Healthy | Act when |
|---|---|---|---|
| **R3** DB CPU | DB host CPU monitoring: 10-minute mean of all postgres processes as % of one core (P2) | up to 60 % through wave 3; **73-79 % expected at 300**; see 3.3 per wave | above 79 %: investigate, add no hosts; **85 %: stop the rollout immediately** (section 7, playbook 6) |
| **D2** in-minute claim | Appendix A queries Q1 (share claimed in the minute) and Q2 (`core.jobs` start lag of `cronhub.dispatch`) | >= 99.5 % | below 99.5 %: playbook 1 (outside the HA drill; during the drill H6 applies ([thresholds.md](../load/thresholds.md) §6)) |
| **D5** 5xx | Webkit access log; rerun4 reports 503 `plugin_unavailable` with `reason=concurrency` (cap 64 in flight) | 0 | any in normal or burst: playbook 6 |
| **D6** 401/403, UI 503 | same | 0 | any |
| **D1** drain | time from tick to last claim | <= 30 s | above 30 s |
| Claim p95 | Webkit access-log or edge percentile (existing monitoring; not in Appendix A) | <= 250 ms normal, <= 1 000 ms burst | above the burst limit |
| Runner heartbeat | Runners list (online within 90 s) | all pilot hosts online | `runner_offline` (5 min) |
| Incident pass | `cronhub.incidents` run time (job runs) | p95 <= 5 s | above 15 s |

### 5.2 Incident kinds to watch

Derived every minute by `cronhub.incidents` ([CH12-incidents.md](../architecture/CH12-incidents.md) section 1); list with
`GET /cronhub/incidents` (filters `status`, `severity`, `kind`, `env`, `job_id`, `runner_id`) or the Home tab and Incidents
page. Notification is one message per (scope, kind), at most every 15 minutes, to workspace group members with
`cronhub:read`; it needs the `notify` and `group_members_public` approvals (without them incidents stay in the app).

| Kind | Severity | Meaning in the pilot | Playbook |
|---|---|---|---|
| `tick_missed` | warning | a `missed` attempt in 24 h after the last success: late dispatch, skew, a stopped runner | 1 |
| `attempt_unknown` | critical | an attempt lost its lease or the runner restarted; the runner is **blocked** until reconcile | 3 |
| `runner_launcher_unavailable` | warning | the launcher does not answer on a runner that is a target of an active script or root revision, or, with the launcher model, of a catalog revision | 4 |
| `runner_root_withheld` | warning | a runner offers no root work (deny-root, refused root directory, root memory cap unknown) while an active root job targets it; the cause is in the incident | 4b |
| `root_new_digest` | critical | first root start of new code, new arguments, or code switched to root; **always notified**, not coalesced | 5 |
| `attempt_failed` | critical | `failed` or `timed_out` after the last success | job owner |
| `runner_offline` | warning | enabled runner not seen for 5 min | section 7, "Other quick references" |
| `runner_reenroll_required` | warning | binding revoked while an active job targets it | 6.5 |

### 5.3 Where to look

- **UI:** Home (counters, five latest unresolved incidents, runners online/offline, five latest failures), Incidents,
  Executions (attempt detail has `reason`: `kill_switch`, `launcher_unavailable`, `draining`), Runners.
- **Runner host:** the journal of `webkit-runner.service` and `cronhub-task-launcher.service` (journal logging works; the
  `journalctl` invocation itself is standard systemd). Key phrases:
  - `runner configuration: account "x" is disabled on this machine: ...` and `catalog entry "x" is disabled`: a host check
    refused something at start.
  - `launcher_peer_refused: ...`: the launcher refused the runner's connection (`peer_refused`); with `/proc` on `hidepid=2,gid=...` the
    launcher needs the drop-in `20-runner-group.conf` that `setup --runner-user` installs (restart the launcher after it).
  - `not started: ... (config_refused): <why>`: a run named something disabled; the attempt is `policy_denied`. The server does not get the cause: `config_refused` is **not** sent to the server today, the UI shows `policy_denied` and the cause is only in the runner log (a separate PR is making it a server-side reason).
  - the log names the level the protocol settled on after a 422, and warns `WARNING ... clock skew` on a 401 renewal probe.
  - `<state_dir>/attempts/` (records in flight), `<state_dir>/rejected/` (final 4xx audit copies, newest 50 of 30 days),
    `<state_dir>/scripts/` (script cache).
- **Server log keys** (plugin, allowlisted): `reason`, `method`, `err`, `count`, with `msg` starting `cronhub:`. Known values:
  `reason=dependency_unavailable` (a plugin 503, logged at most once a second), `reconcile_failed`, `state_drift` (incident
  state repaired), `not_readable` (a script fetch refused, with `actor` and `target_id`). The Webkit host's own 503
  `plugin_unavailable` with `reason=concurrency` or the rate ceiling is logged by the host, not the plugin.
- **Runner exit codes:** 3 re-enrollment required, 6 the bus came back into the runner's namespace (systemd restarts it),
  7 the unit does not hide the bus (not restarted, fix the unit), 8 the in-process catalog model is refused (not restarted, make the switch of 4.4), 1 credential expired before renewal; `drain --wait
  --timeout`: 4 attempts remain, 5 attempts in a pre-0.6 runner.

## 6. Operations

### 6.1 Reconcile unknown attempts

An `unknown` attempt blocks its runner: nothing new is claimed and nothing is retried (new ticks are `skipped_overlap`).
Reconcile from the Executions list or the execution page, or by API. Needs `cronhub:manage`, a recently elevated session, an
`Idempotency-Key`, `If-Match` with the **attempt** version (`"v<n>"`, from `GET /api/v1/cronhub/executions/{id}?scope_id=...`,
`attempts[].version`) and a body with the decision and a reason:

**In the UI** (needs `cronhub:manage` and a freshly elevated session):

1. Open **Executions**, then the execution that holds the attempt (the `attempt_unknown` incident names the job).
2. In the attempts table, on the row with status `unknown`, open the row actions and choose **Reconcile**.
3. Choose the **Outcome** and write the **Reason** (the evidence you checked, for example the host log); it is recorded in the audit log.
4. Confirm **Record decision**. The decision is final.

For reference only (requires a browser session; API tokens are refused): `POST /api/v1/cronhub/attempts/{id}/reconcile?scope_id=...`
with `Idempotency-Key`, `If-Match "v<attempt version>"` (the attempt's `version` in the execution detail) and body
`{"outcome": "...", "reason": "..."}`.

The outcome is `succeeded`, `failed`, `timed_out` or `cancelled` (only `cancelled` for an attempt that never started). The decision keeps history and releases the runner. Check first what ran on the host (the runner
journal and the attempt record in `<state_dir>/attempts/`); a late result from the runner can also resolve it without you. Do
this after every deploy that went through `pending_approval` (2.2).

### 6.2 Kill switches

Section 4.5. To stop script or root work fleet-wide, add the file on every pilot host through the configuration-management tool (4.2). Revoking the script version (6.4) is the central equivalent for one version.

### 6.3 Drain

A restart turns every run in flight into `unknown`, so upgrade through a drain.

```sh
sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json   # stops claiming, waits until nothing is in flight
# install the new package or binary
sudo systemctl daemon-reload
sudo systemctl start webkit-runner
```

`drain` creates `<state_dir>/drain`; `drain --wait --timeout 5m` exits 4 if attempts remain; `drain --wait --timeout 0` only
reports (0 nothing in flight, 4 can drain, 5 pre-0.6 runner: never send `SIGUSR1` to it). **After `--timeout` expires with exit 4
the drain stays requested**: the runner claims nothing, so its Central ticks become `missed`, and it exits 0 and stays stopped
once it is empty. The only ways out are to let it finish and then `systemctl start webkit-runner`, or to restart it, which loses
the runs in flight (`unknown`). Local ticks during a drain are `skipped_overlap`. While a runner is stopped, Central attempts for
it become `missed` at their deadlines. The package `postinst` restarts the runner only if the probe reports nothing in flight,
otherwise it prints the drain commands.

**`needrestart` (Debian, Ubuntu)** restarts a service whose binary was replaced after apt transactions, attempts in flight
or not. The deb and rpm ship a rule that keeps it off `webkit-runner.service` and off the task units
`cronhub-task-<uuid>.service` (their main process is `webkit-runner task-exec`, so a restart kills the running task);
**hosts installed by hand do not have it**. Add it there, through the configuration-management tool, before replacing the
binary:

```sh
sudo install -d /etc/needrestart/conf.d
sudo tee /etc/needrestart/conf.d/webkit-runner.conf >/dev/null <<'EOF'
$nrconf{override_rc}{qr(^webkit-runner\.service$)} = 0;
$nrconf{override_rc}{qr(^cronhub-task-[0-9a-f]{8}-)} = 0;
EOF
```

The file must hold exactly these two lines (no header added by the configuration-management tool): the deb ships the same
file, and if the existing one differs by a byte, a noninteractive first install fails at the conffile question and leaves
the package unconfigured. Otherwise install with `-o Dpkg::Options::=--force-confold` (your file is kept and must contain
both lines). To recover: `sudo dpkg --force-confold --configure -a`.

### 6.4 Revoke a script version

**In the UI:** **Scripts**, open the script, on the version row open the row actions and choose **Revoke version** (shown only to
`cronhub:manage` and only while the version is not revoked), write the reason and confirm. For reference only (browser session
required, API tokens refused): `POST /api/v1/cronhub/scripts/{id}/versions/{version}/revoke?scope_id=...` with `Idempotency-Key`
and body `{"reason": "..."}`.

It needs `cronhub:manage`, an elevated session and a reason, is irreversible and is not an approval. New claims and fetches stop, running Central attempts get `lease_revoked` and are killed, held Local grants get
`stop` at the next sync, publishing a pinning revision is refused (`409 script_revoked`). **Offline Local runners keep
running it until their window expires** (T14); use the machine kill switch for those.

### 6.5 Re-enroll, disable

When the runner exits 3 (`reenroll_required`), or credentials were revoked or a renewal response was lost ("probably lost"):
stop the service, an administrator re-enrolls the binding to get a fresh token, run `webkit-runner enroll --token-file ...`
again, start the service. Keep the state directory and its attempt records. Re-enrollment ends the attempts in flight
(`unknown`) and clears the stored capabilities and profile until the new heartbeat. **The UI offers Re-enroll only on a disabled or revoked runner.** For a healthy runner that must re-enroll (for example exit 3 after a lost renewal): stop the service, **Disable** it, then **Re-enroll**. The unit does not restart a runner that
exited 3, 7 or 8 (`RestartPreventExitStatus=3 7 8`).

**In the UI** (`cronhub:manage`, elevated session): open **Runners**, find the runner, open its row actions and choose
**Re-enroll**, **Disable** or **Revoke**, write the reason and confirm.

- **Re-enroll** issues a new one-time enrollment token and invalidates the previous one. The token is **shown once** in a dialog;
  copy it to a root-only file on the host before closing the dialog.
- **Disable** takes the runner out of a wave and revokes its credential at once (see the behaviour below). Drain the host, stop the service, then disable.
- **Revoke** invalidates the credential permanently and cannot be undone; register a new runner to replace it.

For reference only (browser session required, API tokens refused): `POST /api/v1/cronhub/runners/{id}/reenroll|disable|revoke?scope_id=...`
with `Idempotency-Key`, `If-Match "v<runner version>"` and body `{"reason": "..."}`.

Disable revokes the runner's credential immediately: from then on the server refuses every request from that runner. CronHub does not cancel running attempts at that moment, but the runner can no longer renew their leases. Within one lease (about 2 minutes) it kills each running task, and the attempt ends `unknown` and must be reconciled. Disable therefore interrupts running work, as the confirmation dialog in the UI also says. Always drain the host first (6.3) and disable only a stopped, drained runner. Bringing it back needs Re-enroll (6.5).

### 6.6 Upgrade order

The order is unconditional. The runner config loader rejects unknown members (`DisallowUnknownFields`), and the same loader
serves `run`, `drain`, `setup` and the launcher (which re-reads the file at every start request), so a member that a binary
does not know breaks all four.

1. Back up the database (2.6).
2. **Every Webkit replica** and the plugin first (server before runners). Apply migrations (2.4).
3. **Re-approve** CronHub in Admin > Plugins if the approval hash changed (2.2); then reconcile `unknown` attempts (6.1).
4. **Before installing on a host**, check the host against the new rules: the `grep -lE` and the `systemd-run` dry run of the runner
   README "Upgrade notes" ("Bus hidden"), and the account and path rules of "Opt in". Two outcomes differ: a **writable path over
   a root-owned tree makes the configuration invalid** (the runner will not load it); a failing host check (group, root working
   directory) disables only the account, the catalog entry or root, with a log line at runner start.
5. **Per host, through a drain:** `sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json`; install the
   new binary and unit; `sudo systemctl daemon-reload`. The package `postinst` runs `systemctl try-restart cronhub-task-launcher.service`
   (no drain; task units outlive it; a start racing the restart may end `failed` or `launcher_unavailable`); on a manual install run it
   yourself. On hosts with the launcher run `sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json` (it
   validates the file and reloads systemd; it restarts the launcher only when unit files changed, so the `try-restart` above covers the rest). If `setup` exits 9 (catalog entries on a host that has not switched), run
   `sudo /usr/local/bin/webkit-runner setup --catalog-launcher --no-restart --config /etc/webkit-runner/runner.json` (4.4).
   Then `sudo systemctl start webkit-runner`.
6. **Only after both the runner and the launcher on that host run the new binary**, add new `runner.json` members (for example
   `execution.limits.*.memory_max`), run `setup` (validation), and apply them through a drain and start, never a bare restart.
7. Check the runner's advertised capabilities (`memory_max/1` appears only after the launcher confirmed it).

### 6.7 Rollback order

The order is unconditional. Stop when the problem is gone. For an urgent script or root problem first create the kill-switch
file(s) (4.5): they act within 2 seconds and need no change to `runner.json`.

1. **Revert `runner.json` to the schema of the target version.** A newer member (for example `limits.*.memory_max` before the
   memory policy, or the whole `execution` block, which 0.5.x does not know: it was introduced in 0.6.0 by commit `b99740f`) makes `run`, `drain`, `setup` and the launcher fail. When removing
   `allow_root`, **also remove every `tasks[]` entry with `uid` 0**: such an entry without `allow_root` makes the file invalid
   (`uid 0 needs execution.allow_root`) and the runner refuses to start. Also remove `managed_scripts` and the root accounts if
   they are not wanted. The launcher sees an `allow_root` removal at once; the runner only after a restart.
2. **`sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json`** (never a bare restart). Confirm
   `drain --wait --timeout 0` exits 0 and `<state_dir>/attempts/` is gone. An older runner cannot read the `attempts/` directory or
   the new Local state file: **downgrade only from a drained state**. A runner that finds both `attempt.json` and a non-empty
   `attempts/` refuses to start.
3. **On a host that the Phase 2 flip switched** (the drop-in `/etc/systemd/system/webkit-runner.service.d/10-catalog-launcher.conf` exists), run
   `sudo /usr/local/bin/webkit-runner setup --catalog-launcher --undo --no-restart` with the binary that is **still installed**, before
   replacing it. Without this step an older binary under the empty-bounding-set drop-in fails every in-process catalog start with
   `setresuid` `EPERM`. Do **not** pin `catalog_exec` when downgrading to a release without `execution.catalog_exec` (before Phase 1, the release with
   `launcher/2`): its runner and launcher refuse a `runner.json` with that member (step 1). Pin `in_process` only on a target that has it.
   **Install the older binary** (and unit), then `sudo systemctl daemon-reload`.
4. **Restart the launcher** so it runs the same binary: `sudo systemctl try-restart cronhub-task-launcher.service`, or run
   `sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json` (which also loads and validates the file,
   and removes the launcher units when no opt-in remains; the host is drained, so nothing is running). If `setup` reports an
   invalid file, fix it before step 5.
5. **`sudo systemctl start webkit-runner`.**
6. **Approval / plugin.** Rolling the plugin back needs **another super admin approval** (hash change). App rollback to 0.5.x is
   safe **only while no script revision exists**: `SELECT count(*) FROM cronhub.job_revisions WHERE task_kind = 'script';`
   must be `0`; otherwise roll forward. The migrations' Down sections are not for production. Behavioural effects of 0.5 are
   listed in the README upgrade notes (a `queue` or `parallel` job behaves as `skip`; a run above 1 h ends `unknown`).
   The rollback drill (B1-B3) was **not run**.

## 7. Incident response playbooks (top 6)

Always: note the time, the kind and the subject in the incident, acknowledge it **in the UI** (**Incidents**: row actions or the incident detail dialog, **Acknowledge** or **Resolve**, with a reason; `cronhub:manage` and an elevated session; for reference the API is `POST /api/v1/cronhub/incidents/{id}/acknowledge|resolve?scope_id=...`, browser session only), and do not resolve manually while the condition still holds. A manually resolved **state** kind (runner, assignment, unknown attempt) is not reopened for an hour; an **event** kind (`attempt_failed`, `tick_missed`) reopens only for an attempt newer than the resolution ([CH12-incidents.md](../architecture/CH12-incidents.md) section 2).

### Playbook 1. Scheduled tasks `missed` (`tick_missed`, D2 falling)

- **Signals:** `tick_missed`; many attempts `missed` for one minute; `cronhub.dispatch` started a minute late.
- **Known causes:** (a) the Webkit job-queue delay (rerun4 section 7): fixed in Webkit by PR #178 (G1, `c20e9696dc9c`); if it recurs after the
  pin, it is a regression, escalate to the Webkit core session. (b) an application server clock more than about 3 s ahead of
  PostgreSQL (2.5). (c) a replica catch-up or Webkit retry recording a tick in its last 3 s. (d) a stopped or draining runner.
  (e) `jobs.concurrency` below 3 (2.3).
- **Check:** NTP offset on app servers and DB (under 100 ms); Appendix A Q1 and Q2 (start lag of `cronhub.dispatch`); runner online; which minutes.
- **Act:** fix the clock; do not raise the tolerance. A missed minute is never replayed ("no catch-up"); run affected jobs
  manually if the owner decides. Stop adding hosts while D2 < 99.5 % (outside the HA drill; during the drill H6 applies ([thresholds.md](../load/thresholds.md) §6)).

### Playbook 2. CronHub `pending_approval` after a deploy

- **Signals:** plugin disabled in Admin > Plugins; runners get refused; leases not renewed.
- **Act:** super admin re-approves **now**. Then list `unknown` attempts and reconcile (6.1). If approval cannot happen within 120 s
  of a running attempt, it ends `unknown`. Prevent: deploy in a window with no long run, schedule the approver (G4).

### Playbook 3. `attempt_unknown` (a runner is blocked)

- **Causes:** runner killed or restarted without drain; lease lost (approval gap, network, server restart); credential
  re-enrollment; `lease_revoked`.
- **Check:** runner journal; `<state_dir>/attempts/` and `rejected/`; whether the process ran (the helper kills the task's
  process group when the runner dies).
- **Act:** reconcile (6.1) with evidence. Repeated `unknown` on one host: drain and inspect clock and credential state
  (`reenroll_required`, 6.5).

### Playbook 4. `runner_launcher_unavailable`

- **Meaning:** the runner advertises `launcher: false`, withdraws `managed_script/1` and root, reports Local script and root
  ticks `policy_denied` with reason `launcher_unavailable`, and probes again every 30 s. **On a host switched to the launcher
  (the default for this release) catalog tasks are withheld too**; only a host still on `in_process` keeps running them.
- **Check:** `systemctl status cronhub-task-launcher.socket cronhub-task-launcher.service`; socket present; the launcher binary
  version (it keeps the old binary until restarted); an account or path check failing (log line); a missing `/run/dbus`.
- **Act:** `systemctl restart cronhub-task-launcher.service` (no drain needed; running task units are separate), or
  `webkit-runner setup --config ...` if units are missing. If the incident persists across a package upgrade, the launcher was
  not restarted (it also withdraws `memory_max/1`).

### Playbook 4b. `runner_root_withheld`

- **Meaning:** the runner opted in to root and its launcher works, but it does not offer root work, and an active root
  script or root catalog job targets it. Its Central runs show `policy_denied` in the history and its Local
  schedule stops; before this incident nothing else said so. The incident detail names the cause. **Non-root work is not affected.**
- **Precedence:** when several causes hold at once the incident names the first of `deny_root`, `memory_cap_unknown`,
  `root_dir_refused`: a cause that blocks every root job ranks above one that blocks fewer. `root_dir_refused` affects root
  scripts only (root catalog entries stay offered), so it is named only when no other cause holds; the cause changes as you
  clear them.
- **Cause `deny_root`:** the kill switch `/etc/webkit-runner/deny-root` exists. Intended during a root incident (playbook 5);
  remove the file when the review is done, or archive or retarget the root jobs and the incident resolves itself.
- **Cause `root_dir_refused`:** the host checks refused the root working directory (for example writable by others). Read the
  host-check refusal in the runner journal and fix the directory (`webkit-runner setup --check`).
- **Cause `memory_cap_unknown`:** the launcher cannot compute the root memory cap; set `execution.limits.root.memory_max`
  in `runner.json` (for example `"2G"`) or fix the host memory reading, then restart the runner.
- **Cause `root_off`:** the runner is current and reports no reason, only `root: false`: root is no longer offered (for
  example the `allow_root` opt-in was removed from `runner.json`). Offer root again, or archive or retarget the root script jobs and the
  incident resolves itself. A runner that also left the `managed_scripts` opt-in reports no `root` at all and raises nothing,
  even while root script jobs still target it: check those runners in the runner list instead.
- **Cause `not_reported`:** the runner is older than `root_withheld/1` and says only `root: false`; read its journal for the
  cause, or upgrade it. A launcher that is down is playbook 4 instead.
- **Resolves** by itself at the next pass after the heartbeat that offers root again.

### Playbook 5. `root_new_digest` (critical)

- **Meaning:** a root run started code, arguments or an account never seen on that runner before. It is the only real-time
  signal for T1; for a Local root run it arrives with the report, possibly hours later. It is notified in every state.
- **Act:** identify job, revision, approver and `approval_kind` (self or independent) in the audit; ask whether it was expected.
  If not: create `/etc/webkit-runner/deny-root` on the affected hosts, revoke the script version (6.4), pause the job, then
  investigate. A root catalog entry (code reference `catalog:<task>@<version>/<policy>@<version>`) raises it too, at the first
  start of each task version on a runner that marks the entry as root: there, create `deny-root`, remove or fix the entry in
  the machine's catalog, and pause the job. The mark is the runner's own claim, so a compromised runner raises nothing.

### Playbook 6. DB saturation or 503s (R3, D5, D6)

- **Signals:** DB CPU above the accepted 79 % (investigate, add no hosts) or **85 % (stop the rollout immediately)**; HTTP 503 `plugin_unavailable` `reason=concurrency` in burst minutes; UI actions
  failing for lack of a slot; claim p95 over its limit.
- **Background:** at 1 000 hosts this was the failure mode (cap 64 reached, in-flight 61-64) with the default plugin pool of 4; with `limits.db_pool: 8` (E1) two 1 000-host runs had 0 such rejections inside the measured window ([E1 report](../load/report-2026-12-27-e1-dbpool.md)), but the first synchronized tick of a cold fleet start still reached the cap once. At 300 hosts it was 0.
- **Check:** `webkit_plugin_db_pool_max{plugin="cronhub"}` is 8 on every replica (4 means that replica was not restarted since the approval, 2.2); `pg_stat_statements` top groups (rerun4 section 4: `core_api.machine_require` 36 %, claim 12 %); connection count
  against `max_connections`; synchronized ticks; a host with an extra short poll interval (poll below 5).
- **Act:** at 85 % stop the rollout and drain the newest wave's hosts (6.3, then disable, 6.5); do not add hosts; confirm all runners are at `poll_seconds` 5 (jitter is on by default); if the owner agrees, pause
  the heaviest synchronized jobs. The structural fix (fewer round trips per machine request) belongs to Webkit core (rerun4
  section 10 item 2).

### Other quick references

| Symptom | Likely cause | First action |
|---|---|---|
| `runner_offline` | host or network down, runner stopped, drained | service status; was a drain left? (a starting runner removes a leftover drain file) |
| runner exits 6 | the unit lost its bus hiding | systemd restarts it; compare with the packaged unit |
| runner exits 7 | override dropped `InaccessiblePaths` / `TemporaryFileSystem` | fix the unit; it is not restarted |
| `policy_denied` `kill_switch` | a deny file exists | intended; remove file to resume |
| `policy_denied` (cause `config_refused`) | a host check refused the account or path; the cause is **only in the runner log** | read the log line, fix the group or path |
| renewal warning "clock skew" | runner clock more than 1 h ahead | fix NTP; no re-enroll |

## 8. Known limits and residual risks

| ID | Residual | Status in the pilot |
|---|---|---|
| **T25** | The runner still holds `CAP_SETUID`, `CAP_SETGID` and `CAP_KILL` (a uid 0 process). A process that can see the bus reaches it through `/proc/<pid>/root` when its capabilities are a subset of the runner's; this includes ordinary non-root processes of any account. Other services and user sessions on a host do not hide the bus. Definitive fix: the **accepted ADR [runner-privilege.md](../architecture/runner-privilege.md)** (a runner without setuid capabilities), **still in progress**. Until then: give root services one capability outside the set (for example `CAP_WAKE_ALARM`) and `InaccessiblePaths=/run/dbus` where the bus is not needed. The internal host permission review finding (uid-0 runner with `CAP_SETUID`/`CAP_SETGID` reaching the bus via `/proc/<pid>/root`) is this threat |
| **T26** | PID reuse: on kernels below 6.5 (every supported host except Ubuntu 24.04) the peer check reads the cgroup twice instead of using `SO_PEERPIDFD`; the double read narrows the window but does not close it. VM lab V6: with the launcher stalled, a reused PID that stayed inside the runner's cgroup made the launcher accept a foreign peer **16/16 on Ubuntu 20.04 and 11/11 on Rocky 8**. Needs a foreign uid 0 process and a process of the runner's unit that can fork until it gets the freed PID |
| cgroup v1 swap | On cgroup v1 or hybrid (RHEL/Rocky/Alma 8 default, Ubuntu 20.04 default) swap is not bounded by the task memory limit (4.6) |
| Root catalog tasks | Visible to the server only as far as the runner reports them (`tasks[].root`, `catalog_root/1`): badge, audit and `root_new_digest` rest on the machine's own claim, a runner too old to report is shown as unreported, and a changed executable under the same task version raises `root_new_digest` only for a runner that reports executable digests (`catalog_digest/1`), and a Local root run is judged from the report's `run_as` only for a runner with `local_run_as/1`. Upgrade order: **the server first, then the runner fleet** (a runner that digests against a server without the silent baseline opens one `root_new_digest` per root entry at its first root start). The machine's catalog and `allow_root` stay the control (T13, [managed-scripts.md](../architecture/managed-scripts.md) 4.3 "Root catalog entries"). |
| T1 | A holder of `cronhub:approve` and `cronhub:publish` can self-approve and publish a root script to opted-in machines; no real-time alert on the approval itself, the first signal is `root_new_digest` at the first root start. A workspace can require a second person (setting `self_approval`, off by default: `allowed`) |
| T3, T4 | Arbitrary-SQL attacker or a TLS terminator trusted on both sides can forge a script: accepted for the pilot (D8) |
| T14 | An offline Local runner keeps running a revoked version until its window ends |
| Account isolation | The account is the isolation unit. Tasks of one account see each other in `/proc`, can signal each other and, where Yama `ptrace_scope` is 0, read each other's memory. **One account per trust domain** |
| T11 | Several concurrent tasks can together exceed RAM (each capped at 80 %) |
| Kill switch | Does not contain a root script already running; up to 2 s of full root |
| Bus | Non-root task units have no D-Bus: no `systemctl` from non-root scripts |
| SELinux / VM | VM proofs with SELinux enforcing exist for Rocky 8.10 ([Dec 28 lab](../lab/phase3-vm-lab-2026-12-28.md)) and Rocky 9.9, cgroup v2 ([Dec 29 lab](../lab/phase3-vm-lab-2026-12-29-rocky9-jammy.md)): targeted policy, default booleans, an unconfined service domain only, no CronHub AVC. Ubuntu 22.04.5 has a VM run on the Phase 3 tree (same Dec 29 lab; no SELinux). **Not run in a VM:** Ubuntu 24.04, Debian 11 and Debian 12 (container lab only); a Phase 3 VM against the real backend (mixed versions were a stand-in center only); the 200-run latency gate and catalog parity under the Phase 3 unit; the socket restart with a running task; the spool after migration; RHEL 8 `RestrictSUIDSGID`; `SocketGroup=` with a missing group. Alma and RHEL by analogy with Rocky (owner decision 2026-12-25); R13 coverage under emulation is weak. Finding F3 of the Dec 29 lab (`setup --runner-user --check` refused a plain `hidepid=2` host whose runner works) is fixed in PRs #94 and #95, not re-run in a VM |
| Server capacity | 1 000 hosts at poll 5 s is **not releasable** on current evidence. With `limits.db_pool: 8` (E1, [report](../load/report-2026-12-27-e1-dbpool.md)) D5 and D6 were 0 in both 1 000-host runs, but each run failed one gate: run1000a D2 (99.03 %; the attribution to a cold-start tick in the warm-up is not proven, R3 189 %), run1000b R3 (200 % by rounding, counted as a failure). With pool 4 ([rerun5](../load/report-2026-12-26-rerun5.md)) D5 and D6 failed at 1 000 hosts. Open: R3, and the cap of 64 in burst minutes (rerun4 section 9). The claim-query fix of 2026-12-29 ([report](../load/report-2026-12-29-claim-plan.md)) has no 1 000-host measurement |
| Not measured | Rollback drill, 30-minute windows, poll 2 s, R2 growth, burst class in HA |

## 9. Exit criteria and data for the go/no-go towards 1 000 hosts

**Pilot exit (all of):** wave 4 complete for at least its observation time; every gate of 3.1 held except R3 within 73-79 %;
no unexplained C1-C6 breach; no unreconciled `unknown` older than the playbook time; all `root_new_digest` incidents explained;
no open critical incident without an owner; one HA drill passed (if 2 replicas); one upgrade by drain and one rollback of
`runner.json` rehearsed on the pilot.

**Data to collect (per wave, kept in a results directory with the rerun4 layout, no secrets):**

1. Commit SHAs (plugin, Webkit pin), runner version, host spec, DB spec, and distro/kernel/systemd/cgroup per host group.
2. Per-gate pass/fail with numbers: D1, D2 (Appendix A Q1 and the Q2 `core.jobs` start-lag series), D3-D7, latency p95 by class, R1-R6, H1-H6, with
   `NOT MEASURED` where not measured.
3. DB: CPU as % of one core from the DB host (P2) against the estimate of 3.3, DB ms per request, commits and WAL per request, `pg_stat_statements` top groups
   (compare with rerun4 section 4), connections.
4. Counts per incident kind and time to acknowledge/resolve; every `unknown` with its cause; every `missed` minute with its cause.
5. Root and script usage: runs per account, `root_new_digest` list, kill-switch events, `launcher_unavailable` episodes.
6. Memory-policy events: OOM kills, hosts with cgroup v1 and swap.
7. Upgrade and rollback timings, number of attempts that became `unknown` because of them.
8. A fresh 1 000-host projection: re-run rerun4's 1 000-host profile on the fixed Webkit. Open items there: D5 (482 and 7 261),
   D6, R3 (206-226 % against 200 %), concurrency cap in burst minutes. Since then, with `limits.db_pool: 8` (E1, [report](../load/report-2026-12-27-e1-dbpool.md)):
   D5 and D6 were 0 in both 1 000-host runs; run1000a failed D2 (99.03 %; R3 189 %) and
   run1000b failed R3 (200 % by rounding).

**Go towards 1 000 hosts only if:** the pilot exit holds; D2 holds at 99.5 % or above on real traffic; and the owner has
a decision on the Webkit machine-request-path work (fewer round trips, rerun4 section 10 item 2) or a new approved R3
threshold for the target size. The 1 000-host decision is the owner's; this document sets no number for it.

## 10. To confirm

Nothing open. G2 and G3 were met on 2026-12-25 (plugin PR #49, pin `c20e9696dc9c`; D2 100.00 % at 300 hosts). The HA
criterion for a replica kill was decided by the owner on 2026-12-25 and is gate H6 in
[thresholds.md](../load/thresholds.md): per kill at most one minute of Central ticks lost, all recorded `missed`, no silent
loss, no duplicates, normal dispatch from the next minute.

## Appendix A. Production measurement queries (read-only)

**Monitoring role (owner decision 2026-12-25).** Use a dedicated role with `SELECT` and no write grant. Creating it is an **operator
step that needs a database superuser, or the owner of the tables (the Webkit migrate role)**: granting on `core.jobs` needs the
owner of that table, not only the owner of a schema. Create the role **without a password** and set the password interactively, so
no plaintext lands in DDL logs:

```sql
CREATE ROLE cronhub_monitor LOGIN CONNECTION LIMIT 2;
-- then, in psql:  \password cronhub_monitor
ALTER ROLE cronhub_monitor SET statement_timeout = '30s';
ALTER ROLE cronhub_monitor SET default_transaction_read_only = on;
GRANT USAGE ON SCHEMA cronhub, core TO cronhub_monitor;
GRANT SELECT ON core.jobs TO cronhub_monitor;
-- minimal grants for the queries of this appendix:
GRANT SELECT ON cronhub.job_executions, cronhub.execution_targets, cronhub.job_revisions,
               cronhub.execution_attempts, cronhub.execution_events, cronhub.incidents TO cronhub_monitor;
```

**Broader alternative, with a warning:** `GRANT SELECT ON ALL TABLES IN SCHEMA cronhub TO cronhub_monitor` also lets the role read
**script sources, attempt logs and runner bindings**. Use the six-table list above unless the owner accepts that. Tables added by
a later migration are not covered by either form.

**Post-create check.** The role must be able to execute no `SECURITY DEFINER` function in `core`:

```sql
SELECT p.oid::regprocedure AS function
  FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
 WHERE n.nspname = 'core' AND p.prosecdef
   AND has_function_privilege('cronhub_monitor', p.oid, 'EXECUTE');
```

It must return no rows; if it returns any, revoke `EXECUTE` (the default `PUBLIC` grant is the usual cause) before using the role.
`default_transaction_read_only` is only a session default that a client can switch off: **the real safeguard is that the role has
no write grant** (no `INSERT`, `UPDATE`, `DELETE`, no ownership of any `cronhub` or `core` object, no membership in a role that can
write). The role statements were not executed here.

Run the queries periodically (suggested: every 5 minutes for Q1-Q2, hourly for Q3, every minute or on demand for Q4) with the **read-only** role above. Every statement is a `SELECT`; a session can be forced read-only with `PGOPTIONS='-c default_transaction_read_only=on'`.
Set `scope` to the CronHub workspace UUID (the group id), for example
`psql -v scope="'<uuid>'" -f queries.sql`. Q2 reads the Webkit core table `core.jobs`, which the role above can read.

Checked against: the CronHub migrations 00001-00029 applied on a scratch PostgreSQL 16, with `core.jobs` stood in by a table with
the columns the rerun4 dump selects (`id, name, status, created_at, run_at, redis_published_at, started_at, finished_at,
worker_id, attempt, max_attempts`; the real table is Webkit's and is not in this repository). All five queries ran without error on
that empty schema; they were not run on production data. The D2 logic follows the load generator
(`cmd/cronhub-loadgen/reconcile.go`: attempts of Central ticks against the claim event, `execution_events.status = 'claimed'`)
and the lag logic follows `docs/load/results/2026-12-25-rerun4-tools/jobs_lag.py` (`started_at - created_at`, late when above 1 s).
Webkit (at `c20e969`, `go/internal/core/jobs/jobs.go`) deletes finished `core.jobs` rows older than 30 days (`DeleteFinishedJobs`), so Q2 sees at most 30 days of history; keep the Q2 numbers in your monitoring.

Storage growth: CronHub deletes finished executions (and their attempts, events, results, log chunks) older than 30 days itself (README, Data retention; migration 00035), so the `cronhub.*` ledger tables level off at about 30 days of runs instead of growing without bound. Size the database for 30 days of the measured rate; the first passes after an upgrade remove the older backlog. Measured on a 2 CPU PostgreSQL 16 container with every child table filled per attempt (three events, a claim, a result, four log chunks, two renewals; 450 000 attempts of history): about 0.9 ms per attempt, so a batch of 1 500 attempts takes about 1.7 s, and a pass runs batches for up to 10 s: about 9 000 attempts per 5 minute pass, about 2.6 million attempts a day (leaner rows are about three times faster). Compare it with your ledger growth (1 000 runners ticking every minute write about 1.4 million attempts a day): the margin is about 1.8, not an order of magnitude, so watch the age of the oldest execution; if it is older than 30 days plus a day, the sweep is behind. Not measured on production-sized tables.

### Q1. D2: Central attempts claimed inside their scheduled minute (last hour)

The `created_at` bound lets the planner use the index `executions_by_trigger (scope_id, trigger_kind, created_at)` instead of reading the workspace's whole execution history; a scheduled execution is created at the tick + about 0.25 s, so the 2-hour bound covers a late dispatch. Production D2 also counts attempts on stopped or draining hosts, while the threshold was measured on fast hosts only, so expect production to read lower than the lab. Ticks of the last 5 minutes are excluded so that attempts still waiting to be claimed are not counted as late. `skipped_overlap`
(the previous run still going) counts against D2 here, as in the threshold's definition; read the two counters beside it.

```sql
WITH w AS (
  SELECT a.id AS attempt_id, a.status, e.scheduled_for_utc,
         (SELECT min(ev.occurred_at) FROM cronhub.execution_events ev
           WHERE ev.attempt_id = a.id AND ev.status = 'claimed') AS first_claim
    FROM cronhub.job_executions e
    JOIN cronhub.execution_targets t ON t.execution_id = e.id
    JOIN cronhub.job_revisions r ON r.id = t.revision_id AND r.mode = 'central'
    JOIN cronhub.execution_attempts a ON a.target_id = t.id
   WHERE e.scope_id = :scope
     AND e.trigger_kind = 'schedule'
     AND e.created_at >= now() - interval '2 hours'
     AND e.scheduled_for_utc >= now() - interval '1 hour'
     AND e.scheduled_for_utc <  now() - interval '5 minutes')
SELECT count(*) AS attempts,
       count(*) FILTER (WHERE first_claim < scheduled_for_utc + interval '1 minute') AS claimed_in_minute,
       round(100.0 * count(*) FILTER (WHERE first_claim < scheduled_for_utc + interval '1 minute')
             / nullif(count(*), 0), 2) AS d2_pct,
       count(*) FILTER (WHERE status = 'missed') AS missed,
       count(*) FILTER (WHERE status = 'skipped_overlap') AS skipped_overlap
  FROM w;
```

Alert below `d2_pct` 99.5 (playbook 1). Change the interval for another window.

### Q2. Start lag of `cronhub.dispatch`, `cronhub.incidents`, `cronhub.archive_reconcile`

```sql
SELECT name, date_trunc('hour', created_at) AS hour, count(*) AS runs,
       count(*) FILTER (WHERE started_at - created_at > interval '1 second') AS started_late,
       round(percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM started_at - created_at))::numeric, 3) AS p95_lag_s,
       round(max(extract(epoch FROM started_at - created_at))::numeric, 1) AS max_lag_s
  FROM core.jobs
 WHERE name IN ('cronhub.dispatch', 'cronhub.incidents', 'cronhub.archive_reconcile')
   AND started_at IS NOT NULL AND created_at >= now() - interval '24 hours'
 GROUP BY 1, 2 ORDER BY 2 DESC, 1;

SELECT name, count(*) AS never_started
  FROM core.jobs
 WHERE name IN ('cronhub.dispatch', 'cronhub.incidents', 'cronhub.archive_reconcile')
   AND started_at IS NULL AND created_at < now() - interval '3 minutes' AND created_at >= now() - interval '24 hours'
 GROUP BY 1;
```

Rerun4 healthy values: `cronhub.dispatch` created at the minute + 0.25 s and started within 0.02 s. A start 60 s late is the
queue defect that G1 fixed; any recurrence is a regression to escalate.

### Q3. `missed` and `unknown` per hour (scheduled ticks, last 24 hours)

```sql
SELECT date_trunc('hour', e.scheduled_for_utc) AS hour,
       count(*) FILTER (WHERE a.status = 'missed') AS missed,
       count(*) FILTER (WHERE a.status = 'unknown') AS unknown_now,
       count(*) FILTER (WHERE a.status = 'skipped_overlap') AS skipped_overlap,
       count(*) AS attempts
  FROM cronhub.job_executions e
  JOIN cronhub.execution_targets t ON t.execution_id = e.id
  JOIN cronhub.execution_attempts a ON a.target_id = t.id
 WHERE e.scope_id = :scope AND e.trigger_kind = 'schedule'
   AND e.created_at >= now() - interval '25 hours'
   AND e.scheduled_for_utc >= now() - interval '24 hours'
 GROUP BY 1 ORDER BY 1 DESC;

SELECT count(*) AS unknown_open, min(a.lease_until) AS oldest_lease_until
  FROM cronhub.execution_attempts a
  JOIN cronhub.execution_targets t ON t.id = a.target_id
 WHERE t.scope_id = :scope AND a.status = 'unknown';
```

`unknown_now` is the **current** status of attempts of that hour, so it falls as attempts are reconciled. The second query is the
blocked-runner backlog: alert when `unknown_open` is above 0 for more than 15 minutes (playbook 3).

### Q4. Open critical incidents by kind

```sql
SELECT kind, status, count(*) AS incidents, sum(occurrences) AS occurrences,
       min(first_seen_at) AS oldest_first_seen, max(last_seen_at) AS last_seen
  FROM cronhub.incidents
 WHERE scope_id = :scope AND severity = 'critical' AND status IN ('open', 'acknowledged')
 GROUP BY 1, 2 ORDER BY 1, 2;
```

`status` is `open` or `acknowledged` (both are unresolved). Critical kinds are `attempt_failed`, `attempt_unknown`,
`local_offline_expired` (not expected: Local is off) and `root_new_digest`.
