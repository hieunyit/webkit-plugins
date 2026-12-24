# run100: 100 hosts, 2 replica(s), poll 5s

Window 07:19:00 .. 07:34:00 (UTC). loadgen ch14-1, plugin 09183e34b8b0, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

43 passed, 0 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=570 attempts=570 non-final=0 extra-attempts=0 drained=true by-status=map[failed:40 missed:1 skipped_overlap:3 succeeded:525 unknown:1] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=86 refused=86 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=1 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=21 ms p99.9=42 max=52 n=8226 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=35 ms p99.9=67 max=79 n=2169 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=24 ms p99.9=62 max=183 n=6821 errors=35 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=52 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=20 ms p99.9=29 max=35 n=2762 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=21 ms p99.9=29 max=32 n=784 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=19 ms p99.9=36 max=73 n=2382 errors=3 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=35 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=36 ms p99.9=47 max=47 n=232 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=41 ms p99.9=74 max=74 n=576 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=37 ms p99.9=104 max=104 n=1162 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=47 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=40 ms p99.9=48 max=48 n=102 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=43 ms p99.9=70 max=70 n=128 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=44 ms p99.9=96 max=96 n=287 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=48 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=12 ms max=16 n=418 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=13 ms max=15 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=17 ms max=24 n=418 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=19 ms max=27 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=12 ms max=17 n=418 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=12 ms max=15 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=18.9s p95=23.8s max=24.3s (claim delay p95=17.0s; tick to execution created p95=2.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (516 of 516; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=1 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 14979 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r2-run100-db-1 CPU mean | <= 60 % | mean=33% p95=67% max=142% n=180 rss-max=422 MiB | PASS |
| R1-cronhub-ch14r2-run100-webkit-1 | cronhub-ch14r2-run100-webkit-1 CPU | mean <= 50 % | mean=12% p95=22% max=42% n=180 | PASS |
| R2-cronhub-ch14r2-run100-webkit-1 | cronhub-ch14r2-run100-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=48 MiB | NOT MEASURED |
| R1-cronhub-ch14r2-run100-webkit2-1 | cronhub-ch14r2-run100-webkit2-1 CPU | mean <= 50 % | mean=12% p95=23% max=39% n=180 | PASS |
| R2-cronhub-ch14r2-run100-webkit2-1 | cronhub-ch14r2-run100-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=46 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.4 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0189479 0.01897 1} {cronhub.dispatch succeeded 19 0.35414039999999986 0.420978 1} {cronhub.incidents succeeded 19 0.09500069999999997 0.109677 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 38
- dropped_connections: 1
- enrolled: 100
- offers_claimed: 566
- probes: 86
- probes_accepted: 0
- probes_refused: 86
- replica_failovers: 38
- requests_sent: 32469
- results_accepted: 566
- results_rejected_by_server: 0
- simulated_executions: 566
- results by status: map[failed:40 succeeded:525 unknown:1]
- incidents by kind: map[attempt_failed:15 attempt_unknown:1 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 130 | 0 | 14 | 22 | 29 | 31 | 31 |
| check | burst | 433 | 0 | 16 | 22 | 25 | 31 | 31 |
| check | recovery | 846 | 0 | 14 | 20 | 28 | 35 | 44 |
| claim | normal | 8226 | 0 | 15 | 21 | 30 | 42 | 52 |
| claim | burst | 2169 | 0 | 16 | 35 | 48 | 67 | 79 |
| claim | recovery | 6821 | 35 | 14 | 24 | 35 | 62 | 183 |
| heartbeat | normal | 2762 | 0 | 14 | 20 | 24 | 29 | 35 |
| heartbeat | burst | 784 | 0 | 15 | 21 | 25 | 29 | 32 |
| heartbeat | recovery | 2382 | 3 | 13 | 19 | 24 | 36 | 73 |
| probe | normal | 36 | 0 | 7 | 14 | 18 | 18 | 18 |
| probe | burst | 10 | 0 | 9 | 15 | 15 | 15 | 15 |
| probe | recovery | 36 | 0 | 7 | 14 | 23 | 23 | 23 |
| renew | normal | 3 | 0 | 19 | 22 | 22 | 22 | 22 |
| renew | burst | 13 | 0 | 19 | 23 | 29 | 29 | 29 |
| renew | recovery | 29 | 0 | 18 | 26 | 28 | 28 | 28 |
| result | normal | 102 | 0 | 27 | 40 | 46 | 48 | 48 |
| result | burst | 128 | 0 | 32 | 43 | 56 | 70 | 70 |
| result | recovery | 287 | 0 | 28 | 44 | 54 | 96 | 96 |
| start | normal | 99 | 0 | 24 | 36 | 45 | 47 | 47 |
| start | burst | 130 | 0 | 29 | 41 | 59 | 74 | 74 |
| start | recovery | 287 | 0 | 24 | 37 | 53 | 104 | 104 |
| ui_jobs | normal | 418 | 0 | 8 | 12 | 13 | 16 | 16 |
| ui_jobs | burst | 120 | 0 | 8 | 13 | 15 | 15 | 15 |
| ui_jobs | recovery | 362 | 3 | 8 | 13 | 18 | 67 | 67 |
| ui_overview | normal | 418 | 0 | 7 | 12 | 14 | 17 | 17 |
| ui_overview | burst | 120 | 0 | 7 | 12 | 14 | 15 | 15 |
| ui_overview | recovery | 362 | 3 | 7 | 12 | 15 | 21 | 21 |
| ui_runs | normal | 418 | 0 | 11 | 17 | 20 | 24 | 24 |
| ui_runs | burst | 120 | 0 | 13 | 19 | 22 | 27 | 27 |
| ui_runs | recovery | 362 | 3 | 11 | 16 | 19 | 26 | 26 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x35
- heartbeat / recovery: transport x3
- probe / normal: 404 not_found x18, 422 validation_failed x18
- probe / burst: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x18, 422 validation_failed x18
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r2-run100-db-1 | 180 | 33 | 67 | 142 | 396 | 422 | 299 |
| cronhub-ch14r2-run100-mailpit-1 | 180 | 1 | 12 | 16 | 5 | 6 | 6 |
| cronhub-ch14r2-run100-redis-1 | 180 | 4 | 13 | 16 | 4 | 8 | 4 |
| cronhub-ch14r2-run100-webkit-1 | 180 | 12 | 22 | 42 | 46 | 48 | 43 |
| cronhub-ch14r2-run100-webkit2-1 | 180 | 12 | 23 | 39 | 45 | 46 | 44 |

## Ledger

- executions 192, targets 570, attempts 570, by status map[failed:40 missed:1 skipped_overlap:3 succeeded:525 unknown:1]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0189479 0.01897 1} {cronhub.dispatch succeeded 19 0.35414039999999986 0.420978 1} {cronhub.incidents succeeded 19 0.09500069999999997 0.109677 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 7.137987 16.991173399999997 24.317587} fanout:{81 5.859004 13.908446 19.459479} steady:{180 5.481528 10.774077349999994 14.445771}]
- last claim after tick per tick (seconds): map[burst:{3 18.935598 23.7793881 24.317587} fanout:{9 11.419595 19.057357 19.459479} steady:{180 5.481528 10.774077349999994 14.445771}]
- unknown after start (seconds): {N:1 P50:150.041529 P95:150.041529 Max:150.041529}
- top statements:
  - 1.0 ms mean, 18 ms max, 26119 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 11 ms max, 55181 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.2 ms mean, 8 ms max, 55193 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.3 ms mean, 30 ms max, 17585 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 7 ms max, 26203 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 4.4 ms mean, 17 ms max, 917 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.1 ms mean, 4 ms max, 26161 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 1.9 ms mean, 27 ms max, 1561 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`

## Chaos events

- +5m0s restart webkit2: issued 07:24:00, returned 07:24:01 
- +10m0s restart webkit: issued 07:29:00, returned 07:29:01 
