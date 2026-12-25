# run100: 100 hosts, 2 replica(s), poll 5s

Window 01:05:00 .. 01:20:00 (UTC). loadgen ch14-2, plugin 1f3c2a53ad99, Webkit c20e9696dc9c291afe0ee60f8227e7035c794ea0.

43 passed, 0 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=570 attempts=570 non-final=0 extra-attempts=0 drained=true by-status=map[failed:46 missed:1 skipped_overlap:4 succeeded:514 unknown:5] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=94 refused=94 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=5 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=24 ms p99.9=56 max=96 n=9097 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=30 ms p99.9=53 max=63 n=2389 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=26 ms p99.9=112 max=228 n=7487 errors=53 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=96 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=22 ms p99.9=43 max=46 n=2311 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=20 ms p99.9=26 max=27 n=635 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=23 ms p99.9=84 max=120 n=2021 errors=19 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=46 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=46 ms p99.9=63 max=63 n=246 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=43 ms p99.9=53 max=53 n=585 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=54 ms p99.9=167 max=167 n=1104 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=63 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=51 ms p99.9=81 max=81 n=102 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=53 ms p99.9=62 max=62 n=128 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=58 ms p99.9=104 max=104 n=286 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=81 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=15 ms max=28 n=417 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=15 ms max=23 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=20 ms max=29 n=417 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=21 ms max=30 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=14 ms max=22 n=417 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=14 ms max=17 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=19.2s p95=19.7s max=19.7s (claim delay p95=16.1s; tick to execution created p95=0.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (516 of 516; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=5 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 15493 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r5-run100-db-1 CPU mean | <= 60 % | mean=32% p95=71% max=136% n=180 rss-max=418 MiB | PASS |
| R1-cronhub-ch14r5-run100-webkit-1 | cronhub-ch14r5-run100-webkit-1 CPU | mean <= 50 % | mean=12% p95=24% max=37% n=180 | PASS |
| R2-cronhub-ch14r5-run100-webkit-1 | cronhub-ch14r5-run100-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=50 MiB | NOT MEASURED |
| R1-cronhub-ch14r5-run100-webkit2-1 | cronhub-ch14r5-run100-webkit2-1 CPU | mean <= 50 % | mean=11% p95=22% max=33% n=180 | PASS |
| R2-cronhub-ch14r5-run100-webkit2-1 | cronhub-ch14r5-run100-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=78 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.9 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.027159999999999997 0.027724 1} {cronhub.dispatch succeeded 19 0.6300451999999953 2.616842 2} {cronhub.incidents succeeded 19 0.0936978 0.093876 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 72
- dropped_connections: 5
- enrolled: 100
- offers_claimed: 565
- probes: 94
- probes_accepted: 0
- probes_refused: 94
- replica_failovers: 72
- requests_sent: 33488
- results_accepted: 565
- results_rejected_by_server: 0
- simulated_executions: 565
- results by status: map[failed:46 succeeded:514 unknown:5]
- incidents by kind: map[attempt_failed:15 attempt_unknown:1 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 149 | 0 | 14 | 23 | 25 | 28 | 28 |
| check | burst | 439 | 0 | 14 | 21 | 30 | 36 | 36 |
| check | recovery | 789 | 0 | 13 | 23 | 28 | 47 | 49 |
| claim | normal | 9097 | 0 | 14 | 24 | 34 | 56 | 96 |
| claim | burst | 2389 | 0 | 14 | 30 | 43 | 53 | 63 |
| claim | recovery | 7487 | 53 | 13 | 26 | 48 | 112 | 228 |
| heartbeat | normal | 2311 | 0 | 13 | 22 | 29 | 43 | 46 |
| heartbeat | burst | 635 | 0 | 13 | 20 | 23 | 26 | 27 |
| heartbeat | recovery | 2021 | 19 | 13 | 23 | 34 | 84 | 120 |
| probe | normal | 42 | 0 | 8 | 17 | 27 | 27 | 27 |
| probe | burst | 10 | 0 | 6 | 22 | 22 | 22 | 22 |
| probe | recovery | 36 | 0 | 8 | 17 | 23 | 23 | 23 |
| renew | normal | 4 | 0 | 19 | 22 | 22 | 22 | 22 |
| renew | burst | 16 | 0 | 17 | 25 | 30 | 30 | 30 |
| renew | recovery | 23 | 0 | 17 | 22 | 29 | 29 | 29 |
| result | normal | 102 | 0 | 34 | 51 | 67 | 81 | 81 |
| result | burst | 128 | 0 | 37 | 53 | 61 | 62 | 62 |
| result | recovery | 286 | 0 | 32 | 58 | 71 | 104 | 104 |
| start | normal | 93 | 0 | 30 | 46 | 59 | 63 | 63 |
| start | burst | 130 | 0 | 30 | 43 | 50 | 53 | 53 |
| start | recovery | 292 | 0 | 30 | 54 | 75 | 167 | 167 |
| ui_jobs | normal | 417 | 0 | 9 | 15 | 18 | 28 | 28 |
| ui_jobs | burst | 120 | 0 | 9 | 15 | 18 | 23 | 23 |
| ui_jobs | recovery | 363 | 3 | 9 | 16 | 22 | 29 | 29 |
| ui_overview | normal | 417 | 0 | 7 | 14 | 17 | 22 | 22 |
| ui_overview | burst | 120 | 0 | 8 | 14 | 17 | 17 | 17 |
| ui_overview | recovery | 363 | 3 | 8 | 14 | 19 | 57 | 57 |
| ui_runs | normal | 417 | 0 | 12 | 20 | 25 | 29 | 29 |
| ui_runs | burst | 120 | 0 | 15 | 21 | 26 | 30 | 30 |
| ui_runs | recovery | 363 | 3 | 13 | 22 | 29 | 33 | 33 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x53
- heartbeat / recovery: transport x19
- probe / normal: 404 not_found x21, 422 validation_failed x21
- probe / burst: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x18, 422 validation_failed x18
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r5-run100-db-1 | 180 | 32 | 71 | 136 | 394 | 418 | 304 |
| cronhub-ch14r5-run100-mailpit-1 | 180 | 1 | 9 | 16 | 6 | 6 | 6 |
| cronhub-ch14r5-run100-redis-1 | 180 | 4 | 14 | 16 | 4 | 8 | 4 |
| cronhub-ch14r5-run100-webkit-1 | 180 | 12 | 24 | 37 | 46 | 50 | 43 |
| cronhub-ch14r5-run100-webkit2-1 | 180 | 11 | 22 | 33 | 46 | 78 | 48 |

## Ledger

- executions 192, targets 570, attempts 570, by status map[failed:46 missed:1 skipped_overlap:4 succeeded:514 unknown:5]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.027159999999999997 0.027724 1} {cronhub.dispatch succeeded 19 0.6300451999999953 2.616842 2} {cronhub.incidents succeeded 19 0.0936978 0.093876 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 6.974712 16.11606009999999 19.740422} fanout:{81 3.205809 10.313305 14.056071} steady:{180 2.874562 8.254292949999995 13.4425}]
- last claim after tick per tick (seconds): map[burst:{3 19.219839 19.6883637 19.740422} fanout:{9 9.712079 13.790539399999998 14.056071} steady:{180 2.874562 8.254292949999995 13.4425}]
- unknown after start (seconds): {N:5 P50:150.045011 P95:150.0581268 Max:150.061066}
- top statements:
  - 1.0 ms mean, 27 ms max, 26865 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 15 ms max, 29730 calls: `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id,name FROM g UNION ALL SELECT scope_id AS id,scope`
  - 0.2 ms mean, 6 ms max, 26955 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.2 ms mean, 6 ms max, 29742 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 4.9 ms mean, 17 ms max, 917 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.2 ms mean, 20 ms max, 19356 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 6 ms max, 26910 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 6 ms max, 26865 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`

## Chaos events

- +5m0s restart webkit2: issued 01:10:00, returned 01:10:01 
- +10m0s restart webkit: issued 01:15:00, returned 01:15:01 
