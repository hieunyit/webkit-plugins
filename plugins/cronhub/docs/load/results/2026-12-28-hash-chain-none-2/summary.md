# 300-none-2: 300 hosts, 2 replica(s), poll 5s

Window 03:33:00 .. 03:43:00 (UTC). loadgen ch14-4, plugin 0361639f60ef, Webkit v1.0.0.

42 passed, 0 failed, 8 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1529 attempts=1529 non-final=0 extra-attempts=0 drained=true by-status=map[failed:126 missed:7 skipped_overlap:15 succeeded:1372 unknown:9] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=42 refused=42 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=9 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=6 ms p99.9=13 max=37 n=23633 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=7 ms p99.9=19 max=38 n=14648 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=37 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=5 ms p99.9=14 max=32 n=6060 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=5 ms p99.9=24 max=30 n=3995 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=32 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=8 ms p99.9=22 max=22 n=728 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=12 ms p99.9=28 max=31 n=3130 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=22 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=11 ms p99.9=16 max=16 n=273 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=12 ms p99.9=21 max=21 n=759 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=16 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=6 ms max=8 n=360 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=7 ms max=8 n=240 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=5 ms max=8 n=360 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=5 ms max=7 n=240 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=4 ms max=9 n=360 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=5 ms max=7 n=240 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=11.4s p95=14.7s max=14.7s (claim delay p95=9.0s; tick to execution created p95=0.5s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1366 of 1366; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=9 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 53226 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14-300-none-2-db-1 CPU mean | <= 60 % | mean=20% p95=34% max=83% n=120 rss-max=533 MiB | PASS |
| R1-cronhub-ch14-300-none-2-webkit-1 | cronhub-ch14-300-none-2-webkit-1 CPU | mean <= 50 % | mean=9% p95=13% max=28% n=120 | PASS |
| R2-cronhub-ch14-300-none-2-webkit-1 | cronhub-ch14-300-none-2-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=58 MiB | NOT MEASURED |
| R1-cronhub-ch14-300-none-2-webkit2-1 | cronhub-ch14-300-none-2-webkit2-1 CPU | mean <= 50 % | mean=9% p95=14% max=31% n=120 | PASS |
| R2-cronhub-ch14-300-none-2-webkit2-1 | cronhub-ch14-300-none-2-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=57 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=41 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the request-path statements (top 8 by total time; background jobs and harness statements excluded, listed in the Ledger section) | <= 50 ms | worst mean=0.7 ms over 8 statements; excluded: background 4 statements 0.0 s total (worst mean 3.0 ms, max 11 ms); harness 3 statements 0.4 s total (worst mean 0.5 ms, max 3 ms); unclassified but counted 93 statements 5.1 s total | PASS |
| R6-budget | retention pass duration (10 s budget + one batch of about 0.5 s), whole run | <= 10.5 s | max finished=0.02 s over 3 runs (overshoot of the 10 s budget 0.00 s); unfinished runs older than 10.5 s=0 (oldest 0.0 s) | PASS |
| R6-runs | retention passes failed or cancelled, or run again after a failure or timeout (core.jobs attempt > 1), whole run | 0 | failed/cancelled=0 retried=0 of 3 runs (succeeded x3) | PASS |
| R6-drain | attempts older than 30 days fall over the window (deletion keeps up with new history) | end < start, or end = 0 | no history older than 30 days at either end of the window (run with -seed-old-attempts or a database older than 30 days) | NOT MEASURED |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0224708 0.022952 1 0 0 0} {cronhub.dispatch succeeded 16 0.278696 0.282257 1 0 0 0} {cronhub.incidents succeeded 16 0.05847 0.063432 1 0 0 0}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |
| A0 | audit hash chain was off (no event hashed) | 0 hashed | events=7047 hashed=0 | PASS |

## Client counters

- credential_renew_failed: 0
- credential_renewed: 0
- cycle_backoffs: 1
- dropped_connections: 9
- enrolled: 300
- offers_claimed: 1507
- probes: 42
- probes_accepted: 0
- probes_refused: 42
- replica_failovers: 0
- requests_sent: 81313
- results_accepted: 1507
- results_rejected_by_server: 0
- simulated_executions: 1507
- results by status: map[failed:126 succeeded:1372 unknown:9]
- incidents by kind: map[attempt_failed:41 attempt_unknown:4 tick_missed:3]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 446 | 0 | 4 | 6 | 7 | 13 | 13 |
| check | burst | 2296 | 0 | 4 | 6 | 8 | 25 | 31 |
| claim | normal | 23633 | 0 | 4 | 6 | 8 | 13 | 37 |
| claim | burst | 14648 | 0 | 4 | 7 | 10 | 19 | 38 |
| heartbeat | normal | 6060 | 0 | 4 | 5 | 7 | 14 | 32 |
| heartbeat | burst | 3995 | 0 | 4 | 5 | 7 | 24 | 30 |
| probe | normal | 14 | 0 | 3 | 7 | 9 | 9 | 9 |
| probe | burst | 12 | 0 | 4 | 6 | 8 | 8 | 8 |
| renew | normal | 16 | 0 | 5 | 7 | 8 | 8 | 8 |
| renew | burst | 69 | 0 | 5 | 7 | 9 | 11 | 11 |
| result | normal | 273 | 0 | 6 | 11 | 14 | 16 | 16 |
| result | burst | 759 | 0 | 7 | 12 | 18 | 21 | 21 |
| start | normal | 266 | 0 | 5 | 8 | 11 | 22 | 22 |
| start | burst | 765 | 0 | 6 | 12 | 17 | 28 | 31 |
| ui_jobs | normal | 360 | 0 | 4 | 6 | 8 | 8 | 8 |
| ui_jobs | burst | 240 | 0 | 4 | 7 | 7 | 8 | 8 |
| ui_overview | normal | 360 | 0 | 3 | 4 | 6 | 9 | 9 |
| ui_overview | burst | 240 | 0 | 3 | 5 | 6 | 7 | 7 |
| ui_runs | normal | 360 | 0 | 3 | 5 | 6 | 8 | 8 |
| ui_runs | burst | 240 | 0 | 4 | 5 | 7 | 7 | 7 |

## Non-2xx responses by operation, class and code

- probe / normal: 404 not_found x7, 422 validation_failed x7
- probe / burst: 404 not_found x6, 422 validation_failed x6

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14-300-none-2-db-1 | 120 | 20 | 34 | 83 | 502 | 533 | 532 |
| cronhub-ch14-300-none-2-mailpit-1 | 120 | 0 | 3 | 5 | 7 | 8 | 7 |
| cronhub-ch14-300-none-2-redis-1 | 120 | 1 | 4 | 5 | 5 | 6 | 5 |
| cronhub-ch14-300-none-2-webkit-1 | 120 | 9 | 13 | 28 | 57 | 58 | 58 |
| cronhub-ch14-300-none-2-webkit2-1 | 120 | 9 | 14 | 31 | 57 | 57 | 56 |

## Ledger

- executions 435, targets 1529, attempts 1529, by status map[failed:126 missed:7 skipped_overlap:15 succeeded:1372 unknown:9]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0224708 0.022952 1 0 0 0} {cronhub.dispatch succeeded 16 0.278696 0.282257 1 0 0 0} {cronhub.incidents succeeded 16 0.05847 0.063432 1 0 0 0}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 3.245396 8.963574 14.746531} fanout:{182 3.8357945 11.32130625 17.69586} steady:{419 3.258014 9.936271799999998 12.122671}]
- last claim after tick per tick (seconds): map[burst:{9 11.422702 14.680854199999999 14.746531} fanout:{7 11.023877 17.043375899999997 17.69586} steady:{419 3.258014 9.936271799999998 12.122671}]
- unknown after start (seconds): {N:9 P50:150.010622 P95:150.013904 Max:150.015392}
- top statements:
  - 0.4 ms mean, 3 ms max, 53226 calls, 20.2 s total, request: `SELECT core_api.machine_require($1)`
  - 0.1 ms mean, 4 ms max, 53252 calls, 7.4 s total, request: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.0 ms mean, 1 ms max, 53239 calls, 2.1 s total, request: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.7 ms mean, 5 ms max, 3094 calls, 2.1 s total, request: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.0 ms mean, 4 ms max, 38281 calls, 1.0 s total, request: `WITH mine AS MATERIALIZED ( SELECT id,target_id,status,lease_until,not_after FROM cronhub.execution_attempts WHERE runner_id=$1 AND finished_at IS NULL UNION AL`
  - 0.1 ms mean, 16 ms max, 4903 calls, 0.7 s total, unclassified: `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10::text], lease.occurred_at+make_interval(secs=>lea`
  - 0.2 ms mean, 2 ms max, 3095 calls, 0.7 s total, unclassified: `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, actor_email) VALUES ($1,$2,$3,$4,$5,$6)`
  - 0.1 ms mean, 1 ms max, 10055 calls, 0.6 s total, request: `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1`
- statements read: 123 (top by total time); by class: map[background:{4 24 46.47442300000001 3.0039468000000005 11.376053} harness:{3 840 377.1489990000002 0.5473741450000003 3.033258} request:{16 231461 36042.80491499999 0.9167831400000002 4.866358} unclassified:{93 272046 5052.183842000001 1.858167 15.63904}]
- excluded from R5 by rule:
  - background: cronhub.archive_reconcile: ledger retention, candidates: 1 statements, 2 calls, 0.0 s total, worst mean 0.0 ms
  - background: cronhub.archive_reconcile: renewal sweep: 1 statements, 2 calls, 0.0 s total, worst mean 0.0 ms
  - background: cronhub.incidents: incident pass: 2 statements, 20 calls, 0.0 s total, worst mean 3.0 ms
  - harness: loadgen dbSampler: connections: 1 statements, 120 calls, 0.0 s total, worst mean 0.2 ms
  - harness: loadgen dbSampler: runners with two live leases: 1 statements, 120 calls, 0.0 s total, worst mean 0.2 ms
  - harness: loadgen: audit queue, chain and WAL samples: 1 statements, 600 calls, 0.3 s total, worst mean 0.5 ms
- retention: old attempts at window start 0, end 0; retention DELETE rows -1 (-1: not measured)

## Audit chain

- audit.tamper_evidence: none
- host CPUs 4, container CPU limits: webkit=2 db=4; loadgen process 5 % of one core (measured window)
- queue (core.audit_plugin_pending, 600 samples of 1 s): mean 0.0, p99 1, max 2, at window end 0, oldest entry max 0.005 s; first empty sample 1.1 s after the window end (-1: never)
- lock waits (sampled): max backends waiting on any lock 0; on core.audit_chain_head: 0 samples, max 0 backends, longest 0 ms
- WAL written in the window: 29.2 MiB
- log lines, whole run: writes refused at audit_max_pending 0, drains not finished 0; sample errors 0
- proof: events 7047, with event_hash 0; cronhub 4958, with event_hash 0; chain head seq 0, max hashed seq 0, broken links 0; pending 0, quarantined 0, audit_max_pending 10000
- audit statements in the window (pg_stat_statements; time includes lock waits):
  - 0.68 ms mean, 5 ms max, 3094 calls, 2.1 s total: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.22 ms mean, 2 ms max, 3095 calls, 0.7 s total: `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, actor_email) VALUES ($1,$2,$3,$4,$5,$6)`
  - 0.14 ms mean, 3 ms max, 3095 calls, 0.4 s total: `-- name: InsertPlainEvent :one INSERT INTO core.audit_events (id, occurred_at, actor_type, actor_id, session_id_hash, action, module, target_type, target_id, scope_module, scope_kind, scope_id, result`
  - 0.06 ms mean, 1 ms max, 4465 calls, 0.3 s total: `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scope_module, scope_kind, scope_id, result, changes, reason, batch_id, request_id, pii_digest,`
  - 0.02 ms mean, 0 ms max, 2942 calls, 0.1 s total: `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AND e.occurred_at = k.at`
  - 0.02 ms mean, 1 ms max, 2942 calls, 0.0 s total: `DELETE FROM core.audit_plugin_pending WHERE id = ANY($1)`
  - 0.01 ms mean, 0 ms max, 514 calls, 0.0 s total: `SELECT count(*) FROM core.audit_plugin_pending`
