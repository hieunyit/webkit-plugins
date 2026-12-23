# rerun-ha: 100 hosts, 2 replica(s), poll 5s

Window 18:05:00 .. 18:15:00 (UTC). loadgen ch14-1, plugin a46e6adae1ca, Webkit 76cd01513760eda734601e9965224473f2fd9528.

32 passed, 2 failed, 10 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=400 attempts=400 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:29 skipped_overlap:1 succeeded:368 unknown:1] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=66 refused=66 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=1 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | no samples | NOT MEASURED |
| L1-burst | claim p95 burst | <= 1000 ms | p95=88 ms p99.9=118 max=132 n=2153 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=90 ms p99.9=162 max=223 n=9082 errors=69 | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | no samples | NOT MEASURED |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=51 ms p99.9=75 max=79 n=755 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=62 ms p99.9=167 max=205 n=3167 errors=71 | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=83 ms p99.9=157 max=157 n=567 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=110 ms p99.9=139 max=139 n=773 errors=10 | PASS |
| L4-normal | result p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L4-burst | result p95 burst | <= 1000 ms | p95=76 ms p99.9=107 max=107 n=129 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=103 ms p99.9=139 max=139 n=220 errors=0 | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | no samples | NOT MEASURED |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=18 ms max=25 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | no samples | NOT MEASURED |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=26 ms max=40 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | no samples | NOT MEASURED |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=20 ms max=27 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=2 p50=29.0s p95=30.7s max=30.8s (claim delay p95=24.3s; tick to execution created p95=5.6s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (363 of 363; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=1 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 3604 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r-rerun-ha-db-1 CPU mean | <= 60 % | mean=129% p95=188% max=242% n=120 rss-max=383 MiB | FAIL |
| R1-cronhub-ch14r-rerun-ha-webkit-1 | cronhub-ch14r-rerun-ha-webkit-1 CPU | mean <= 50 % | mean=18% p95=41% max=60% n=101 | PASS |
| R2-cronhub-ch14r-rerun-ha-webkit-1 | cronhub-ch14r-rerun-ha-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=62 MiB | NOT MEASURED |
| R1-cronhub-ch14r-rerun-ha-webkit2-1 | cronhub-ch14r-rerun-ha-webkit2-1 CPU | mean <= 50 % | mean=17% p95=38% max=66% n=101 | PASS |
| R2-cronhub-ch14r-rerun-ha-webkit2-1 | cronhub-ch14r-rerun-ha-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=58 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=32 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.4 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.020184499999999998 0.021074 1} {cronhub.dispatch succeeded 14 0.3943754 0.394469 1} {cronhub.incidents succeeded 14 0.0807373 0.082231 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit2 killed at 18:07:00: 12.8 -> 25.8 req/s (x2.01) | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit killed at 18:11:00: 0.0 -> 25.9 req/s (x25899.09) | PASS |

## Client counters

- cycle_backoffs: 141
- dropped_connections: 1
- enrolled: 100
- offers_claimed: 399
- probes: 66
- probes_accepted: 0
- probes_refused: 66
- replica_failovers: 150
- requests_sent: 22779
- results_accepted: 399
- results_rejected_by_server: 0
- simulated_executions: 399
- results by status: map[cancelled:1 failed:29 succeeded:368 unknown:1]
- incidents by kind: map[attempt_failed:13 attempt_unknown:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | burst | 424 | 0 | 36 | 53 | 79 | 108 | 108 |
| check | recovery | 537 | 10 | 38 | 71 | 93 | 111 | 127 |
| claim | burst | 2153 | 0 | 62 | 88 | 105 | 118 | 132 |
| claim | recovery | 9082 | 69 | 62 | 90 | 115 | 162 | 223 |
| heartbeat | burst | 755 | 0 | 35 | 51 | 60 | 75 | 79 |
| heartbeat | recovery | 3167 | 71 | 35 | 62 | 93 | 167 | 205 |
| probe | burst | 12 | 0 | 15 | 33 | 34 | 34 | 34 |
| probe | recovery | 48 | 0 | 17 | 45 | 58 | 58 | 58 |
| renew | burst | 13 | 0 | 39 | 52 | 65 | 65 | 65 |
| renew | recovery | 17 | 0 | 42 | 82 | 107 | 107 | 107 |
| result | burst | 129 | 0 | 58 | 76 | 104 | 107 | 107 |
| result | recovery | 220 | 0 | 56 | 103 | 128 | 139 | 139 |
| start | burst | 130 | 0 | 54 | 83 | 104 | 157 | 157 |
| start | recovery | 219 | 0 | 56 | 110 | 130 | 139 | 139 |
| ui_jobs | burst | 120 | 0 | 12 | 18 | 24 | 25 | 25 |
| ui_jobs | recovery | 480 | 95 | 12 | 19 | 26 | 39 | 39 |
| ui_overview | burst | 120 | 0 | 13 | 20 | 25 | 27 | 27 |
| ui_overview | recovery | 480 | 95 | 13 | 21 | 28 | 80 | 80 |
| ui_runs | burst | 120 | 0 | 19 | 26 | 39 | 40 | 40 |
| ui_runs | recovery | 480 | 95 | 18 | 26 | 29 | 46 | 46 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x10
- claim / recovery: transport x69
- heartbeat / recovery: transport x71
- probe / burst: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x24, 422 validation_failed x24
- ui_jobs / recovery: transport x95
- ui_overview / recovery: transport x95
- ui_runs / recovery: transport x95

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r-rerun-ha-db-1 | 120 | 129 | 188 | 242 | 369 | 383 | 235 |
| cronhub-ch14r-rerun-ha-mailpit-1 | 120 | 2 | 15 | 18 | 5 | 6 | 6 |
| cronhub-ch14r-rerun-ha-migrate-1 | 2 | 0 | 0 | 0 | 0 | 0 | 0 |
| cronhub-ch14r-rerun-ha-redis-1 | 120 | 5 | 14 | 17 | 4 | 8 | 4 |
| cronhub-ch14r-rerun-ha-webkit-1 | 101 | 18 | 41 | 60 | 44 | 62 | 34 |
| cronhub-ch14r-rerun-ha-webkit2-1 | 101 | 17 | 38 | 66 | 42 | 58 | 45 |

## Ledger

- executions 139, targets 400, attempts 400, by status map[cancelled:1 failed:29 skipped_overlap:1 succeeded:368 unknown:1]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.020184499999999998 0.021074 1} {cronhub.dispatch succeeded 14 0.3943754 0.394469 1} {cronhub.incidents succeeded 14 0.0807373 0.082231 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{170 10.775437 24.29738394999998 30.845792} fanout:{63 8.767748 15.6186546 17.50158} steady:{130 8.19436 10.9570843 18.106199}]
- last claim after tick per tick (seconds): map[burst:{2 29.024808 30.6636936 30.845792} fanout:{7 15.636561 17.4384501 17.50158} steady:{130 8.19436 10.9570843 18.106199}]
- unknown after start (seconds): {N:1 P50:150.05325 P95:150.05325 Max:150.05325}
- top statements:
  - 4.4 ms mean, 133 ms max, 34593 calls: `SELECT core_api.machine_require($1)`
  - 1.2 ms mean, 17 ms max, 36298 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 13 ms max, 36306 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.0 ms mean, 10 ms max, 214776 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN `
  - 0.1 ms mean, 6 ms max, 34594 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.4 ms mean, 28 ms max, 11627 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 3.5 ms mean, 22 ms max, 1060 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.2 ms mean, 7 ms max, 17344 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `

## Chaos events

- +2m0s kill webkit2: issued 18:07:00, returned 18:07:01 
- +3m30s start webkit2: issued 18:08:30, returned 18:08:33 
- +6m0s kill webkit: issued 18:11:00, returned 18:11:01 
- +7m30s start webkit: issued 18:12:30, returned 18:12:33 
