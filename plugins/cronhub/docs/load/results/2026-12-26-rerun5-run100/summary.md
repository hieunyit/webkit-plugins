# run100: 100 hosts, 2 replica(s), poll 5s

Window 08:20:00 .. 08:30:00 (UTC). loadgen ch14-2, plugin 36aee681f9cb, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

43 passed, 0 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=390 attempts=390 non-final=0 extra-attempts=0 drained=true by-status=map[failed:31 missed:1 skipped_overlap:4 succeeded:351 unknown:3] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=62 refused=62 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=3 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=17 ms p99.9=32 max=36 n=2604 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=21 ms p99.9=45 max=53 n=2372 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=20 ms p99.9=168 max=216 n=7692 errors=71 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=36 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=16 ms p99.9=22 max=22 n=678 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=16 ms p99.9=28 max=32 n=669 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=17 ms p99.9=178 max=219 n=2007 errors=11 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=22 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=29 ms p99.9=35 max=35 n=72 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=30 ms p99.9=52 max=52 n=550 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=35 ms p99.9=160 max=160 n=630 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=35 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=34 ms p99.9=43 max=43 n=33 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=32 ms p99.9=42 max=42 n=126 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=35 ms p99.9=93 max=93 n=186 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=43 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=13 ms max=18 n=120 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=14 ms max=28 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=23 ms max=35 n=120 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=20 ms max=34 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=13 ms max=17 n=120 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=12 ms max=22 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=2 p50=14.6s p95=14.8s max=14.8s (claim delay p95=12.3s; tick to execution created p95=0.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (354 of 354; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=3 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 7104 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r6-run100-db-1 CPU mean | <= 60 % | mean=45% p95=85% max=153% n=120 rss-max=398 MiB | PASS |
| R1-cronhub-ch14r6-run100-webkit-1 | cronhub-ch14r6-run100-webkit-1 CPU | mean <= 50 % | mean=13% p95=24% max=40% n=120 | PASS |
| R2-cronhub-ch14r6-run100-webkit-1 | cronhub-ch14r6-run100-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=50 MiB | NOT MEASURED |
| R1-cronhub-ch14r6-run100-webkit2-1 | cronhub-ch14r6-run100-webkit2-1 CPU | mean <= 50 % | mean=9% p95=19% max=24% n=120 | PASS |
| R2-cronhub-ch14r6-run100-webkit2-1 | cronhub-ch14r6-run100-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=100 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=6.6 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0711407 0.075356 1} {cronhub.dispatch succeeded 14 1.0651869999999994 2.347637 2} {cronhub.incidents succeeded 14 0.10000055 0.10361 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 82
- dropped_connections: 3
- enrolled: 100
- offers_claimed: 385
- probes: 62
- probes_accepted: 0
- probes_refused: 62
- replica_failovers: 82
- requests_sent: 23944
- results_accepted: 385
- results_rejected_by_server: 0
- simulated_executions: 385
- results by status: map[failed:31 succeeded:351 unknown:3]
- incidents by kind: map[attempt_failed:11 attempt_unknown:1 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 41 | 0 | 11 | 18 | 23 | 23 | 23 |
| check | burst | 408 | 0 | 11 | 20 | 28 | 36 | 36 |
| check | recovery | 432 | 0 | 11 | 18 | 25 | 33 | 33 |
| claim | normal | 2604 | 0 | 11 | 17 | 23 | 32 | 36 |
| claim | burst | 2372 | 0 | 11 | 21 | 29 | 45 | 53 |
| claim | recovery | 7692 | 71 | 11 | 20 | 49 | 168 | 216 |
| heartbeat | normal | 678 | 0 | 10 | 16 | 20 | 22 | 22 |
| heartbeat | burst | 669 | 0 | 11 | 16 | 20 | 28 | 32 |
| heartbeat | recovery | 2007 | 11 | 11 | 17 | 50 | 178 | 219 |
| probe | normal | 12 | 0 | 7 | 16 | 17 | 17 | 17 |
| probe | burst | 12 | 0 | 8 | 17 | 20 | 20 | 20 |
| probe | recovery | 34 | 0 | 8 | 15 | 23 | 23 | 23 |
| renew | normal | 1 | 0 | 15 | 15 | 15 | 15 | 15 |
| renew | burst | 13 | 0 | 17 | 26 | 27 | 27 | 27 |
| renew | recovery | 12 | 0 | 18 | 25 | 30 | 30 | 30 |
| result | normal | 33 | 0 | 23 | 34 | 43 | 43 | 43 |
| result | burst | 126 | 0 | 23 | 32 | 37 | 42 | 42 |
| result | recovery | 186 | 0 | 22 | 35 | 58 | 93 | 93 |
| start | normal | 30 | 0 | 18 | 29 | 35 | 35 | 35 |
| start | burst | 129 | 0 | 18 | 30 | 40 | 52 | 52 |
| start | recovery | 186 | 0 | 19 | 35 | 42 | 160 | 160 |
| ui_jobs | normal | 120 | 0 | 9 | 13 | 16 | 18 | 18 |
| ui_jobs | burst | 120 | 0 | 9 | 14 | 19 | 28 | 28 |
| ui_jobs | recovery | 360 | 2 | 9 | 16 | 20 | 45 | 45 |
| ui_overview | normal | 120 | 0 | 8 | 13 | 16 | 17 | 17 |
| ui_overview | burst | 120 | 0 | 7 | 12 | 15 | 22 | 22 |
| ui_overview | recovery | 360 | 3 | 8 | 14 | 18 | 24 | 24 |
| ui_runs | normal | 120 | 0 | 14 | 23 | 32 | 35 | 35 |
| ui_runs | burst | 120 | 0 | 14 | 20 | 28 | 34 | 34 |
| ui_runs | recovery | 360 | 2 | 13 | 23 | 28 | 80 | 80 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x71
- heartbeat / recovery: transport x11
- probe / normal: 404 not_found x6, 422 validation_failed x6
- probe / burst: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x17, 422 validation_failed x17
- ui_jobs / recovery: transport x2
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x2

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r6-run100-db-1 | 120 | 45 | 85 | 153 | 382 | 398 | 305 |
| cronhub-ch14r6-run100-mailpit-1 | 120 | 1 | 0 | 18 | 6 | 10 | 6 |
| cronhub-ch14r6-run100-redis-1 | 120 | 5 | 14 | 16 | 4 | 8 | 4 |
| cronhub-ch14r6-run100-webkit-1 | 120 | 13 | 24 | 40 | 47 | 50 | 42 |
| cronhub-ch14r6-run100-webkit2-1 | 120 | 9 | 19 | 24 | 47 | 100 | 48 |

## Ledger

- executions 138, targets 390, attempts 390, by status map[failed:31 missed:1 skipped_overlap:4 succeeded:351 unknown:3]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0711407 0.075356 1} {cronhub.dispatch succeeded 14 1.0651869999999994 2.347637 2} {cronhub.incidents succeeded 14 0.10000055 0.10361 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{170 4.0882995 12.284346549999997 14.847534} fanout:{54 3.2820115000000003 9.919243249999996 12.380851} steady:{130 2.991167 9.388521749999999 14.615477}]
- last claim after tick per tick (seconds): map[burst:{2 14.6488605 14.82766665 14.847534} fanout:{6 8.489324499999999 12.01657175 12.380851} steady:{130 2.991167 9.388521749999999 14.615477}]
- unknown after start (seconds): {N:3 P50:150.025283 P95:150.0323228 Max:150.033105}
- top statements:
  - 1.2 ms mean, 24 ms max, 18091 calls: `SELECT core_api.machine_require($1)`
  - 0.4 ms mean, 6 ms max, 16800 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.3 ms mean, 17 ms max, 13041 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 5.9 ms mean, 25 ms max, 618 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.2 ms mean, 3 ms max, 18121 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 2.2 ms mean, 26 ms max, 1047 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 6.6 ms mean, 17 ms max, 248 calls: `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plugin_backends()`
  - 0.1 ms mean, 4 ms max, 18091 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +4m0s restart webkit2: issued 08:24:00, returned 08:24:01 
- +7m0s restart webkit: issued 08:27:00, returned 08:27:01 
