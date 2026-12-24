# run100: 100 hosts, 2 replica(s), poll 5s

Window 21:26:00 .. 21:41:00 (UTC). loadgen ch14-2, plugin 9d71e23d9a38+dirty, Webkit 3433d0d2cffce9cf8a6bcb7a66a236db3d235179.

43 passed, 0 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=670 attempts=670 non-final=0 extra-attempts=0 drained=true by-status=map[failed:68 missed:1 skipped_overlap:6 succeeded:591 unknown:4] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=106 refused=105 accepted=0 inconclusive(5xx, timeout)=1 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=4 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=19 ms p99.9=47 max=58 n=6474 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=32 ms p99.9=57 max=67 n=4742 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=19 ms p99.9=98 max=134 n=7823 errors=57 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=58 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=18 ms p99.9=27 max=32 n=1640 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=17 ms p99.9=28 max=28 n=1345 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=18 ms p99.9=50 max=87 n=2013 errors=16 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=32 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=42 ms p99.9=46 max=46 n=185 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=41 ms p99.9=57 max=57 n=1370 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=48 ms p99.9=67 max=67 n=356 errors=11 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=46 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=54 ms p99.9=67 max=67 n=72 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=46 ms p99.9=62 max=62 n=347 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=66 ms p99.9=91 max=91 n=107 errors=2 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=67 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=13 ms max=22 n=296 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=13 ms max=19 n=240 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=19 ms max=28 n=296 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=21 ms max=24 n=240 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=12 ms max=17 n=296 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=12 ms max=20 n=240 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=4 p50=17.0s p95=19.9s max=20.3s (claim delay p95=13.9s; tick to execution created p95=0.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (601 of 601; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=4 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 16175 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r4-run100-db-1 CPU mean | <= 60 % | mean=39% p95=85% max=165% n=180 rss-max=428 MiB | PASS |
| R1-cronhub-ch14r4-run100-webkit-1 | cronhub-ch14r4-run100-webkit-1 CPU | mean <= 50 % | mean=17% p95=28% max=41% n=180 | PASS |
| R2-cronhub-ch14r4-run100-webkit-1 | cronhub-ch14r4-run100-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=80 MiB | NOT MEASURED |
| R1-cronhub-ch14r4-run100-webkit2-1 | cronhub-ch14r4-run100-webkit2-1 CPU | mean <= 50 % | mean=14% p95=26% max=33% n=180 | PASS |
| R2-cronhub-ch14r4-run100-webkit2-1 | cronhub-ch14r4-run100-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=83 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=5.4 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.033284549999999996 0.035271 1} {cronhub.dispatch succeeded 20 0.4765316000000015 2.435557 2} {cronhub.incidents succeeded 20 0.09287805000000002 0.108459 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 75
- dropped_connections: 4
- enrolled: 100
- offers_claimed: 663
- probes: 106
- probes_accepted: 0
- probes_refused: 105
- replica_failovers: 87
- requests_sent: 37122
- results_accepted: 663
- results_rejected_by_server: 0
- simulated_executions: 663
- results by status: map[failed:68 succeeded:591 unknown:4]
- incidents by kind: map[attempt_failed:13 attempt_unknown:1 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 120 | 0 | 14 | 19 | 21 | 24 | 24 |
| check | burst | 977 | 0 | 14 | 18 | 23 | 28 | 30 |
| check | recovery | 249 | 11 | 13 | 21 | 30 | 32 | 32 |
| claim | normal | 6474 | 0 | 14 | 19 | 31 | 47 | 58 |
| claim | burst | 4742 | 0 | 14 | 32 | 42 | 57 | 67 |
| claim | recovery | 7823 | 57 | 13 | 19 | 37 | 98 | 134 |
| heartbeat | normal | 1640 | 0 | 13 | 18 | 24 | 27 | 32 |
| heartbeat | burst | 1345 | 0 | 13 | 17 | 21 | 28 | 28 |
| heartbeat | recovery | 2013 | 16 | 13 | 18 | 24 | 50 | 87 |
| probe | normal | 30 | 0 | 7 | 17 | 19 | 19 | 19 |
| probe | burst | 24 | 0 | 8 | 16 | 20 | 20 | 20 |
| probe | recovery | 36 | 1 | 8 | 13 | 24 | 24 | 24 |
| renew | normal | 4 | 0 | 19 | 20 | 20 | 20 | 20 |
| renew | burst | 30 | 0 | 18 | 23 | 24 | 24 | 24 |
| renew | recovery | 8 | 0 | 22 | 25 | 25 | 25 | 25 |
| result | normal | 72 | 0 | 35 | 54 | 59 | 67 | 67 |
| result | burst | 347 | 0 | 33 | 46 | 56 | 62 | 62 |
| result | recovery | 107 | 2 | 34 | 66 | 85 | 91 | 91 |
| start | normal | 61 | 0 | 29 | 42 | 46 | 46 | 46 |
| start | burst | 363 | 0 | 29 | 41 | 45 | 57 | 57 |
| start | recovery | 99 | 0 | 31 | 48 | 65 | 67 | 67 |
| ui_jobs | normal | 296 | 0 | 9 | 13 | 16 | 22 | 22 |
| ui_jobs | burst | 240 | 0 | 9 | 13 | 16 | 19 | 19 |
| ui_jobs | recovery | 364 | 3 | 9 | 14 | 17 | 35 | 35 |
| ui_overview | normal | 296 | 0 | 7 | 12 | 14 | 17 | 17 |
| ui_overview | burst | 240 | 0 | 7 | 12 | 15 | 20 | 20 |
| ui_overview | recovery | 364 | 3 | 7 | 13 | 17 | 23 | 23 |
| ui_runs | normal | 296 | 0 | 13 | 19 | 23 | 28 | 28 |
| ui_runs | burst | 240 | 0 | 13 | 21 | 23 | 24 | 24 |
| ui_runs | recovery | 364 | 3 | 12 | 19 | 23 | 26 | 26 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x11
- claim / recovery: transport x57
- heartbeat / recovery: transport x16
- probe / normal: 404 not_found x15, 422 validation_failed x15
- probe / burst: 404 not_found x12, 422 validation_failed x12
- probe / recovery: 404 not_found x17, 422 validation_failed x18, transport x1
- result / recovery: transport x2
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r4-run100-db-1 | 180 | 39 | 85 | 165 | 403 | 428 | 300 |
| cronhub-ch14r4-run100-mailpit-1 | 180 | 1 | 15 | 17 | 6 | 10 | 10 |
| cronhub-ch14r4-run100-redis-1 | 180 | 5 | 16 | 17 | 7 | 8 | 4 |
| cronhub-ch14r4-run100-webkit-1 | 180 | 17 | 28 | 41 | 46 | 80 | 44 |
| cronhub-ch14r4-run100-webkit2-1 | 180 | 14 | 26 | 33 | 43 | 83 | 46 |

## Ledger

- executions 193, targets 670, attempts 670, by status map[failed:68 missed:1 skipped_overlap:6 succeeded:591 unknown:4]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.033284549999999996 0.035271 1} {cronhub.dispatch succeeded 20 0.4765316000000015 2.435557 2} {cronhub.incidents succeeded 20 0.09287805000000002 0.108459 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{340 4.6286735 13.945698400000001 20.286199} fanout:{81 3.022391 8.337173 9.238603} steady:{180 3.2513765 8.358146349999998 13.75157}]
- last claim after tick per tick (seconds): map[burst:{4 16.967969 19.944868749999998 20.286199} fanout:{9 7.195024 9.047400199999998 9.238603} steady:{180 3.2513765 8.358146349999998 13.75157}]
- unknown after start (seconds): {N:4 P50:150.040668 P95:150.0472541 Max:150.048206}
- top statements:
  - 1.1 ms mean, 21 ms max, 29629 calls: `SELECT core_api.machine_require($1)`
  - 0.4 ms mean, 18 ms max, 32796 calls: `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id,name FROM g UNION ALL SELECT scope_id AS id,scope`
  - 0.2 ms mean, 6 ms max, 29730 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.2 ms mean, 8 ms max, 32807 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 5.4 ms mean, 16 ms max, 1014 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.2 ms mean, 4 ms max, 29679 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.2 ms mean, 15 ms max, 21490 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.1 ms mean, 4 ms max, 29629 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`

## Chaos events

- +5m0s restart webkit2: issued 21:31:00, returned 21:31:01 
- +10m0s restart webkit: issued 21:36:00, returned 21:36:01 
