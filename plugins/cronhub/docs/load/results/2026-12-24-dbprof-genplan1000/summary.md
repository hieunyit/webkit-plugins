# genplan1000: 1000 hosts, 2 replica(s), poll 15s

Window 21:13:00 .. 21:21:00 (UTC). loadgen ch14-1, plugin d7213647c8f4, Webkit 76cd01513760eda734601e9965224473f2fd9528.

27 passed, 14 failed, 5 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=3500 attempts=3500 non-final=61 extra-attempts=0 drained=false by-status=map[cancelled:150 claimed:53 failed:240 missed:83 running:8 skipped_overlap:28 succeeded:2921 unknown:17] | FAIL |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=12 refused=11 accepted=0 inconclusive(5xx, timeout)=1 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=25 not-unknown=8 extra-attempts=0 | FAIL |
| L1-normal | claim p95 normal | <= 250 ms | p95=901 ms p99.9=1158 max=1269 n=18747 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=1131 ms p99.9=1458 max=1548 n=8076 errors=0 | FAIL |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=1269 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=868 ms p99.9=1136 max=1239 n=19087 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=1068 ms p99.9=1332 max=1478 n=10587 errors=0 | FAIL |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=1239 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=1049 ms p99.9=1192 max=1255 n=1739 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1188 ms p99.9=1458 max=1491 n=6655 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=1255 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=1011 ms p99.9=1249 max=1256 n=789 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=1149 ms p99.9=1412 max=1424 n=2780 errors=0 | FAIL |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=1256 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=36 ms max=60 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=39 ms max=75 n=180 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=32 ms max=42 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=37 ms max=57 n=180 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=30 ms max=54 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=32 ms max=50 n=180 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=16 p50=54.2s p95=59.8s max=59.8s (claim delay p95=48.8s; tick to execution created p95=7.2s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 97.63 % (3051 of 3125; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=17 p50=150s p95=150s max=151s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 68460 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=3572 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=54 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x191] | PASS |
| R3-cpu | cronhub-dbprof-genplan1000-db-1 CPU mean | <= 200 % | mean=503% p95=605% max=675% n=96 rss-max=515 MiB | FAIL |
| R1-cronhub-dbprof-genplan1000-webkit-1 | cronhub-dbprof-genplan1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=59% p95=83% max=108% n=96 | PASS |
| R2-cronhub-dbprof-genplan1000-webkit-1 | cronhub-dbprof-genplan1000-webkit-1 RSS | <= 1024 MiB | max=78 MiB | PASS |
| R1-cronhub-dbprof-genplan1000-webkit2-1 | cronhub-dbprof-genplan1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=63% p95=86% max=98% n=96 | PASS |
| R2-cronhub-dbprof-genplan1000-webkit2-1 | cronhub-dbprof-genplan1000-webkit2-1 RSS | <= 1024 MiB | max=76 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.6 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.0257009 0.026291 1} {cronhub.dispatch succeeded 12 3.96518215 3.996217 1} {cronhub.incidents succeeded 12 0.20648934999999996 0.257674 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 3317
- dropped_connections: 25
- enrolled: 1000
- offers_claimed: 3400
- probes: 12
- probes_accepted: 0
- probes_refused: 11
- replica_failovers: 0
- requests_sent: 107474
- results_accepted: 3180
- results_rejected_by_server: 212
- simulated_executions: 3186
- results by status: map[cancelled:2 failed:240 succeeded:2921 unknown:17]
- incidents by kind: map[attempt_failed:72 attempt_unknown:9 tick_missed:13]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 991 | 0 | 334 | 947 | 1045 | 1094 | 1220 |
| check | burst | 4130 | 0 | 669 | 1058 | 1206 | 1431 | 1491 |
| claim | normal | 18747 | 0 | 138 | 901 | 1055 | 1158 | 1269 |
| claim | burst | 8076 | 0 | 546 | 1131 | 1279 | 1458 | 1548 |
| heartbeat | normal | 19087 | 0 | 106 | 868 | 1022 | 1136 | 1239 |
| heartbeat | burst | 10587 | 0 | 481 | 1068 | 1214 | 1332 | 1478 |
| probe | normal | 8 | 0 | 23 | 864 | 864 | 864 | 864 |
| probe | burst | 2 | 0 | 8 | 19 | 19 | 19 | 19 |
| renew | normal | 39 | 0 | 275 | 863 | 902 | 902 | 902 |
| renew | burst | 140 | 0 | 634 | 869 | 937 | 1212 | 1212 |
| result | normal | 789 | 0 | 621 | 1011 | 1116 | 1249 | 1256 |
| result | burst | 2780 | 0 | 726 | 1149 | 1268 | 1412 | 1424 |
| start | normal | 709 | 0 | 674 | 1049 | 1117 | 1192 | 1255 |
| start | burst | 2385 | 0 | 829 | 1188 | 1291 | 1458 | 1476 |
| ui_jobs | normal | 300 | 0 | 22 | 36 | 43 | 60 | 60 |
| ui_jobs | burst | 180 | 0 | 21 | 39 | 45 | 75 | 75 |
| ui_overview | normal | 300 | 0 | 18 | 30 | 39 | 54 | 54 |
| ui_overview | burst | 180 | 0 | 18 | 32 | 43 | 50 | 50 |
| ui_runs | normal | 300 | 0 | 18 | 32 | 38 | 42 | 42 |
| ui_runs | burst | 180 | 0 | 17 | 37 | 51 | 57 | 57 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x37
- check / burst: 503 plugin_unavailable x691
- claim / normal: 503 plugin_unavailable x65
- claim / burst: 503 plugin_unavailable x225
- heartbeat / normal: 503 plugin_unavailable x223
- heartbeat / burst: 503 plugin_unavailable x1501
- probe / normal: 404 not_found x4, 422 validation_failed x4
- probe / burst: 422 validation_failed x1, 503 plugin_unavailable x1
- renew / burst: 503 plugin_unavailable x5
- result / normal: 409 invalid_state_transition x14, 503 plugin_unavailable x44
- result / burst: 409 invalid_state_transition x177, 503 plugin_unavailable x574
- start / normal: 503 plugin_unavailable x14
- start / burst: 503 plugin_unavailable x193
- ui_jobs / normal: 503 plugin_unavailable x1
- ui_jobs / burst: 503 plugin_unavailable x18
- ui_overview / burst: 503 plugin_unavailable x17
- ui_runs / burst: 503 plugin_unavailable x18

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-dbprof-genplan1000-db-1 | 96 | 503 | 605 | 675 | 454 | 515 | 515 |
| cronhub-dbprof-genplan1000-mailpit-1 | 96 | 1 | 12 | 18 | 6 | 6 | 6 |
| cronhub-dbprof-genplan1000-redis-1 | 96 | 4 | 14 | 16 | 4 | 8 | 4 |
| cronhub-dbprof-genplan1000-webkit-1 | 96 | 59 | 83 | 108 | 77 | 78 | 76 |
| cronhub-dbprof-genplan1000-webkit2-1 | 96 | 63 | 86 | 98 | 74 | 76 | 74 |

## Ledger

- executions 1021, targets 3500, attempts 3500, by status map[cancelled:150 claimed:53 failed:240 missed:83 running:8 skipped_overlap:28 succeeded:2921 unknown:17]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.0257009 0.026291 1} {cronhub.dispatch succeeded 12 3.96518215 3.996217 1} {cronhub.incidents succeeded 12 0.20648934999999996 0.257674 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{1602 19.824994 48.84064939999999 59.782476} fanout:{390 19.129199 49.86967839999998 59.65109} steady:{930 17.3166945 44.844677749999974 59.726241}]
- last claim after tick per tick (seconds): map[burst:{16 54.2022515 59.7678435 59.782476} fanout:{5 50.429852 59.650975800000005 59.65109} steady:{930 17.3166945 44.844677749999974 59.726241}]
- unknown after start (seconds): {N:17 P50:150.080068 P95:150.3767194 Max:150.893885}
- top statements:
  - 4.6 ms mean, 43 ms max, 153391 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 17 ms max, 155483 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 17 ms max, 155496 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 2.9 ms mean, 51 ms max, 31671 calls: `SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::t`
  - 3.5 ms mean, 28 ms max, 8827 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.0 ms mean, 15 ms max, 967684 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN `
  - 0.1 ms mean, 12 ms max, 153393 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 19 ms max, 80461 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
