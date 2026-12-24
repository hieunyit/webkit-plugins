# run1000: 1000 hosts, 2 replica(s), poll 5s

Window 12:19:00 .. 12:34:00 (UTC). loadgen ch14-2, plugin fe84b4fb6b8b, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

41 passed, 4 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=5700 attempts=5700 non-final=0 extra-attempts=0 drained=true by-status=map[failed:440 missed:39 skipped_overlap:80 succeeded:5107 unknown:34] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=26 refused=20 accepted=0 inconclusive(5xx, timeout)=6 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=34 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=62 ms p99.9=333 max=380 n=90406 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=293 ms p99.9=548 max=592 n=22791 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=275 ms p99.9=611 max=726 n=70754 errors=612 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=380 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=69 ms p99.9=336 max=375 n=22864 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=379 ms p99.9=546 max=577 n=6906 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=331 ms p99.9=604 max=682 n=20881 errors=145 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=375 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=303 ms p99.9=363 max=369 n=2495 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=505 ms p99.9=589 max=590 n=5094 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=510 ms p99.9=655 max=691 n=11358 errors=2 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=369 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=290 ms p99.9=369 max=375 n=1065 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=461 ms p99.9=574 max=588 n=1693 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=447 ms p99.9=651 max=697 n=3866 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=375 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=28 ms max=45 n=417 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=29 ms max=36 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=20 ms max=35 n=417 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=19 ms max=23 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=19 ms max=31 n=417 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=17 ms max=22 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=24 p50=38.2s p95=58.7s max=59.0s (claim delay p95=28.4s; tick to execution created p95=14.3s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 99.98 % (5114 of 5115; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=34 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 153314 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=1510 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=12 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x126] | PASS |
| R3-cpu | cronhub-ch14r3-run1000-db-1 CPU mean | <= 200 % | mean=256% p95=361% max=471% n=180 rss-max=506 MiB | FAIL |
| R1-cronhub-ch14r3-run1000-webkit-1 | cronhub-ch14r3-run1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=104% p95=162% max=183% n=180 | PASS |
| R2-cronhub-ch14r3-run1000-webkit-1 | cronhub-ch14r3-run1000-webkit-1 RSS | <= 1024 MiB | max=105 MiB | PASS |
| R1-cronhub-ch14r3-run1000-webkit2-1 | cronhub-ch14r3-run1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=99% p95=156% max=183% n=180 | PASS |
| R2-cronhub-ch14r3-run1000-webkit2-1 | cronhub-ch14r3-run1000-webkit2-1 RSS | <= 1024 MiB | max=96 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=36 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.8 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.034688899999999995 0.035792 1} {cronhub.dispatch succeeded 19 2.5896483999999997 2.727775 1} {cronhub.incidents succeeded 19 0.14418849999999994 0.168313 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 6157
- dropped_connections: 34
- enrolled: 1000
- offers_claimed: 6047
- probes: 26
- probes_accepted: 0
- probes_refused: 20
- replica_failovers: 759
- requests_sent: 336105
- results_accepted: 5581
- results_rejected_by_server: 466
- simulated_executions: 5581
- results by status: map[failed:440 succeeded:5107 unknown:34]
- incidents by kind: map[attempt_failed:138 attempt_unknown:9 tick_missed:4]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1458 | 0 | 20 | 176 | 296 | 339 | 355 |
| check | burst | 3570 | 0 | 21 | 358 | 439 | 516 | 577 |
| check | recovery | 7949 | 2 | 24 | 330 | 439 | 555 | 632 |
| claim | normal | 90406 | 0 | 19 | 62 | 254 | 333 | 380 |
| claim | burst | 22791 | 0 | 19 | 293 | 477 | 548 | 592 |
| claim | recovery | 70754 | 612 | 22 | 275 | 442 | 611 | 726 |
| heartbeat | normal | 22864 | 0 | 19 | 69 | 262 | 336 | 375 |
| heartbeat | burst | 6906 | 0 | 18 | 379 | 479 | 546 | 577 |
| heartbeat | recovery | 20881 | 145 | 22 | 331 | 447 | 604 | 682 |
| probe | normal | 10 | 0 | 11 | 50 | 50 | 50 | 50 |
| probe | burst | 4 | 0 | 4 | 11 | 11 | 11 | 11 |
| probe | recovery | 10 | 0 | 8 | 155 | 155 | 155 | 155 |
| renew | normal | 42 | 0 | 26 | 52 | 60 | 60 | 60 |
| renew | burst | 125 | 0 | 23 | 85 | 219 | 225 | 225 |
| renew | recovery | 265 | 0 | 28 | 263 | 319 | 542 | 542 |
| result | normal | 1065 | 0 | 46 | 290 | 338 | 369 | 375 |
| result | burst | 1693 | 0 | 57 | 461 | 520 | 574 | 588 |
| result | recovery | 3866 | 0 | 77 | 447 | 553 | 651 | 697 |
| start | normal | 995 | 0 | 51 | 303 | 343 | 363 | 369 |
| start | burst | 1399 | 0 | 263 | 505 | 561 | 589 | 590 |
| start | recovery | 3144 | 0 | 190 | 510 | 590 | 655 | 691 |
| ui_jobs | normal | 417 | 0 | 17 | 28 | 32 | 45 | 45 |
| ui_jobs | burst | 120 | 0 | 17 | 29 | 32 | 36 | 36 |
| ui_jobs | recovery | 363 | 3 | 17 | 27 | 32 | 45 | 45 |
| ui_overview | normal | 417 | 0 | 12 | 19 | 24 | 31 | 31 |
| ui_overview | burst | 120 | 0 | 11 | 17 | 21 | 22 | 22 |
| ui_overview | recovery | 363 | 3 | 12 | 20 | 27 | 40 | 40 |
| ui_runs | normal | 417 | 0 | 12 | 20 | 26 | 35 | 35 |
| ui_runs | burst | 120 | 0 | 12 | 19 | 23 | 23 | 23 |
| ui_runs | recovery | 363 | 3 | 13 | 21 | 27 | 39 | 39 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x6
- check / burst: 503 plugin_unavailable x121
- check / recovery: 503 plugin_unavailable x301, transport x2
- claim / normal: 503 plugin_unavailable x107
- claim / burst: 503 plugin_unavailable x446
- claim / recovery: 503 plugin_unavailable x1671, transport x612
- heartbeat / normal: 503 plugin_unavailable x48
- heartbeat / burst: 503 plugin_unavailable x323
- heartbeat / recovery: 503 plugin_unavailable x1256, transport x145
- probe / normal: 404 not_found x5, 422 validation_failed x5
- probe / burst: 404 not_found x1, 422 validation_failed x1, 503 plugin_unavailable x2
- probe / recovery: 404 not_found x3, 422 validation_failed x3, 503 plugin_unavailable x4
- renew / recovery: 503 plugin_unavailable x1
- result / normal: 409 invalid_state_transition x11, 503 plugin_unavailable x20
- result / burst: 409 invalid_state_transition x115, 503 plugin_unavailable x313
- result / recovery: 409 invalid_state_transition x330, 503 plugin_unavailable x744
- start / normal: 503 plugin_unavailable x11
- start / burst: 503 plugin_unavailable x115
- start / recovery: 503 plugin_unavailable x330
- ui_jobs / normal: 503 plugin_unavailable x1
- ui_jobs / burst: 503 plugin_unavailable x5
- ui_jobs / recovery: 503 plugin_unavailable x12, transport x3
- ui_overview / normal: 503 plugin_unavailable x1
- ui_overview / burst: 503 plugin_unavailable x3
- ui_overview / recovery: 503 plugin_unavailable x6, transport x3
- ui_runs / normal: 503 plugin_unavailable x1
- ui_runs / burst: 503 plugin_unavailable x1
- ui_runs / recovery: 503 plugin_unavailable x9, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r3-run1000-db-1 | 180 | 256 | 361 | 471 | 482 | 506 | 376 |
| cronhub-ch14r3-run1000-mailpit-1 | 180 | 1 | 13 | 18 | 7 | 8 | 7 |
| cronhub-ch14r3-run1000-redis-1 | 180 | 5 | 15 | 19 | 7 | 11 | 7 |
| cronhub-ch14r3-run1000-webkit-1 | 180 | 104 | 162 | 183 | 85 | 105 | 71 |
| cronhub-ch14r3-run1000-webkit2-1 | 180 | 99 | 156 | 183 | 81 | 96 | 95 |

## Ledger

- executions 1833, targets 5700, attempts 5700, by status map[failed:440 missed:39 skipped_overlap:80 succeeded:5107 unknown:34]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.034688899999999995 0.035792 1} {cronhub.dispatch succeeded 19 2.5896483999999997 2.727775 1} {cronhub.incidents succeeded 19 0.14418849999999994 0.168313 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{2550 10.094789 28.43307105 58.987058} fanout:{765 9.537507 26.575642599999995 49.796407} steady:{1799 7.322341 24.622052599999993 50.86466}]
- last claim after tick per tick (seconds): map[burst:{24 38.1958365 58.69400375 58.987058} fanout:{9 22.66335 44.634493799999994 49.796407} steady:{1799 7.322341 24.622052599999993 50.86466}]
- unknown after start (seconds): {N:34 P50:150.04137300000002 P95:150.0613648 Max:150.069731}
- top statements:
  - 1.2 ms mean, 19 ms max, 259120 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 20 ms max, 522115 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.5 ms mean, 68 ms max, 185874 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 13 ms max, 522136 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 12 ms max, 265410 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 9 ms max, 259119 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.8 ms mean, 83 ms max, 15364 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 9 ms max, 259120 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 12:24:00, returned 12:24:01 
- +10m0s restart webkit: issued 12:29:00, returned 12:29:02 
