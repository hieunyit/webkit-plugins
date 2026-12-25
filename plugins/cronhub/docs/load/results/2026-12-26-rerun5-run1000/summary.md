# run1000: 1000 hosts, 2 replica(s), poll 5s

Window 06:09:00 .. 06:24:00 (UTC). loadgen ch14-2, plugin 36aee681f9cb, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

43 passed, 2 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=5780 attempts=5780 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:80 failed:458 missed:31 skipped_overlap:65 succeeded:5118 unknown:28] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=18 refused=18 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=28 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=21 ms p99.9=78 max=123 n=90852 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=94 ms p99.9=376 max=399 n=23743 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=85 ms p99.9=426 max=476 n=73375 errors=686 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=123 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=19 ms p99.9=72 max=108 n=22884 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=256 ms p99.9=359 max=377 n=6812 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=205 ms p99.9=427 max=463 n=20780 errors=226 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=108 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=56 ms p99.9=119 max=122 n=2491 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=348 ms p99.9=377 max=383 n=5347 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=352 ms p99.9=461 max=478 n=11605 errors=3 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=122 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=55 ms p99.9=120 max=120 n=1023 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=341 ms p99.9=385 max=391 n=1505 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=310 ms p99.9=456 max=477 n=3639 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=120 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=27 ms max=36 n=416 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=30 ms max=47 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=26 n=417 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=21 ms max=35 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=18 ms max=23 n=417 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=19 ms max=27 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=24 p50=23.9s p95=33.1s max=35.0s (claim delay p95=19.6s; tick to execution created p95=2.3s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (5195 of 5195; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=28 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 154657 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=588 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=3 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x78] | PASS |
| R3-cpu | cronhub-ch14r6-run1000-db-1 CPU mean | <= 200 % | mean=200% p95=324% max=584% n=179 rss-max=521 MiB | PASS |
| R1-cronhub-ch14r6-run1000-webkit-1 | cronhub-ch14r6-run1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=82% p95=147% max=196% n=179 | PASS |
| R2-cronhub-ch14r6-run1000-webkit-1 | cronhub-ch14r6-run1000-webkit-1 RSS | <= 1024 MiB | max=113 MiB | PASS |
| R1-cronhub-ch14r6-run1000-webkit2-1 | cronhub-ch14r6-run1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=73% p95=128% max=198% n=179 | PASS |
| R2-cronhub-ch14r6-run1000-webkit2-1 | cronhub-ch14r6-run1000-webkit2-1 RSS | <= 1024 MiB | max=100 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.9 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.025773449999999996 0.026277 1} {cronhub.dispatch succeeded 20 2.5375773 2.790416 1} {cronhub.incidents succeeded 20 0.1819475 0.218361 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 4593
- dropped_connections: 28
- enrolled: 1000
- offers_claimed: 6005
- probes: 18
- probes_accepted: 0
- probes_refused: 18
- replica_failovers: 915
- requests_sent: 349459
- results_accepted: 5604
- results_rejected_by_server: 401
- simulated_executions: 5604
- results by status: map[failed:458 succeeded:5118 unknown:28]
- incidents by kind: map[attempt_failed:146 attempt_unknown:8 tick_missed:4]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1512 | 0 | 11 | 25 | 53 | 87 | 100 |
| check | burst | 3853 | 0 | 11 | 174 | 325 | 360 | 368 |
| check | recovery | 8136 | 3 | 12 | 177 | 296 | 393 | 460 |
| claim | normal | 90852 | 0 | 11 | 21 | 34 | 78 | 123 |
| claim | burst | 23743 | 0 | 12 | 94 | 337 | 376 | 399 |
| claim | recovery | 73375 | 686 | 12 | 85 | 297 | 426 | 476 |
| heartbeat | normal | 22884 | 0 | 11 | 19 | 32 | 72 | 108 |
| heartbeat | burst | 6812 | 0 | 11 | 256 | 332 | 359 | 377 |
| heartbeat | recovery | 20780 | 226 | 11 | 205 | 317 | 427 | 463 |
| probe | normal | 4 | 0 | 8 | 23 | 23 | 23 | 23 |
| probe | burst | 2 | 0 | 4 | 8 | 8 | 8 | 8 |
| probe | recovery | 8 | 0 | 8 | 19 | 19 | 19 | 19 |
| renew | normal | 49 | 0 | 17 | 25 | 45 | 45 | 45 |
| renew | burst | 131 | 0 | 15 | 22 | 30 | 31 | 31 |
| renew | recovery | 270 | 0 | 17 | 31 | 42 | 70 | 70 |
| result | normal | 1023 | 0 | 24 | 55 | 94 | 120 | 120 |
| result | burst | 1505 | 0 | 30 | 341 | 375 | 385 | 391 |
| result | recovery | 3639 | 0 | 32 | 310 | 402 | 456 | 477 |
| start | normal | 930 | 0 | 22 | 56 | 97 | 119 | 122 |
| start | burst | 1363 | 0 | 167 | 348 | 366 | 377 | 383 |
| start | recovery | 3199 | 0 | 53 | 352 | 429 | 461 | 478 |
| ui_jobs | normal | 416 | 0 | 17 | 27 | 33 | 36 | 36 |
| ui_jobs | burst | 120 | 0 | 18 | 30 | 35 | 47 | 47 |
| ui_jobs | recovery | 364 | 3 | 18 | 29 | 38 | 82 | 82 |
| ui_overview | normal | 417 | 0 | 11 | 18 | 21 | 23 | 23 |
| ui_overview | burst | 120 | 0 | 11 | 19 | 22 | 27 | 27 |
| ui_overview | recovery | 363 | 3 | 12 | 22 | 28 | 41 | 41 |
| ui_runs | normal | 417 | 0 | 12 | 18 | 24 | 26 | 26 |
| ui_runs | burst | 120 | 0 | 12 | 21 | 26 | 35 | 35 |
| ui_runs | recovery | 363 | 3 | 12 | 20 | 25 | 37 | 37 |

## Non-2xx responses by operation, class and code

- check / burst: 503 plugin_unavailable x64
- check / recovery: 503 plugin_unavailable x177, transport x3
- claim / burst: 503 plugin_unavailable x180
- claim / recovery: 503 plugin_unavailable x925, transport x686
- heartbeat / burst: 503 plugin_unavailable x113
- heartbeat / recovery: 503 plugin_unavailable x572, transport x226
- probe / normal: 404 not_found x2, 422 validation_failed x2
- probe / burst: 404 not_found x1, 422 validation_failed x1
- probe / recovery: 404 not_found x4, 422 validation_failed x4
- result / burst: 409 invalid_state_transition x78, 503 plugin_unavailable x153
- result / recovery: 409 invalid_state_transition x308, 503 plugin_unavailable x512
- start / burst: 503 plugin_unavailable x78
- start / recovery: 503 plugin_unavailable x308
- ui_jobs / burst: 503 plugin_unavailable x1
- ui_jobs / recovery: 503 plugin_unavailable x4, transport x3
- ui_overview / burst: 503 plugin_unavailable x1
- ui_overview / recovery: 503 plugin_unavailable x4, transport x3
- ui_runs / burst: 503 plugin_unavailable x1
- ui_runs / recovery: 503 plugin_unavailable x5, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r6-run1000-db-1 | 179 | 200 | 324 | 584 | 482 | 521 | 385 |
| cronhub-ch14r6-run1000-mailpit-1 | 179 | 1 | 13 | 19 | 6 | 10 | 6 |
| cronhub-ch14r6-run1000-redis-1 | 179 | 5 | 16 | 17 | 4 | 8 | 4 |
| cronhub-ch14r6-run1000-webkit-1 | 179 | 82 | 147 | 196 | 86 | 113 | 71 |
| cronhub-ch14r6-run1000-webkit2-1 | 179 | 73 | 128 | 198 | 81 | 100 | 100 |

## Ledger

- executions 1913, targets 5780, attempts 5780, by status map[cancelled:80 failed:458 missed:31 skipped_overlap:65 succeeded:5118 unknown:28]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.025773449999999996 0.026277 1} {cronhub.dispatch succeeded 20 2.5375773 2.790416 1} {cronhub.incidents succeeded 20 0.1819475 0.218361 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{2550 5.6920915 19.573076949999976 35.036864} fanout:{765 5.828953 19.8062494 30.64342} steady:{1800 4.5996545 17.8648444 35.218547}]
- last claim after tick per tick (seconds): map[burst:{24 23.917271 33.13204669999999 35.036864} fanout:{9 18.255606 29.268616799999997 30.64342} steady:{1800 4.5996545 17.8648444 35.218547}]
- unknown after start (seconds): {N:28 P50:150.02659799999998 P95:150.0346558 Max:150.035647}
- top statements:
  - 1.2 ms mean, 52 ms max, 282417 calls: `SELECT core_api.machine_require($1)`
  - 0.4 ms mean, 10 ms max, 283202 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.3 ms mean, 37 ms max, 204354 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.1 ms mean, 8 ms max, 282417 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 1.9 ms mean, 17 ms max, 15437 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 9 ms max, 282810 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 6 ms max, 282417 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.6 ms mean, 77 ms max, 24323 calls: `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10::text], lease.occurred_at+make_interval(secs=>lea`

## Chaos events

- +5m0s restart webkit2: issued 06:14:00, returned 06:14:02 
- +10m0s restart webkit: issued 06:19:00, returned 06:19:01 
