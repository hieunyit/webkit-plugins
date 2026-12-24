# ha300: 300 hosts, 2 replica(s), poll 5s

Window 21:48:00 .. 22:00:00 (UTC). loadgen ch14-2, plugin 9d71e23d9a38+dirty, Webkit 3433d0d2cffce9cf8a6bcb7a66a236db3d235179.

36 passed, 2 failed, 10 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1578 attempts=1578 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:18 failed:109 missed:65 skipped_overlap:15 succeeded:1362 unknown:9] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=54 refused=54 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=9 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=17 ms p99.9=41 max=52 n=13584 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=23 ms p99.9=392 max=461 n=32277 errors=348 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=52 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=17 ms p99.9=28 max=139 n=3453 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=22 ms p99.9=383 max=431 n=8591 errors=102 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=139 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=37 ms p99.9=45 max=45 n=276 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=345 ms p99.9=444 max=446 n=3594 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=45 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=41 ms p99.9=46 max=46 n=119 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=297 ms p99.9=428 max=448 n=954 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=46 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=20 ms max=28 n=206 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | no samples | NOT MEASURED |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=16 ms max=20 n=206 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | no samples | NOT MEASURED |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=14 ms max=21 n=206 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | no samples | NOT MEASURED |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=18.5s p95=21.5s max=22.2s (claim delay p95=14.1s; tick to execution created p95=60.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 96.04 % (1359 of 1415; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=9 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 17432 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r4-ha300-db-1 CPU mean | <= 60 % | mean=79% p95=143% max=229% n=144 rss-max=436 MiB | FAIL |
| R1-cronhub-ch14r4-ha300-webkit-1 | cronhub-ch14r4-ha300-webkit-1 CPU | mean <= 50 % | mean=34% p95=78% max=144% n=125 | PASS |
| R2-cronhub-ch14r4-ha300-webkit-1 | cronhub-ch14r4-ha300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=72 MiB | NOT MEASURED |
| R1-cronhub-ch14r4-ha300-webkit2-1 | cronhub-ch14r4-ha300-webkit2-1 CPU | mean <= 50 % | mean=42% p95=76% max=155% n=125 | PASS |
| R2-cronhub-ch14r4-ha300-webkit2-1 | cronhub-ch14r4-ha300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=67 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=2.0 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.021947049999999996 0.022954 1} {cronhub.dispatch succeeded 17 0.7827015999999999 0.878252 1} {cronhub.incidents succeeded 17 0.09331739999999998 0.101431 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit2 killed at 21:50:00: 41.8 -> 77.3 req/s (x1.85) | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit killed at 21:54:00: 0.0 -> 76.8 req/s (x76824.12) | PASS |

## Client counters

- cycle_backoffs: 472
- dropped_connections: 9
- enrolled: 300
- offers_claimed: 1484
- probes: 54
- probes_accepted: 0
- probes_refused: 54
- replica_failovers: 450
- requests_sent: 87095
- results_accepted: 1480
- results_rejected_by_server: 4
- simulated_executions: 1480
- results by status: map[failed:109 succeeded:1362 unknown:9]
- incidents by kind: map[attempt_failed:41 attempt_unknown:4 tick_missed:4]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 152 | 0 | 13 | 19 | 22 | 25 | 25 |
| check | recovery | 2570 | 0 | 13 | 32 | 310 | 401 | 432 |
| claim | normal | 13584 | 0 | 13 | 17 | 27 | 41 | 52 |
| claim | recovery | 32277 | 348 | 13 | 23 | 68 | 392 | 461 |
| heartbeat | normal | 3453 | 0 | 13 | 17 | 20 | 28 | 139 |
| heartbeat | recovery | 8591 | 102 | 13 | 22 | 227 | 383 | 431 |
| probe | normal | 10 | 0 | 6 | 19 | 19 | 19 | 19 |
| probe | recovery | 26 | 0 | 9 | 17 | 24 | 24 | 24 |
| renew | normal | 4 | 0 | 19 | 21 | 21 | 21 | 21 |
| renew | recovery | 80 | 0 | 18 | 24 | 25 | 28 | 28 |
| result | normal | 119 | 0 | 32 | 41 | 46 | 46 | 46 |
| result | recovery | 954 | 0 | 35 | 297 | 387 | 428 | 448 |
| start | normal | 120 | 0 | 28 | 37 | 43 | 45 | 45 |
| start | recovery | 944 | 0 | 35 | 345 | 415 | 444 | 446 |
| ui_jobs | normal | 206 | 0 | 14 | 20 | 23 | 28 | 28 |
| ui_jobs | recovery | 514 | 95 | 14 | 20 | 27 | 66 | 66 |
| ui_overview | normal | 206 | 0 | 9 | 14 | 18 | 21 | 21 |
| ui_overview | recovery | 514 | 95 | 9 | 15 | 18 | 36 | 36 |
| ui_runs | normal | 206 | 0 | 11 | 16 | 18 | 20 | 20 |
| ui_runs | recovery | 514 | 95 | 11 | 18 | 25 | 30 | 30 |

## Non-2xx responses by operation, class and code

- check / recovery: 503 plugin_unavailable x4
- claim / recovery: 503 plugin_unavailable x2, transport x348
- heartbeat / recovery: 503 plugin_unavailable x10, transport x102
- probe / normal: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x13, 422 validation_failed x13
- result / recovery: 409 invalid_state_transition x4, 503 plugin_unavailable x9
- start / recovery: 503 plugin_unavailable x4
- ui_jobs / recovery: transport x95
- ui_overview / recovery: transport x95
- ui_runs / recovery: transport x95

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r4-ha300-db-1 | 144 | 79 | 143 | 229 | 430 | 436 | 294 |
| cronhub-ch14r4-ha300-mailpit-1 | 144 | 1 | 13 | 17 | 6 | 9 | 6 |
| cronhub-ch14r4-ha300-redis-1 | 144 | 5 | 16 | 18 | 4 | 8 | 4 |
| cronhub-ch14r4-ha300-webkit-1 | 125 | 34 | 78 | 144 | 59 | 72 | 39 |
| cronhub-ch14r4-ha300-webkit2-1 | 125 | 42 | 76 | 155 | 55 | 67 | 66 |

## Ledger

- executions 484, targets 1578, attempts 1578, by status map[cancelled:18 failed:109 missed:65 skipped_overlap:15 succeeded:1362 unknown:9]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.021947049999999996 0.022954 1} {cronhub.dispatch succeeded 17 0.7827015999999999 0.878252 1} {cronhub.incidents succeeded 17 0.09331739999999998 0.101431 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 5.270994 14.068065999999995 22.248812} fanout:{156 4.091132 10.738972 24.202994} steady:{420 3.7899165 13.590969999999999 21.987644}]
- last claim after tick per tick (seconds): map[burst:{9 18.541005 21.496828400000002 22.248812} fanout:{6 9.592661 21.66370075 24.202994} steady:{420 3.7899165 13.590969999999999 21.987644}]
- unknown after start (seconds): {N:9 P50:150.040382 P95:150.04505279999998 Max:150.045538}
- top statements:
  - 1.1 ms mean, 20 ms max, 69059 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 12 ms max, 71290 calls: `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id,name FROM g UNION ALL SELECT scope_id AS id,scope`
  - 0.2 ms mean, 14 ms max, 69133 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.2 ms mean, 4 ms max, 71305 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 10 ms max, 50881 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.1 ms mean, 7 ms max, 69059 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 2.0 ms mean, 22 ms max, 3214 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 5 ms max, 69084 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`

## Chaos events

- +2m0s kill webkit2: issued 21:50:00, returned 21:50:01 
- +3m30s start webkit2: issued 21:51:30, returned 21:51:33 
- +6m0s kill webkit: issued 21:54:00, returned 21:54:01 
- +7m30s start webkit: issued 21:55:30, returned 21:55:33 
