# run1000nj: 1000 hosts, 2 replica(s), poll 5s

Window 12:40:00 .. 12:55:00 (UTC). loadgen ch14-2, plugin fe84b4fb6b8b, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

42 passed, 3 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=5700 attempts=5700 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:2 failed:443 missed:53 skipped_overlap:51 succeeded:5121 unknown:30] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=22 refused=20 accepted=0 inconclusive(5xx, timeout)=2 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=30 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=61 ms p99.9=273 max=323 n=81638 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=329 ms p99.9=714 max=754 n=20903 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=272 ms p99.9=836 max=1051 n=63038 errors=410 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=323 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=64 ms p99.9=269 max=310 n=27328 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=327 ms p99.9=489 max=676 n=7430 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=340 ms p99.9=786 max=1040 n=24234 errors=366 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=310 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=246 ms p99.9=315 max=318 n=2732 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=644 ms p99.9=722 max=730 n=5241 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=560 ms p99.9=933 max=983 n=11716 errors=5 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=318 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=245 ms p99.9=315 max=319 n=1092 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=523 ms p99.9=706 max=717 n=1666 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=465 ms p99.9=665 max=850 n=3868 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=319 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=26 ms max=35 n=416 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=28 ms max=39 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=20 ms max=32 n=416 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=20 ms max=33 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=18 ms max=33 n=416 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=19 ms max=33 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=24 p50=48.1s p95=54.7s max=55.4s (claim delay p95=37.4s; tick to execution created p95=12.9s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 99.69 % (5099 of 5115; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=30 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 148030 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=1168 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=9 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x102] | PASS |
| R3-cpu | cronhub-ch14r3-run1000nj-db-1 CPU mean | <= 200 % | mean=248% p95=378% max=490% n=180 rss-max=522 MiB | FAIL |
| R1-cronhub-ch14r3-run1000nj-webkit-1 | cronhub-ch14r3-run1000nj-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=110% p95=162% max=185% n=180 | PASS |
| R2-cronhub-ch14r3-run1000nj-webkit-1 | cronhub-ch14r3-run1000nj-webkit-1 RSS | <= 1024 MiB | max=108 MiB | PASS |
| R1-cronhub-ch14r3-run1000nj-webkit2-1 | cronhub-ch14r3-run1000nj-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=85% p95=143% max=167% n=180 | PASS |
| R2-cronhub-ch14r3-run1000nj-webkit2-1 | cronhub-ch14r3-run1000nj-webkit2-1 RSS | <= 1024 MiB | max=95 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=36 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.9 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.0331213 0.034618 1} {cronhub.dispatch succeeded 19 3.0949422999999987 3.650812 1} {cronhub.incidents succeeded 19 0.17446339999999996 0.189029 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 5485
- dropped_connections: 30
- enrolled: 1000
- offers_claimed: 6038
- probes: 22
- probes_accepted: 0
- probes_refused: 20
- replica_failovers: 781
- requests_sent: 323567
- results_accepted: 5594
- results_rejected_by_server: 444
- simulated_executions: 5594
- results by status: map[failed:443 succeeded:5121 unknown:30]
- incidents by kind: map[attempt_failed:152 attempt_unknown:9 tick_missed:9]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1605 | 0 | 19 | 169 | 244 | 289 | 297 |
| check | burst | 3720 | 0 | 21 | 344 | 566 | 698 | 720 |
| check | recovery | 8271 | 5 | 21 | 327 | 457 | 560 | 770 |
| claim | normal | 81638 | 0 | 19 | 61 | 205 | 273 | 323 |
| claim | burst | 20903 | 0 | 20 | 329 | 591 | 714 | 754 |
| claim | recovery | 63038 | 410 | 19 | 272 | 498 | 836 | 1051 |
| heartbeat | normal | 27328 | 0 | 18 | 64 | 197 | 269 | 310 |
| heartbeat | burst | 7430 | 0 | 21 | 327 | 420 | 489 | 676 |
| heartbeat | recovery | 24234 | 366 | 18 | 340 | 503 | 786 | 1040 |
| probe | normal | 10 | 0 | 9 | 56 | 56 | 56 | 56 |
| probe | recovery | 10 | 0 | 8 | 241 | 241 | 241 | 241 |
| renew | normal | 46 | 0 | 24 | 36 | 77 | 77 | 77 |
| renew | burst | 130 | 0 | 23 | 60 | 168 | 168 | 168 |
| renew | recovery | 279 | 0 | 24 | 184 | 274 | 351 | 351 |
| result | normal | 1092 | 0 | 44 | 245 | 277 | 315 | 319 |
| result | burst | 1666 | 0 | 107 | 523 | 680 | 706 | 717 |
| result | recovery | 3868 | 0 | 54 | 465 | 559 | 665 | 850 |
| start | normal | 1081 | 0 | 47 | 246 | 285 | 315 | 318 |
| start | burst | 1391 | 0 | 294 | 644 | 694 | 722 | 730 |
| start | recovery | 3166 | 0 | 181 | 560 | 808 | 933 | 983 |
| ui_jobs | normal | 416 | 0 | 17 | 26 | 32 | 35 | 35 |
| ui_jobs | burst | 120 | 0 | 18 | 28 | 30 | 39 | 39 |
| ui_jobs | recovery | 364 | 3 | 17 | 29 | 42 | 115 | 115 |
| ui_overview | normal | 416 | 0 | 11 | 18 | 22 | 33 | 33 |
| ui_overview | burst | 120 | 0 | 11 | 19 | 33 | 33 | 33 |
| ui_overview | recovery | 364 | 3 | 11 | 22 | 29 | 32 | 32 |
| ui_runs | normal | 416 | 0 | 11 | 20 | 26 | 32 | 32 |
| ui_runs | burst | 120 | 0 | 12 | 20 | 27 | 33 | 33 |
| ui_runs | recovery | 364 | 3 | 12 | 22 | 30 | 49 | 49 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x1
- check / burst: 503 plugin_unavailable x127
- check / recovery: 503 plugin_unavailable x330, transport x5
- claim / normal: 503 plugin_unavailable x9
- claim / burst: 503 plugin_unavailable x470
- claim / recovery: 503 plugin_unavailable x1602, transport x410
- heartbeat / normal: 503 plugin_unavailable x2
- heartbeat / burst: 503 plugin_unavailable x173
- heartbeat / recovery: 503 plugin_unavailable x1463, transport x366
- probe / normal: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x4, 422 validation_failed x4, 503 plugin_unavailable x2
- result / normal: 503 plugin_unavailable x1
- result / burst: 409 invalid_state_transition x102, 503 plugin_unavailable x283
- result / recovery: 409 invalid_state_transition x342, 503 plugin_unavailable x712
- start / burst: 503 plugin_unavailable x102
- start / recovery: 503 plugin_unavailable x342
- ui_jobs / burst: 503 plugin_unavailable x4
- ui_jobs / recovery: 503 plugin_unavailable x14, transport x3
- ui_overview / burst: 503 plugin_unavailable x2
- ui_overview / recovery: 503 plugin_unavailable x11, transport x3
- ui_runs / burst: 503 plugin_unavailable x3
- ui_runs / recovery: 503 plugin_unavailable x18, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r3-run1000nj-db-1 | 180 | 248 | 378 | 490 | 484 | 522 | 379 |
| cronhub-ch14r3-run1000nj-mailpit-1 | 180 | 1 | 9 | 17 | 6 | 10 | 6 |
| cronhub-ch14r3-run1000nj-redis-1 | 180 | 5 | 15 | 16 | 4 | 7 | 4 |
| cronhub-ch14r3-run1000nj-webkit-1 | 180 | 110 | 162 | 185 | 82 | 108 | 73 |
| cronhub-ch14r3-run1000nj-webkit2-1 | 180 | 85 | 143 | 167 | 76 | 95 | 94 |

## Ledger

- executions 1833, targets 5700, attempts 5700, by status map[cancelled:2 failed:443 missed:53 skipped_overlap:51 succeeded:5121 unknown:30]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.0331213 0.034618 1} {cronhub.dispatch succeeded 19 3.0949422999999987 3.650812 1} {cronhub.incidents succeeded 19 0.17446339999999996 0.189029 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{2540 15.216041 37.35683775 55.423767} fanout:{763 8.223504 29.6879976 59.518646} steady:{1796 6.5674295 28.68767275 59.297761}]
- last claim after tick per tick (seconds): map[burst:{24 48.1339215 54.739166499999996 55.423767} fanout:{9 19.899119 50.60688999999999 59.518646} steady:{1796 6.5674295 28.68767275 59.297761}]
- unknown after start (seconds): {N:30 P50:150.0366305 P95:150.05246515000002 Max:150.0576}
- top statements:
  - 1.2 ms mean, 43 ms max, 260278 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 14 ms max, 524522 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.2 ms mean, 9 ms max, 524542 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.5 ms mean, 73 ms max, 175173 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 9 ms max, 266359 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 9 ms max, 260278 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.9 ms mean, 23 ms max, 15692 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 9 ms max, 260278 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 12:45:00, returned 12:45:01 
- +10m0s restart webkit: issued 12:50:00, returned 12:50:02 
