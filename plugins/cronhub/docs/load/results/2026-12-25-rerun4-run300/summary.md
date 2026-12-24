# run300: 300 hosts, 2 replica(s), poll 5s

Window 21:08:00 .. 21:18:00 (UTC). loadgen ch14-2, plugin 9d71e23d9a38+dirty, Webkit 3433d0d2cffce9cf8a6bcb7a66a236db3d235179.

41 passed, 2 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1470 attempts=1470 non-final=0 extra-attempts=0 drained=true by-status=map[failed:66 missed:720 skipped_overlap:2 succeeded:676 unknown:6] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=28 refused=28 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=6 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=20 ms p99.9=44 max=59 n=7878 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=22 ms p99.9=64 max=87 n=7947 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=22 ms p99.9=133 max=281 n=23518 errors=219 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=59 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=18 ms p99.9=29 max=38 n=1940 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=21 ms p99.9=542 max=631 n=1993 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=21 ms p99.9=300 max=510 n=6012 errors=39 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=38 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=38 ms p99.9=41 max=41 n=249 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=53 ms p99.9=54 max=54 n=39 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=79 ms p99.9=334 max=334 n=590 errors=1 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=41 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=45 ms p99.9=53 max=53 n=90 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=42 ms p99.9=48 max=48 n=30 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=60 ms p99.9=91 max=91 n=239 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=53 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=18 ms max=22 n=120 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=21 ms max=32 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=16 ms max=20 n=120 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=17 ms max=24 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=15 ms max=18 n=120 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=16 ms max=18 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=15.7s p95=18.6s max=19.0s (claim delay p95=13.6s; tick to execution created p95=62.4s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 52.25 % (685 of 1311; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=6 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 20166 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r4-run300-db-1 CPU mean | <= 60 % | mean=73% p95=123% max=181% n=120 rss-max=475 MiB | FAIL |
| R1-cronhub-ch14r4-run300-webkit-1 | cronhub-ch14r4-run300-webkit-1 CPU | mean <= 50 % | mean=36% p95=61% max=92% n=120 | PASS |
| R2-cronhub-ch14r4-run300-webkit-1 | cronhub-ch14r4-run300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=64 MiB | NOT MEASURED |
| R1-cronhub-ch14r4-run300-webkit2-1 | cronhub-ch14r4-run300-webkit2-1 CPU | mean <= 50 % | mean=32% p95=55% max=80% n=120 | PASS |
| R2-cronhub-ch14r4-run300-webkit2-1 | cronhub-ch14r4-run300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=61 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.1 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0191489 0.019323 1} {cronhub.dispatch queued 1 0 0 0} {cronhub.dispatch succeeded 13 2.028812199999998 2.766268 1} {cronhub.incidents queued 1 0 0 0} {cronhub.incidents succeeded 13 0.13624179999999994 0.161449 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 259
- dropped_connections: 6
- enrolled: 300
- offers_claimed: 749
- probes: 28
- probes_accepted: 0
- probes_refused: 28
- replica_failovers: 259
- requests_sent: 72466
- results_accepted: 748
- results_rejected_by_server: 1
- simulated_executions: 748
- results by status: map[failed:66 succeeded:676 unknown:6]
- incidents by kind: map[attempt_failed:22 attempt_unknown:3 tick_missed:9]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 154 | 0 | 14 | 19 | 26 | 30 | 30 |
| check | burst | 9 | 0 | 13 | 16 | 16 | 16 | 16 |
| check | recovery | 342 | 0 | 14 | 23 | 34 | 70 | 70 |
| claim | normal | 7878 | 0 | 14 | 20 | 31 | 44 | 59 |
| claim | burst | 7947 | 0 | 14 | 22 | 31 | 64 | 87 |
| claim | recovery | 23518 | 219 | 14 | 22 | 46 | 133 | 281 |
| heartbeat | normal | 1940 | 0 | 13 | 18 | 22 | 29 | 38 |
| heartbeat | burst | 1993 | 0 | 13 | 21 | 32 | 542 | 631 |
| heartbeat | recovery | 6012 | 39 | 13 | 21 | 56 | 300 | 510 |
| probe | normal | 6 | 0 | 7 | 16 | 16 | 16 | 16 |
| probe | burst | 2 | 0 | 5 | 16 | 16 | 16 | 16 |
| probe | recovery | 12 | 0 | 8 | 12 | 14 | 14 | 14 |
| renew | normal | 5 | 0 | 27 | 37 | 37 | 37 | 37 |
| renew | recovery | 9 | 0 | 22 | 29 | 29 | 29 | 29 |
| result | normal | 90 | 0 | 34 | 45 | 51 | 53 | 53 |
| result | burst | 30 | 0 | 32 | 42 | 48 | 48 | 48 |
| result | recovery | 239 | 0 | 36 | 60 | 82 | 91 | 91 |
| start | normal | 90 | 0 | 30 | 38 | 39 | 41 | 41 |
| start | burst | 30 | 0 | 33 | 53 | 54 | 54 | 54 |
| start | recovery | 239 | 1 | 33 | 79 | 109 | 334 | 334 |
| ui_jobs | normal | 120 | 0 | 13 | 18 | 21 | 22 | 22 |
| ui_jobs | burst | 120 | 0 | 13 | 21 | 31 | 32 | 32 |
| ui_jobs | recovery | 360 | 3 | 13 | 20 | 24 | 27 | 27 |
| ui_overview | normal | 120 | 0 | 9 | 15 | 17 | 18 | 18 |
| ui_overview | burst | 120 | 0 | 9 | 16 | 17 | 18 | 18 |
| ui_overview | recovery | 360 | 3 | 9 | 15 | 21 | 30 | 30 |
| ui_runs | normal | 120 | 0 | 11 | 16 | 19 | 20 | 20 |
| ui_runs | burst | 120 | 0 | 11 | 17 | 21 | 24 | 24 |
| ui_runs | recovery | 360 | 3 | 11 | 18 | 23 | 34 | 34 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x219
- heartbeat / recovery: transport x39
- probe / normal: 404 not_found x3, 422 validation_failed x3
- probe / burst: 404 not_found x1, 422 validation_failed x1
- probe / recovery: 404 not_found x6, 422 validation_failed x6
- result / recovery: 409 invalid_state_transition x1
- start / recovery: transport x1
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r4-run300-db-1 | 120 | 73 | 123 | 181 | 456 | 475 | 309 |
| cronhub-ch14r4-run300-mailpit-1 | 120 | 2 | 16 | 25 | 6 | 7 | 6 |
| cronhub-ch14r4-run300-redis-1 | 120 | 5 | 16 | 17 | 4 | 8 | 8 |
| cronhub-ch14r4-run300-webkit-1 | 120 | 36 | 61 | 92 | 56 | 64 | 47 |
| cronhub-ch14r4-run300-webkit2-1 | 120 | 32 | 55 | 80 | 54 | 61 | 61 |

## Ledger

- executions 405, targets 1470, attempts 1470, by status map[failed:66 missed:720 skipped_overlap:2 succeeded:676 unknown:6]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0191489 0.019323 1} {cronhub.dispatch queued 1 0 0 0} {cronhub.dispatch succeeded 13 2.028812199999998 2.766268 1} {cronhub.incidents queued 1 0 0 0} {cronhub.incidents succeeded 13 0.13624179999999994 0.161449 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 4.66131 13.619251899999997 18.950943} fanout:{130 3.5603245 10.264833399999999 14.839945} steady:{300 3.4654030000000002 8.80057915 11.907829}]
- last claim after tick per tick (seconds): map[burst:{3 15.665751 18.6224238 18.950943} fanout:{5 10.678638 14.5148902 14.839945} steady:{300 3.4654030000000002 8.80057915 11.907829}]
- unknown after start (seconds): {N:6 P50:150.0389515 P95:150.0494735 Max:150.051661}
- top statements:
  - 1.1 ms mean, 19 ms max, 51932 calls: `SELECT core_api.machine_require($1)`
  - 0.4 ms mean, 11 ms max, 53875 calls: `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id,name FROM g UNION ALL SELECT scope_id AS id,scope`
  - 0.2 ms mean, 11 ms max, 51953 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.3 ms mean, 48 ms max, 40472 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 7 ms max, 53885 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.6 ms mean, 613 ms max, 10225 calls: `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1`
  - 0.1 ms mean, 6 ms max, 51932 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.1 ms mean, 8 ms max, 51943 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`

## Chaos events

- +4m0s restart webkit2: issued 21:12:00, returned 21:12:01 
- +7m0s restart webkit: issued 21:15:00, returned 21:15:01 
