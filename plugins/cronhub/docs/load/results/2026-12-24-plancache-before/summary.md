# before: 300 hosts, 2 replica(s), poll 10s

Window 23:22:00 .. 23:27:00 (UTC). loadgen ch14-1, plugin c15427e78a26, Webkit 76cd01513760eda734601e9965224473f2fd9528.

36 passed, 3 failed, 7 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=570 attempts=570 non-final=0 extra-attempts=0 drained=false by-status=map[failed:43 missed:1 succeeded:520 unknown:6] | FAIL |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=8 refused=8 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=6 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=74 ms p99.9=185 max=321 n=5294 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=155 ms p99.9=751 max=764 n=3211 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=321 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=65 ms p99.9=170 max=251 n=2636 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=141 ms p99.9=684 max=696 n=1685 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=251 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=95 ms p99.9=161 max=161 n=388 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=457 ms p99.9=691 max=691 n=1604 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=161 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=87 ms p99.9=134 max=134 n=147 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=410 ms p99.9=718 max=718 n=381 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=134 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=28 ms max=39 n=180 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=25 ms max=31 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=33 ms max=58 n=180 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=33 ms max=43 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=23 ms max=83 n=180 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=23 ms max=30 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=40.0s p95=42.0s max=42.2s (claim delay p95=31.6s; tick to execution created p95=11.8s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (513 of 513; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=6 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 15346 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-plancache-before-db-1 CPU mean | <= 60 % | mean=176% p95=322% max=569% n=60 rss-max=402 MiB | FAIL |
| R1-cronhub-plancache-before-webkit-1 | cronhub-plancache-before-webkit-1 CPU | mean <= 50 % | mean=25% p95=49% max=81% n=60 | PASS |
| R2-cronhub-plancache-before-webkit-1 | cronhub-plancache-before-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=55 MiB | NOT MEASURED |
| R1-cronhub-plancache-before-webkit2-1 | cronhub-plancache-before-webkit2-1 CPU | mean <= 50 % | mean=29% p95=45% max=68% n=60 | PASS |
| R2-cronhub-plancache-before-webkit2-1 | cronhub-plancache-before-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=50 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=33 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.5 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 1 0.029153 0.029153 1} {cronhub.dispatch succeeded 8 0.9971726999999999 1.033992 1} {cronhub.incidents succeeded 8 0.11701915 0.126235 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 2
- dropped_connections: 6
- enrolled: 300
- offers_claimed: 569
- probes: 8
- probes_accepted: 0
- probes_refused: 8
- replica_failovers: 0
- requests_sent: 23511
- results_accepted: 569
- results_rejected_by_server: 0
- simulated_executions: 569
- results by status: map[failed:43 succeeded:520 unknown:6]
- incidents by kind: map[attempt_failed:16 attempt_unknown:3 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 233 | 0 | 40 | 65 | 108 | 161 | 161 |
| check | burst | 1175 | 0 | 39 | 82 | 228 | 546 | 617 |
| claim | normal | 5294 | 0 | 47 | 74 | 106 | 185 | 321 |
| claim | burst | 3211 | 0 | 49 | 155 | 493 | 751 | 764 |
| heartbeat | normal | 2636 | 0 | 37 | 65 | 102 | 170 | 251 |
| heartbeat | burst | 1685 | 0 | 39 | 141 | 471 | 684 | 696 |
| probe | burst | 6 | 0 | 19 | 57 | 57 | 57 | 57 |
| renew | normal | 5 | 0 | 44 | 48 | 48 | 48 | 48 |
| renew | burst | 40 | 0 | 46 | 61 | 63 | 63 | 63 |
| result | normal | 147 | 0 | 60 | 87 | 112 | 134 | 134 |
| result | burst | 381 | 0 | 61 | 410 | 677 | 718 | 718 |
| start | normal | 150 | 0 | 55 | 95 | 124 | 137 | 137 |
| start | burst | 389 | 0 | 61 | 457 | 629 | 691 | 691 |
| ui_jobs | normal | 180 | 0 | 17 | 28 | 33 | 39 | 39 |
| ui_jobs | burst | 120 | 0 | 17 | 25 | 29 | 31 | 31 |
| ui_overview | normal | 180 | 0 | 14 | 23 | 27 | 83 | 83 |
| ui_overview | burst | 120 | 0 | 14 | 23 | 30 | 30 | 30 |
| ui_runs | normal | 180 | 0 | 18 | 33 | 39 | 58 | 58 |
| ui_runs | burst | 120 | 0 | 20 | 33 | 37 | 43 | 43 |

## Non-2xx responses by operation, class and code

- probe / burst: 404 not_found x3, 422 validation_failed x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-plancache-before-db-1 | 60 | 176 | 322 | 569 | 364 | 402 | 400 |
| cronhub-plancache-before-mailpit-1 | 60 | 1 | 13 | 17 | 6 | 10 | 6 |
| cronhub-plancache-before-redis-1 | 60 | 5 | 15 | 16 | 4 | 7 | 4 |
| cronhub-plancache-before-webkit-1 | 60 | 25 | 49 | 81 | 55 | 55 | 54 |
| cronhub-plancache-before-webkit2-1 | 60 | 29 | 45 | 68 | 49 | 50 | 50 |

## Ledger

- executions 186, targets 570, attempts 570, by status map[failed:43 missed:1 succeeded:520 unknown:6]
- core job runs: [{cronhub.archive_reconcile succeeded 1 0.029153 0.029153 1} {cronhub.dispatch succeeded 8 0.9971726999999999 1.033992 1} {cronhub.incidents succeeded 8 0.11701915 0.126235 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 19.577308 31.625974899999996 42.17632} fanout:{78 17.6182625 29.348227749999996 31.008134} steady:{180 17.2351325 29.045289899999997 34.075849}]
- last claim after tick per tick (seconds): map[burst:{3 40.043255 41.963013499999995 42.17632} fanout:{3 30.775758 30.984896399999997 31.008134} steady:{180 17.2351325 29.045289899999997 34.075849}]
- unknown after start (seconds): {N:6 P50:150.0596455 P95:150.07612600000002 Max:150.076782}
- top statements:
  - 4.5 ms mean, 41 ms max, 37945 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 27 ms max, 39169 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 26 ms max, 39177 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 2.4 ms mean, 159 ms max, 10856 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.0 ms mean, 11 ms max, 237497 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 3.2 ms mean, 15 ms max, 1651 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 7 ms max, 37946 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 10 ms max, 18979 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
