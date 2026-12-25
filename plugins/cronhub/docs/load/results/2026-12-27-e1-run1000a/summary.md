# run1000a: 1000 hosts, 2 replica(s), poll 5s

Window 11:37:00 .. 11:52:00 (UTC). loadgen ch14-2, plugin 575e564fdc36+dirty, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

44 passed, 1 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=6734 attempts=6734 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:34 failed:532 missed:119 skipped_overlap:96 succeeded:5916 unknown:37] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=20 refused=20 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=37 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=18 ms p99.9=48 max=138 n=39206 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=27 ms p99.9=125 max=232 n=72330 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=20 ms p99.9=73 max=218 n=79336 errors=473 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=138 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=17 ms p99.9=31 max=136 n=9966 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=19 ms p99.9=91 max=150 n=19949 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=19 ms p99.9=56 max=172 n=20239 errors=158 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=136 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=35 ms p99.9=56 max=56 n=1124 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=69 ms p99.9=156 max=167 n=15396 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=51 ms p99.9=99 max=105 n=2498 errors=1 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=56 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=36 ms p99.9=67 max=67 n=438 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=52 ms p99.9=118 max=170 n=3743 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=43 ms p99.9=76 max=79 n=922 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=67 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=26 ms max=37 n=180 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=28 ms max=43 n=356 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=21 ms max=28 n=180 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=20 ms max=32 n=356 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=28 ms max=42 n=180 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=23 ms max=44 n=356 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=32 p50=19.9s p95=59.6s max=59.6s (claim delay p95=50.4s; tick to execution created p95=2.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 99.03 % (5941 of 5999; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=37 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 162152 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-e1-run1000a-db-1 CPU mean | <= 200 % | mean=189% p95=326% max=540% n=180 rss-max=651 MiB | PASS |
| R1-cronhub-e1-run1000a-webkit-1 | cronhub-e1-run1000a-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=68% p95=106% max=139% n=180 | PASS |
| R2-cronhub-e1-run1000a-webkit-1 | cronhub-e1-run1000a-webkit-1 RSS | <= 1024 MiB | max=112 MiB | PASS |
| R1-cronhub-e1-run1000a-webkit2-1 | cronhub-e1-run1000a-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=72% p95=113% max=159% n=180 | PASS |
| R2-cronhub-e1-run1000a-webkit2-1 | cronhub-e1-run1000a-webkit2-1 RSS | <= 1024 MiB | max=108 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=43 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=2.0 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.0267729 0.027135 1} {cronhub.dispatch succeeded 20 2.9168502000000003 3.254123 1} {cronhub.incidents succeeded 20 0.16851625000000003 0.191074 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 5054
- dropped_connections: 37
- enrolled: 1000
- offers_claimed: 6614
- probes: 20
- probes_accepted: 0
- probes_refused: 20
- replica_failovers: 632
- requests_sent: 354574
- results_accepted: 6485
- results_rejected_by_server: 129
- simulated_executions: 6485
- results by status: map[failed:532 succeeded:5916 unknown:37]
- incidents by kind: map[attempt_failed:136 attempt_unknown:9 tick_missed:10]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 705 | 0 | 11 | 18 | 24 | 32 | 35 |
| check | burst | 11496 | 0 | 11 | 22 | 37 | 76 | 104 |
| check | recovery | 1318 | 1 | 11 | 20 | 27 | 38 | 39 |
| claim | normal | 39206 | 0 | 11 | 18 | 25 | 48 | 138 |
| claim | burst | 72330 | 0 | 11 | 27 | 62 | 125 | 232 |
| claim | recovery | 79336 | 473 | 11 | 20 | 31 | 73 | 218 |
| heartbeat | normal | 9966 | 0 | 11 | 17 | 22 | 31 | 136 |
| heartbeat | burst | 19949 | 0 | 10 | 19 | 38 | 91 | 150 |
| heartbeat | recovery | 20239 | 158 | 11 | 19 | 26 | 56 | 172 |
| probe | burst | 8 | 0 | 6 | 14 | 14 | 14 | 14 |
| probe | recovery | 2 | 0 | 7 | 19 | 19 | 19 | 19 |
| renew | normal | 26 | 0 | 15 | 27 | 28 | 28 | 28 |
| renew | burst | 371 | 0 | 15 | 25 | 38 | 97 | 97 |
| renew | recovery | 40 | 0 | 18 | 32 | 33 | 33 | 33 |
| result | normal | 438 | 0 | 22 | 36 | 44 | 67 | 67 |
| result | burst | 3743 | 0 | 23 | 52 | 81 | 118 | 170 |
| result | recovery | 922 | 0 | 24 | 43 | 60 | 76 | 79 |
| start | normal | 393 | 0 | 21 | 35 | 43 | 56 | 56 |
| start | burst | 3529 | 0 | 23 | 69 | 104 | 156 | 167 |
| start | recovery | 1140 | 0 | 23 | 51 | 73 | 99 | 105 |
| ui_jobs | normal | 180 | 0 | 17 | 26 | 30 | 37 | 37 |
| ui_jobs | burst | 356 | 0 | 16 | 28 | 33 | 43 | 43 |
| ui_jobs | recovery | 364 | 3 | 17 | 28 | 32 | 36 | 36 |
| ui_overview | normal | 180 | 0 | 17 | 28 | 34 | 42 | 42 |
| ui_overview | burst | 356 | 0 | 13 | 23 | 28 | 44 | 44 |
| ui_overview | recovery | 364 | 3 | 13 | 25 | 34 | 59 | 59 |
| ui_runs | normal | 180 | 0 | 12 | 21 | 25 | 28 | 28 |
| ui_runs | burst | 356 | 0 | 12 | 20 | 24 | 32 | 32 |
| ui_runs | recovery | 364 | 3 | 14 | 23 | 27 | 41 | 41 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x1
- claim / recovery: transport x473
- heartbeat / recovery: transport x158
- probe / burst: 404 not_found x4, 422 validation_failed x4
- probe / recovery: 404 not_found x1, 422 validation_failed x1
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-e1-run1000a-db-1 | 180 | 189 | 326 | 540 | 583 | 651 | 486 |
| cronhub-e1-run1000a-mailpit-1 | 180 | 1 | 11 | 19 | 7 | 12 | 8 |
| cronhub-e1-run1000a-redis-1 | 180 | 5 | 15 | 18 | 7 | 11 | 7 |
| cronhub-e1-run1000a-webkit-1 | 180 | 68 | 106 | 139 | 90 | 112 | 88 |
| cronhub-e1-run1000a-webkit2-1 | 180 | 72 | 113 | 159 | 76 | 108 | 86 |

## Ledger

- executions 1875, targets 6734, attempts 6734, by status map[cancelled:34 failed:532 missed:119 skipped_overlap:96 succeeded:5916 unknown:37]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.0267729 0.027135 1} {cronhub.dispatch succeeded 20 2.9168502000000003 3.254123 1} {cronhub.incidents succeeded 20 0.16851625000000003 0.191074 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{3361 6.929156 50.400869 59.584244} fanout:{765 5.718913 15.485512199999999 26.245927} steady:{1781 4.386493 14.318295 59.968642}]
- last claim after tick per tick (seconds): map[burst:{32 19.8855265 59.56055055 59.584244} fanout:{9 18.128206 24.702699799999998 26.245927} steady:{1781 4.386493 14.318295 59.968642}]
- unknown after start (seconds): {N:37 P50:150.030144 P95:150.0469462 Max:150.055291}
- top statements:
  - 1.2 ms mean, 32 ms max, 286975 calls: `SELECT core_api.machine_require($1)`
  - 0.5 ms mean, 128 ms max, 208373 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.4 ms mean, 12 ms max, 278423 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.1 ms mean, 12 ms max, 286975 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 2.0 ms mean, 42 ms max, 15340 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 11 ms max, 286975 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.1 ms mean, 10 ms max, 286982 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.6 ms mean, 38 ms max, 24139 calls: `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10::text], lease.occurred_at+make_interval(secs=>lea`

## Chaos events

- +5m0s restart webkit2: issued 11:42:00, returned 11:42:01 
- +10m0s restart webkit: issued 11:47:00, returned 11:47:02 
