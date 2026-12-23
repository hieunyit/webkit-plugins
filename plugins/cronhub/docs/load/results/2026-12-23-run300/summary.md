# run300: 300 hosts, 2 replica(s), poll 10s

Window 11:28:00 .. 11:38:00 (UTC). loadgen ch14-1, plugin 327624810005, Webkit 725e3a87eda68ae4b713ec78464a80d635b3ec37.

35 passed, 8 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1470 attempts=1470 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:104 missed:9 skipped_overlap:14 succeeded:1332 unknown:10] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=42 refused=42 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=10 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=322 ms p99.9=498 max=553 n=3474 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=796 ms p99.9=1515 max=1764 n=3124 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=472 ms p99.9=1041 max=1222 n=10027 errors=45 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=553 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=285 ms p99.9=480 max=583 n=1734 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=730 ms p99.9=1402 max=1556 n=1713 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=474 ms p99.9=1046 max=1139 n=5220 errors=45 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=583 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=372 ms p99.9=487 max=487 n=204 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1264 ms p99.9=1401 max=1401 n=1481 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=888 ms p99.9=1051 max=1069 n=1987 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=487 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=351 ms p99.9=476 max=476 n=91 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=1239 ms p99.9=1388 max=1388 n=378 errors=0 | FAIL |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=564 ms p99.9=965 max=1036 n=565 errors=1 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=476 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=28 ms max=37 n=120 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=39 ms max=62 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=31 ms max=70 n=120 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=40 ms max=93 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=29 ms max=49 n=120 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=32 ms max=72 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=45.6s p95=54.6s max=57.5s (claim delay p95=36.6s; tick to execution created p95=5.6s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1311 of 1311; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=10 p50=150s p95=150s max=151s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 12199 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14-run300-db-1 CPU mean | <= 60 % | mean=475% p95=792% max=934% n=120 rss-max=684 MiB | FAIL |
| R1-cronhub-ch14-run300-webkit-1 | cronhub-ch14-run300-webkit-1 CPU | mean <= 50 % | mean=22% p95=35% max=96% n=120 | PASS |
| R2-cronhub-ch14-run300-webkit-1 | cronhub-ch14-run300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=62 MiB | NOT MEASURED |
| R1-cronhub-ch14-run300-webkit2-1 | cronhub-ch14-run300-webkit2-1 CPU | mean <= 50 % | mean=20% p95=40% max=59% n=120 | PASS |
| R2-cronhub-ch14-run300-webkit2-1 | cronhub-ch14-run300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=72 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=8.5 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.014703599999999999 0.014835 1} {cronhub.dispatch succeeded 14 1.4746590499999999 1.625916 1} {cronhub.incidents succeeded 14 0.2242616 0.238286 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 207
- dropped_connections: 10
- enrolled: 300
- offers_claimed: 1454
- probes: 42
- probes_accepted: 0
- probes_refused: 42
- replica_failovers: 91
- requests_sent: 43179
- results_accepted: 1447
- results_rejected_by_server: 7
- simulated_executions: 1447
- results by status: map[cancelled:1 failed:104 succeeded:1332 unknown:10]
- incidents by kind: map[attempt_failed:29 attempt_unknown:3 tick_missed:3]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 111 | 0 | 137 | 314 | 361 | 369 | 369 |
| check | burst | 1060 | 0 | 176 | 820 | 1297 | 1349 | 1366 |
| check | recovery | 1379 | 0 | 133 | 423 | 694 | 1038 | 1054 |
| claim | normal | 3474 | 0 | 160 | 322 | 418 | 498 | 553 |
| claim | burst | 3124 | 0 | 196 | 796 | 1298 | 1515 | 1764 |
| claim | recovery | 10027 | 45 | 167 | 472 | 875 | 1041 | 1222 |
| heartbeat | normal | 1734 | 0 | 129 | 285 | 380 | 480 | 583 |
| heartbeat | burst | 1713 | 0 | 163 | 730 | 1258 | 1402 | 1556 |
| heartbeat | recovery | 5220 | 45 | 132 | 474 | 870 | 1046 | 1139 |
| probe | normal | 6 | 0 | 162 | 221 | 221 | 221 | 221 |
| probe | burst | 10 | 0 | 112 | 587 | 587 | 587 | 587 |
| probe | recovery | 16 | 0 | 123 | 209 | 628 | 628 | 628 |
| renew | normal | 3 | 0 | 123 | 180 | 180 | 180 | 180 |
| renew | burst | 40 | 0 | 181 | 545 | 749 | 749 | 749 |
| renew | recovery | 48 | 0 | 141 | 270 | 377 | 377 | 377 |
| result | normal | 91 | 0 | 184 | 351 | 459 | 476 | 476 |
| result | burst | 378 | 0 | 276 | 1239 | 1355 | 1388 | 1388 |
| result | recovery | 565 | 1 | 163 | 564 | 929 | 965 | 1036 |
| start | normal | 90 | 0 | 179 | 372 | 479 | 487 | 487 |
| start | burst | 381 | 0 | 351 | 1264 | 1379 | 1401 | 1401 |
| start | recovery | 560 | 0 | 175 | 888 | 1006 | 1051 | 1069 |
| ui_jobs | normal | 120 | 0 | 15 | 28 | 37 | 37 | 37 |
| ui_jobs | burst | 120 | 0 | 15 | 39 | 54 | 62 | 62 |
| ui_jobs | recovery | 360 | 2 | 16 | 34 | 46 | 85 | 85 |
| ui_overview | normal | 120 | 0 | 14 | 29 | 43 | 49 | 49 |
| ui_overview | burst | 120 | 0 | 15 | 32 | 67 | 72 | 72 |
| ui_overview | recovery | 360 | 2 | 14 | 29 | 43 | 56 | 56 |
| ui_runs | normal | 120 | 0 | 15 | 31 | 46 | 70 | 70 |
| ui_runs | burst | 120 | 0 | 16 | 40 | 61 | 93 | 93 |
| ui_runs | recovery | 360 | 2 | 17 | 31 | 47 | 94 | 94 |

## Non-2xx responses by operation, class and code

- check / recovery: 503 plugin_unavailable x1
- claim / recovery: 503 plugin_unavailable x3, transport x45
- heartbeat / recovery: transport x45
- probe / normal: 404 not_found x3, 422 validation_failed x3
- probe / burst: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x8, 422 validation_failed x8
- result / recovery: 409 invalid_state_transition x2, 503 plugin_unavailable x2, transport x1
- start / recovery: 503 plugin_unavailable x2
- ui_jobs / recovery: transport x2
- ui_overview / recovery: transport x2
- ui_runs / recovery: transport x2

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14-run300-db-1 | 120 | 475 | 792 | 934 | 614 | 684 | 680 |
| cronhub-ch14-run300-mailpit-1 | 120 | 1 | 0 | 14 | 6 | 6 | 6 |
| cronhub-ch14-run300-redis-1 | 120 | 4 | 13 | 15 | 4 | 7 | 4 |
| cronhub-ch14-run300-webkit-1 | 120 | 22 | 35 | 96 | 54 | 62 | 51 |
| cronhub-ch14-run300-webkit2-1 | 120 | 20 | 40 | 59 | 50 | 72 | 51 |

## Ledger

- executions 405, targets 1470, attempts 1470, by status map[cancelled:1 failed:104 missed:9 skipped_overlap:14 succeeded:1332 unknown:10]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.014703599999999999 0.014835 1} {cronhub.dispatch succeeded 14 1.4746590499999999 1.625916 1} {cronhub.incidents succeeded 14 0.2242616 0.238286 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 14.788533 36.606535199999996 57.510595} fanout:{156 11.417555 23.7850555 31.498034} steady:{390 11.6615565 26.397848799999988 39.68288}]
- last claim after tick per tick (seconds): map[burst:{9 45.618006 54.608803 57.510595} fanout:{6 25.622763 31.16122425 31.498034} steady:{390 11.6615565 26.397848799999988 39.68288}]
- unknown after start (seconds): {N:10 P50:150.114805 P95:150.46408885 Max:150.523447}
- top statements:
  - 8.5 ms mean, 70 ms max, 61651 calls: `SELECT core_api.machine_require($1)`
  - 1.2 ms mean, 21 ms max, 63623 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 21 ms max, 63636 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.5 ms mean, 154 ms max, 17188 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 0.3 ms mean, 30 ms max, 61652 calls: `SELECT least(c.expires_at, rb.expires_at, p.expires_at) FROM core.machine_credentials c JOIN core.service_accounts sa ON sa.id = c.service_account_id AND sa.sta`
  - 0.0 ms mean, 16 ms max, 387868 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 3.3 ms mean, 39 ms max, 3122 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 25 ms max, 61650 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND transaction_id = txid_current() RETURNING *`

## Chaos events

- +4m0s restart webkit2: issued 11:32:00, returned 11:32:02 
- +7m0s restart webkit: issued 11:35:00, returned 11:35:01 
