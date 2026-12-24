# run1000: 1000 hosts, 2 replica(s), poll 5s

Window 20:45:00 .. 21:00:00 (UTC). loadgen ch14-2, plugin 9d71e23d9a38, Webkit 3433d0d2cffce9cf8a6bcb7a66a236db3d235179.

39 passed, 6 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=5600 attempts=5600 non-final=0 extra-attempts=0 drained=true by-status=map[failed:290 missed:2407 skipped_overlap:19 succeeded:2869 unknown:15] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=18 refused=18 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=100 total-missing=100 worst-per-job=1 gaps=[{steady-0000 1 2026-12-24T20:59:00Z} {steady-0001 1 2026-12-24T20:59:00Z} {steady-0002 1 2026-12-24T20:59:00Z} {steady-0003 1 2026-12-24T20:59:00Z} {steady-0004 1 2026-12-24T20:59:00Z}] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=15 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=35 ms p99.9=347 max=479 n=90831 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=47 ms p99.9=1242 max=1767 n=25954 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=160 ms p99.9=661 max=1007 n=74727 errors=626 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=479 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=32 ms p99.9=343 max=447 n=22935 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=214 ms p99.9=1697 max=1879 n=6797 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=249 ms p99.9=717 max=1053 n=20677 errors=215 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=447 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=318 ms p99.9=459 max=465 n=2193 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=387 ms p99.9=624 max=624 n=611 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=456 ms p99.9=785 max=802 n=6257 errors=3 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=465 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=307 ms p99.9=450 max=463 n=921 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=251 ms p99.9=387 max=387 n=208 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=411 ms p99.9=567 max=572 n=2077 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=463 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=27 ms max=41 n=415 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=32 ms max=37 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=42 n=415 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=20 ms max=23 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=27 ms max=44 n=415 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=19 ms max=31 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=8 p50=52.3s p95=55.5s max=55.7s (claim delay p95=35.3s; tick to execution created p95=122.1s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 58.42 % (2930 of 5015; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=15 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 150450 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=482 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=6 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x13] | PASS |
| R3-cpu | cronhub-ch14r4-run1000-db-1 CPU mean | <= 200 % | mean=206% p95=299% max=418% n=180 rss-max=518 MiB | FAIL |
| R1-cronhub-ch14r4-run1000-webkit-1 | cronhub-ch14r4-run1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=89% p95=145% max=166% n=180 | PASS |
| R2-cronhub-ch14r4-run1000-webkit-1 | cronhub-ch14r4-run1000-webkit-1 RSS | <= 1024 MiB | max=106 MiB | PASS |
| R1-cronhub-ch14r4-run1000-webkit2-1 | cronhub-ch14r4-run1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=90% p95=158% max=170% n=180 | PASS |
| R2-cronhub-ch14r4-run1000-webkit2-1 | cronhub-ch14r4-run1000-webkit2-1 RSS | <= 1024 MiB | max=103 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.1 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.05603594999999999 0.062085 1} {cronhub.dispatch queued 2 0 0 0} {cronhub.dispatch succeeded 17 4.3552678 4.771459 1} {cronhub.incidents succeeded 19 0.23191409999999976 0.326271 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 3378
- dropped_connections: 15
- enrolled: 1000
- offers_claimed: 3362
- probes: 18
- probes_accepted: 0
- probes_refused: 18
- replica_failovers: 844
- requests_sent: 326107
- results_accepted: 3174
- results_rejected_by_server: 188
- simulated_executions: 3174
- results by status: map[failed:290 succeeded:2869 unknown:15]
- incidents by kind: map[attempt_failed:112 attempt_unknown:7 tick_missed:28]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1317 | 0 | 15 | 177 | 308 | 353 | 432 |
| check | burst | 395 | 0 | 15 | 64 | 193 | 237 | 237 |
| check | recovery | 4299 | 3 | 18 | 332 | 431 | 527 | 572 |
| claim | normal | 90831 | 0 | 15 | 35 | 175 | 347 | 479 |
| claim | burst | 25954 | 0 | 15 | 47 | 376 | 1242 | 1767 |
| claim | recovery | 74727 | 626 | 16 | 160 | 382 | 661 | 1007 |
| heartbeat | normal | 22935 | 0 | 14 | 32 | 156 | 343 | 447 |
| heartbeat | burst | 6797 | 0 | 15 | 214 | 856 | 1697 | 1879 |
| heartbeat | recovery | 20677 | 215 | 15 | 249 | 410 | 717 | 1053 |
| probe | normal | 10 | 0 | 8 | 82 | 82 | 82 | 82 |
| probe | burst | 2 | 0 | 5 | 8 | 8 | 8 | 8 |
| probe | recovery | 2 | 0 | 9 | 24 | 24 | 24 | 24 |
| renew | normal | 36 | 0 | 21 | 32 | 33 | 33 | 33 |
| renew | burst | 11 | 0 | 23 | 31 | 37 | 37 | 37 |
| renew | recovery | 140 | 0 | 24 | 267 | 340 | 346 | 346 |
| result | normal | 921 | 0 | 44 | 307 | 361 | 450 | 463 |
| result | burst | 208 | 0 | 37 | 251 | 368 | 387 | 387 |
| result | recovery | 2077 | 0 | 52 | 411 | 468 | 567 | 572 |
| start | normal | 840 | 0 | 48 | 318 | 442 | 459 | 465 |
| start | burst | 205 | 0 | 140 | 387 | 605 | 624 | 624 |
| start | recovery | 1818 | 0 | 137 | 456 | 643 | 785 | 802 |
| ui_jobs | normal | 415 | 0 | 17 | 27 | 32 | 41 | 41 |
| ui_jobs | burst | 120 | 0 | 19 | 32 | 37 | 37 | 37 |
| ui_jobs | recovery | 365 | 3 | 18 | 27 | 33 | 43 | 43 |
| ui_overview | normal | 415 | 0 | 15 | 27 | 39 | 44 | 44 |
| ui_overview | burst | 120 | 0 | 11 | 19 | 29 | 31 | 31 |
| ui_overview | recovery | 365 | 3 | 17 | 27 | 35 | 56 | 56 |
| ui_runs | normal | 415 | 0 | 12 | 18 | 22 | 42 | 42 |
| ui_runs | burst | 120 | 0 | 12 | 20 | 22 | 23 | 23 |
| ui_runs | recovery | 365 | 3 | 12 | 21 | 26 | 32 | 32 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x4
- check / recovery: 503 plugin_unavailable x207, transport x3
- claim / normal: 503 plugin_unavailable x78
- claim / burst: 503 plugin_unavailable x150
- claim / recovery: 503 plugin_unavailable x1026, transport x626
- heartbeat / normal: 503 plugin_unavailable x37
- heartbeat / burst: 503 plugin_unavailable x178
- heartbeat / recovery: 503 plugin_unavailable x733, transport x215
- probe / normal: 404 not_found x5, 422 validation_failed x5
- probe / burst: 404 not_found x1, 422 validation_failed x1
- probe / recovery: 404 not_found x1, 422 validation_failed x1
- result / normal: 409 invalid_state_transition x7, 503 plugin_unavailable x17
- result / burst: 409 invalid_state_transition x6, 503 plugin_unavailable x5
- result / recovery: 409 invalid_state_transition x175, 503 plugin_unavailable x316
- start / normal: 503 plugin_unavailable x7
- start / burst: 503 plugin_unavailable x6
- start / recovery: 503 plugin_unavailable x175
- ui_jobs / burst: 503 plugin_unavailable x2
- ui_jobs / recovery: 503 plugin_unavailable x3, transport x3
- ui_overview / burst: 503 plugin_unavailable x2
- ui_overview / recovery: 503 plugin_unavailable x2, transport x3
- ui_runs / burst: 503 plugin_unavailable x2
- ui_runs / recovery: 503 plugin_unavailable x3, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r4-run1000-db-1 | 180 | 206 | 299 | 418 | 489 | 518 | 371 |
| cronhub-ch14r4-run1000-mailpit-1 | 180 | 1 | 15 | 18 | 8 | 12 | 8 |
| cronhub-ch14r4-run1000-redis-1 | 180 | 5 | 16 | 18 | 8 | 12 | 8 |
| cronhub-ch14r4-run1000-webkit-1 | 180 | 89 | 145 | 166 | 88 | 106 | 64 |
| cronhub-ch14r4-run1000-webkit2-1 | 180 | 90 | 158 | 170 | 83 | 103 | 102 |

## Ledger

- executions 1733, targets 5600, attempts 5600, by status map[failed:290 missed:2407 skipped_overlap:19 succeeded:2869 unknown:15]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.05603594999999999 0.062085 1} {cronhub.dispatch queued 2 0 0 0} {cronhub.dispatch succeeded 17 4.3552678 4.771459 1} {cronhub.incidents succeeded 19 0.23191409999999976 0.326271 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{850 10.480713000000002 35.2767984 55.711815} fanout:{680 5.03369 13.79894175 19.716434} steady:{1400 4.4278075 13.652998599999991 57.769405}]
- last claim after tick per tick (seconds): map[burst:{8 52.3270175 55.473346 55.711815} fanout:{8 15.940566 19.59706825 19.716434} steady:{1400 4.4278075 13.652998599999991 57.769405}]
- unknown after start (seconds): {N:15 P50:150.043532 P95:150.0590451 Max:150.065168}
- top statements:
  - 1.1 ms mean, 23 ms max, 256304 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 17 ms max, 259474 calls: `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id,name FROM g UNION ALL SELECT scope_id AS id,scope`
  - 0.2 ms mean, 12 ms max, 259452 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.3 ms mean, 22 ms max, 194464 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 9 ms max, 259488 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.1 ms mean, 8 ms max, 256305 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.5 ms mean, 624 ms max, 50503 calls: `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1`
  - 0.1 ms mean, 7 ms max, 256305 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 20:50:00, returned 20:50:02 
- +10m0s restart webkit: issued 20:55:00, returned 20:55:02 
