# run1000-conc128: 1000 hosts, 2 replica(s), poll 5s

Window 14:56:00 .. 15:11:00 (UTC). loadgen ch14-2, plugin 7dd5e9959f84, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

38 passed, 7 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=6700 attempts=6700 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:40 failed:554 missed:34 skipped_overlap:87 succeeded:5948 unknown:37] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=16 refused=16 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=37 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=137 ms p99.9=659 max=713 n=63733 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=831 ms p99.9=1540 max=1610 n=39409 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=433 ms p99.9=688 max=776 n=75143 errors=774 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=713 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=160 ms p99.9=673 max=708 n=16273 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=900 ms p99.9=1510 max=1580 n=14328 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=478 ms p99.9=736 max=777 n=20352 errors=278 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=708 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=554 ms p99.9=705 max=707 n=1724 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1299 ms p99.9=1576 max=1603 n=11978 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=634 ms p99.9=749 max=758 n=4749 errors=174 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=707 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=555 ms p99.9=710 max=713 n=738 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=1003 ms p99.9=1458 max=1546 n=5108 errors=0 | FAIL |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=609 ms p99.9=772 max=779 n=1246 errors=4 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=713 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=26 ms max=36 n=295 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=30 ms max=39 n=240 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=20 ms max=31 n=295 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=21 ms max=37 n=240 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=21 ms max=49 n=295 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=22 ms max=30 n=240 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=32 p50=44.5s p95=58.7s max=59.3s (claim delay p95=37.3s; tick to execution created p95=11.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 99.97 % (5963 of 5965; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=37 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 153291 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=7121 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=51 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x565] | PASS |
| R3-cpu | cronhub-ch14r3-run1000-conc128-db-1 CPU mean | <= 200 % | mean=231% p95=333% max=444% n=180 rss-max=524 MiB | FAIL |
| R1-cronhub-ch14r3-run1000-conc128-webkit-1 | cronhub-ch14r3-run1000-conc128-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=86% p95=158% max=181% n=180 | PASS |
| R2-cronhub-ch14r3-run1000-conc128-webkit-1 | cronhub-ch14r3-run1000-conc128-webkit-1 RSS | <= 1024 MiB | max=116 MiB | PASS |
| R1-cronhub-ch14r3-run1000-conc128-webkit2-1 | cronhub-ch14r3-run1000-conc128-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=96% p95=169% max=188% n=179 | PASS |
| R2-cronhub-ch14r3-run1000-conc128-webkit2-1 | cronhub-ch14r3-run1000-conc128-webkit2-1 RSS | <= 1024 MiB | max=118 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=36 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.8 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.030315599999999998 0.030381 1} {cronhub.dispatch succeeded 21 2.958021 3.106015 1} {cronhub.incidents succeeded 21 0.175944 0.197169 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 10722
- dropped_connections: 37
- enrolled: 1000
- offers_claimed: 7279
- probes: 16
- probes_accepted: 0
- probes_refused: 16
- replica_failovers: 1230
- requests_sent: 361548
- results_accepted: 6539
- results_rejected_by_server: 740
- simulated_executions: 6539
- results by status: map[failed:554 succeeded:5948 unknown:37]
- incidents by kind: map[attempt_failed:157 attempt_unknown:9 tick_missed:3]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 999 | 0 | 22 | 396 | 560 | 683 | 698 |
| check | burst | 7631 | 0 | 49 | 855 | 1104 | 1361 | 1485 |
| check | recovery | 3652 | 173 | 46 | 530 | 634 | 719 | 738 |
| claim | normal | 63733 | 0 | 19 | 137 | 456 | 659 | 713 |
| claim | burst | 39409 | 0 | 24 | 831 | 1231 | 1540 | 1610 |
| claim | recovery | 75143 | 774 | 27 | 433 | 589 | 688 | 776 |
| heartbeat | normal | 16273 | 0 | 18 | 160 | 517 | 673 | 708 |
| heartbeat | burst | 14328 | 0 | 27 | 900 | 1171 | 1510 | 1580 |
| heartbeat | recovery | 20352 | 278 | 29 | 478 | 615 | 736 | 777 |
| probe | normal | 8 | 0 | 8 | 98 | 98 | 98 | 98 |
| probe | burst | 2 | 0 | 5 | 299 | 299 | 299 | 299 |
| probe | recovery | 4 | 0 | 10 | 34 | 34 | 34 | 34 |
| renew | normal | 24 | 0 | 25 | 62 | 67 | 67 | 67 |
| renew | burst | 228 | 0 | 32 | 342 | 649 | 653 | 653 |
| renew | recovery | 154 | 0 | 78 | 524 | 651 | 728 | 728 |
| result | normal | 738 | 0 | 101 | 555 | 684 | 710 | 713 |
| result | burst | 5108 | 0 | 395 | 1003 | 1229 | 1458 | 1546 |
| result | recovery | 1246 | 4 | 184 | 609 | 676 | 772 | 779 |
| start | normal | 701 | 0 | 120 | 554 | 636 | 705 | 707 |
| start | burst | 4119 | 0 | 617 | 1299 | 1506 | 1576 | 1603 |
| start | recovery | 943 | 1 | 285 | 634 | 696 | 749 | 758 |
| ui_jobs | normal | 295 | 0 | 17 | 26 | 33 | 36 | 36 |
| ui_jobs | burst | 240 | 0 | 17 | 30 | 33 | 39 | 39 |
| ui_jobs | recovery | 365 | 4 | 18 | 30 | 35 | 73 | 73 |
| ui_overview | normal | 295 | 0 | 12 | 21 | 31 | 49 | 49 |
| ui_overview | burst | 240 | 0 | 13 | 22 | 25 | 30 | 30 |
| ui_overview | recovery | 365 | 4 | 12 | 22 | 26 | 34 | 34 |
| ui_runs | normal | 295 | 0 | 11 | 20 | 26 | 31 | 31 |
| ui_runs | burst | 240 | 0 | 11 | 21 | 27 | 37 | 37 |
| ui_runs | recovery | 365 | 4 | 12 | 23 | 30 | 38 | 38 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x7
- check / burst: 503 plugin_unavailable x631
- check / recovery: 503 plugin_unavailable x107, transport x173
- claim / normal: 503 plugin_unavailable x126
- claim / burst: 503 plugin_unavailable x2468
- claim / recovery: 503 plugin_unavailable x780, transport x774
- heartbeat / normal: 503 plugin_unavailable x60
- heartbeat / burst: 503 plugin_unavailable x2046
- heartbeat / recovery: 503 plugin_unavailable x442, transport x278
- probe / normal: 404 not_found x4, 422 validation_failed x4
- probe / burst: 404 not_found x1, 422 validation_failed x1
- probe / recovery: 404 not_found x2, 422 validation_failed x2
- renew / recovery: 503 plugin_unavailable x1
- result / normal: 409 invalid_state_transition x8, 503 plugin_unavailable x13
- result / burst: 409 invalid_state_transition x557, 503 plugin_unavailable x1204
- result / recovery: 409 invalid_state_transition x58, 503 plugin_unavailable x102, transport x4
- start / normal: 503 plugin_unavailable x8
- start / burst: 503 plugin_unavailable x558
- start / recovery: 503 plugin_unavailable x56, transport x1
- ui_jobs / burst: 503 plugin_unavailable x16
- ui_jobs / recovery: transport x4
- ui_overview / normal: 503 plugin_unavailable x2
- ui_overview / burst: 503 plugin_unavailable x13
- ui_overview / recovery: 503 plugin_unavailable x5, transport x4
- ui_runs / normal: 503 plugin_unavailable x2
- ui_runs / burst: 503 plugin_unavailable x18
- ui_runs / recovery: 503 plugin_unavailable x1, transport x4

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r3-run1000-conc128-db-1 | 180 | 231 | 333 | 444 | 477 | 524 | 379 |
| cronhub-ch14r3-run1000-conc128-mailpit-1 | 180 | 1 | 10 | 19 | 6 | 9 | 6 |
| cronhub-ch14r3-run1000-conc128-redis-1 | 180 | 4 | 14 | 16 | 4 | 8 | 4 |
| cronhub-ch14r3-run1000-conc128-webkit-1 | 180 | 86 | 158 | 181 | 85 | 116 | 46 |
| cronhub-ch14r3-run1000-conc128-webkit2-1 | 179 | 96 | 169 | 188 | 83 | 118 | 112 |

## Ledger

- executions 1841, targets 6700, attempts 6700, by status map[cancelled:40 failed:554 missed:34 skipped_overlap:87 succeeded:5948 unknown:37]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.030315599999999998 0.030381 1} {cronhub.dispatch succeeded 21 2.958021 3.106015 1} {cronhub.incidents succeeded 21 0.175944 0.197169 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{3398 15.107869999999998 37.31062844999998 59.281959} fanout:{761 13.48001 40.169877 58.989843} steady:{1795 12.513924 38.4500633 59.479376}]
- last claim after tick per tick (seconds): map[burst:{32 44.470838 58.69381565 59.281959} fanout:{9 26.270289 56.5568074 58.989843} steady:{1795 12.513924 38.4500633 59.479376}]
- unknown after start (seconds): {N:37 P50:150.039554 P95:150.0775248 Max:150.080927}
- top statements:
  - 1.1 ms mean, 34 ms max, 284968 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 29 ms max, 574487 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.5 ms mean, 66 ms max, 205239 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 8 ms max, 574509 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 13 ms max, 294210 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 8 ms max, 284967 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.8 ms mean, 29 ms max, 15652 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 8 ms max, 284967 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 15:01:00, returned 15:01:02 
- +10m0s restart webkit: issued 15:06:00, returned 15:06:03 
