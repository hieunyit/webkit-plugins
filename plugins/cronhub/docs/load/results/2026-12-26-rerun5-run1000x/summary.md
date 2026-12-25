# run1000: 1000 hosts, 2 replica(s), poll 5s

Window 05:31:00 .. 05:46:00 (UTC). loadgen ch14-2, plugin 36aee681f9cb, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

42 passed, 3 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=6766 attempts=6766 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:71 failed:541 missed:33 skipped_overlap:119 succeeded:5958 unknown:44] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=38 refused=35 accepted=0 inconclusive(5xx, timeout)=3 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=44 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=20 ms p99.9=64 max=143 n=64627 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=189 ms p99.9=436 max=614 n=45510 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=27 ms p99.9=218 max=330 n=77885 errors=634 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=143 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=19 ms p99.9=58 max=126 n=16294 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=231 ms p99.9=438 max=594 n=13876 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=34 ms p99.9=277 max=327 n=20298 errors=253 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=126 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=47 ms p99.9=79 max=132 n=1897 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=332 ms p99.9=578 max=616 n=13338 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=172 ms p99.9=305 max=338 n=4054 errors=149 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=132 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=44 ms p99.9=136 max=136 n=796 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=284 ms p99.9=525 max=607 n=4068 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=147 ms p99.9=313 max=321 n=1062 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=136 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=26 ms max=37 n=296 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=29 ms max=43 n=240 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=27 n=296 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=19 ms max=26 n=240 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=22 ms max=35 n=296 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=25 ms max=40 n=240 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=32 p50=22.3s p95=30.9s max=35.9s (claim delay p95=17.6s; tick to execution created p95=3.0s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (6031 of 6031; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=44 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 160406 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=2653 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=7 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x312] | PASS |
| R3-cpu | cronhub-ch14r6-run1000-db-1 CPU mean | <= 200 % | mean=203% p95=342% max=456% n=180 rss-max=551 MiB | FAIL |
| R1-cronhub-ch14r6-run1000-webkit-1 | cronhub-ch14r6-run1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=79% p95=144% max=190% n=180 | PASS |
| R2-cronhub-ch14r6-run1000-webkit-1 | cronhub-ch14r6-run1000-webkit-1 RSS | <= 1024 MiB | max=116 MiB | PASS |
| R1-cronhub-ch14r6-run1000-webkit2-1 | cronhub-ch14r6-run1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=74% p95=139% max=181% n=180 | PASS |
| R2-cronhub-ch14r6-run1000-webkit2-1 | cronhub-ch14r6-run1000-webkit2-1 RSS | <= 1024 MiB | max=106 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.9 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.0308664 0.030978 1} {cronhub.dispatch succeeded 21 2.884367 4.456282 2} {cronhub.incidents succeeded 21 0.158957 0.18276 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 3400
- dropped_connections: 44
- enrolled: 1000
- offers_claimed: 6915
- probes: 38
- probes_accepted: 0
- probes_refused: 35
- replica_failovers: 1036
- requests_sent: 367885
- results_accepted: 6543
- results_rejected_by_server: 372
- simulated_executions: 6543
- results by status: map[failed:541 succeeded:5958 unknown:44]
- incidents by kind: map[attempt_failed:178 attempt_unknown:9 tick_missed:4]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1124 | 0 | 11 | 22 | 36 | 59 | 60 |
| check | burst | 9338 | 0 | 12 | 196 | 268 | 331 | 450 |
| check | recovery | 3010 | 149 | 12 | 70 | 176 | 262 | 306 |
| claim | normal | 64627 | 0 | 11 | 20 | 32 | 64 | 143 |
| claim | burst | 45510 | 0 | 12 | 189 | 309 | 436 | 614 |
| claim | recovery | 77885 | 634 | 12 | 27 | 129 | 218 | 330 |
| heartbeat | normal | 16294 | 0 | 11 | 19 | 29 | 58 | 126 |
| heartbeat | burst | 13876 | 0 | 12 | 231 | 309 | 438 | 594 |
| heartbeat | recovery | 20298 | 253 | 11 | 34 | 161 | 277 | 327 |
| probe | normal | 8 | 0 | 8 | 26 | 26 | 26 | 26 |
| probe | burst | 10 | 0 | 5 | 227 | 227 | 227 | 227 |
| probe | recovery | 8 | 0 | 10 | 19 | 19 | 19 | 19 |
| renew | normal | 30 | 0 | 17 | 24 | 25 | 25 | 25 |
| renew | burst | 303 | 0 | 16 | 28 | 37 | 37 | 37 |
| renew | recovery | 112 | 0 | 17 | 32 | 37 | 117 | 117 |
| result | normal | 796 | 0 | 23 | 44 | 67 | 136 | 136 |
| result | burst | 4068 | 0 | 33 | 284 | 356 | 525 | 607 |
| result | recovery | 1062 | 0 | 24 | 147 | 204 | 313 | 321 |
| start | normal | 743 | 0 | 21 | 47 | 68 | 79 | 132 |
| start | burst | 3697 | 0 | 110 | 332 | 405 | 578 | 616 |
| start | recovery | 932 | 0 | 27 | 172 | 263 | 305 | 338 |
| ui_jobs | normal | 296 | 0 | 18 | 26 | 33 | 37 | 37 |
| ui_jobs | burst | 240 | 0 | 18 | 29 | 38 | 43 | 43 |
| ui_jobs | recovery | 364 | 4 | 18 | 27 | 34 | 39 | 39 |
| ui_overview | normal | 296 | 0 | 12 | 22 | 28 | 35 | 35 |
| ui_overview | burst | 240 | 0 | 12 | 25 | 38 | 40 | 40 |
| ui_overview | recovery | 364 | 4 | 12 | 20 | 25 | 29 | 29 |
| ui_runs | normal | 296 | 0 | 12 | 18 | 22 | 27 | 27 |
| ui_runs | burst | 240 | 0 | 12 | 19 | 26 | 26 | 26 |
| ui_runs | recovery | 364 | 4 | 12 | 20 | 27 | 34 | 34 |

## Non-2xx responses by operation, class and code

- check / burst: 503 plugin_unavailable x223
- check / recovery: 503 plugin_unavailable x15, transport x149
- claim / burst: 503 plugin_unavailable x995
- claim / recovery: 503 plugin_unavailable x67, transport x634
- heartbeat / burst: 503 plugin_unavailable x592
- heartbeat / recovery: 503 plugin_unavailable x41, transport x253
- probe / normal: 404 not_found x4, 422 validation_failed x4
- probe / burst: 404 not_found x4, 422 validation_failed x5, 503 plugin_unavailable x1
- probe / recovery: 404 not_found x4, 422 validation_failed x4
- result / burst: 409 invalid_state_transition x312, 503 plugin_unavailable x531
- result / recovery: 409 invalid_state_transition x3, 503 plugin_unavailable x8
- start / burst: 503 plugin_unavailable x312
- start / recovery: 503 plugin_unavailable x3
- ui_jobs / burst: 503 plugin_unavailable x2
- ui_jobs / recovery: 503 plugin_unavailable x1, transport x4
- ui_overview / burst: 503 plugin_unavailable x3
- ui_overview / recovery: transport x4
- ui_runs / burst: 503 plugin_unavailable x2
- ui_runs / recovery: transport x4

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r6-run1000-db-1 | 180 | 203 | 342 | 456 | 501 | 551 | 399 |
| cronhub-ch14r6-run1000-mailpit-1 | 180 | 1 | 15 | 19 | 6 | 10 | 6 |
| cronhub-ch14r6-run1000-redis-1 | 180 | 5 | 16 | 19 | 4 | 8 | 4 |
| cronhub-ch14r6-run1000-webkit-1 | 180 | 79 | 144 | 190 | 87 | 116 | 58 |
| cronhub-ch14r6-run1000-webkit2-1 | 180 | 74 | 139 | 181 | 82 | 106 | 105 |

## Ledger

- executions 1907, targets 6766, attempts 6766, by status map[cancelled:71 failed:541 missed:33 skipped_overlap:119 succeeded:5958 unknown:44]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.0308664 0.030978 1} {cronhub.dispatch succeeded 21 2.884367 4.456282 2} {cronhub.incidents succeeded 21 0.158957 0.18276 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{3400 5.3740575 17.64648344999999 35.940151} fanout:{765 5.510873 21.1244014 34.81704} steady:{1800 4.6112705 16.048594350000002 39.09229}]
- last claim after tick per tick (seconds): map[burst:{32 22.330557 30.94487345 35.940151} fanout:{9 17.837313 31.385375999999997 34.81704} steady:{1800 4.6112705 16.048594350000002 39.09229}]
- unknown after start (seconds): {N:44 P50:150.0269445 P95:150.03521790000002 Max:150.039168}
- top statements:
  - 1.2 ms mean, 23 ms max, 295342 calls: `SELECT core_api.machine_require($1)`
  - 0.4 ms mean, 10 ms max, 292554 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.3 ms mean, 27 ms max, 213940 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 1.9 ms mean, 21 ms max, 15375 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 9 ms max, 295670 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 7 ms max, 295342 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.1 ms mean, 8 ms max, 295342 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 0.5 ms mean, 29 ms max, 25111 calls: `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10::text], lease.occurred_at+make_interval(secs=>lea`

## Chaos events

- +5m0s restart webkit2: issued 05:36:00, returned 05:36:01 
- +10m0s restart webkit: issued 05:41:00, returned 05:41:02 
