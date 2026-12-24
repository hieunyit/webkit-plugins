# run1000: 1000 hosts, 2 replica(s), poll 15s

Window 08:19:00 .. 08:34:00 (UTC). loadgen ch14-1, plugin 09183e34b8b0, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

45 passed, 0 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=5700 attempts=5700 non-final=0 extra-attempts=0 drained=true by-status=map[failed:462 missed:35 skipped_overlap:54 succeeded:5116 unknown:33] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=26 refused=26 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=33 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=23 ms p99.9=48 max=97 n=27385 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=45 ms p99.9=148 max=171 n=7289 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=38 ms p99.9=187 max=256 n=22569 errors=0 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=97 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=20 ms p99.9=39 max=98 n=27523 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=27 ms p99.9=123 max=148 n=7669 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=27 ms p99.9=181 max=236 n=23515 errors=157 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=98 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=37 ms p99.9=56 max=58 n=2592 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=85 ms p99.9=162 max=175 n=5226 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=86 ms p99.9=222 max=246 n=11218 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=58 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=39 ms p99.9=64 max=69 n=1033 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=89 ms p99.9=166 max=168 n=1270 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=81 ms p99.9=209 max=222 n=2817 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=69 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=21 ms max=35 n=416 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=22 ms max=36 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=15 ms max=24 n=416 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=15 ms max=22 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=15 ms max=24 n=416 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=13 ms max=20 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=24 p50=43.9s p95=53.1s max=56.2s (claim delay p95=32.5s; tick to execution created p95=9.5s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 99.98 % (5114 of 5115; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=33 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 79987 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r2-run1000-db-1 CPU mean | <= 200 % | mean=136% p95=293% max=418% n=180 rss-max=508 MiB | PASS |
| R1-cronhub-ch14r2-run1000-webkit-1 | cronhub-ch14r2-run1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=51% p95=89% max=112% n=180 | PASS |
| R2-cronhub-ch14r2-run1000-webkit-1 | cronhub-ch14r2-run1000-webkit-1 RSS | <= 1024 MiB | max=84 MiB | PASS |
| R1-cronhub-ch14r2-run1000-webkit2-1 | cronhub-ch14r2-run1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=57% p95=95% max=125% n=180 | PASS |
| R2-cronhub-ch14r2-run1000-webkit2-1 | cronhub-ch14r2-run1000-webkit2-1 RSS | <= 1024 MiB | max=80 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.6 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.024259899999999994 0.025573 1} {cronhub.dispatch succeeded 20 2.229126 2.278222 1} {cronhub.incidents succeeded 20 0.13888895 0.140788 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 158
- dropped_connections: 33
- enrolled: 1000
- offers_claimed: 5611
- probes: 26
- probes_accepted: 0
- probes_refused: 26
- replica_failovers: 157
- requests_sent: 180793
- results_accepted: 5611
- results_rejected_by_server: 0
- simulated_executions: 5611
- results by status: map[failed:462 succeeded:5116 unknown:33]
- incidents by kind: map[attempt_failed:154 attempt_unknown:9 tick_missed:5]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1556 | 0 | 14 | 21 | 27 | 38 | 41 |
| check | burst | 3809 | 0 | 14 | 31 | 84 | 136 | 150 |
| check | recovery | 8120 | 0 | 14 | 35 | 107 | 211 | 237 |
| claim | normal | 27385 | 0 | 13 | 23 | 33 | 48 | 97 |
| claim | burst | 7289 | 0 | 14 | 45 | 95 | 148 | 171 |
| claim | recovery | 22569 | 0 | 14 | 38 | 82 | 187 | 256 |
| heartbeat | normal | 27523 | 0 | 13 | 20 | 26 | 39 | 98 |
| heartbeat | burst | 7669 | 0 | 13 | 27 | 72 | 123 | 148 |
| heartbeat | recovery | 23515 | 157 | 14 | 27 | 66 | 181 | 236 |
| probe | normal | 4 | 0 | 7 | 12 | 12 | 12 | 12 |
| probe | recovery | 14 | 0 | 7 | 16 | 24 | 24 | 24 |
| renew | normal | 47 | 0 | 17 | 22 | 24 | 24 | 24 |
| renew | burst | 130 | 0 | 16 | 22 | 29 | 31 | 31 |
| renew | recovery | 261 | 0 | 18 | 27 | 32 | 34 | 34 |
| result | normal | 1033 | 0 | 26 | 39 | 51 | 64 | 69 |
| result | burst | 1270 | 0 | 27 | 89 | 138 | 166 | 168 |
| result | recovery | 2817 | 0 | 28 | 81 | 144 | 209 | 222 |
| start | normal | 989 | 0 | 23 | 37 | 46 | 56 | 58 |
| start | burst | 1287 | 0 | 27 | 85 | 130 | 162 | 175 |
| start | recovery | 2837 | 0 | 27 | 86 | 174 | 222 | 246 |
| ui_jobs | normal | 416 | 0 | 14 | 21 | 25 | 35 | 35 |
| ui_jobs | burst | 120 | 0 | 14 | 22 | 29 | 36 | 36 |
| ui_jobs | recovery | 364 | 2 | 14 | 23 | 27 | 38 | 38 |
| ui_overview | normal | 416 | 0 | 9 | 15 | 18 | 24 | 24 |
| ui_overview | burst | 120 | 0 | 8 | 13 | 17 | 20 | 20 |
| ui_overview | recovery | 364 | 2 | 10 | 17 | 23 | 42 | 42 |
| ui_runs | normal | 416 | 0 | 9 | 15 | 17 | 24 | 24 |
| ui_runs | burst | 120 | 0 | 9 | 15 | 19 | 22 | 22 |
| ui_runs | recovery | 364 | 2 | 10 | 15 | 20 | 25 | 25 |

## Non-2xx responses by operation, class and code

- heartbeat / recovery: transport x157
- probe / normal: 404 not_found x2, 422 validation_failed x2
- probe / recovery: 404 not_found x7, 422 validation_failed x7
- ui_jobs / recovery: transport x2
- ui_overview / recovery: transport x2
- ui_runs / recovery: transport x2

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r2-run1000-db-1 | 180 | 136 | 293 | 418 | 465 | 508 | 374 |
| cronhub-ch14r2-run1000-mailpit-1 | 180 | 1 | 10 | 13 | 6 | 9 | 6 |
| cronhub-ch14r2-run1000-redis-1 | 180 | 4 | 13 | 16 | 4 | 8 | 4 |
| cronhub-ch14r2-run1000-webkit-1 | 180 | 51 | 89 | 112 | 78 | 84 | 76 |
| cronhub-ch14r2-run1000-webkit2-1 | 180 | 57 | 95 | 125 | 74 | 80 | 78 |

## Ledger

- executions 1833, targets 5700, attempts 5700, by status map[failed:462 missed:35 skipped_overlap:54 succeeded:5116 unknown:33]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.024259899999999994 0.025573 1} {cronhub.dispatch succeeded 20 2.229126 2.278222 1} {cronhub.incidents succeeded 20 0.13888895 0.140788 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{2549 13.866236 32.48424559999999 56.21039} fanout:{765 17.111964 37.02807259999999 57.082561} steady:{1800 15.446356 32.896128399999995 53.553859}]
- last claim after tick per tick (seconds): map[burst:{24 43.925607 53.1130186 56.21039} fanout:{9 47.697618 54.5967218 57.082561} steady:{1800 15.446356 32.896128399999995 53.553859}]
- unknown after start (seconds): {N:33 P50:150.030419 P95:150.0396512 Max:150.045806}
- top statements:
  - 1.0 ms mean, 27 ms max, 150340 calls: `SELECT core_api.machine_require($1)`
  - 0.2 ms mean, 9 ms max, 303866 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.1 ms mean, 7 ms max, 303889 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.4 ms mean, 32 ms max, 62438 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 8 ms max, 150360 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 1.6 ms mean, 13 ms max, 15456 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 4 ms max, 150339 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.1 ms mean, 13 ms max, 150339 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 08:24:00, returned 08:24:01 
- +10m0s restart webkit: issued 08:29:00, returned 08:29:01 
