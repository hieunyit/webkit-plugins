# ha: 100 hosts, 2 replica(s), poll 5s

Window 09:06:00 .. 09:16:00 (UTC). loadgen ch14-1, plugin 09183e34b8b0, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

45 passed, 0 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=506 attempts=506 non-final=0 extra-attempts=0 drained=true by-status=map[failed:42 missed:1 skipped_overlap:2 succeeded:460 unknown:1] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=74 refused=74 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=1 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=19 ms p99.9=43 max=46 n=1180 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=20 ms p99.9=37 max=42 n=1106 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=23 ms p99.9=60 max=134 n=9084 errors=71 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=46 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=18 ms p99.9=26 max=26 n=394 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=18 ms p99.9=29 max=29 n=384 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=20 ms p99.9=43 max=81 n=3194 errors=79 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=26 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=29 ms p99.9=29 max=29 n=23 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=28 ms p99.9=39 max=39 n=193 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=35 ms p99.9=79 max=79 n=1124 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=29 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=36 ms p99.9=42 max=42 n=12 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=39 ms p99.9=49 max=49 n=29 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=40 ms p99.9=63 max=63 n=308 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=42 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=11 ms max=17 n=60 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=11 ms max=13 n=60 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=19 ms max=23 n=60 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=22 ms max=29 n=60 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=12 ms max=14 n=60 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=11 ms max=14 n=60 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=24.2s p95=28.6s max=29.0s (claim delay p95=23.2s; tick to execution created p95=11.4s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (454 of 454; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=1 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 3321 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r2-ha-db-1 CPU mean | <= 60 % | mean=34% p95=68% max=120% n=120 rss-max=413 MiB | PASS |
| R1-cronhub-ch14r2-ha-webkit-1 | cronhub-ch14r2-ha-webkit-1 CPU | mean <= 50 % | mean=16% p95=35% max=61% n=102 | PASS |
| R2-cronhub-ch14r2-ha-webkit-1 | cronhub-ch14r2-ha-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=83 MiB | NOT MEASURED |
| R1-cronhub-ch14r2-ha-webkit2-1 | cronhub-ch14r2-ha-webkit2-1 CPU | mean <= 50 % | mean=14% p95=35% max=57% n=102 | PASS |
| R2-cronhub-ch14r2-ha-webkit2-1 | cronhub-ch14r2-ha-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=79 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.7 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.013352399999999999 0.013399 1} {cronhub.dispatch succeeded 16 0.3776895 0.38526 1} {cronhub.incidents succeeded 16 0.13923725 0.147389 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit2 killed at 09:08:00: 13.1 -> 26.4 req/s (x2.01) | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit killed at 09:12:00: 0.0 -> 26.2 req/s (x26213.69) | PASS |

## Client counters

- cycle_backoffs: 150
- dropped_connections: 1
- enrolled: 100
- offers_claimed: 503
- probes: 74
- probes_accepted: 0
- probes_refused: 74
- replica_failovers: 150
- requests_sent: 26224
- results_accepted: 503
- results_rejected_by_server: 0
- simulated_executions: 503
- results by status: map[failed:42 succeeded:460 unknown:1]
- incidents by kind: map[attempt_failed:12 attempt_unknown:1 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 13 | 0 | 14 | 16 | 17 | 17 | 17 |
| check | burst | 168 | 0 | 15 | 19 | 24 | 29 | 29 |
| check | recovery | 783 | 0 | 15 | 20 | 23 | 33 | 36 |
| claim | normal | 1180 | 0 | 15 | 19 | 29 | 43 | 46 |
| claim | burst | 1106 | 0 | 15 | 20 | 27 | 37 | 42 |
| claim | recovery | 9084 | 71 | 15 | 23 | 37 | 60 | 134 |
| heartbeat | normal | 394 | 0 | 15 | 18 | 21 | 26 | 26 |
| heartbeat | burst | 384 | 0 | 15 | 18 | 20 | 29 | 29 |
| heartbeat | recovery | 3194 | 79 | 15 | 20 | 26 | 43 | 81 |
| probe | normal | 6 | 0 | 5 | 15 | 15 | 15 | 15 |
| probe | burst | 6 | 0 | 6 | 16 | 16 | 16 | 16 |
| probe | recovery | 48 | 0 | 8 | 16 | 19 | 19 | 19 |
| renew | burst | 5 | 0 | 22 | 23 | 23 | 23 | 23 |
| renew | recovery | 24 | 0 | 20 | 25 | 27 | 27 | 27 |
| result | normal | 12 | 0 | 31 | 36 | 42 | 42 | 42 |
| result | burst | 29 | 0 | 29 | 39 | 49 | 49 | 49 |
| result | recovery | 308 | 0 | 29 | 40 | 53 | 63 | 63 |
| start | normal | 10 | 0 | 27 | 29 | 29 | 29 | 29 |
| start | burst | 20 | 0 | 22 | 28 | 39 | 39 | 39 |
| start | recovery | 317 | 0 | 24 | 35 | 44 | 79 | 79 |
| ui_jobs | normal | 60 | 0 | 8 | 11 | 15 | 17 | 17 |
| ui_jobs | burst | 60 | 0 | 9 | 11 | 12 | 13 | 13 |
| ui_jobs | recovery | 480 | 93 | 9 | 15 | 20 | 65 | 65 |
| ui_overview | normal | 60 | 0 | 8 | 12 | 13 | 14 | 14 |
| ui_overview | burst | 60 | 0 | 8 | 11 | 13 | 14 | 14 |
| ui_overview | recovery | 480 | 93 | 7 | 12 | 17 | 28 | 28 |
| ui_runs | normal | 60 | 0 | 15 | 19 | 21 | 23 | 23 |
| ui_runs | burst | 60 | 0 | 14 | 22 | 25 | 29 | 29 |
| ui_runs | recovery | 480 | 93 | 11 | 16 | 19 | 25 | 25 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x71
- heartbeat / recovery: transport x79
- probe / normal: 404 not_found x3, 422 validation_failed x3
- probe / burst: 404 not_found x3, 422 validation_failed x3
- probe / recovery: 404 not_found x24, 422 validation_failed x24
- ui_jobs / recovery: transport x93
- ui_overview / recovery: transport x93
- ui_runs / recovery: transport x93

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r2-ha-db-1 | 120 | 34 | 68 | 120 | 401 | 413 | 264 |
| cronhub-ch14r2-ha-mailpit-1 | 120 | 1 | 13 | 15 | 6 | 6 | 6 |
| cronhub-ch14r2-ha-redis-1 | 120 | 4 | 14 | 16 | 4 | 8 | 4 |
| cronhub-ch14r2-ha-webkit-1 | 102 | 16 | 35 | 61 | 47 | 83 | 40 |
| cronhub-ch14r2-ha-webkit2-1 | 102 | 14 | 35 | 57 | 45 | 79 | 48 |

## Ledger

- executions 146, targets 506, attempts 506, by status map[failed:42 missed:1 skipped_overlap:2 succeeded:460 unknown:1]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.013352399999999999 0.013399 1} {cronhub.dispatch succeeded 16 0.3776895 0.38526 1} {cronhub.incidents succeeded 16 0.13923725 0.147389 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 13.09884 23.210981899999993 29.032621} fanout:{63 13.060324 19.7984779 23.892872} steady:{136 11.9084455 15.7672895 16.2966}]
- last claim after tick per tick (seconds): map[burst:{3 24.246887 28.554047599999997 29.032621} fanout:{7 18.643476 23.5265624 23.892872} steady:{136 11.9084455 15.7672895 16.2966}]
- unknown after start (seconds): {N:1 P50:150.037969 P95:150.037969 Max:150.037969}
- top statements:
  - 1.1 ms mean, 82 ms max, 18844 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 11 ms max, 39583 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.2 ms mean, 4 ms max, 39591 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.3 ms mean, 10 ms max, 12661 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 2 ms max, 18911 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.2 ms mean, 2 ms max, 18877 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 4.7 ms mean, 15 ms max, 579 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.1 ms mean, 3 ms max, 18843 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`

## Chaos events

- +2m0s kill webkit2: issued 09:08:00, returned 09:08:00 
- +3m30s start webkit2: issued 09:09:30, returned 09:09:33 
- +6m0s kill webkit: issued 09:12:00, returned 09:12:00 
- +7m30s start webkit: issued 09:13:30, returned 09:13:32 
