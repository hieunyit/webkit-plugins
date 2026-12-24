# run1000p5: 1000 hosts, 2 replica(s), poll 5s

Window 08:44:00 .. 08:59:00 (UTC). loadgen ch14-1, plugin 09183e34b8b0, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

42 passed, 3 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=5700 attempts=5700 non-final=0 extra-attempts=0 drained=true by-status=map[failed:459 missed:18 skipped_overlap:61 succeeded:5128 unknown:34] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=26 refused=26 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=34 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=24 ms p99.9=111 max=173 n=81930 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=122 ms p99.9=555 max=595 n=21273 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=110 ms p99.9=555 max=635 n=65739 errors=296 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=173 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=23 ms p99.9=106 max=131 n=27489 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=224 ms p99.9=432 max=532 n=7756 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=173 ms p99.9=497 max=610 n=23625 errors=219 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=131 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=78 ms p99.9=143 max=147 n=3019 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=462 ms p99.9=558 max=567 n=5511 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=477 ms p99.9=615 max=626 n=11760 errors=7 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=147 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=75 ms p99.9=138 max=148 n=1114 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=418 ms p99.9=566 max=591 n=1510 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=366 ms p99.9=541 max=617 n=3455 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=148 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=18 ms max=31 n=418 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=19 ms max=26 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=14 ms max=23 n=418 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=15 ms max=21 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=14 ms max=23 n=418 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=13 ms max=16 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=24 p50=25.8s p95=30.5s max=32.2s (claim delay p95=20.1s; tick to execution created p95=4.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (5115 of 5115; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=34 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 149602 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=648 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=4 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x70] | PASS |
| R3-cpu | cronhub-ch14r2-run1000p5-db-1 CPU mean | <= 200 % | mean=203% p95=346% max=562% n=180 rss-max=504 MiB | FAIL |
| R1-cronhub-ch14r2-run1000p5-webkit-1 | cronhub-ch14r2-run1000p5-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=88% p95=130% max=174% n=180 | PASS |
| R2-cronhub-ch14r2-run1000p5-webkit-1 | cronhub-ch14r2-run1000p5-webkit-1 RSS | <= 1024 MiB | max=100 MiB | PASS |
| R1-cronhub-ch14r2-run1000p5-webkit2-1 | cronhub-ch14r2-run1000p5-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=73% p95=125% max=143% n=180 | PASS |
| R2-cronhub-ch14r2-run1000p5-webkit2-1 | cronhub-ch14r2-run1000p5-webkit2-1 RSS | <= 1024 MiB | max=86 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.5 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.01781895 0.018678 1} {cronhub.dispatch succeeded 20 3.2699060000000006 4.229938 2} {cronhub.incidents succeeded 20 0.13163010000000006 0.227069 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 2973
- dropped_connections: 34
- enrolled: 1000
- offers_claimed: 5914
- probes: 26
- probes_accepted: 0
- probes_refused: 26
- replica_failovers: 522
- requests_sent: 336045
- results_accepted: 5621
- results_rejected_by_server: 293
- simulated_executions: 5621
- results by status: map[failed:459 succeeded:5128 unknown:34]
- incidents by kind: map[attempt_failed:136 attempt_unknown:9 tick_missed:3]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1873 | 0 | 13 | 26 | 73 | 117 | 121 |
| check | burst | 4009 | 0 | 14 | 241 | 412 | 531 | 565 |
| check | recovery | 8419 | 7 | 14 | 182 | 346 | 441 | 599 |
| claim | normal | 81930 | 0 | 13 | 24 | 45 | 111 | 173 |
| claim | burst | 21273 | 0 | 14 | 122 | 428 | 555 | 595 |
| claim | recovery | 65739 | 296 | 14 | 110 | 385 | 555 | 635 |
| heartbeat | normal | 27489 | 0 | 13 | 23 | 44 | 106 | 131 |
| heartbeat | burst | 7756 | 0 | 13 | 224 | 344 | 432 | 532 |
| heartbeat | recovery | 23625 | 219 | 13 | 173 | 356 | 497 | 610 |
| probe | normal | 10 | 0 | 6 | 22 | 22 | 22 | 22 |
| probe | burst | 2 | 0 | 6 | 14 | 14 | 14 | 14 |
| probe | recovery | 8 | 0 | 5 | 12 | 12 | 12 | 12 |
| renew | normal | 61 | 0 | 18 | 29 | 39 | 43 | 43 |
| renew | burst | 136 | 0 | 17 | 41 | 51 | 60 | 60 |
| renew | recovery | 282 | 0 | 18 | 27 | 36 | 45 | 45 |
| result | normal | 1114 | 0 | 26 | 75 | 119 | 138 | 148 |
| result | burst | 1510 | 0 | 35 | 418 | 543 | 566 | 591 |
| result | recovery | 3455 | 0 | 30 | 366 | 450 | 541 | 617 |
| start | normal | 1085 | 0 | 24 | 78 | 120 | 143 | 147 |
| start | burst | 1366 | 0 | 98 | 462 | 542 | 558 | 567 |
| start | recovery | 3059 | 0 | 81 | 477 | 552 | 615 | 626 |
| ui_jobs | normal | 418 | 0 | 13 | 18 | 22 | 31 | 31 |
| ui_jobs | burst | 120 | 0 | 13 | 19 | 22 | 26 | 26 |
| ui_jobs | recovery | 362 | 2 | 13 | 20 | 24 | 42 | 42 |
| ui_overview | normal | 418 | 0 | 9 | 14 | 18 | 23 | 23 |
| ui_overview | burst | 120 | 0 | 8 | 13 | 16 | 16 | 16 |
| ui_overview | recovery | 362 | 2 | 9 | 14 | 19 | 24 | 24 |
| ui_runs | normal | 418 | 0 | 9 | 14 | 17 | 23 | 23 |
| ui_runs | burst | 120 | 0 | 9 | 15 | 17 | 21 | 21 |
| ui_runs | recovery | 362 | 2 | 9 | 15 | 19 | 32 | 32 |

## Non-2xx responses by operation, class and code

- check / burst: 503 plugin_unavailable x65
- check / recovery: 503 plugin_unavailable x125, transport x7
- claim / burst: 503 plugin_unavailable x246
- claim / recovery: 503 plugin_unavailable x864, transport x296
- heartbeat / burst: 503 plugin_unavailable x112
- heartbeat / recovery: 503 plugin_unavailable x495, transport x219
- probe / normal: 404 not_found x5, 422 validation_failed x5
- probe / burst: 404 not_found x1, 422 validation_failed x1
- probe / recovery: 404 not_found x4, 422 validation_failed x4
- result / burst: 409 invalid_state_transition x70, 503 plugin_unavailable x155
- result / recovery: 409 invalid_state_transition x219, 503 plugin_unavailable x421
- start / burst: 503 plugin_unavailable x70
- start / recovery: 503 plugin_unavailable x219
- ui_jobs / burst: 503 plugin_unavailable x2
- ui_jobs / recovery: 503 plugin_unavailable x8, transport x2
- ui_overview / burst: 503 plugin_unavailable x1
- ui_overview / recovery: 503 plugin_unavailable x6, transport x2
- ui_runs / burst: 503 plugin_unavailable x1
- ui_runs / recovery: 503 plugin_unavailable x5, transport x2

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r2-run1000p5-db-1 | 180 | 203 | 346 | 562 | 475 | 504 | 378 |
| cronhub-ch14r2-run1000p5-mailpit-1 | 180 | 1 | 11 | 17 | 6 | 8 | 6 |
| cronhub-ch14r2-run1000p5-redis-1 | 180 | 3 | 11 | 15 | 6 | 8 | 4 |
| cronhub-ch14r2-run1000p5-webkit-1 | 180 | 88 | 130 | 174 | 83 | 100 | 75 |
| cronhub-ch14r2-run1000p5-webkit2-1 | 180 | 73 | 125 | 143 | 74 | 86 | 85 |

## Ledger

- executions 1833, targets 5700, attempts 5700, by status map[failed:459 missed:18 skipped_overlap:61 succeeded:5128 unknown:34]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.01781895 0.018678 1} {cronhub.dispatch succeeded 20 3.2699060000000006 4.229938 2} {cronhub.incidents succeeded 20 0.13163010000000006 0.227069 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{2550 7.8687075 20.142875699999994 32.242245} fanout:{765 6.300965 20.47339359999999 37.663496} steady:{1800 5.6605039999999995 17.158038199999993 41.594237}]
- last claim after tick per tick (seconds): map[burst:{24 25.77435 30.46477285 32.242245} fanout:{9 18.688428 31.142628799999997 37.663496} steady:{1800 5.6605039999999995 17.158038199999993 41.594237}]
- unknown after start (seconds): {N:34 P50:150.0299845 P95:150.0404823 Max:150.044975}
- top statements:
  - 1.0 ms mean, 22 ms max, 267328 calls: `SELECT core_api.machine_require($1)`
  - 0.2 ms mean, 24 ms max, 538358 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.1 ms mean, 7 ms max, 538380 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.4 ms mean, 53 ms max, 180003 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 6 ms max, 270412 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 6 ms max, 267329 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.5 ms mean, 14 ms max, 15773 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 6 ms max, 267329 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 08:49:00, returned 08:49:01 
- +10m0s restart webkit: issued 08:54:00, returned 08:54:01 
