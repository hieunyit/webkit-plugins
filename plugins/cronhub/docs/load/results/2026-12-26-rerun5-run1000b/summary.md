# run1000b: 1000 hosts, 2 replica(s), poll 5s

Window 06:37:00 .. 06:52:00 (UTC). loadgen ch14-2, plugin 36aee681f9cb, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

39 passed, 6 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=5066 attempts=5066 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:70 failed:367 missed:108 skipped_overlap:57 succeeded:4406 unknown:58] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=22 refused=22 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=98 total-missing=455 worst-per-job=5 gaps=[{burst-00 1 2026-12-25T06:50:00Z} {burst-01 1 2026-12-25T06:50:00Z} {burst-02 1 2026-12-25T06:50:00Z} {burst-03 1 2026-12-25T06:50:00Z} {burst-04 1 2026-12-25T06:50:00Z}] | FAIL |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=31 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=21 ms p99.9=64 max=132 n=39353 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=240 ms p99.9=1300 max=7611 n=38657 errors=489 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=29 ms p99.9=363 max=396 n=39550 errors=267 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=132 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=19 ms p99.9=50 max=80 n=9939 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=122 ms p99.9=5833 max=9904 n=34579 errors=1984 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=17 ms p99.9=7290 max=7991 n=50600 errors=172 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=80 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=43 ms p99.9=79 max=109 n=999 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=422 ms p99.9=3728 max=6329 n=9456 errors=122 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=353 ms p99.9=386 max=388 n=1421 errors=3 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=109 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=42 ms p99.9=128 max=128 n=417 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=389 ms p99.9=5824 max=6242 n=3267 errors=71 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=89 ms p99.9=371 max=541 n=532 errors=1 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=128 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=30 ms max=43 n=180 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=37 ms max=40404 n=295 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=20 ms max=28 n=180 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=23 ms max=95 n=294 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=29 ms max=53 n=180 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=26 ms max=328 n=294 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=24 p50=27.6s p95=32.3s max=33.9s (claim delay p95=23.4s; tick to execution created p95=2.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 98.14 % (4427 of 4511; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=31 p50=150s p95=399s max=406s | FAIL |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 2666 of 136667 requests | FAIL |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=2651 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=20913 ui-errors=308 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x230] | PASS |
| R3-cpu | cronhub-ch14r6-run1000b-db-1 CPU mean | <= 200 % | mean=139% p95=310% max=622% n=167 rss-max=501 MiB | PASS |
| R1-cronhub-ch14r6-run1000b-webkit-1 | cronhub-ch14r6-run1000b-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=62% p95=125% max=159% n=167 | PASS |
| R2-cronhub-ch14r6-run1000b-webkit-1 | cronhub-ch14r6-run1000b-webkit-1 RSS | <= 1024 MiB | max=118 MiB | PASS |
| R1-cronhub-ch14r6-run1000b-webkit2-1 | cronhub-ch14r6-run1000b-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=48% p95=92% max=152% n=167 | PASS |
| R2-cronhub-ch14r6-run1000b-webkit2-1 | cronhub-ch14r6-run1000b-webkit2-1 RSS | <= 1024 MiB | max=111 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.4 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.04970084999999999 0.053262 1} {cronhub.dispatch succeeded 15 2.3984798 2.546478 1} {cronhub.incidents succeeded 15 0.19387529999999997 0.205748 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 6919
- dropped_connections: 31
- enrolled: 1000
- offers_claimed: 5154
- probes: 22
- probes_accepted: 0
- probes_refused: 22
- replica_failovers: 3128
- requests_sent: 323838
- results_accepted: 4822
- results_rejected_by_server: 332
- simulated_executions: 4831
- results by status: map[failed:367 succeeded:4406 unknown:49]
- incidents by kind: map[attempt_failed:88 attempt_unknown:9 tick_missed:41]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 585 | 0 | 12 | 24 | 43 | 79 | 109 |
| check | burst | 6711 | 118 | 13 | 264 | 421 | 3728 | 6329 |
| check | recovery | 759 | 2 | 12 | 37 | 107 | 146 | 351 |
| claim | normal | 39353 | 0 | 11 | 21 | 32 | 64 | 132 |
| claim | burst | 38657 | 489 | 13 | 240 | 433 | 1300 | 7611 |
| claim | recovery | 39550 | 267 | 11 | 29 | 122 | 363 | 396 |
| heartbeat | normal | 9939 | 0 | 11 | 19 | 30 | 50 | 80 |
| heartbeat | burst | 34579 | 1984 | 4 | 122 | 454 | 5833 | 9904 |
| heartbeat | recovery | 50600 | 172 | 3 | 17 | 922 | 7290 | 7991 |
| probe | normal | 2 | 0 | 5 | 20 | 20 | 20 | 20 |
| probe | burst | 6 | 0 | 3 | 18 | 18 | 18 | 18 |
| probe | recovery | 8 | 0 | 2 | 10 | 10 | 10 | 10 |
| renew | normal | 18 | 0 | 17 | 23 | 38 | 38 | 38 |
| renew | burst | 197 | 1 | 17 | 36 | 46 | 196 | 196 |
| renew | recovery | 21 | 0 | 24 | 33 | 33 | 33 | 33 |
| result | normal | 417 | 0 | 23 | 42 | 62 | 128 | 128 |
| result | burst | 3267 | 71 | 35 | 389 | 3505 | 5824 | 6242 |
| result | recovery | 532 | 1 | 25 | 89 | 321 | 371 | 541 |
| start | normal | 396 | 0 | 22 | 43 | 66 | 73 | 73 |
| start | burst | 2548 | 3 | 132 | 422 | 473 | 560 | 1311 |
| start | recovery | 641 | 1 | 29 | 353 | 378 | 386 | 388 |
| ui_jobs | normal | 180 | 0 | 18 | 30 | 34 | 43 | 43 |
| ui_jobs | burst | 295 | 0 | 16 | 37 | 132 | 40404 | 40404 |
| ui_jobs | recovery | 365 | 3 | 11 | 25 | 30 | 45 | 45 |
| ui_overview | normal | 180 | 0 | 17 | 29 | 38 | 53 | 53 |
| ui_overview | burst | 294 | 0 | 11 | 26 | 42 | 328 | 328 |
| ui_overview | recovery | 366 | 3 | 8 | 18 | 26 | 35 | 35 |
| ui_runs | normal | 180 | 0 | 12 | 20 | 24 | 28 | 28 |
| ui_runs | burst | 294 | 0 | 11 | 23 | 55 | 95 | 95 |
| ui_runs | recovery | 366 | 3 | 7 | 19 | 21 | 34 | 34 |

## Non-2xx responses by operation, class and code

- check / burst: 401 unauthenticated x6, 403 permission_denied x9, 503 plugin_unavailable x225, timeout x118
- check / recovery: 503 plugin_unavailable x2, timeout x1, transport x1
- claim / burst: 503 plugin_unavailable x1043, timeout x489
- claim / recovery: 503 plugin_unavailable x74, transport x267
- heartbeat / burst: 401 unauthenticated x20789, 403 permission_denied x81, 503 plugin_unavailable x654, timeout x1984
- heartbeat / recovery: 401 unauthenticated x40386, 503 plugin_unavailable x17, timeout x18, transport x154
- probe / normal: 404 not_found x1, 422 validation_failed x1
- probe / burst: 401 unauthenticated x4, 404 not_found x1, 422 validation_failed x1
- probe / recovery: 401 unauthenticated x4, 404 not_found x2, 422 validation_failed x2
- renew / burst: timeout x1
- result / burst: 401 unauthenticated x10, 403 permission_denied x18, 409 invalid_state_transition x230, 503 plugin_unavailable x503, timeout x71
- result / recovery: 401 unauthenticated x8, 409 invalid_state_transition x6, 503 plugin_unavailable x16, transport x1
- start / burst: 503 plugin_unavailable x226, timeout x3
- start / recovery: 503 plugin_unavailable x15, transport x1
- ui_jobs / burst: 404 plugin_disabled x97, 503 plugin_unavailable x8
- ui_jobs / recovery: 404 plugin_disabled x180, transport x3
- ui_overview / burst: 404 plugin_disabled x95, 503 plugin_unavailable x7
- ui_overview / recovery: 404 plugin_disabled x181, transport x3
- ui_runs / burst: 404 plugin_disabled x96, 503 plugin_unavailable x5
- ui_runs / recovery: 404 plugin_disabled x181, 503 plugin_unavailable x1, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r6-run1000b-db-1 | 167 | 139 | 310 | 622 | 460 | 501 | 330 |
| cronhub-ch14r6-run1000b-mailpit-1 | 167 | 1 | 13 | 19 | 6 | 16 | 13 |
| cronhub-ch14r6-run1000b-redis-1 | 167 | 5 | 15 | 17 | 4 | 10 | 5 |
| cronhub-ch14r6-run1000b-webkit-1 | 167 | 62 | 125 | 159 | 88 | 118 | 82 |
| cronhub-ch14r6-run1000b-webkit2-1 | 167 | 48 | 92 | 152 | 85 | 111 | 111 |

## Ledger

- executions 1397, targets 5066, attempts 5066, by status map[cancelled:70 failed:367 missed:108 skipped_overlap:57 succeeded:4406 unknown:58]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.04970084999999999 0.053262 1} {cronhub.dispatch succeeded 15 2.3984798 2.546478 1} {cronhub.incidents succeeded 15 0.19387529999999997 0.205748 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{2550 9.499763 23.390838749999993 33.945059} fanout:{556 4.657062 17.45079225 29.434044} steady:{1268 4.6148935 22.073028599999994 34.873729}]
- last claim after tick per tick (seconds): map[burst:{24 27.5825065 32.339304199999994 33.945059} fanout:{7 15.280923 25.87685279999999 29.434044} steady:{1268 4.6148935 22.073028599999994 34.873729}]
- unknown after start (seconds): {N:31 P50:150.027874 P95:399.1094695 Max:405.513051}
- top statements:
  - 1.2 ms mean, 340 ms max, 184526 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 437 ms max, 239732 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.5 ms mean, 55 ms max, 133875 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.1 ms mean, 39 ms max, 184532 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 1.8 ms mean, 164 ms max, 10169 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 4.4 ms mean, 147 ms max, 4144 calls: `DELETE FROM core.machine_tx_proofs p USING ( SELECT id FROM core.machine_tx_proofs WHERE id = $1 FOR UPDATE SKIP LOCKED) x WHERE p.id = x.id`
  - 0.1 ms mean, 25 ms max, 184896 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 8 ms max, 184527 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 06:42:00, returned 06:42:02 
- +10m0s restart webkit: issued 06:47:00, returned 06:47:13 
