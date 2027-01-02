# CronHub CH14 load, HA and rollback thresholds

**Status: proposed — pending owner approval.** Revision 2026-12-25: gate H6 added (owner decision); all other gates unchanged. Written and committed before any measured run, as
`cronhub-acceptance.md` ("Tải mô phỏng") requires. The numbers are a-priori targets derived from the plan
(`plugin-cronhub.md` lines 155-167), the Webkit `standard` plugin tier (DB pool 4, concurrency 64, rate limit 500 req/s,
burst 1000), the runner defaults (`webkit-runner`: heartbeat 15 s, claim poll `poll_seconds`, check every 2 s while a task
runs, lease 120 s renewed every lease/3) and the schedule engine (a Central tick is claimable only inside its own minute).
They are not measurements. A result file that changes any of them is invalid; changing them needs a new approved revision of
this file before the next run. The lab is one 16-core / 31 GB host that also runs the load generator, so latency and CPU
numbers are lab numbers, not production sizing.

## 1. Configuration under test

| Item | Value |
|---|---|
| Fake hosts | 100 and 1 000, one TLS 1.3 + mTLS identity each, enrolled through the real machine-auth flow |
| Replicas | 2 Webkit replicas (with the plugin) on one PostgreSQL 16, one Redis; hosts are spread round-robin over both |
| Plugin DB pool | the `standard` tier default is 4; since 2026-12-27 the manifest declares `limits.db_pool: 8` (E1: 7 gate slots per replica, 16 connections for two replicas). Runs up to rerun5 used 4; this is a configuration change, no threshold changed ([report-2026-12-27-e1-dbpool.md](report-2026-12-27-e1-dbpool.md)) |
| Duration | 30 minutes of measured load after a warm-up of 3 minutes (HA drill and CH12 pass: shorter, see 6 and 7) |
| Runner `poll_seconds` | 5 (the range the runner accepts is 1-30; 2 is the runner default and is reported separately) |
| Jobs | burst: every host in the same minute (8 jobs x 125 targets at 1 000, 1 x 100 at 100) every 5 minutes; fan-out: 10 % of hosts every 2 minutes; steady: 10 % of hosts as single-host jobs every minute |
| Host profile | 85 % fast (0.5-3 s simulated task), 10 % slow (30-100 s, crosses a lease renewal), 5 % drop (go silent mid-run for longer than the 120 s lease, then reconnect) |
| Chaos | one rolling restart of each replica (not simultaneous) inside the measured window; one `docker kill` of a replica in the HA drill |
| UI traffic | one simulated operator polling job list, run history and overview every second during the whole window |

Measurement classes (reported separately, as the plan asks): **normal** (minutes with no burst tick and no chaos),
**burst** (the minute of a synchronized tick and the next), **recovery** (from a replica stop until 3 minutes after it is
serving again).

## 2. Correctness (hard gates, no tolerance)

| ID | Threshold |
|---|---|
| C1 | Processed == requested: after drain, every attempt created for a tick of the window is in a final state or `unknown` (none `queued`, `claimed`, `running`); the count of attempts equals the sum of targets of the ticks created |
| C2 | Duplicate executions = 0: no two executions for the same (job, tick); no two targets for the same (execution, runner); no attempt with more than one `running` event; the client never started the same attempt twice |
| C3 | Lease double-owner = 0: no attempt claimed by two runners, no two unreleased schedule assignments for one job, no host with two live leases |
| C4 | Wrong target = 0: no host is ever offered an attempt addressed to another host; a cross-host probe (a host reporting on another host's attempt) is refused every time |
| C5 | Tick coverage: every (job, minute) of the window has its execution (a tick may be `missed` as a recorded outcome, never absent) outside the failure window of a replica stop; at most 1 absent minute per job inside it |
| C6 | Every attempt a host dropped (silent past the lease) ends `unknown`, not `succeeded`, and no automatic retry is created |

## 3. Latency (client-measured, request sent to response complete, TLS connection reuse on)

| Operation | normal p95 | burst p95 | recovery p95 | p99.9 / max in normal |
|---|---|---|---|---|
| claim | <= 250 ms | <= 1 000 ms | <= 2 000 ms | < 8 s (runner request timeout) |
| heartbeat | <= 250 ms | <= 1 000 ms | <= 2 000 ms | < 8 s |
| start, renew, check | <= 300 ms | <= 1 000 ms | <= 2 000 ms | < 8 s |
| result report | <= 300 ms | <= 1 000 ms | <= 2 000 ms | < 8 s |
| UI job list (plan) | <= 200 ms | <= 200 ms | not gated | - |
| UI run history (plan) | <= 300 ms | <= 300 ms | not gated | - |
| UI overview (plan) | <= 500 ms | <= 500 ms | not gated | - |

## 4. Throughput, drain and timeouts

| ID | Threshold |
|---|---|
| D1 | Queue drain: from the start of a synchronized tick to the last claim of a non-slow, non-dropped host <= 30 s at 100 hosts, <= 60 s at 1 000 hosts (poll 5 s + one request each) |
| D2 | Tick eligibility: >= 99.5 % of the Central attempts of fast hosts are claimed inside their own minute; the rest are recorded `missed`/`skipped_overlap` (never lost) |
| D3 | Unknown resolution: a dropped attempt reads `unknown` within lease (120 s) + 90 s of the drop |
| D4 | Client timeouts (8 s) in the normal and burst classes = 0 at 100 hosts, <= 0.1 % of requests at 1 000 hosts |
| D5 | HTTP 5xx = 0 in normal and burst classes; 429 (plugin rate limit) = 0 at `poll_seconds` 5; at poll 2 the count is reported, no gate |
| D6 | 401/403 outside the designed cross-host probe = 0; 0 admin (UI) requests failing for lack of a DB slot |
| D7 | Rejections by code are listed in the report (conflict, lease_revoked, not_found, rate limit ...); unexplained codes fail the run |

**Audit backpressure (Webkit core).** When the pod's estimate of `core.audit_plugin_pending` exceeds 200 rows (`machineDrainLag`), a machine request waits for one audit drain, at most 1 s (`drainBehindWait`, `go/internal/plugins/listen.go` at the pinned Webkit). It adds latency, not errors. Reports record the sampled queue (see `report-2026-12-26-rerun5.md`: the threshold never tripped), and `webkit_audit_plugin_pending` (alert `WebkitAuditPluginPending`) shows it in production. A run where it trips explains the latency it adds against §3.

## 5. Resources (docker stats, 5 s samples)

| ID | Threshold |
|---|---|
| R1 | Webkit replica CPU mean <= 150 % of one core and p95 <= 300 % at 1 000 hosts (<= 50 % mean at 100) |
| R2 | Webkit replica RSS <= 1 GiB at 1 000 hosts; growth from end of warm-up to end of run <= 25 % (leak check) |
| R3 | PostgreSQL CPU mean <= 200 % at 1 000 hosts (<= 60 % at 100); `pg_stat_activity` connections <= 80 % of `max_connections` |
| R4 | No replica restart not requested by the drill (OOM, panic); no `deadlock detected` and no `lock timeout` in the PostgreSQL log |
| R5 | Owner decision 2026-12-27: among the statements that serve requests (machine API: claim, heartbeat, start/renew/check, result; UI and API routes), the top 8 by total time from `pg_stat_statements` have a mean <= 50 ms in normal load (a larger value is reported with its EXPLAIN). Excluded: statements of background jobs (the `cronhub.archive_reconcile` retention batches and renewal sweep, the prune statements of the `cronhub.incidents` pass) and of the harness (sampler, soak collector, old-history counts, the seed). Background statements are judged by R6. A statement text shared by a request and a background job (for example `endEventsSQL`, which runs from `ledger.Ingest` for the machine result API and for the dispatch reconcile) stays counted. The result column lists what was excluded (statements, total time, worst mean and max per class). `pg_stat_statements` is read at the end of the measured window, after a reset at its start, top-level statements only, rows of one text merged across roles |
| R6-budget | Owner decision 2026-12-27: every `cronhub.archive_reconcile` pass takes <= 10.5 s (the 10 s budget plus at most one batch of about 0.5 s), from the core job log (`finished_at - started_at`); an unfinished run started more than 10.5 s before the end-of-run reconciliation also fails. Counted over the whole run (warm-up and drain included), not only the measured window |
| R6-runs | Owner decision 2026-12-27: no `cronhub.archive_reconcile` run ended failed or cancelled, and none ran again after a failure or timeout (`core.jobs` has no timed_out status: such a run is requeued and ends succeeded with attempt > 1). Whole run, as R6-budget |
| R6-drain | Owner decision 2026-12-27: deletion keeps up with new history: attempts finished more than 30 days ago (two counts, no per-minute scan) fall between the start and the end of the window, or are gone (end < start, or end = 0). End equal to start above zero fails. In a window shorter than 30 days nothing new ages past 30 days, so this needs a backlog (`-seed-old-attempts` or an old database); with no old attempt at either end it is NOT MEASURED, not a pass. In a longer window the count falls only if deletion is at least as fast as the creation rate of 30 days earlier |

R5 classification (`cmd/cronhub-loadgen/statements.go`) is fail-closed: a statement leaves R5 only if it matches an explicit
exclusion rule (text prefix of the normalised statement plus the job or harness component that issues it). A statement that
matches no rule is counted as `unclassified`, so a new slow request statement cannot be hidden by a missing rule. Request rules
only label. The database role is reported but does not classify (the collector and the loadgen use the same role as the Webkit
application). A warning line is printed if a statement of a plugin role has a max execution time at the 10 s statement_timeout.
Reports written before 2026-12-27 used the old definition of R5 (every statement, top 8) and are not rewritten.

## 6. High availability (2 replicas, 100 hosts, 12 minutes, one replica killed mid-burst)

| ID | Threshold |
|---|---|
| H1 | Gates C1-C6 hold across the kill and the restart of the replica |
| H2 | Hosts connected to the killed replica reach the survivor (client side failover) and resume claiming within 30 s |
| H3 | Scheduler and `cronhub.incidents` pass are single-owner: 0 duplicate ticks; no second concurrent pass (row lock `incident_pass_lock`); `cronhub.dispatch` runs at most once per minute across replicas (job runs table) |
| H4 | Leases renewed through replica A are accepted by replica B (renew counter continues, no `lease_revoked` for a live task) |
| H5 | Attempts in flight on the killed replica end `succeeded`/`failed` by their host or `unknown` by lease expiry within lease + 90 s; none stay open |
| H6 | Owner decision 2026-12-25: during a replica kill, D2 is judged by this criterion instead of the >= 99.5 % gate. Per kill, at most one minute of Central ticks is lost; every lost tick is recorded `missed` (no silent loss, 0 duplicates, C1-C6 hold); dispatch is normal from the next minute. Cause: Webkit's fixed 5-minute job lease prevents an in-minute re-run of a `cronhub.dispatch` that ran on the killed replica ([re-check report](report-2026-12-25-recheck-c20e969.md)). |

## 7. CH12 incident pass at 1 000 hosts with 24 h of attempts

Volume: 1 000 runners, 100 jobs, about 500 000 attempts finished inside the last 24 h (mix of succeeded, failed, timed out,
missed, unknown, skipped), seeded as it would accumulate from the job mix above.

| ID | Threshold |
|---|---|
| I1 | `reconcileIncidents` transaction: p95 <= 5 s, max <= 15 s (the job timeout is 30 s and the cadence 60 s) |
| I2 | Passes do not overlap themselves: the lock row serializes them, no pass is skipped for more than 2 consecutive minutes |
| I3 | EXPLAIN ANALYZE of its heaviest statement: no sequential scan over `execution_attempts`; execution time <= 1 s |
| I4 | Dispatch pass (`cronhub.dispatch`) duration at the same volume: p95 <= 10 s |

**I3 scope (owner decision, 2026-12-24):** I3 applies only to the per-minute incident pass (the statement that runs every minute inside `cronhub.incidents`). The hourly state reconciliation is not gated by I3; its timing is reported for information only. The I3 numbers above are unchanged.

## 8. Rollback drill (0.4.x schema to 0.5.0 and back)

| ID | Threshold |
|---|---|
| B1 | Upgrade of a populated 0.4 schema (migrations through 00014) to 0.5.0 (00015, 00016) completes while the runner protocol keeps working; the one concurrent index build does not block claims (claim p95 stays within the burst limit) |
| B2 | Rolling combination: old plugin build and new schema, then new build and new schema, keep one schedule owner and 0 duplicates |
| B3 | Rollback per the runbook (stop issuing commands, stop the scheduler, reconcile running executions, return to the compatible build, keep audit and logs, verify one scheduler owner) leaves 0 data loss in ledger, audit and logs; any step the platform cannot do is listed as a limit, not skipped |

## 9. Harness checks (not acceptance gates)

These rows say whether a run measured what it claims to measure. They set no limit on CronHub, but they count in the
pass/fail total and a FAIL makes the run invalid: repeat it, do not read it as a result of the product. An unreadable proof
is a FAIL for the same reason.

| ID | Applies to | Condition |
|---|---|---|
| A0 | `CRONHUB_LOAD_TAMPER_EVIDENCE=none` (default) | No audit event has a hash: the chain was really off |
| A1 | `hash_chain` | Every audit event has a hash and links to the one before it, and the chain head is the last event |
| A2 | `hash_chain` | After the drain no plugin audit entry is queued and none is quarantined |

## 10. Evidence rules

The report states commit SHAs, Webkit ref, runner/loadgen version, exact commands, host specification, numbers and pass/fail
per row above, and every deviation from this file. A row that was not measured is marked `NOT MEASURED` with the reason; it is
never counted as passed. Secrets, tokens and certificates are not stored in the report.
