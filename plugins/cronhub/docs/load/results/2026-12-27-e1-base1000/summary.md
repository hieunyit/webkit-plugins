# base1000: 1000 hosts, 2 replica(s), poll 5s

Window 13:03:00 .. 13:18:00 (UTC). loadgen ch14-2, plugin 575e564fdc36+dirty, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

43 passed, 2 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=6787 attempts=6787 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:87 failed:559 missed:32 skipped_overlap:89 succeeded:5986 unknown:34] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=28 refused=26 accepted=0 inconclusive(5xx, timeout)=2 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=34 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=18 ms p99.9=43 max=119 n=65462 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=25 ms p99.9=461 max=547 n=48389 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=41 ms p99.9=395 max=477 n=75694 errors=443 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=119 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=17 ms p99.9=40 max=119 n=16876 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=24 ms p99.9=423 max=487 n=12990 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=74 ms p99.9=418 max=471 n=20417 errors=177 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=119 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=42 ms p99.9=79 max=96 n=1980 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=414 ms p99.9=509 max=516 n=7532 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=327 ms p99.9=455 max=473 n=9736 errors=4 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=96 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=40 ms p99.9=56 max=56 n=721 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=379 ms p99.9=514 max=532 n=1901 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=334 ms p99.9=479 max=485 n=3069 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=56 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=27 ms max=43 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=26 ms max=36 n=236 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=30 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=17 ms max=24 n=236 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=23 ms max=38 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=19 ms max=29 n=237 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=32 p50=20.0s p95=26.3s max=28.5s (claim delay p95=15.7s; tick to execution created p95=2.7s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (6052 of 6052; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=34 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 155851 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=528 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=3 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x69] | PASS |
| R3-cpu | cronhub-e1-base1000-db-1 CPU mean | <= 200 % | mean=197% p95=331% max=643% n=179 rss-max=539 MiB | PASS |
| R1-cronhub-e1-base1000-webkit-1 | cronhub-e1-base1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=74% p95=117% max=183% n=179 | PASS |
| R2-cronhub-e1-base1000-webkit-1 | cronhub-e1-base1000-webkit-1 RSS | <= 1024 MiB | max=114 MiB | PASS |
| R1-cronhub-e1-base1000-webkit2-1 | cronhub-e1-base1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=78% p95=131% max=146% n=179 | PASS |
| R2-cronhub-e1-base1000-webkit2-1 | cronhub-e1-base1000-webkit2-1 RSS | <= 1024 MiB | max=105 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=36 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.8 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.0362587 0.037828 1} {cronhub.dispatch succeeded 20 2.602367100000001 3.982054 2} {cronhub.incidents succeeded 20 0.1551119 0.16024 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 2011
- dropped_connections: 34
- enrolled: 1000
- offers_claimed: 6818
- probes: 28
- probes_accepted: 0
- probes_refused: 26
- replica_failovers: 624
- requests_sent: 361494
- results_accepted: 6579
- results_rejected_by_server: 239
- simulated_executions: 6579
- results by status: map[failed:559 succeeded:5986 unknown:34]
- incidents by kind: map[attempt_failed:136 attempt_unknown:9 tick_missed:3]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1251 | 0 | 11 | 19 | 32 | 45 | 96 |
| check | burst | 5739 | 0 | 11 | 65 | 327 | 482 | 506 |
| check | recovery | 6552 | 4 | 12 | 222 | 330 | 455 | 471 |
| claim | normal | 65462 | 0 | 11 | 18 | 26 | 43 | 119 |
| claim | burst | 48389 | 0 | 11 | 25 | 316 | 461 | 547 |
| claim | recovery | 75694 | 443 | 11 | 41 | 297 | 395 | 477 |
| heartbeat | normal | 16876 | 0 | 10 | 17 | 24 | 40 | 119 |
| heartbeat | burst | 12990 | 0 | 10 | 24 | 264 | 423 | 487 |
| heartbeat | recovery | 20417 | 177 | 11 | 74 | 300 | 418 | 471 |
| probe | normal | 6 | 0 | 7 | 29 | 29 | 29 | 29 |
| probe | burst | 6 | 0 | 7 | 11 | 11 | 11 | 11 |
| probe | recovery | 12 | 0 | 9 | 25 | 25 | 25 | 25 |
| renew | normal | 38 | 0 | 15 | 27 | 30 | 30 | 30 |
| renew | burst | 192 | 0 | 15 | 30 | 36 | 96 | 96 |
| renew | recovery | 194 | 0 | 16 | 40 | 54 | 60 | 60 |
| result | normal | 721 | 0 | 22 | 40 | 50 | 56 | 56 |
| result | burst | 1901 | 0 | 24 | 379 | 477 | 514 | 532 |
| result | recovery | 3069 | 0 | 28 | 334 | 431 | 479 | 485 |
| start | normal | 691 | 0 | 21 | 42 | 58 | 79 | 80 |
| start | burst | 1601 | 0 | 42 | 414 | 487 | 509 | 516 |
| start | recovery | 2990 | 0 | 56 | 327 | 382 | 452 | 473 |
| ui_jobs | normal | 300 | 0 | 18 | 27 | 31 | 43 | 43 |
| ui_jobs | burst | 236 | 0 | 17 | 26 | 30 | 36 | 36 |
| ui_jobs | recovery | 364 | 3 | 17 | 28 | 35 | 49 | 49 |
| ui_overview | normal | 300 | 0 | 12 | 23 | 29 | 38 | 38 |
| ui_overview | burst | 237 | 0 | 11 | 19 | 25 | 29 | 29 |
| ui_overview | recovery | 363 | 3 | 12 | 20 | 25 | 84 | 84 |
| ui_runs | normal | 300 | 0 | 12 | 18 | 26 | 30 | 30 |
| ui_runs | burst | 236 | 0 | 12 | 17 | 22 | 24 | 24 |
| ui_runs | recovery | 364 | 3 | 12 | 20 | 24 | 27 | 27 |

## Non-2xx responses by operation, class and code

- check / burst: 503 plugin_unavailable x58
- check / recovery: 503 plugin_unavailable x104, transport x4
- claim / burst: 503 plugin_unavailable x212
- claim / recovery: 503 plugin_unavailable x354, transport x443
- heartbeat / burst: 503 plugin_unavailable x49
- heartbeat / recovery: 503 plugin_unavailable x150, transport x177
- probe / normal: 404 not_found x3, 422 validation_failed x3
- probe / burst: 404 not_found x3, 422 validation_failed x3
- probe / recovery: 404 not_found x5, 422 validation_failed x5, 503 plugin_unavailable x2
- result / burst: 409 invalid_state_transition x69, 503 plugin_unavailable x140
- result / recovery: 409 invalid_state_transition x125, 503 plugin_unavailable x265
- start / burst: 503 plugin_unavailable x69
- start / recovery: 503 plugin_unavailable x125
- ui_jobs / burst: 503 plugin_unavailable x1
- ui_jobs / recovery: transport x3
- ui_overview / burst: 503 plugin_unavailable x1
- ui_overview / recovery: 503 plugin_unavailable x1, transport x3
- ui_runs / burst: 503 plugin_unavailable x1
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-e1-base1000-db-1 | 179 | 197 | 331 | 643 | 496 | 539 | 388 |
| cronhub-e1-base1000-mailpit-1 | 179 | 1 | 14 | 18 | 6 | 10 | 6 |
| cronhub-e1-base1000-redis-1 | 179 | 5 | 15 | 16 | 4 | 8 | 4 |
| cronhub-e1-base1000-webkit-1 | 179 | 74 | 117 | 183 | 88 | 114 | 86 |
| cronhub-e1-base1000-webkit2-1 | 179 | 78 | 131 | 146 | 76 | 105 | 85 |

## Ledger

- executions 1928, targets 6787, attempts 6787, by status map[cancelled:87 failed:559 missed:32 skipped_overlap:89 succeeded:5986 unknown:34]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.0362587 0.037828 1} {cronhub.dispatch succeeded 20 2.602367100000001 3.982054 2} {cronhub.incidents succeeded 20 0.1551119 0.16024 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{3400 4.895573000000001 15.689776699999992 28.478471} fanout:{765 5.461145 16.341510999999993 28.391416} steady:{1800 4.5124825 15.44687475 28.679461}]
- last claim after tick per tick (seconds): map[burst:{32 20.024696 26.318017899999997 28.478471} fanout:{9 17.100509 28.3184144 28.391416} steady:{1800 4.5124825 15.44687475 28.679461}]
- unknown after start (seconds): {N:34 P50:150.02722599999998 P95:150.03793065000002 Max:150.041358}
- top statements:
  - 1.2 ms mean, 28 ms max, 285073 calls: `SELECT core_api.machine_require($1)`
  - 0.4 ms mean, 9 ms max, 279597 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.4 ms mean, 42 ms max, 206691 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 1.8 ms mean, 23 ms max, 15382 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 9 ms max, 285072 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 0.1 ms mean, 5 ms max, 285278 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 15 ms max, 285072 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.6 ms mean, 70 ms max, 24211 calls: `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10::text], lease.occurred_at+make_interval(secs=>lea`

## Chaos events

- +5m0s restart webkit2: issued 13:08:00, returned 13:08:02 
- +10m0s restart webkit: issued 13:13:00, returned 13:13:01 
