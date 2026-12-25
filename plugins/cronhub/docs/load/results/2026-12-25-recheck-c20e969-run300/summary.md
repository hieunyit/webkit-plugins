# run300: 300 hosts, 2 replica(s), poll 5s

Window 00:49:00 .. 00:59:00 (UTC). loadgen ch14-2, plugin 1f3c2a53ad99, Webkit c20e9696dc9c291afe0ee60f8227e7035c794ea0.

42 passed, 1 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1209 attempts=1209 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:9 failed:98 missed:4 skipped_overlap:12 succeeded:1076 unknown:10] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=38 refused=38 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=10 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=23 ms p99.9=56 max=76 n=7833 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=35 ms p99.9=114 max=153 n=7209 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=25 ms p99.9=258 max=302 n=22865 errors=166 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=76 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=21 ms p99.9=36 max=38 n=1911 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=24 ms p99.9=113 max=129 n=2033 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=23 ms p99.9=242 max=285 n=6052 errors=75 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=38 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=50 ms p99.9=65 max=65 n=218 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=85 ms p99.9=136 max=136 n=1589 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=236 ms p99.9=296 max=308 n=2013 errors=15 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=65 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=59 ms p99.9=77 max=77 n=95 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=84 ms p99.9=131 max=131 n=379 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=197 ms p99.9=291 max=312 n=560 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=77 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=21 ms max=25 n=120 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=20 ms max=29 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=20 ms max=33 n=120 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=23 ms max=31 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=18 ms max=21 n=120 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=14 ms max=23 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=6 p50=15.6s p95=18.7s max=18.9s (claim delay p95=12.8s; tick to execution created p95=2.7s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1091 of 1091; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=10 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 21267 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r5-run300-db-1 CPU mean | <= 60 % | mean=70% p95=132% max=224% n=120 rss-max=478 MiB | FAIL |
| R1-cronhub-ch14r5-run300-webkit-1 | cronhub-ch14r5-run300-webkit-1 CPU | mean <= 50 % | mean=32% p95=57% max=108% n=120 | PASS |
| R2-cronhub-ch14r5-run300-webkit-1 | cronhub-ch14r5-run300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=66 MiB | NOT MEASURED |
| R1-cronhub-ch14r5-run300-webkit2-1 | cronhub-ch14r5-run300-webkit2-1 CPU | mean <= 50 % | mean=27% p95=45% max=98% n=120 | PASS |
| R2-cronhub-ch14r5-run300-webkit2-1 | cronhub-ch14r5-run300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=62 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=36 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.8 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0282957 0.028914 1} {cronhub.dispatch succeeded 15 1.4094191999999979 2.742936 2} {cronhub.incidents succeeded 15 0.10992179999999999 0.11666 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 243
- dropped_connections: 10
- enrolled: 300
- offers_claimed: 1184
- probes: 38
- probes_accepted: 0
- probes_refused: 38
- replica_failovers: 256
- requests_sent: 79203
- results_accepted: 1184
- results_rejected_by_server: 0
- simulated_executions: 1184
- results by status: map[failed:98 succeeded:1076 unknown:10]
- incidents by kind: map[attempt_failed:36 attempt_unknown:4 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 124 | 0 | 14 | 24 | 34 | 44 | 44 |
| check | burst | 1165 | 0 | 14 | 26 | 52 | 92 | 123 |
| check | recovery | 1411 | 15 | 14 | 28 | 236 | 273 | 286 |
| claim | normal | 7833 | 0 | 13 | 23 | 36 | 56 | 76 |
| claim | burst | 7209 | 0 | 14 | 35 | 70 | 114 | 153 |
| claim | recovery | 22865 | 166 | 13 | 25 | 55 | 258 | 302 |
| heartbeat | normal | 1911 | 0 | 13 | 21 | 27 | 36 | 38 |
| heartbeat | burst | 2033 | 0 | 13 | 24 | 55 | 113 | 129 |
| heartbeat | recovery | 6052 | 75 | 13 | 23 | 46 | 242 | 285 |
| probe | normal | 4 | 0 | 6 | 14 | 14 | 14 | 14 |
| probe | burst | 10 | 0 | 7 | 17 | 17 | 17 | 17 |
| probe | recovery | 16 | 0 | 8 | 16 | 23 | 23 | 23 |
| renew | normal | 5 | 0 | 17 | 22 | 22 | 22 | 22 |
| renew | burst | 38 | 0 | 18 | 31 | 42 | 42 | 42 |
| renew | recovery | 42 | 0 | 19 | 30 | 32 | 32 | 32 |
| result | normal | 95 | 0 | 39 | 59 | 66 | 77 | 77 |
| result | burst | 379 | 0 | 33 | 84 | 118 | 131 | 131 |
| result | recovery | 560 | 0 | 36 | 197 | 282 | 291 | 312 |
| start | normal | 89 | 0 | 33 | 50 | 56 | 65 | 65 |
| start | burst | 386 | 0 | 32 | 85 | 116 | 136 | 136 |
| start | recovery | 560 | 0 | 33 | 236 | 283 | 296 | 308 |
| ui_jobs | normal | 120 | 0 | 13 | 21 | 24 | 25 | 25 |
| ui_jobs | burst | 120 | 0 | 13 | 20 | 25 | 29 | 29 |
| ui_jobs | recovery | 360 | 3 | 14 | 24 | 29 | 39 | 39 |
| ui_overview | normal | 120 | 0 | 8 | 18 | 21 | 21 | 21 |
| ui_overview | burst | 120 | 0 | 9 | 14 | 21 | 23 | 23 |
| ui_overview | recovery | 360 | 3 | 9 | 18 | 21 | 28 | 28 |
| ui_runs | normal | 120 | 0 | 12 | 20 | 30 | 33 | 33 |
| ui_runs | burst | 120 | 0 | 13 | 23 | 28 | 31 | 31 |
| ui_runs | recovery | 360 | 3 | 12 | 21 | 27 | 38 | 38 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x15
- claim / recovery: transport x166
- heartbeat / recovery: transport x75
- probe / normal: 404 not_found x2, 422 validation_failed x2
- probe / burst: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x8, 422 validation_failed x8
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r5-run300-db-1 | 120 | 70 | 132 | 224 | 446 | 478 | 312 |
| cronhub-ch14r5-run300-mailpit-1 | 120 | 1 | 11 | 17 | 7 | 10 | 7 |
| cronhub-ch14r5-run300-redis-1 | 120 | 5 | 14 | 15 | 8 | 12 | 8 |
| cronhub-ch14r5-run300-webkit-1 | 120 | 32 | 57 | 108 | 56 | 66 | 50 |
| cronhub-ch14r5-run300-webkit2-1 | 120 | 27 | 45 | 98 | 52 | 62 | 61 |

## Ledger

- executions 412, targets 1209, attempts 1209, by status map[cancelled:9 failed:98 missed:4 skipped_overlap:12 succeeded:1076 unknown:10]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0282957 0.028914 1} {cronhub.dispatch succeeded 15 1.4094191999999979 2.742936 2} {cronhub.incidents succeeded 15 0.10992179999999999 0.11666 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{510 4.1795065000000005 12.823491849999998 18.864479} fanout:{182 3.4295415 9.5102401 12.480895} steady:{390 3.601477 9.117854899999998 12.080323}]
- last claim after tick per tick (seconds): map[burst:{6 15.629439 18.6583 18.864479} fanout:{7 9.677442 12.461306800000001 12.480895} steady:{390 3.601477 9.117854899999998 12.080323}]
- unknown after start (seconds): {N:10 P50:150.0364245 P95:150.0452369 Max:150.045785}
- top statements:
  - 1.0 ms mean, 33 ms max, 59226 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 17 ms max, 61360 calls: `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id,name FROM g UNION ALL SELECT scope_id AS id,scope`
  - 0.3 ms mean, 49 ms max, 43101 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 9 ms max, 59258 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.2 ms mean, 14 ms max, 61372 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.1 ms mean, 5 ms max, 59226 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.8 ms mean, 18 ms max, 3140 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 10 ms max, 59242 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`

## Chaos events

- +4m0s restart webkit2: issued 00:53:00, returned 00:53:01 
- +7m0s restart webkit: issued 00:56:00, returned 00:56:01 
