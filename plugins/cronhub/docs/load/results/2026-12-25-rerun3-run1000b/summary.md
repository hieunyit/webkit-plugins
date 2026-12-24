# run1000b: 1000 hosts, 2 replica(s), poll 5s

Window 14:08:00 .. 14:23:00 (UTC). loadgen ch14-2, plugin fe84b4fb6b8b, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

39 passed, 6 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=6700 attempts=6700 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:499 missed:72 skipped_overlap:97 succeeded:5992 unknown:39] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=16 refused=16 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=39 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=126 ms p99.9=399 max=466 n=64796 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=259 ms p99.9=748 max=812 n=45017 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=273 ms p99.9=634 max=693 n=70284 errors=907 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=466 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=136 ms p99.9=414 max=443 n=16334 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=391 ms p99.9=749 max=777 n=13450 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=337 ms p99.9=601 max=669 n=21416 errors=257 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=443 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=327 ms p99.9=452 max=456 n=2142 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=659 ms p99.9=783 max=819 n=8478 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=564 ms p99.9=671 max=687 n=8667 errors=4 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=456 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=317 ms p99.9=456 max=457 n=857 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=609 ms p99.9=766 max=783 n=2339 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=507 ms p99.9=644 max=672 n=4165 errors=1 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=457 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=26 ms max=33 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=27 ms max=60 n=233 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=29 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=20 ms max=24 n=233 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=19 ms max=30 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=18 ms max=27 n=233 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=32 p50=40.0s p95=59.7s max=59.9s (claim delay p95=35.6s; tick to execution created p95=13.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 99.46 % (5933 of 5965; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=39 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 153413 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=3061 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=20 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x194] | PASS |
| R3-cpu | cronhub-ch14r3-run1000b-db-1 CPU mean | <= 200 % | mean=245% p95=362% max=525% n=180 rss-max=536 MiB | FAIL |
| R1-cronhub-ch14r3-run1000b-webkit-1 | cronhub-ch14r3-run1000b-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=115% p95=192% max=206% n=180 | PASS |
| R2-cronhub-ch14r3-run1000b-webkit-1 | cronhub-ch14r3-run1000b-webkit-1 RSS | <= 1024 MiB | max=123 MiB | PASS |
| R1-cronhub-ch14r3-run1000b-webkit2-1 | cronhub-ch14r3-run1000b-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=78% p95=147% max=172% n=180 | PASS |
| R2-cronhub-ch14r3-run1000b-webkit2-1 | cronhub-ch14r3-run1000b-webkit2-1 RSS | <= 1024 MiB | max=95 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.9 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.0353062 0.035845 1} {cronhub.dispatch succeeded 19 3.010606599999999 3.434242 1} {cronhub.incidents succeeded 19 0.1892575 0.195229 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 9998
- dropped_connections: 39
- enrolled: 1000
- offers_claimed: 7289
- probes: 16
- probes_accepted: 0
- probes_refused: 16
- replica_failovers: 1169
- requests_sent: 336248
- results_accepted: 6530
- results_rejected_by_server: 759
- simulated_executions: 6530
- results by status: map[failed:499 succeeded:5992 unknown:39]
- incidents by kind: map[attempt_failed:146 attempt_unknown:9 tick_missed:10]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1303 | 0 | 20 | 243 | 356 | 430 | 444 |
| check | burst | 6468 | 0 | 25 | 344 | 566 | 700 | 777 |
| check | recovery | 5256 | 4 | 26 | 374 | 534 | 625 | 651 |
| claim | normal | 64796 | 0 | 18 | 126 | 265 | 399 | 466 |
| claim | burst | 45017 | 0 | 21 | 259 | 601 | 748 | 812 |
| claim | recovery | 70284 | 907 | 21 | 273 | 519 | 634 | 693 |
| heartbeat | normal | 16334 | 0 | 18 | 136 | 270 | 414 | 443 |
| heartbeat | burst | 13450 | 0 | 21 | 391 | 616 | 749 | 777 |
| heartbeat | recovery | 21416 | 257 | 22 | 337 | 502 | 601 | 669 |
| probe | normal | 6 | 0 | 17 | 35 | 35 | 35 | 35 |
| probe | burst | 4 | 0 | 10 | 89 | 89 | 89 | 89 |
| probe | recovery | 2 | 0 | 9 | 62 | 62 | 62 | 62 |
| renew | normal | 39 | 0 | 23 | 161 | 289 | 289 | 289 |
| renew | burst | 260 | 0 | 27 | 223 | 251 | 316 | 316 |
| renew | recovery | 141 | 0 | 24 | 186 | 225 | 240 | 240 |
| result | normal | 857 | 0 | 51 | 317 | 404 | 456 | 457 |
| result | burst | 2339 | 0 | 72 | 609 | 687 | 766 | 783 |
| result | recovery | 4165 | 1 | 92 | 507 | 587 | 644 | 672 |
| start | normal | 800 | 0 | 61 | 327 | 430 | 452 | 456 |
| start | burst | 1750 | 0 | 241 | 659 | 745 | 783 | 819 |
| start | recovery | 3270 | 0 | 218 | 564 | 631 | 671 | 687 |
| ui_jobs | normal | 300 | 0 | 16 | 26 | 30 | 33 | 33 |
| ui_jobs | burst | 233 | 0 | 17 | 27 | 40 | 60 | 60 |
| ui_jobs | recovery | 367 | 3 | 16 | 25 | 32 | 63 | 63 |
| ui_overview | normal | 300 | 0 | 12 | 19 | 24 | 30 | 30 |
| ui_overview | burst | 233 | 0 | 11 | 18 | 24 | 27 | 27 |
| ui_overview | recovery | 367 | 3 | 10 | 17 | 24 | 47 | 47 |
| ui_runs | normal | 300 | 0 | 11 | 18 | 23 | 29 | 29 |
| ui_runs | burst | 233 | 0 | 12 | 20 | 24 | 24 | 24 |
| ui_runs | recovery | 367 | 3 | 11 | 19 | 30 | 43 | 43 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x12
- check / burst: 503 plugin_unavailable x264
- check / recovery: 503 plugin_unavailable x442, transport x4
- claim / normal: 503 plugin_unavailable x222
- claim / burst: 503 plugin_unavailable x1073
- claim / recovery: 503 plugin_unavailable x2922, transport x907
- heartbeat / normal: 503 plugin_unavailable x74
- heartbeat / burst: 503 plugin_unavailable x746
- heartbeat / recovery: 503 plugin_unavailable x1824, transport x257
- probe / normal: 404 not_found x3, 422 validation_failed x3
- probe / burst: 404 not_found x2, 422 validation_failed x2
- probe / recovery: 404 not_found x1, 422 validation_failed x1
- renew / normal: 503 plugin_unavailable x1
- renew / recovery: 503 plugin_unavailable x1
- result / normal: 409 invalid_state_transition x12, 503 plugin_unavailable x19
- result / burst: 409 invalid_state_transition x182, 503 plugin_unavailable x458
- result / recovery: 409 invalid_state_transition x496, 503 plugin_unavailable x1069, transport x1
- start / normal: 503 plugin_unavailable x12
- start / burst: 503 plugin_unavailable x180
- start / recovery: 503 plugin_unavailable x498
- ui_jobs / normal: 503 plugin_unavailable x1
- ui_jobs / burst: 503 plugin_unavailable x7
- ui_jobs / recovery: 503 plugin_unavailable x18, transport x3
- ui_overview / burst: 503 plugin_unavailable x6
- ui_overview / recovery: 503 plugin_unavailable x20, transport x3
- ui_runs / burst: 503 plugin_unavailable x6
- ui_runs / recovery: 503 plugin_unavailable x22, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r3-run1000b-db-1 | 180 | 245 | 362 | 525 | 500 | 536 | 394 |
| cronhub-ch14r3-run1000b-mailpit-1 | 180 | 1 | 3 | 17 | 6 | 10 | 6 |
| cronhub-ch14r3-run1000b-redis-1 | 180 | 5 | 14 | 17 | 4 | 8 | 4 |
| cronhub-ch14r3-run1000b-webkit-1 | 180 | 115 | 192 | 206 | 81 | 123 | 72 |
| cronhub-ch14r3-run1000b-webkit2-1 | 180 | 78 | 147 | 172 | 77 | 95 | 93 |

## Ledger

- executions 1841, targets 6700, attempts 6700, by status map[cancelled:1 failed:499 missed:72 skipped_overlap:97 succeeded:5992 unknown:39]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.0353062 0.035845 1} {cronhub.dispatch succeeded 19 3.010606599999999 3.434242 1} {cronhub.incidents succeeded 19 0.1892575 0.195229 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{3381 10.706436 35.59634 59.88911} fanout:{765 9.704851 29.92431779999999 56.539758} steady:{1787 8.442528 34.43461949999999 59.468562}]
- last claim after tick per tick (seconds): map[burst:{32 39.9886075 59.66107 59.88911} fanout:{9 21.080082 53.711782 56.539758} steady:{1787 8.442528 34.43461949999999 59.468562}]
- unknown after start (seconds): {N:39 P50:150.037248 P95:150.0687411 Max:150.157231}
- top statements:
  - 1.1 ms mean, 29 ms max, 263117 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 14 ms max, 530641 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.2 ms mean, 9 ms max, 530662 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.4 ms mean, 74 ms max, 188342 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 16 ms max, 273631 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 8 ms max, 263115 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.9 ms mean, 33 ms max, 15502 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 16 ms max, 263117 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 14:13:00, returned 14:13:04 
- +10m0s restart webkit: issued 14:18:00, returned 14:18:02 
