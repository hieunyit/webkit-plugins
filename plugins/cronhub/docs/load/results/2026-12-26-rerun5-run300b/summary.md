# run300b: 300 hosts, 2 replica(s), poll 5s

Window 10:27:00 .. 10:37:00 (UTC). loadgen ch14-2, plugin 36aee681f9cb, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

42 passed, 1 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1505 attempts=1505 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:6 failed:148 missed:7 skipped_overlap:22 succeeded:1310 unknown:12] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=42 refused=41 accepted=0 inconclusive(5xx, timeout)=1 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=12 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=13 ms p99.9=32 max=80 n=11808 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=36 ms p99.9=76 max=95 n=3515 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=16 ms p99.9=52 max=165 n=22826 errors=162 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=80 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=12 ms p99.9=20 max=24 n=2985 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=13 ms p99.9=34 max=37 n=971 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=15 ms p99.9=33 max=102 n=6039 errors=60 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=24 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=24 ms p99.9=32 max=32 n=309 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=40 ms p99.9=71 max=71 n=1229 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=33 ms p99.9=58 max=78 n=2245 errors=16 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=32 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=28 ms p99.9=46 max=46 n=129 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=35 ms p99.9=54 max=54 n=330 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=35 ms p99.9=51 max=57 n=573 errors=2 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=46 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=18 ms max=27 n=180 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=17 ms max=31 n=60 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=15 ms max=20 n=180 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=21 ms max=30 n=60 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=14 ms max=22 n=180 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=13 ms max=18 n=60 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=14.1s p95=19.6s max=20.5s (claim delay p95=12.3s; tick to execution created p95=2.8s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1342 of 1342; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=12 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 21276 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r6-run300b-db-1 CPU mean | <= 60 % | mean=78% p95=137% max=325% n=120 rss-max=468 MiB | FAIL |
| R1-cronhub-ch14r6-run300b-webkit-1 | cronhub-ch14r6-run300b-webkit-1 CPU | mean <= 50 % | mean=29% p95=48% max=112% n=120 | PASS |
| R2-cronhub-ch14r6-run300b-webkit-1 | cronhub-ch14r6-run300b-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=98 MiB | NOT MEASURED |
| R1-cronhub-ch14r6-run300b-webkit2-1 | cronhub-ch14r6-run300b-webkit2-1 CPU | mean <= 50 % | mean=25% p95=54% max=113% n=120 | PASS |
| R2-cronhub-ch14r6-run300b-webkit2-1 | cronhub-ch14r6-run300b-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=85 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=3.8 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0273471 0.027597 1} {cronhub.dispatch succeeded 15 1.4248649999999978 2.809955 2} {cronhub.incidents succeeded 15 0.10003409999999999 0.103651 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 224
- dropped_connections: 12
- enrolled: 300
- offers_claimed: 1470
- probes: 42
- probes_accepted: 0
- probes_refused: 41
- replica_failovers: 241
- requests_sent: 78630
- results_accepted: 1470
- results_rejected_by_server: 0
- simulated_executions: 1470
- results by status: map[failed:148 succeeded:1310 unknown:12]
- incidents by kind: map[attempt_failed:40 attempt_unknown:4 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 184 | 0 | 10 | 13 | 17 | 18 | 18 |
| check | burst | 855 | 0 | 10 | 15 | 24 | 45 | 51 |
| check | recovery | 1638 | 16 | 10 | 16 | 22 | 31 | 41 |
| claim | normal | 11808 | 0 | 9 | 13 | 20 | 32 | 80 |
| claim | burst | 3515 | 0 | 10 | 36 | 56 | 76 | 95 |
| claim | recovery | 22826 | 162 | 9 | 16 | 27 | 52 | 165 |
| heartbeat | normal | 2985 | 0 | 9 | 12 | 15 | 20 | 24 |
| heartbeat | burst | 971 | 0 | 9 | 13 | 19 | 34 | 37 |
| heartbeat | recovery | 6039 | 60 | 9 | 15 | 21 | 33 | 102 |
| probe | normal | 10 | 0 | 5 | 17 | 17 | 17 | 17 |
| probe | burst | 4 | 0 | 4 | 9 | 9 | 9 | 9 |
| probe | recovery | 14 | 1 | 9 | 14 | 15 | 15 | 15 |
| renew | normal | 6 | 0 | 14 | 22 | 22 | 22 | 22 |
| renew | burst | 25 | 0 | 12 | 15 | 18 | 18 | 18 |
| renew | recovery | 51 | 0 | 16 | 22 | 25 | 27 | 27 |
| result | normal | 129 | 0 | 19 | 28 | 38 | 46 | 46 |
| result | burst | 330 | 0 | 20 | 35 | 46 | 54 | 54 |
| result | recovery | 573 | 2 | 20 | 35 | 43 | 51 | 57 |
| start | normal | 119 | 0 | 16 | 24 | 31 | 32 | 32 |
| start | burst | 349 | 0 | 18 | 40 | 58 | 71 | 71 |
| start | recovery | 556 | 0 | 18 | 33 | 42 | 58 | 78 |
| ui_jobs | normal | 180 | 0 | 13 | 18 | 23 | 27 | 27 |
| ui_jobs | burst | 60 | 0 | 12 | 17 | 26 | 31 | 31 |
| ui_jobs | recovery | 360 | 3 | 12 | 20 | 24 | 38 | 38 |
| ui_overview | normal | 180 | 0 | 9 | 14 | 16 | 22 | 22 |
| ui_overview | burst | 60 | 0 | 9 | 13 | 17 | 18 | 18 |
| ui_overview | recovery | 360 | 3 | 8 | 15 | 22 | 33 | 33 |
| ui_runs | normal | 180 | 0 | 10 | 15 | 18 | 20 | 20 |
| ui_runs | burst | 60 | 0 | 13 | 21 | 22 | 30 | 30 |
| ui_runs | recovery | 360 | 3 | 11 | 17 | 22 | 28 | 28 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x16
- claim / recovery: transport x162
- heartbeat / recovery: transport x60
- probe / normal: 404 not_found x5, 422 validation_failed x5
- probe / burst: 404 not_found x2, 422 validation_failed x2
- probe / recovery: 404 not_found x6, 422 validation_failed x7, transport x1
- result / recovery: transport x2
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r6-run300b-db-1 | 120 | 78 | 137 | 325 | 443 | 468 | 318 |
| cronhub-ch14r6-run300b-mailpit-1 | 120 | 2 | 15 | 19 | 6 | 10 | 6 |
| cronhub-ch14r6-run300b-redis-1 | 120 | 5 | 14 | 15 | 4 | 8 | 4 |
| cronhub-ch14r6-run300b-webkit-1 | 120 | 29 | 48 | 112 | 56 | 98 | 54 |
| cronhub-ch14r6-run300b-webkit2-1 | 120 | 25 | 54 | 113 | 54 | 85 | 59 |

## Ledger

- executions 411, targets 1505, attempts 1505, by status map[cancelled:6 failed:148 missed:7 skipped_overlap:22 succeeded:1310 unknown:12]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0273471 0.027597 1} {cronhub.dispatch succeeded 15 1.4248649999999978 2.809955 2} {cronhub.incidents succeeded 15 0.10003409999999999 0.103651 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 4.418845 12.337163799999999 20.524561} fanout:{182 3.4439425000000004 8.798228799999997 13.563712} steady:{390 3.818501 10.206163499999999 12.204}]
- last claim after tick per tick (seconds): map[burst:{9 14.146491 19.5530182 20.524561} fanout:{7 9.848915 12.847722099999999 13.563712} steady:{390 3.818501 10.206163499999999 12.204}]
- unknown after start (seconds): {N:12 P50:150.0277245 P95:150.03308375 Max:150.03329}
- top statements:
  - 1.0 ms mean, 22 ms max, 59447 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 10 ms max, 55685 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.4 ms mean, 58 ms max, 43316 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 1.8 ms mean, 27 ms max, 3116 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 6 ms max, 59462 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 5 ms max, 59447 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.1 ms mean, 3 ms max, 59447 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 3.8 ms mean, 14 ms max, 677 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`

## Chaos events

- +4m0s restart webkit2: issued 10:31:00, returned 10:31:01 
- +7m0s restart webkit: issued 10:34:00, returned 10:34:01 
