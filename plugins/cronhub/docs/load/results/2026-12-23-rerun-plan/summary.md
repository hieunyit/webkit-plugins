# rerun-plan: 1000 hosts, 2 replica(s), poll 15s

Window 19:31:00 .. 19:39:00 (UTC). loadgen ch14-1, plugin a46e6adae1ca, Webkit 76cd01513760eda734601e9965224473f2fd9528.

30 passed, 11 failed, 5 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=3744 attempts=3744 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:74 failed:270 missed:201 skipped_overlap:43 succeeded:3132 unknown:24] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=10 refused=8 accepted=0 inconclusive(5xx, timeout)=2 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=24 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=919 ms p99.9=1220 max=1361 n=18551 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=1047 ms p99.9=1272 max=1308 n=8936 errors=0 | FAIL |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=1361 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=890 ms p99.9=1162 max=1269 n=19016 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=996 ms p99.9=1210 max=1274 n=10787 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=1269 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=1042 ms p99.9=1222 max=1255 n=2049 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1097 ms p99.9=1251 max=1275 n=5264 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=1255 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=1032 ms p99.9=1237 max=1269 n=898 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=1071 ms p99.9=1242 max=1258 n=1824 errors=0 | FAIL |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=1269 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=34 ms max=49 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=37 ms max=54 n=180 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=31 ms max=42 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=32 ms max=47 n=180 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=33 ms max=44 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=32 ms max=59 n=180 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=16 p50=56.9s p95=59.8s max=59.9s (claim delay p95=47.5s; tick to execution created p95=4.3s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 94.62 % (3028 of 3200; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=24 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 67325 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=2671 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=31 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x136] | PASS |
| R3-cpu | cronhub-ch14r-rerun-plan-db-1 CPU mean | <= 200 % | mean=510% p95=592% max=622% n=96 rss-max=509 MiB | FAIL |
| R1-cronhub-ch14r-rerun-plan-webkit-1 | cronhub-ch14r-rerun-plan-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=58% p95=76% max=85% n=96 | PASS |
| R2-cronhub-ch14r-rerun-plan-webkit-1 | cronhub-ch14r-rerun-plan-webkit-1 RSS | <= 1024 MiB | max=77 MiB | PASS |
| R1-cronhub-ch14r-rerun-plan-webkit2-1 | cronhub-ch14r-rerun-plan-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=62% p95=78% max=91% n=96 | PASS |
| R2-cronhub-ch14r-rerun-plan-webkit2-1 | cronhub-ch14r-rerun-plan-webkit2-1 RSS | <= 1024 MiB | max=74 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.7 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0188389 0.018944 1} {cronhub.dispatch succeeded 12 4.03002275 4.279819 1} {cronhub.incidents succeeded 12 0.26181309999999997 0.300455 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 3120
- dropped_connections: 24
- enrolled: 1000
- offers_claimed: 3632
- probes: 10
- probes_accepted: 0
- probes_refused: 8
- replica_failovers: 0
- requests_sent: 110709
- results_accepted: 3436
- results_rejected_by_server: 196
- simulated_executions: 3433
- results by status: map[cancelled:10 failed:270 succeeded:3132 unknown:24]
- incidents by kind: map[attempt_failed:75 attempt_unknown:9 tick_missed:16]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1194 | 0 | 316 | 956 | 1076 | 1222 | 1255 |
| check | burst | 3675 | 0 | 697 | 987 | 1098 | 1175 | 1225 |
| claim | normal | 18551 | 0 | 150 | 919 | 1086 | 1220 | 1361 |
| claim | burst | 8936 | 0 | 434 | 1047 | 1154 | 1272 | 1308 |
| heartbeat | normal | 19016 | 0 | 119 | 890 | 1042 | 1162 | 1269 |
| heartbeat | burst | 10787 | 0 | 393 | 996 | 1111 | 1210 | 1274 |
| probe | normal | 8 | 0 | 18 | 598 | 598 | 598 | 598 |
| probe | burst | 2 | 0 | 10 | 112 | 112 | 112 | 112 |
| renew | normal | 53 | 0 | 384 | 865 | 995 | 1041 | 1041 |
| renew | burst | 170 | 0 | 728 | 947 | 1126 | 1163 | 1163 |
| result | normal | 898 | 0 | 510 | 1032 | 1137 | 1237 | 1269 |
| result | burst | 1824 | 0 | 738 | 1071 | 1161 | 1242 | 1258 |
| start | normal | 802 | 0 | 629 | 1042 | 1137 | 1221 | 1224 |
| start | burst | 1419 | 0 | 822 | 1097 | 1184 | 1251 | 1275 |
| ui_jobs | normal | 300 | 0 | 20 | 34 | 44 | 49 | 49 |
| ui_jobs | burst | 180 | 0 | 20 | 37 | 50 | 54 | 54 |
| ui_overview | normal | 300 | 0 | 18 | 33 | 39 | 44 | 44 |
| ui_overview | burst | 180 | 0 | 18 | 32 | 44 | 59 | 59 |
| ui_runs | normal | 300 | 0 | 18 | 31 | 36 | 42 | 42 |
| ui_runs | burst | 180 | 0 | 17 | 32 | 41 | 47 | 47 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x65
- check / burst: 503 plugin_unavailable x497
- claim / normal: 503 plugin_unavailable x72
- claim / burst: 503 plugin_unavailable x210
- heartbeat / normal: 503 plugin_unavailable x307
- heartbeat / burst: 503 plugin_unavailable x1019
- probe / normal: 404 not_found x3, 422 validation_failed x3, 503 plugin_unavailable x2
- probe / burst: 404 not_found x1, 422 validation_failed x1
- renew / normal: 503 plugin_unavailable x1
- renew / burst: 503 plugin_unavailable x7
- result / normal: 409 invalid_state_transition x16, 503 plugin_unavailable x51
- result / burst: 409 invalid_state_transition x120, 503 plugin_unavailable x315
- start / normal: 503 plugin_unavailable x16
- start / burst: 503 plugin_unavailable x111
- ui_jobs / burst: 503 plugin_unavailable x11
- ui_overview / burst: 503 plugin_unavailable x10
- ui_runs / burst: 503 plugin_unavailable x10

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r-rerun-plan-db-1 | 96 | 510 | 592 | 622 | 466 | 509 | 509 |
| cronhub-ch14r-rerun-plan-mailpit-1 | 96 | 1 | 9 | 16 | 7 | 11 | 7 |
| cronhub-ch14r-rerun-plan-redis-1 | 96 | 5 | 14 | 16 | 4 | 8 | 4 |
| cronhub-ch14r-rerun-plan-webkit-1 | 96 | 58 | 76 | 85 | 74 | 77 | 77 |
| cronhub-ch14r-rerun-plan-webkit2-1 | 96 | 62 | 78 | 91 | 74 | 74 | 74 |

## Ledger

- executions 1166, targets 3744, attempts 3744, by status map[cancelled:74 failed:270 missed:201 skipped_overlap:43 succeeded:3132 unknown:24]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0188389 0.018944 1} {cronhub.dispatch succeeded 12 4.03002275 4.279819 1} {cronhub.incidents succeeded 12 0.26181309999999997 0.300455 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{1625 17.68377 47.513435599999994 59.863062} fanout:{404 14.1939905 44.3750716 59.991464} steady:{937 14.58421 45.91802679999999 59.955568}]
- last claim after tick per tick (seconds): map[burst:{16 56.936128 59.837869500000004 59.863062} fanout:{5 45.931646 58.7146112 59.991464} steady:{937 14.58421 45.91802679999999 59.955568}]
- unknown after start (seconds): {N:24 P50:150.079297 P95:150.3727738 Max:150.474063}
- top statements:
  - 4.6 ms mean, 42 ms max, 150973 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 27 ms max, 152909 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 4.7 ms mean, 46 ms max, 32616 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 0.7 ms mean, 27 ms max, 152926 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.0 ms mean, 27 ms max, 941563 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 3.6 ms mean, 22 ms max, 6540 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 7 ms max, 150970 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 14 ms max, 78191 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
