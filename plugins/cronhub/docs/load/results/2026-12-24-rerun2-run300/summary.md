# run300: 300 hosts, 2 replica(s), poll 10s

Window 07:55:00 .. 08:05:00 (UTC). loadgen ch14-1, plugin 09183e34b8b0, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

41 passed, 2 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1200 attempts=1200 non-final=0 extra-attempts=0 drained=true by-status=map[failed:86 missed:2 skipped_overlap:10 succeeded:1093 unknown:9] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=36 refused=36 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=9 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=28 ms p99.9=54 max=69 n=3516 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=34 ms p99.9=73 max=105 n=3243 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=37 ms p99.9=325 max=398 n=10361 errors=38 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=69 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=18 ms p99.9=26 max=31 n=1772 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=19 ms p99.9=31 max=39 n=1769 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=23 ms p99.9=98 max=124 n=5358 errors=33 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=31 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=34 ms p99.9=46 max=46 n=236 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=35 ms p99.9=60 max=60 n=1636 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=124 ms p99.9=314 max=345 n=2032 errors=2 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=46 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=40 ms p99.9=44 max=44 n=96 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=40 ms p99.9=71 max=71 n=383 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=99 ms p99.9=315 max=318 n=559 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=44 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=17 ms max=24 n=120 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=16 ms max=23 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=15 ms max=29 n=120 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=20 ms max=38 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=11 ms max=14 n=120 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=11 ms max=22 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=6 p50=29.3s p95=43.0s max=44.5s (claim delay p95=22.9s; tick to execution created p95=12.6s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1082 of 1082; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=9 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 12651 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r2-run300-db-1 CPU mean | <= 60 % | mean=63% p95=130% max=410% n=120 rss-max=462 MiB | FAIL |
| R1-cronhub-ch14r2-run300-webkit-1 | cronhub-ch14r2-run300-webkit-1 CPU | mean <= 50 % | mean=25% p95=49% max=66% n=120 | PASS |
| R2-cronhub-ch14r2-run300-webkit-1 | cronhub-ch14r2-run300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=59 MiB | NOT MEASURED |
| R1-cronhub-ch14r2-run300-webkit2-1 | cronhub-ch14r2-run300-webkit2-1 CPU | mean <= 50 % | mean=20% p95=39% max=63% n=120 | PASS |
| R2-cronhub-ch14r2-run300-webkit2-1 | cronhub-ch14r2-run300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=68 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=2.2 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0234567 0.023937 1} {cronhub.dispatch succeeded 14 0.91734635 0.938147 1} {cronhub.incidents succeeded 14 0.11746614999999999 0.141379 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 72
- dropped_connections: 9
- enrolled: 300
- offers_claimed: 1188
- probes: 36
- probes_accepted: 0
- probes_refused: 36
- replica_failovers: 73
- requests_sent: 43688
- results_accepted: 1188
- results_rejected_by_server: 0
- simulated_executions: 1188
- results by status: map[failed:86 succeeded:1093 unknown:9]
- incidents by kind: map[attempt_failed:30 attempt_unknown:4 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 143 | 0 | 14 | 19 | 24 | 25 | 25 |
| check | burst | 1208 | 0 | 14 | 20 | 26 | 42 | 50 |
| check | recovery | 1428 | 2 | 13 | 23 | 80 | 250 | 261 |
| claim | normal | 3516 | 0 | 14 | 28 | 41 | 54 | 69 |
| claim | burst | 3243 | 0 | 14 | 34 | 46 | 73 | 105 |
| claim | recovery | 10361 | 38 | 14 | 37 | 138 | 325 | 398 |
| heartbeat | normal | 1772 | 0 | 14 | 18 | 21 | 26 | 31 |
| heartbeat | burst | 1769 | 0 | 13 | 19 | 25 | 31 | 39 |
| heartbeat | recovery | 5358 | 33 | 14 | 23 | 36 | 98 | 124 |
| probe | normal | 8 | 0 | 6 | 11 | 11 | 11 | 11 |
| probe | burst | 6 | 0 | 5 | 12 | 12 | 12 | 12 |
| probe | recovery | 14 | 0 | 7 | 13 | 14 | 14 | 14 |
| renew | normal | 5 | 0 | 21 | 27 | 27 | 27 | 27 |
| renew | burst | 38 | 0 | 17 | 23 | 26 | 26 | 26 |
| renew | recovery | 44 | 0 | 18 | 23 | 28 | 28 | 28 |
| result | normal | 96 | 0 | 29 | 40 | 43 | 44 | 44 |
| result | burst | 383 | 0 | 26 | 40 | 51 | 71 | 71 |
| result | recovery | 559 | 0 | 26 | 99 | 188 | 315 | 318 |
| start | normal | 88 | 0 | 26 | 34 | 39 | 46 | 46 |
| start | burst | 390 | 0 | 23 | 35 | 48 | 60 | 60 |
| start | recovery | 560 | 0 | 25 | 124 | 250 | 314 | 345 |
| ui_jobs | normal | 120 | 0 | 11 | 17 | 20 | 24 | 24 |
| ui_jobs | burst | 120 | 0 | 12 | 16 | 20 | 23 | 23 |
| ui_jobs | recovery | 360 | 2 | 11 | 18 | 24 | 32 | 32 |
| ui_overview | normal | 120 | 0 | 7 | 11 | 14 | 14 | 14 |
| ui_overview | burst | 120 | 0 | 7 | 11 | 14 | 22 | 22 |
| ui_overview | recovery | 360 | 2 | 7 | 13 | 16 | 22 | 22 |
| ui_runs | normal | 120 | 0 | 10 | 15 | 19 | 29 | 29 |
| ui_runs | burst | 120 | 0 | 12 | 20 | 37 | 38 | 38 |
| ui_runs | recovery | 360 | 2 | 10 | 16 | 23 | 39 | 39 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x2
- claim / recovery: transport x38
- heartbeat / recovery: transport x33
- probe / normal: 404 not_found x4, 422 validation_failed x4
- probe / burst: 404 not_found x3, 422 validation_failed x3
- probe / recovery: 404 not_found x7, 422 validation_failed x7
- ui_jobs / recovery: transport x2
- ui_overview / recovery: transport x2
- ui_runs / recovery: transport x2

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r2-run300-db-1 | 120 | 63 | 130 | 410 | 442 | 462 | 307 |
| cronhub-ch14r2-run300-mailpit-1 | 120 | 1 | 12 | 16 | 5 | 8 | 6 |
| cronhub-ch14r2-run300-redis-1 | 120 | 4 | 14 | 16 | 4 | 8 | 4 |
| cronhub-ch14r2-run300-webkit-1 | 120 | 25 | 49 | 66 | 55 | 59 | 53 |
| cronhub-ch14r2-run300-webkit2-1 | 120 | 20 | 39 | 63 | 53 | 68 | 52 |

## Ledger

- executions 403, targets 1200, attempts 1200, by status map[failed:86 missed:2 skipped_overlap:10 succeeded:1093 unknown:9]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0234567 0.023937 1} {cronhub.dispatch succeeded 14 0.91734635 0.938147 1} {cronhub.incidents succeeded 14 0.11746614999999999 0.141379 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{510 8.689412 22.945305749999996 44.501486} fanout:{182 7.8678930000000005 20.31628795 27.604537} steady:{390 7.991189 20.733234449999994 24.827115}]
- last claim after tick per tick (seconds): map[burst:{6 29.339379 43.01719275 44.501486} fanout:{7 23.627423 26.8767079 27.604537} steady:{390 7.991189 20.733234449999994 24.827115}]
- unknown after start (seconds): {N:9 P50:150.033387 P95:150.040871 Max:150.044033}
- top statements:
  - 2.2 ms mean, 188 ms max, 18585 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 1.0 ms mean, 27 ms max, 33093 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 10 ms max, 68260 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.1 ms mean, 4 ms max, 68273 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 4 ms max, 33124 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 1.7 ms mean, 15 ms max, 3150 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 4 ms max, 33093 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.1 ms mean, 4 ms max, 33093 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +4m0s restart webkit2: issued 07:59:00, returned 07:59:01 
- +7m0s restart webkit: issued 08:02:00, returned 08:02:01 
