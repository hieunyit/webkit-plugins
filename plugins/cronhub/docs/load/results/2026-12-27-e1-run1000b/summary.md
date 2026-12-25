# run1000b: 1000 hosts, 2 replica(s), poll 5s

Window 12:08:00 .. 12:23:00 (UTC). loadgen ch14-2, plugin 575e564fdc36+dirty, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

44 passed, 1 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=6722 attempts=6722 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:26 failed:528 missed:55 skipped_overlap:77 succeeded:6001 unknown:35] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=20 refused=20 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=35 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=18 ms p99.9=44 max=107 n=65479 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=21 ms p99.9=87 max=140 n=48955 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=23 ms p99.9=83 max=223 n=76471 errors=506 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=107 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=17 ms p99.9=31 max=89 n=16437 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=17 ms p99.9=69 max=92 n=13205 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=18 ms p99.9=71 max=171 n=20377 errors=148 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=89 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=31 ms p99.9=64 max=71 n=2086 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=54 ms p99.9=129 max=139 n=7473 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=53 ms p99.9=108 max=117 n=9927 errors=6 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=71 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=35 ms p99.9=50 max=56 n=801 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=49 ms p99.9=134 max=163 n=1684 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=50 ms p99.9=98 max=110 n=2677 errors=1 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=56 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=27 ms max=38 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=26 ms max=38 n=236 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=20 ms max=29 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=21 ms max=33 n=236 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=25 ms max=45 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=21 ms max=38 n=236 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=32 p50=18.6s p95=22.1s max=23.1s (claim delay p95=14.5s; tick to execution created p95=2.7s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (5987 of 5987; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=35 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 156120 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-e1-run1000b-db-1 CPU mean | <= 200 % | mean=200% p95=317% max=682% n=180 rss-max=628 MiB | FAIL |
| R1-cronhub-e1-run1000b-webkit-1 | cronhub-e1-run1000b-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=71% p95=111% max=163% n=179 | PASS |
| R2-cronhub-e1-run1000b-webkit-1 | cronhub-e1-run1000b-webkit-1 RSS | <= 1024 MiB | max=115 MiB | PASS |
| R1-cronhub-e1-run1000b-webkit2-1 | cronhub-e1-run1000b-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=76% p95=124% max=156% n=179 | PASS |
| R2-cronhub-e1-run1000b-webkit2-1 | cronhub-e1-run1000b-webkit2-1 RSS | <= 1024 MiB | max=109 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=43 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=2.0 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.0309912 0.031968 1} {cronhub.dispatch succeeded 20 3.0229082500000004 3.199233 1} {cronhub.incidents succeeded 20 0.14878845000000002 0.153889 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 657
- dropped_connections: 35
- enrolled: 1000
- offers_claimed: 6564
- probes: 20
- probes_accepted: 0
- probes_refused: 20
- replica_failovers: 661
- requests_sent: 355424
- results_accepted: 6564
- results_rejected_by_server: 0
- simulated_executions: 6564
- results by status: map[failed:528 succeeded:6001 unknown:35]
- incidents by kind: map[attempt_failed:157 attempt_unknown:9 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1265 | 0 | 11 | 18 | 24 | 36 | 41 |
| check | burst | 5747 | 0 | 11 | 18 | 27 | 86 | 126 |
| check | recovery | 6864 | 6 | 11 | 20 | 37 | 75 | 91 |
| claim | normal | 65479 | 0 | 11 | 18 | 25 | 44 | 107 |
| claim | burst | 48955 | 0 | 11 | 21 | 45 | 87 | 140 |
| claim | recovery | 76471 | 506 | 11 | 23 | 43 | 83 | 223 |
| heartbeat | normal | 16437 | 0 | 10 | 17 | 22 | 31 | 89 |
| heartbeat | burst | 13205 | 0 | 10 | 17 | 25 | 69 | 92 |
| heartbeat | recovery | 20377 | 148 | 11 | 18 | 29 | 71 | 171 |
| probe | normal | 2 | 0 | 7 | 23 | 23 | 23 | 23 |
| probe | burst | 10 | 0 | 7 | 16 | 16 | 16 | 16 |
| probe | recovery | 6 | 0 | 11 | 18 | 18 | 18 | 18 |
| renew | normal | 38 | 0 | 15 | 20 | 28 | 28 | 28 |
| renew | burst | 195 | 0 | 15 | 27 | 38 | 46 | 46 |
| renew | recovery | 209 | 0 | 15 | 22 | 27 | 53 | 53 |
| result | normal | 801 | 0 | 23 | 35 | 46 | 50 | 56 |
| result | burst | 1684 | 0 | 22 | 49 | 90 | 134 | 163 |
| result | recovery | 2677 | 1 | 23 | 50 | 71 | 98 | 110 |
| start | normal | 783 | 0 | 21 | 31 | 45 | 64 | 71 |
| start | burst | 1531 | 0 | 22 | 54 | 79 | 129 | 139 |
| start | recovery | 2854 | 0 | 23 | 53 | 74 | 108 | 117 |
| ui_jobs | normal | 300 | 0 | 16 | 27 | 30 | 38 | 38 |
| ui_jobs | burst | 236 | 0 | 16 | 26 | 35 | 38 | 38 |
| ui_jobs | recovery | 364 | 3 | 16 | 28 | 34 | 68 | 68 |
| ui_overview | normal | 300 | 0 | 13 | 25 | 30 | 45 | 45 |
| ui_overview | burst | 236 | 0 | 11 | 21 | 26 | 38 | 38 |
| ui_overview | recovery | 364 | 3 | 12 | 23 | 28 | 34 | 34 |
| ui_runs | normal | 300 | 0 | 12 | 20 | 25 | 29 | 29 |
| ui_runs | burst | 236 | 0 | 12 | 21 | 25 | 33 | 33 |
| ui_runs | recovery | 364 | 3 | 12 | 22 | 30 | 38 | 38 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x6
- claim / recovery: transport x506
- heartbeat / recovery: transport x148
- probe / normal: 404 not_found x1, 422 validation_failed x1
- probe / burst: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x3, 422 validation_failed x3
- result / recovery: transport x1
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-e1-run1000b-db-1 | 180 | 200 | 317 | 682 | 581 | 628 | 476 |
| cronhub-e1-run1000b-mailpit-1 | 180 | 1 | 8 | 18 | 6 | 10 | 6 |
| cronhub-e1-run1000b-redis-1 | 180 | 5 | 15 | 17 | 4 | 8 | 4 |
| cronhub-e1-run1000b-webkit-1 | 179 | 71 | 111 | 163 | 85 | 115 | 88 |
| cronhub-e1-run1000b-webkit2-1 | 179 | 76 | 124 | 156 | 86 | 109 | 86 |

## Ledger

- executions 1863, targets 6722, attempts 6722, by status map[cancelled:26 failed:528 missed:55 skipped_overlap:77 succeeded:6001 unknown:35]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.0309912 0.031968 1} {cronhub.dispatch succeeded 20 3.0229082500000004 3.199233 1} {cronhub.incidents succeeded 20 0.14878845000000002 0.153889 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{3400 5.226338 14.486319949999993 23.105685} fanout:{765 5.968795 14.8729644 23.309295} steady:{1800 4.205548 10.98096645 16.879576}]
- last claim after tick per tick (seconds): map[burst:{32 18.636641 22.05626095 23.105685} fanout:{9 17.50829 22.605608999999998 23.309295} steady:{1800 4.205548 10.98096645 16.879576}]
- unknown after start (seconds): {N:35 P50:150.030431 P95:150.04516579999998 Max:150.04968}
- top statements:
  - 1.3 ms mean, 48 ms max, 287342 calls: `SELECT core_api.machine_require($1)`
  - 0.4 ms mean, 12 ms max, 285152 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.5 ms mean, 77 ms max, 208312 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.1 ms mean, 10 ms max, 287343 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 2.0 ms mean, 25 ms max, 15614 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 8 ms max, 287352 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 10 ms max, 287343 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.6 ms mean, 76 ms max, 24756 calls: `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10::text], lease.occurred_at+make_interval(secs=>lea`

## Chaos events

- +5m0s restart webkit2: issued 12:13:00, returned 12:13:01 
- +10m0s restart webkit: issued 12:18:00, returned 12:18:01 
