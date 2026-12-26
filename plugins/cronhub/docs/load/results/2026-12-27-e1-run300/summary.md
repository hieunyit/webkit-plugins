# run300: 300 hosts, 2 replica(s), poll 5s

Window 12:37:00 .. 12:47:00 (UTC). loadgen ch14-2, plugin 575e564fdc36+dirty, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

42 passed, 1 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1500 attempts=1500 non-final=0 extra-attempts=0 drained=true by-status=map[failed:127 missed:6 skipped_overlap:18 succeeded:1338 unknown:11] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=38 refused=38 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=11 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=15 ms p99.9=35 max=49 n=11809 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=35 ms p99.9=85 max=149 n=3485 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=17 ms p99.9=54 max=189 n=22788 errors=136 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=49 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=14 ms p99.9=22 max=29 n=2986 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=14 ms p99.9=35 max=57 n=1075 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=14 ms p99.9=29 max=136 n=5996 errors=35 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=29 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=25 ms p99.9=29 max=29 n=332 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=33 ms p99.9=55 max=55 n=1239 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=37 ms p99.9=76 max=93 n=2312 errors=20 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=29 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=32 ms p99.9=46 max=46 n=126 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=32 ms p99.9=49 max=49 n=326 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=38 ms p99.9=73 max=81 n=579 errors=1 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=46 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=22 ms max=26 n=180 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=20 ms max=21 n=60 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=16 ms max=24 n=180 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=22 ms max=34 n=60 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=15 ms max=19 n=180 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=16 ms max=17 n=60 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=16.7s p95=20.7s max=21.3s (claim delay p95=13.9s; tick to execution created p95=2.9s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1337 of 1337; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=11 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 21378 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-e1-run300-db-1 CPU mean | <= 60 % | mean=88% p95=175% max=325% n=120 rss-max=549 MiB | FAIL |
| R1-cronhub-e1-run300-webkit-1 | cronhub-e1-run300-webkit-1 CPU | mean <= 50 % | mean=28% p95=48% max=68% n=120 | PASS |
| R2-cronhub-e1-run300-webkit-1 | cronhub-e1-run300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=66 MiB | NOT MEASURED |
| R1-cronhub-e1-run300-webkit2-1 | cronhub-e1-run300-webkit2-1 CPU | mean <= 50 % | mean=29% p95=60% max=83% n=120 | PASS |
| R2-cronhub-e1-run300-webkit2-1 | cronhub-e1-run300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=95 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=42 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.2 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.027614200000000002 0.028025 1} {cronhub.dispatch succeeded 15 2.8030006999999997 2.863774 2} {cronhub.incidents succeeded 15 0.12985909999999995 0.153048 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 175
- dropped_connections: 11
- enrolled: 300
- offers_claimed: 1476
- probes: 38
- probes_accepted: 0
- probes_refused: 38
- replica_failovers: 192
- requests_sent: 79395
- results_accepted: 1476
- results_rejected_by_server: 0
- simulated_executions: 1476
- results by status: map[failed:127 succeeded:1338 unknown:11]
- incidents by kind: map[attempt_failed:38 attempt_unknown:4 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 207 | 0 | 10 | 15 | 19 | 22 | 22 |
| check | burst | 859 | 0 | 11 | 15 | 18 | 23 | 24 |
| check | recovery | 1698 | 20 | 11 | 16 | 22 | 29 | 34 |
| claim | normal | 11809 | 0 | 10 | 15 | 22 | 35 | 49 |
| claim | burst | 3485 | 0 | 11 | 35 | 55 | 85 | 149 |
| claim | recovery | 22788 | 136 | 11 | 17 | 28 | 54 | 189 |
| heartbeat | normal | 2986 | 0 | 10 | 14 | 16 | 22 | 29 |
| heartbeat | burst | 1075 | 0 | 10 | 14 | 20 | 35 | 57 |
| heartbeat | recovery | 5996 | 35 | 10 | 14 | 19 | 29 | 136 |
| probe | normal | 6 | 0 | 7 | 17 | 17 | 17 | 17 |
| probe | burst | 6 | 0 | 5 | 11 | 11 | 11 | 11 |
| probe | recovery | 16 | 0 | 9 | 12 | 17 | 17 | 17 |
| renew | normal | 6 | 0 | 14 | 17 | 17 | 17 | 17 |
| renew | burst | 29 | 0 | 16 | 22 | 23 | 23 | 23 |
| renew | recovery | 56 | 0 | 15 | 22 | 24 | 24 | 24 |
| result | normal | 126 | 0 | 20 | 32 | 36 | 46 | 46 |
| result | burst | 326 | 0 | 21 | 32 | 41 | 49 | 49 |
| result | recovery | 579 | 1 | 22 | 38 | 47 | 73 | 81 |
| start | normal | 119 | 0 | 18 | 25 | 28 | 29 | 29 |
| start | burst | 351 | 0 | 20 | 33 | 45 | 55 | 55 |
| start | recovery | 558 | 0 | 20 | 37 | 48 | 76 | 93 |
| ui_jobs | normal | 180 | 0 | 14 | 22 | 25 | 26 | 26 |
| ui_jobs | burst | 60 | 0 | 14 | 20 | 21 | 21 | 21 |
| ui_jobs | recovery | 360 | 3 | 13 | 20 | 24 | 37 | 37 |
| ui_overview | normal | 180 | 0 | 9 | 15 | 18 | 19 | 19 |
| ui_overview | burst | 60 | 0 | 9 | 16 | 16 | 17 | 17 |
| ui_overview | recovery | 360 | 3 | 9 | 16 | 22 | 27 | 27 |
| ui_runs | normal | 180 | 0 | 11 | 16 | 22 | 24 | 24 |
| ui_runs | burst | 60 | 0 | 15 | 22 | 25 | 34 | 34 |
| ui_runs | recovery | 360 | 3 | 12 | 21 | 26 | 37 | 37 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x20
- claim / recovery: transport x136
- heartbeat / recovery: transport x35
- probe / normal: 404 not_found x3, 422 validation_failed x3
- probe / burst: 404 not_found x3, 422 validation_failed x3
- probe / recovery: 404 not_found x8, 422 validation_failed x8
- result / recovery: transport x1
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-e1-run300-db-1 | 120 | 88 | 175 | 325 | 500 | 549 | 390 |
| cronhub-e1-run300-mailpit-1 | 120 | 1 | 14 | 18 | 6 | 10 | 6 |
| cronhub-e1-run300-redis-1 | 120 | 5 | 15 | 19 | 4 | 7 | 4 |
| cronhub-e1-run300-webkit-1 | 120 | 28 | 48 | 68 | 57 | 66 | 57 |
| cronhub-e1-run300-webkit2-1 | 120 | 29 | 60 | 83 | 54 | 95 | 59 |

## Ledger

- executions 406, targets 1500, attempts 1500, by status map[failed:127 missed:6 skipped_overlap:18 succeeded:1338 unknown:11]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.027614200000000002 0.028025 1} {cronhub.dispatch succeeded 15 2.8030006999999997 2.863774 2} {cronhub.incidents succeeded 15 0.12985909999999995 0.153048 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 4.714325 13.892276199999998 21.27454} fanout:{182 3.398209 8.948781849999998 13.616797} steady:{390 3.834029 9.569310899999998 12.285274}]
- last claim after tick per tick (seconds): map[burst:{9 16.65998 20.722611599999997 21.27454} fanout:{7 9.577643 13.416824799999999 13.616797} steady:{390 3.834029 9.569310899999998 12.285274}]
- unknown after start (seconds): {N:11 P50:150.027386 P95:150.03549049999998 Max:150.036319}
- top statements:
  - 1.1 ms mean, 47 ms max, 58018 calls: `SELECT core_api.machine_require($1)`
  - 0.4 ms mean, 5 ms max, 57113 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.4 ms mean, 62 ms max, 42059 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 2.1 ms mean, 29 ms max, 3125 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 4 ms max, 58035 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 4 ms max, 58019 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.1 ms mean, 4 ms max, 58019 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 4.2 ms mean, 15 ms max, 659 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`

## Chaos events

- +4m0s restart webkit2: issued 12:41:00, returned 12:41:01 
- +7m0s restart webkit: issued 12:44:00, returned 12:44:01 
