# ha300: 300 hosts, 2 replica(s), poll 5s

Window 07:38:00 .. 07:50:00 (UTC). loadgen ch14-2, plugin 36aee681f9cb, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

37 passed, 1 failed, 10 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1578 attempts=1578 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:18 failed:120 missed:5 skipped_overlap:19 succeeded:1404 unknown:12] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=42 refused=42 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=12 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=18 ms p99.9=59 max=98 n=13578 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=23 ms p99.9=66 max=142 n=32274 errors=348 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=98 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=17 ms p99.9=59 max=69 n=3431 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=22 ms p99.9=66 max=114 n=8587 errors=101 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=69 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=32 ms p99.9=46 max=46 n=281 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=35 ms p99.9=68 max=112 n=3723 errors=1 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=46 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=29 ms p99.9=39 max=39 n=122 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=39 ms p99.9=73 max=77 n=995 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=39 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=21 ms max=48 n=206 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | no samples | NOT MEASURED |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=20 ms max=36 n=206 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | no samples | NOT MEASURED |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=16 ms max=27 n=206 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | no samples | NOT MEASURED |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=18.2s p95=22.9s max=23.2s (claim delay p95=14.3s; tick to execution created p95=1.0s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1415 of 1415; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=12 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 17412 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r6-ha300-db-1 CPU mean | <= 60 % | mean=62% p95=133% max=181% n=144 rss-max=436 MiB | FAIL |
| R1-cronhub-ch14r6-ha300-webkit-1 | cronhub-ch14r6-ha300-webkit-1 CPU | mean <= 50 % | mean=26% p95=70% max=104% n=126 | PASS |
| R2-cronhub-ch14r6-ha300-webkit-1 | cronhub-ch14r6-ha300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=79 MiB | NOT MEASURED |
| R1-cronhub-ch14r6-ha300-webkit2-1 | cronhub-ch14r6-ha300-webkit2-1 CPU | mean <= 50 % | mean=22% p95=44% max=87% n=126 | PASS |
| R2-cronhub-ch14r6-ha300-webkit2-1 | cronhub-ch14r6-ha300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=93 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=3.5 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.028025449999999997 0.029513 1} {cronhub.dispatch succeeded 17 0.8903175999999999 0.934844 1} {cronhub.incidents succeeded 17 0.15523119999999999 0.172856 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit2 killed at 07:40:00: 41.5 -> 77.5 req/s (x1.87) | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit killed at 07:44:00: 0.0 -> 77.5 req/s (x77451.65) | PASS |

## Client counters

- cycle_backoffs: 450
- dropped_connections: 12
- enrolled: 300
- offers_claimed: 1537
- probes: 42
- probes_accepted: 0
- probes_refused: 42
- replica_failovers: 450
- requests_sent: 91700
- results_accepted: 1537
- results_rejected_by_server: 0
- simulated_executions: 1536
- results by status: map[cancelled:1 failed:120 succeeded:1404 unknown:12]
- incidents by kind: map[attempt_failed:36 attempt_unknown:4 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 158 | 0 | 11 | 17 | 23 | 23 | 23 |
| check | recovery | 2645 | 1 | 11 | 21 | 33 | 60 | 112 |
| claim | normal | 13578 | 0 | 11 | 18 | 28 | 59 | 98 |
| claim | recovery | 32274 | 348 | 11 | 23 | 38 | 66 | 142 |
| heartbeat | normal | 3431 | 0 | 10 | 17 | 26 | 59 | 69 |
| heartbeat | recovery | 8587 | 101 | 10 | 22 | 34 | 66 | 114 |
| probe | normal | 8 | 0 | 8 | 28 | 28 | 28 | 28 |
| probe | recovery | 26 | 0 | 9 | 16 | 43 | 43 | 43 |
| renew | normal | 4 | 0 | 12 | 16 | 16 | 16 | 16 |
| renew | recovery | 81 | 0 | 16 | 29 | 34 | 37 | 37 |
| result | normal | 122 | 0 | 22 | 29 | 36 | 39 | 39 |
| result | recovery | 995 | 0 | 22 | 39 | 54 | 73 | 77 |
| start | normal | 119 | 0 | 20 | 32 | 44 | 46 | 46 |
| start | recovery | 997 | 0 | 19 | 35 | 55 | 68 | 108 |
| ui_jobs | normal | 206 | 0 | 14 | 21 | 26 | 48 | 48 |
| ui_jobs | recovery | 514 | 94 | 13 | 23 | 32 | 91 | 91 |
| ui_overview | normal | 206 | 0 | 9 | 16 | 21 | 27 | 27 |
| ui_overview | recovery | 514 | 94 | 9 | 17 | 25 | 39 | 39 |
| ui_runs | normal | 206 | 0 | 11 | 20 | 24 | 36 | 36 |
| ui_runs | recovery | 514 | 94 | 12 | 23 | 38 | 57 | 57 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x1
- claim / recovery: transport x348
- heartbeat / recovery: transport x101
- probe / normal: 404 not_found x4, 422 validation_failed x4
- probe / recovery: 404 not_found x13, 422 validation_failed x13
- ui_jobs / recovery: transport x94
- ui_overview / recovery: transport x94
- ui_runs / recovery: transport x94

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r6-ha300-db-1 | 144 | 62 | 133 | 181 | 430 | 436 | 327 |
| cronhub-ch14r6-ha300-mailpit-1 | 144 | 1 | 9 | 19 | 6 | 9 | 6 |
| cronhub-ch14r6-ha300-redis-1 | 144 | 3 | 14 | 16 | 6 | 10 | 6 |
| cronhub-ch14r6-ha300-webkit-1 | 126 | 26 | 70 | 104 | 58 | 79 | 41 |
| cronhub-ch14r6-ha300-webkit2-1 | 126 | 22 | 44 | 87 | 55 | 93 | 69 |

## Ledger

- executions 484, targets 1578, attempts 1578, by status map[cancelled:18 failed:120 missed:5 skipped_overlap:19 succeeded:1404 unknown:12]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.028025449999999997 0.029513 1} {cronhub.dispatch succeeded 17 0.8903175999999999 0.934844 1} {cronhub.incidents succeeded 17 0.15523119999999999 0.172856 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 4.977508 14.349358799999997 23.224853} fanout:{182 4.140852 10.4356364 15.947389} steady:{451 3.495657 12.902566 17.277798}]
- last claim after tick per tick (seconds): map[burst:{9 18.186807 22.910739799999998 23.224853} fanout:{7 10.436702 15.343713399999999 15.947389} steady:{451 3.495657 12.902566 17.277798}]
- unknown after start (seconds): {N:12 P50:150.028762 P95:150.042881 Max:150.053815}
- top statements:
  - 1.0 ms mean, 25 ms max, 69241 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 28 ms max, 62655 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.2 ms mean, 10 ms max, 50877 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 1.8 ms mean, 20 ms max, 3385 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 15 ms max, 69259 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 10 ms max, 69241 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.1 ms mean, 9 ms max, 69241 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 3.5 ms mean, 17 ms max, 707 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_requested_at AS paused_at,r.id AS latest_revision_i`

## Chaos events

- +2m0s kill webkit2: issued 07:40:00, returned 07:40:01 
- +3m30s start webkit2: issued 07:41:30, returned 07:41:33 
- +6m0s kill webkit: issued 07:44:00, returned 07:44:01 
- +7m30s start webkit: issued 07:45:30, returned 07:45:33 
