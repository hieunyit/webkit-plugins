# run1000b: 1000 hosts, 2 replica(s), poll 5s

Window 22:17:00 .. 22:32:00 (UTC). loadgen ch14-2, plugin 9d71e23d9a38+dirty, Webkit 3433d0d2cffce9cf8a6bcb7a66a236db3d235179.

40 passed, 5 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=6752 attempts=6752 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:52 failed:530 missed:147 skipped_overlap:105 succeeded:5879 unknown:39] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=28 refused=25 accepted=0 inconclusive(5xx, timeout)=3 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=39 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=25 ms p99.9=325 max=370 n=39265 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=299 ms p99.9=740 max=816 n=64383 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=126 ms p99.9=578 max=686 n=78126 errors=812 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=370 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=23 ms p99.9=326 max=359 n=9934 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=368 ms p99.9=714 max=768 n=20772 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=200 ms p99.9=541 max=637 n=20646 errors=340 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=359 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=313 ms p99.9=363 max=363 n=902 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=598 ms p99.9=773 max=788 n=15795 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=558 ms p99.9=660 max=667 n=2509 errors=15 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=363 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=270 ms p99.9=394 max=394 n=327 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=483 ms p99.9=745 max=778 n=5654 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=287 ms p99.9=628 max=644 n=1105 errors=3 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=394 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=23 ms max=32 n=180 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=24 ms max=39 n=355 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=17 ms max=25 n=180 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=18 ms max=26 n=355 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=24 ms max=34 n=180 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=20 ms max=30 n=355 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=32 p50=41.7s p95=56.3s max=57.6s (claim delay p95=34.3s; tick to execution created p95=61.2s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 98.30 % (5915 of 6017; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=39 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 157032 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=7261 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=39 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x612] | PASS |
| R3-cpu | cronhub-ch14r4-run1000b-db-1 CPU mean | <= 200 % | mean=226% p95=329% max=536% n=180 rss-max=503 MiB | FAIL |
| R1-cronhub-ch14r4-run1000b-webkit-1 | cronhub-ch14r4-run1000b-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=88% p95=170% max=194% n=180 | PASS |
| R2-cronhub-ch14r4-run1000b-webkit-1 | cronhub-ch14r4-run1000b-webkit-1 RSS | <= 1024 MiB | max=114 MiB | PASS |
| R1-cronhub-ch14r4-run1000b-webkit2-1 | cronhub-ch14r4-run1000b-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=93% p95=178% max=192% n=180 | PASS |
| R2-cronhub-ch14r4-run1000b-webkit2-1 | cronhub-ch14r4-run1000b-webkit2-1 RSS | <= 1024 MiB | max=114 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=36 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.9 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.01894255 0.019087 1} {cronhub.dispatch succeeded 21 2.60216 4.543349 1} {cronhub.incidents queued 1 0 0 0} {cronhub.incidents succeeded 20 0.12708765000000002 0.149767 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 10420
- dropped_connections: 39
- enrolled: 1000
- offers_claimed: 7200
- probes: 28
- probes_accepted: 0
- probes_refused: 25
- replica_failovers: 1190
- requests_sent: 360230
- results_accepted: 6448
- results_rejected_by_server: 752
- simulated_executions: 6448
- results by status: map[failed:530 succeeded:5879 unknown:39]
- incidents by kind: map[attempt_failed:105 attempt_unknown:9 tick_missed:15]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 585 | 0 | 15 | 127 | 272 | 332 | 363 |
| check | burst | 11266 | 0 | 17 | 325 | 487 | 669 | 743 |
| check | recovery | 1298 | 15 | 15 | 211 | 283 | 522 | 624 |
| claim | normal | 39265 | 0 | 14 | 25 | 92 | 325 | 370 |
| claim | burst | 64383 | 0 | 16 | 299 | 551 | 740 | 816 |
| claim | recovery | 78126 | 812 | 15 | 126 | 274 | 578 | 686 |
| heartbeat | normal | 9934 | 0 | 13 | 23 | 75 | 326 | 359 |
| heartbeat | burst | 20772 | 0 | 15 | 368 | 534 | 714 | 768 |
| heartbeat | recovery | 20646 | 340 | 14 | 200 | 284 | 541 | 637 |
| probe | burst | 14 | 0 | 8 | 28 | 321 | 321 | 321 |
| probe | recovery | 8 | 1 | 12 | 276 | 276 | 276 | 276 |
| renew | normal | 21 | 0 | 19 | 60 | 105 | 105 | 105 |
| renew | burst | 377 | 0 | 21 | 84 | 215 | 266 | 266 |
| renew | recovery | 37 | 0 | 23 | 38 | 58 | 58 | 58 |
| result | normal | 327 | 0 | 44 | 270 | 370 | 394 | 394 |
| result | burst | 5654 | 0 | 67 | 483 | 619 | 745 | 778 |
| result | recovery | 1105 | 3 | 42 | 287 | 514 | 628 | 644 |
| start | normal | 296 | 0 | 45 | 313 | 354 | 363 | 363 |
| start | burst | 4152 | 0 | 174 | 598 | 721 | 773 | 788 |
| start | recovery | 1174 | 0 | 66 | 558 | 637 | 660 | 667 |
| ui_jobs | normal | 180 | 0 | 16 | 23 | 29 | 32 | 32 |
| ui_jobs | burst | 355 | 0 | 16 | 24 | 31 | 39 | 39 |
| ui_jobs | recovery | 365 | 4 | 16 | 26 | 30 | 37 | 37 |
| ui_overview | normal | 180 | 0 | 15 | 24 | 30 | 34 | 34 |
| ui_overview | burst | 355 | 0 | 11 | 20 | 23 | 30 | 30 |
| ui_overview | recovery | 365 | 4 | 11 | 20 | 25 | 53 | 53 |
| ui_runs | normal | 180 | 0 | 11 | 17 | 19 | 25 | 25 |
| ui_runs | burst | 355 | 0 | 11 | 18 | 23 | 26 | 26 |
| ui_runs | recovery | 365 | 4 | 11 | 19 | 24 | 32 | 32 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x1
- check / burst: 503 plugin_unavailable x632
- check / recovery: 503 plugin_unavailable x29, transport x15
- claim / normal: 503 plugin_unavailable x3
- claim / burst: 503 plugin_unavailable x2738
- claim / recovery: 503 plugin_unavailable x755, transport x812
- heartbeat / normal: 503 plugin_unavailable x1
- heartbeat / burst: 503 plugin_unavailable x2006
- heartbeat / recovery: 503 plugin_unavailable x357, transport x340
- probe / burst: 404 not_found x6, 422 validation_failed x7, 503 plugin_unavailable x1
- probe / recovery: 404 not_found x3, 422 validation_failed x4, transport x1
- renew / burst: 503 plugin_unavailable x1
- result / normal: 409 invalid_state_transition x1, 503 plugin_unavailable x3
- result / burst: 409 invalid_state_transition x611, 503 plugin_unavailable x1316
- result / recovery: 409 invalid_state_transition x54, 503 plugin_unavailable x123, transport x3
- start / normal: 503 plugin_unavailable x1
- start / burst: 503 plugin_unavailable x559
- start / recovery: 503 plugin_unavailable x106
- ui_jobs / burst: 503 plugin_unavailable x15
- ui_jobs / recovery: 503 plugin_unavailable x1, transport x4
- ui_overview / burst: 503 plugin_unavailable x10
- ui_overview / recovery: 503 plugin_unavailable x1, transport x4
- ui_runs / burst: 503 plugin_unavailable x14
- ui_runs / recovery: 503 plugin_unavailable x1, transport x4

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r4-run1000b-db-1 | 180 | 226 | 329 | 536 | 473 | 503 | 391 |
| cronhub-ch14r4-run1000b-mailpit-1 | 180 | 1 | 14 | 17 | 6 | 10 | 6 |
| cronhub-ch14r4-run1000b-redis-1 | 180 | 5 | 15 | 18 | 4 | 8 | 4 |
| cronhub-ch14r4-run1000b-webkit-1 | 180 | 88 | 170 | 194 | 86 | 114 | 52 |
| cronhub-ch14r4-run1000b-webkit2-1 | 180 | 93 | 178 | 192 | 77 | 114 | 112 |

## Ledger

- executions 1893, targets 6752, attempts 6752, by status map[cancelled:52 failed:530 missed:147 skipped_overlap:105 succeeded:5879 unknown:39]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.01894255 0.019087 1} {cronhub.dispatch succeeded 21 2.60216 4.543349 1} {cronhub.incidents queued 1 0 0 0} {cronhub.incidents succeeded 20 0.12708765000000002 0.149767 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{3400 11.4969885 34.250553849999996 57.575386} fanout:{764 5.7965035 31.36825645 59.575828} steady:{1699 5.133092 30.981667699999996 58.833553}]
- last claim after tick per tick (seconds): map[burst:{32 41.6869085 56.2913926 57.575386} fanout:{9 17.795581 50.676316799999995 59.575828} steady:{1699 5.133092 30.981667699999996 58.833553}]
- unknown after start (seconds): {N:39 P50:150.041303 P95:150.0518693 Max:150.079113}
- top statements:
  - 1.1 ms mean, 29 ms max, 288158 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 21 ms max, 292136 calls: `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id,name FROM g UNION ALL SELECT scope_id AS id,scope`
  - 0.4 ms mean, 51 ms max, 208767 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 8 ms max, 297478 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.2 ms mean, 8 ms max, 292152 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.1 ms mean, 9 ms max, 288157 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.9 ms mean, 19 ms max, 15006 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 4 ms max, 288158 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 22:22:00, returned 22:22:02 
- +10m0s restart webkit: issued 22:27:00, returned 22:27:02 
