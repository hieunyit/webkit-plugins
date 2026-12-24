# run300: 300 hosts, 2 replica(s), poll 5s

Window 13:02:00 .. 13:12:00 (UTC). loadgen ch14-2, plugin fe84b4fb6b8b, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

41 passed, 2 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1470 attempts=1470 non-final=0 extra-attempts=0 drained=true by-status=map[failed:120 missed:9 skipped_overlap:17 succeeded:1314 unknown:10] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=50 refused=50 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=10 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=26 ms p99.9=57 max=81 n=11760 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=660 ms p99.9=1127 max=1187 n=3374 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=26 ms p99.9=148 max=294 n=22846 errors=163 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=81 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=24 ms p99.9=38 max=44 n=2995 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=818 ms p99.9=1099 max=1111 n=957 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=24 ms p99.9=146 max=286 n=6030 errors=49 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=44 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=45 ms p99.9=81 max=81 n=388 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=983 ms p99.9=1147 max=1147 n=1169 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=94 ms p99.9=171 max=172 n=2152 errors=21 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=81 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=53 ms p99.9=92 max=92 n=152 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=878 ms p99.9=1078 max=1078 n=318 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=79 ms p99.9=172 max=177 n=578 errors=2 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=92 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=22 ms max=33 n=180 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=18 ms max=21 n=60 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=23 n=180 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=18 ms max=22 n=60 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=17 ms max=22 n=180 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=19 ms max=22 n=60 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=20.8s p95=26.2s max=26.6s (claim delay p95=16.7s; tick to execution created p95=3.9s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1311 of 1311; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=10 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 21113 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=45 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x1] | PASS |
| R3-cpu | cronhub-ch14r3-run300-db-1 CPU mean | <= 60 % | mean=89% p95=174% max=530% n=120 rss-max=467 MiB | FAIL |
| R1-cronhub-ch14r3-run300-webkit-1 | cronhub-ch14r3-run300-webkit-1 CPU | mean <= 50 % | mean=38% p95=62% max=115% n=120 | PASS |
| R2-cronhub-ch14r3-run300-webkit-1 | cronhub-ch14r3-run300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=64 MiB | NOT MEASURED |
| R1-cronhub-ch14r3-run300-webkit2-1 | cronhub-ch14r3-run300-webkit2-1 CPU | mean <= 50 % | mean=34% p95=66% max=103% n=120 | PASS |
| R2-cronhub-ch14r3-run300-webkit2-1 | cronhub-ch14r3-run300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=61 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=36 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.8 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.036613599999999996 0.03702 1} {cronhub.dispatch succeeded 14 0.97640165 1.007029 1} {cronhub.incidents succeeded 14 0.10785905 0.112671 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 250
- dropped_connections: 10
- enrolled: 300
- offers_claimed: 1445
- probes: 50
- probes_accepted: 0
- probes_refused: 50
- replica_failovers: 235
- requests_sent: 75425
- results_accepted: 1444
- results_rejected_by_server: 1
- simulated_executions: 1444
- results by status: map[failed:120 succeeded:1314 unknown:10]
- incidents by kind: map[attempt_failed:46 attempt_unknown:4 tick_missed:3]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 234 | 0 | 16 | 27 | 32 | 49 | 49 |
| check | burst | 817 | 0 | 16 | 522 | 927 | 1024 | 1028 |
| check | recovery | 1549 | 21 | 15 | 25 | 54 | 88 | 139 |
| claim | normal | 11760 | 0 | 16 | 26 | 36 | 57 | 81 |
| claim | burst | 3374 | 0 | 17 | 660 | 1015 | 1127 | 1187 |
| claim | recovery | 22846 | 163 | 15 | 26 | 44 | 148 | 294 |
| heartbeat | normal | 2995 | 0 | 16 | 24 | 29 | 38 | 44 |
| heartbeat | burst | 957 | 0 | 16 | 818 | 959 | 1099 | 1111 |
| heartbeat | recovery | 6030 | 49 | 14 | 24 | 39 | 146 | 286 |
| probe | normal | 10 | 0 | 6 | 21 | 21 | 21 | 21 |
| probe | burst | 4 | 0 | 7 | 12 | 12 | 12 | 12 |
| probe | recovery | 24 | 0 | 8 | 16 | 17 | 17 | 17 |
| renew | normal | 6 | 0 | 18 | 26 | 26 | 26 | 26 |
| renew | burst | 27 | 0 | 19 | 31 | 45 | 45 | 45 |
| renew | recovery | 47 | 0 | 21 | 31 | 37 | 37 | 37 |
| result | normal | 152 | 0 | 30 | 53 | 74 | 92 | 92 |
| result | burst | 318 | 0 | 37 | 878 | 968 | 1078 | 1078 |
| result | recovery | 578 | 2 | 33 | 79 | 150 | 172 | 177 |
| start | normal | 148 | 0 | 29 | 45 | 70 | 81 | 81 |
| start | burst | 325 | 0 | 462 | 983 | 1093 | 1147 | 1147 |
| start | recovery | 556 | 0 | 30 | 94 | 152 | 171 | 172 |
| ui_jobs | normal | 180 | 0 | 14 | 22 | 25 | 33 | 33 |
| ui_jobs | burst | 60 | 0 | 12 | 18 | 20 | 21 | 21 |
| ui_jobs | recovery | 360 | 3 | 12 | 19 | 22 | 28 | 28 |
| ui_overview | normal | 180 | 0 | 9 | 17 | 18 | 22 | 22 |
| ui_overview | burst | 60 | 0 | 10 | 19 | 20 | 22 | 22 |
| ui_overview | recovery | 360 | 3 | 7 | 13 | 18 | 44 | 44 |
| ui_runs | normal | 180 | 0 | 11 | 18 | 21 | 23 | 23 |
| ui_runs | burst | 60 | 0 | 10 | 18 | 19 | 22 | 22 |
| ui_runs | recovery | 360 | 3 | 10 | 18 | 22 | 29 | 29 |

## Non-2xx responses by operation, class and code

- check / burst: 503 plugin_unavailable x8
- check / recovery: transport x21
- claim / burst: 503 plugin_unavailable x12
- claim / recovery: transport x163
- heartbeat / burst: 503 plugin_unavailable x10
- heartbeat / recovery: transport x49
- probe / normal: 404 not_found x5, 422 validation_failed x5
- probe / burst: 404 not_found x2, 422 validation_failed x2
- probe / recovery: 404 not_found x12, 422 validation_failed x12
- result / burst: 409 invalid_state_transition x1, 503 plugin_unavailable x14
- result / recovery: transport x2
- start / burst: 503 plugin_unavailable x1
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r3-run300-db-1 | 120 | 89 | 174 | 530 | 448 | 467 | 330 |
| cronhub-ch14r3-run300-mailpit-1 | 120 | 1 | 11 | 17 | 6 | 10 | 6 |
| cronhub-ch14r3-run300-redis-1 | 120 | 5 | 14 | 16 | 4 | 7 | 4 |
| cronhub-ch14r3-run300-webkit-1 | 120 | 38 | 62 | 115 | 56 | 64 | 49 |
| cronhub-ch14r3-run300-webkit2-1 | 120 | 34 | 66 | 103 | 56 | 61 | 61 |

## Ledger

- executions 405, targets 1470, attempts 1470, by status map[failed:120 missed:9 skipped_overlap:17 succeeded:1314 unknown:10]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.036613599999999996 0.03702 1} {cronhub.dispatch succeeded 14 0.97640165 1.007029 1} {cronhub.incidents succeeded 14 0.10785905 0.112671 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 7.520239 16.717090199999998 26.641457} fanout:{156 6.936782 15.276567499999999 20.296089} steady:{390 6.4870865 14.097379149999997 19.529647}]
- last claim after tick per tick (seconds): map[burst:{9 20.77502 26.249631 26.641457} fanout:{6 16.670465 20.142798 20.296089} steady:{390 6.4870865 14.097379149999997 19.529647}]
- unknown after start (seconds): {N:10 P50:150.03488249999998 P95:150.04865264999998 Max:150.052677}
- top statements:
  - 1.1 ms mean, 24 ms max, 57600 calls: `SELECT core_api.machine_require($1)`
  - 1.0 ms mean, 174 ms max, 41909 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.3 ms mean, 13 ms max, 117333 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.2 ms mean, 10 ms max, 117348 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 7 ms max, 57689 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 5 ms max, 57600 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.8 ms mean, 19 ms max, 3124 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 8 ms max, 57600 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +4m0s restart webkit2: issued 13:06:00, returned 13:06:01 
- +7m0s restart webkit: issued 13:09:00, returned 13:09:01 
