# run100: 100 hosts, 2 replica(s), poll 5s

Window 13:19:00 .. 13:34:00 (UTC). loadgen ch14-2, plugin fe84b4fb6b8b, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

42 passed, 1 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=674 attempts=674 non-final=0 extra-attempts=0 drained=true by-status=map[failed:55 missed:2 skipped_overlap:9 succeeded:603 unknown:5] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=112 refused=112 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=5 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=23 ms p99.9=42 max=49 n=9066 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=29 ms p99.9=53 max=61 n=2423 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=29 ms p99.9=109 max=144 n=7540 errors=51 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=49 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=22 ms p99.9=36 max=45 n=2307 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=23 ms p99.9=32 max=40 n=666 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=24 ms p99.9=45 max=51 n=2029 errors=16 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=45 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=37 ms p99.9=41 max=41 n=309 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=48 ms p99.9=64 max=64 n=523 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=49 ms p99.9=93 max=112 n=1067 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=41 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=43 ms p99.9=50 max=50 n=104 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=47 ms p99.9=51 max=51 n=126 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=50 ms p99.9=75 max=75 n=280 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=50 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=13 ms max=23 n=416 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=14 ms max=19 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=21 ms max=30 n=416 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=30 ms max=39 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=12 ms max=22 n=416 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=12 ms max=15 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=4 p50=24.1s p95=31.7s max=32.5s (claim delay p95=21.4s; tick to execution created p95=10.2s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (605 of 605; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=5 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 15524 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r3-run100-db-1 CPU mean | <= 60 % | mean=37% p95=67% max=147% n=180 rss-max=438 MiB | PASS |
| R1-cronhub-ch14r3-run100-webkit-1 | cronhub-ch14r3-run100-webkit-1 CPU | mean <= 50 % | mean=16% p95=27% max=40% n=180 | PASS |
| R2-cronhub-ch14r3-run100-webkit-1 | cronhub-ch14r3-run100-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=49 MiB | NOT MEASURED |
| R1-cronhub-ch14r3-run100-webkit2-1 | cronhub-ch14r3-run100-webkit2-1 CPU | mean <= 50 % | mean=15% p95=28% max=95% n=180 | PASS |
| R2-cronhub-ch14r3-run100-webkit2-1 | cronhub-ch14r3-run100-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=83 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=5.8 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.04421909999999999 0.046581 1} {cronhub.dispatch succeeded 20 0.38623985 0.390759 1} {cronhub.incidents succeeded 20 0.0960574 0.100378 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 67
- dropped_connections: 5
- enrolled: 100
- offers_claimed: 663
- probes: 112
- probes_accepted: 0
- probes_refused: 112
- replica_failovers: 67
- requests_sent: 34522
- results_accepted: 663
- results_rejected_by_server: 0
- simulated_executions: 663
- results by status: map[failed:55 succeeded:603 unknown:5]
- incidents by kind: map[attempt_failed:16 attempt_unknown:1 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 202 | 0 | 15 | 24 | 31 | 39 | 39 |
| check | burst | 384 | 0 | 17 | 26 | 31 | 39 | 39 |
| check | recovery | 761 | 0 | 16 | 26 | 34 | 93 | 112 |
| claim | normal | 9066 | 0 | 15 | 23 | 32 | 42 | 49 |
| claim | burst | 2423 | 0 | 16 | 29 | 41 | 53 | 61 |
| claim | recovery | 7540 | 51 | 16 | 29 | 45 | 109 | 144 |
| heartbeat | normal | 2307 | 0 | 15 | 22 | 28 | 36 | 45 |
| heartbeat | burst | 666 | 0 | 16 | 23 | 29 | 32 | 40 |
| heartbeat | recovery | 2029 | 16 | 15 | 24 | 32 | 45 | 51 |
| probe | normal | 36 | 0 | 9 | 16 | 33 | 33 | 33 |
| probe | burst | 12 | 0 | 10 | 15 | 28 | 28 | 28 |
| probe | recovery | 40 | 0 | 9 | 20 | 25 | 25 | 25 |
| renew | normal | 7 | 0 | 19 | 26 | 26 | 26 | 26 |
| renew | burst | 12 | 0 | 20 | 25 | 32 | 32 | 32 |
| renew | recovery | 24 | 0 | 20 | 29 | 30 | 30 | 30 |
| result | normal | 104 | 0 | 31 | 43 | 47 | 50 | 50 |
| result | burst | 126 | 0 | 32 | 47 | 50 | 51 | 51 |
| result | recovery | 280 | 0 | 33 | 50 | 58 | 75 | 75 |
| start | normal | 100 | 0 | 26 | 37 | 38 | 41 | 41 |
| start | burst | 127 | 0 | 29 | 48 | 53 | 64 | 64 |
| start | recovery | 282 | 0 | 29 | 49 | 59 | 67 | 67 |
| ui_jobs | normal | 416 | 0 | 8 | 13 | 18 | 23 | 23 |
| ui_jobs | burst | 120 | 0 | 9 | 14 | 16 | 19 | 19 |
| ui_jobs | recovery | 364 | 3 | 9 | 15 | 23 | 27 | 27 |
| ui_overview | normal | 416 | 0 | 7 | 12 | 17 | 22 | 22 |
| ui_overview | burst | 120 | 0 | 8 | 12 | 14 | 15 | 15 |
| ui_overview | recovery | 364 | 3 | 8 | 14 | 21 | 24 | 24 |
| ui_runs | normal | 416 | 0 | 12 | 21 | 26 | 30 | 30 |
| ui_runs | burst | 120 | 0 | 16 | 30 | 36 | 39 | 39 |
| ui_runs | recovery | 364 | 3 | 12 | 19 | 22 | 36 | 36 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x51
- heartbeat / recovery: transport x16
- probe / normal: 404 not_found x18, 422 validation_failed x18
- probe / burst: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x20, 422 validation_failed x20
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r3-run100-db-1 | 180 | 37 | 67 | 147 | 410 | 438 | 319 |
| cronhub-ch14r3-run100-mailpit-1 | 180 | 1 | 13 | 21 | 6 | 10 | 6 |
| cronhub-ch14r3-run100-redis-1 | 180 | 5 | 14 | 18 | 4 | 8 | 4 |
| cronhub-ch14r3-run100-webkit-1 | 180 | 16 | 27 | 40 | 46 | 49 | 43 |
| cronhub-ch14r3-run100-webkit2-1 | 180 | 15 | 28 | 95 | 43 | 83 | 48 |

## Ledger

- executions 197, targets 674, attempts 674, by status map[failed:55 missed:2 skipped_overlap:9 succeeded:603 unknown:5]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.04421909999999999 0.046581 1} {cronhub.dispatch succeeded 20 0.38623985 0.390759 1} {cronhub.incidents succeeded 20 0.0960574 0.100378 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{340 12.044608499999999 21.443654400000007 32.521011} fanout:{81 11.02382 14.912724 18.829001} steady:{184 10.357054 14.41825765 20.034373}]
- last claim after tick per tick (seconds): map[burst:{4 24.098194 31.65827865 32.521011} fanout:{9 13.601644 18.2024586 18.829001} steady:{184 10.357054 14.41825765 20.034373}]
- unknown after start (seconds): {N:5 P50:150.044544 P95:150.0470606 Max:150.047237}
- top statements:
  - 1.1 ms mean, 18 ms max, 26939 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 11 ms max, 56833 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.2 ms mean, 5 ms max, 56844 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 7 ms max, 27029 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 5.8 ms mean, 31 ms max, 917 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.3 ms mean, 22 ms max, 19430 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 4 ms max, 26984 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 2.0 ms mean, 20 ms max, 1540 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`

## Chaos events

- +5m0s restart webkit2: issued 13:24:00, returned 13:24:01 
- +10m0s restart webkit: issued 13:29:00, returned 13:29:01 
