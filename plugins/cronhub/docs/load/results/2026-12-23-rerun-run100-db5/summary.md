# rerun-run100-db5: 100 hosts, 2 replica(s), poll 5s

Window 19:10:00 .. 19:25:00 (UTC). loadgen ch14-1, plugin a46e6adae1ca, Webkit 76cd01513760eda734601e9965224473f2fd9528.

42 passed, 1 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=570 attempts=570 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:42 missed:2 skipped_overlap:2 succeeded:522 unknown:1] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=96 refused=96 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=1 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=85 ms p99.9=144 max=178 n=8116 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=80 ms p99.9=176 max=180 n=2163 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=91 ms p99.9=202 max=258 n=6735 errors=30 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=178 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=51 ms p99.9=85 max=135 n=2732 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=43 ms p99.9=107 max=109 n=775 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=53 ms p99.9=185 max=195 n=2345 errors=18 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=135 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=65 ms p99.9=91 max=91 n=292 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=93 ms p99.9=163 max=163 n=549 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=106 ms p99.9=205 max=205 n=1123 errors=1 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=91 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=81 ms p99.9=92 max=92 n=110 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=90 ms p99.9=175 max=175 n=128 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=95 ms p99.9=223 max=223 n=287 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=92 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=19 ms max=52 n=418 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=17 ms max=22 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=24 ms max=41 n=418 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=23 ms max=32 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=21 ms max=39 n=418 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=19 ms max=23 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=22.0s p95=25.2s max=25.5s (claim delay p95=17.9s; tick to execution created p95=2.9s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (516 of 516; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=1 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 14865 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r-rerun-run100-db5-db-1 CPU mean | <= 60 % | mean=129% p95=208% max=299% n=180 rss-max=389 MiB | FAIL |
| R1-cronhub-ch14r-rerun-run100-db5-webkit-1 | cronhub-ch14r-rerun-run100-db5-webkit-1 CPU | mean <= 50 % | mean=16% p95=32% max=42% n=180 | PASS |
| R2-cronhub-ch14r-rerun-run100-db5-webkit-1 | cronhub-ch14r-rerun-run100-db5-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=47 MiB | NOT MEASURED |
| R1-cronhub-ch14r-rerun-run100-db5-webkit2-1 | cronhub-ch14r-rerun-run100-db5-webkit2-1 CPU | mean <= 50 % | mean=13% p95=27% max=44% n=180 | PASS |
| R2-cronhub-ch14r-rerun-run100-db5-webkit2-1 | cronhub-ch14r-rerun-run100-db5-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=57 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=33 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.2 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.03921859999999999 0.043496 1} {cronhub.dispatch succeeded 19 0.3849516 0.396954 1} {cronhub.incidents succeeded 19 0.0708323 0.071051 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 50
- dropped_connections: 1
- enrolled: 100
- offers_claimed: 566
- probes: 96
- probes_accepted: 0
- probes_refused: 96
- replica_failovers: 49
- requests_sent: 32492
- results_accepted: 566
- results_rejected_by_server: 0
- simulated_executions: 566
- results by status: map[cancelled:1 failed:42 succeeded:522 unknown:1]
- incidents by kind: map[attempt_failed:14 attempt_unknown:1 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 177 | 0 | 36 | 54 | 75 | 91 | 91 |
| check | burst | 408 | 0 | 34 | 46 | 66 | 133 | 133 |
| check | recovery | 808 | 1 | 36 | 56 | 72 | 91 | 106 |
| claim | normal | 8116 | 0 | 59 | 85 | 104 | 144 | 178 |
| claim | burst | 2163 | 0 | 60 | 80 | 98 | 176 | 180 |
| claim | recovery | 6735 | 30 | 65 | 91 | 110 | 202 | 258 |
| heartbeat | normal | 2732 | 0 | 33 | 51 | 69 | 85 | 135 |
| heartbeat | burst | 775 | 0 | 31 | 43 | 72 | 107 | 109 |
| heartbeat | recovery | 2345 | 18 | 34 | 53 | 85 | 185 | 195 |
| probe | normal | 42 | 0 | 20 | 42 | 46 | 46 | 46 |
| probe | burst | 12 | 0 | 22 | 30 | 48 | 48 | 48 |
| probe | recovery | 36 | 0 | 18 | 40 | 51 | 51 | 51 |
| renew | normal | 5 | 0 | 39 | 48 | 48 | 48 | 48 |
| renew | burst | 12 | 0 | 35 | 43 | 49 | 49 | 49 |
| renew | recovery | 28 | 0 | 37 | 52 | 53 | 53 | 53 |
| result | normal | 110 | 0 | 53 | 81 | 84 | 92 | 92 |
| result | burst | 128 | 0 | 51 | 90 | 153 | 175 | 175 |
| result | recovery | 287 | 0 | 56 | 95 | 132 | 223 | 223 |
| start | normal | 110 | 0 | 50 | 65 | 74 | 75 | 75 |
| start | burst | 129 | 0 | 50 | 93 | 140 | 163 | 163 |
| start | recovery | 287 | 0 | 53 | 106 | 184 | 205 | 205 |
| ui_jobs | normal | 418 | 0 | 12 | 19 | 25 | 52 | 52 |
| ui_jobs | burst | 120 | 0 | 12 | 17 | 20 | 22 | 22 |
| ui_jobs | recovery | 362 | 2 | 12 | 19 | 24 | 36 | 36 |
| ui_overview | normal | 418 | 0 | 13 | 21 | 28 | 39 | 39 |
| ui_overview | burst | 120 | 0 | 12 | 19 | 21 | 23 | 23 |
| ui_overview | recovery | 362 | 2 | 13 | 20 | 25 | 28 | 28 |
| ui_runs | normal | 418 | 0 | 16 | 24 | 29 | 41 | 41 |
| ui_runs | burst | 120 | 0 | 17 | 23 | 28 | 32 | 32 |
| ui_runs | recovery | 362 | 2 | 18 | 27 | 34 | 41 | 41 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x1
- claim / recovery: transport x30
- heartbeat / recovery: transport x18
- probe / normal: 404 not_found x21, 422 validation_failed x21
- probe / burst: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x18, 422 validation_failed x18
- ui_jobs / recovery: transport x2
- ui_overview / recovery: transport x2
- ui_runs / recovery: transport x2

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r-rerun-run100-db5-db-1 | 180 | 129 | 208 | 299 | 369 | 389 | 283 |
| cronhub-ch14r-rerun-run100-db5-mailpit-1 | 180 | 1 | 12 | 16 | 6 | 7 | 6 |
| cronhub-ch14r-rerun-run100-db5-redis-1 | 180 | 4 | 14 | 15 | 3 | 7 | 4 |
| cronhub-ch14r-rerun-run100-db5-webkit-1 | 180 | 16 | 32 | 42 | 44 | 47 | 40 |
| cronhub-ch14r-rerun-run100-db5-webkit2-1 | 180 | 13 | 27 | 44 | 40 | 57 | 43 |

## Ledger

- executions 192, targets 570, attempts 570, by status map[cancelled:1 failed:42 missed:2 skipped_overlap:2 succeeded:522 unknown:1]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.03921859999999999 0.043496 1} {cronhub.dispatch succeeded 19 0.3849516 0.396954 1} {cronhub.incidents succeeded 19 0.0708323 0.071051 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 7.485659 17.874786799999985 25.541582} fanout:{81 5.858587 14.204124 20.483457} steady:{180 4.7848375 9.371422999999982 15.249995}]
- last claim after tick per tick (seconds): map[burst:{3 22.037761 25.191199899999997 25.541582} fanout:{9 12.760517 20.1640686 20.483457} steady:{180 4.7848375 9.371422999999982 15.249995}]
- unknown after start (seconds): {N:1 P50:150.051782 P95:150.051782 Max:150.051782}
- top statements:
  - 4.2 ms mean, 36 ms max, 51696 calls: `SELECT core_api.machine_require($1)`
  - 1.2 ms mean, 13 ms max, 54612 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 11 ms max, 54625 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.6 ms mean, 27 ms max, 17384 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 0.0 ms mean, 10 ms max, 321207 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.1 ms mean, 5 ms max, 51696 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 3.4 ms mean, 14 ms max, 1590 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.2 ms mean, 13 ms max, 25917 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `

## Chaos events

- +5m0s restart webkit2: issued 19:15:00, returned 19:15:01 
- +10m0s restart webkit: issued 19:20:00, returned 19:20:01 
