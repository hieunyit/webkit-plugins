# rerun-run1000: 1000 hosts, 2 replica(s), poll 15s

Window 17:43:00 .. 17:58:00 (UTC). loadgen ch14-1, plugin a46e6adae1ca, Webkit 76cd01513760eda734601e9965224473f2fd9528.

35 passed, 10 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=6801 attempts=6801 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:37 failed:505 missed:405 skipped_overlap:103 succeeded:5714 unknown:37] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=26 refused=22 accepted=0 inconclusive(5xx, timeout)=4 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=37 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=892 ms p99.9=1211 max=1268 n=18546 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=1006 ms p99.9=1254 max=1307 n=12436 errors=0 | FAIL |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=1103 ms p99.9=1412 max=1491 n=19218 errors=8 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=1268 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=856 ms p99.9=1171 max=1213 n=18906 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=963 ms p99.9=1198 max=1233 n=14313 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=1039 ms p99.9=1333 max=1429 n=22282 errors=191 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=1213 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=964 ms p99.9=1162 max=1198 n=2114 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1029 ms p99.9=1209 max=1262 n=7228 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=1187 ms p99.9=1353 max=1415 n=6679 errors=7 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=1198 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=939 ms p99.9=1198 max=1206 n=784 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=976 ms p99.9=1220 max=1242 n=2134 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=1152 ms p99.9=1372 max=1453 n=3019 errors=1 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=1206 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=31 ms max=59 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=29 ms max=54 n=236 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=29 ms max=54 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=27 ms max=41 n=236 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=31 ms max=42 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=31 ms max=54 n=236 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=32 p50=56.9s p95=59.6s max=60.0s (claim delay p95=50.6s; tick to execution created p95=11.2s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 94.42 % (5668 of 6003; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=37 p50=150s p95=154s max=167s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 76461 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=2202 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=55 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x114] | PASS |
| R3-cpu | cronhub-ch14r-rerun-run1000-db-1 CPU mean | <= 200 % | mean=448% p95=612% max=668% n=180 rss-max=473 MiB | FAIL |
| R1-cronhub-ch14r-rerun-run1000-webkit-1 | cronhub-ch14r-rerun-run1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=50% p95=73% max=90% n=180 | PASS |
| R2-cronhub-ch14r-rerun-run1000-webkit-1 | cronhub-ch14r-rerun-run1000-webkit-1 RSS | <= 1024 MiB | max=82 MiB | PASS |
| R1-cronhub-ch14r-rerun-run1000-webkit2-1 | cronhub-ch14r-rerun-run1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=52% p95=76% max=84% n=180 | PASS |
| R2-cronhub-ch14r-rerun-run1000-webkit2-1 | cronhub-ch14r-rerun-run1000-webkit2-1 RSS | <= 1024 MiB | max=76 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=9.2 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.14514189999999993 0.167293 1} {cronhub.dispatch succeeded 20 3.6137832000000003 3.897343 1} {cronhub.incidents succeeded 20 0.23719905000000002 0.267334 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 5663
- dropped_connections: 37
- enrolled: 1000
- offers_claimed: 6589
- probes: 26
- probes_accepted: 0
- probes_refused: 22
- replica_failovers: 207
- requests_sent: 178999
- results_accepted: 6261
- results_rejected_by_server: 328
- simulated_executions: 6259
- results by status: map[cancelled:5 failed:505 succeeded:5714 unknown:37]
- incidents by kind: map[attempt_failed:141 attempt_unknown:9 tick_missed:25]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1354 | 0 | 260 | 903 | 1029 | 1146 | 1161 |
| check | burst | 5301 | 0 | 491 | 932 | 1053 | 1173 | 1241 |
| check | recovery | 3876 | 7 | 737 | 1058 | 1188 | 1301 | 1415 |
| claim | normal | 18546 | 0 | 166 | 892 | 1081 | 1211 | 1268 |
| claim | burst | 12436 | 0 | 330 | 1006 | 1134 | 1254 | 1307 |
| claim | recovery | 19218 | 8 | 412 | 1103 | 1279 | 1412 | 1491 |
| heartbeat | normal | 18906 | 0 | 132 | 856 | 1035 | 1171 | 1213 |
| heartbeat | burst | 14313 | 0 | 295 | 963 | 1087 | 1198 | 1233 |
| heartbeat | recovery | 22282 | 191 | 342 | 1039 | 1208 | 1333 | 1429 |
| probe | burst | 8 | 0 | 18 | 922 | 922 | 922 | 922 |
| probe | recovery | 14 | 0 | 17 | 141 | 771 | 771 | 771 |
| renew | normal | 62 | 0 | 284 | 921 | 1014 | 1034 | 1034 |
| renew | burst | 242 | 0 | 517 | 991 | 1123 | 1185 | 1185 |
| renew | recovery | 115 | 0 | 724 | 1031 | 1176 | 1229 | 1229 |
| result | normal | 784 | 0 | 421 | 939 | 1156 | 1198 | 1206 |
| result | burst | 2134 | 0 | 579 | 976 | 1084 | 1220 | 1242 |
| result | recovery | 3019 | 1 | 791 | 1152 | 1264 | 1372 | 1453 |
| start | normal | 698 | 0 | 469 | 964 | 1118 | 1162 | 1198 |
| start | burst | 1685 | 0 | 687 | 1029 | 1130 | 1209 | 1262 |
| start | recovery | 2688 | 0 | 842 | 1187 | 1283 | 1353 | 1379 |
| ui_jobs | normal | 300 | 0 | 19 | 31 | 40 | 59 | 59 |
| ui_jobs | burst | 236 | 0 | 17 | 29 | 35 | 54 | 54 |
| ui_jobs | recovery | 364 | 3 | 18 | 31 | 42 | 92 | 92 |
| ui_overview | normal | 300 | 0 | 17 | 31 | 38 | 42 | 42 |
| ui_overview | burst | 236 | 0 | 16 | 31 | 39 | 54 | 54 |
| ui_overview | recovery | 364 | 3 | 16 | 30 | 38 | 61 | 61 |
| ui_runs | normal | 300 | 0 | 17 | 29 | 35 | 54 | 54 |
| ui_runs | burst | 236 | 0 | 15 | 27 | 40 | 41 | 41 |
| ui_runs | recovery | 364 | 3 | 15 | 31 | 41 | 48 | 48 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x36
- check / burst: 503 plugin_unavailable x531
- check / recovery: 503 plugin_unavailable x654, transport x7
- claim / normal: 503 plugin_unavailable x40
- claim / burst: 503 plugin_unavailable x149
- claim / recovery: 503 plugin_unavailable x274, transport x8
- heartbeat / normal: 503 plugin_unavailable x213
- heartbeat / burst: 503 plugin_unavailable x869
- heartbeat / recovery: 503 plugin_unavailable x1943, transport x191
- probe / burst: 404 not_found x4, 422 validation_failed x4
- probe / recovery: 404 not_found x5, 422 validation_failed x5, 503 plugin_unavailable x4
- renew / burst: 503 plugin_unavailable x2
- renew / recovery: 503 plugin_unavailable x5
- result / normal: 409 invalid_state_transition x4, 503 plugin_unavailable x17
- result / burst: 409 invalid_state_transition x110, 503 plugin_unavailable x255
- result / recovery: 409 invalid_state_transition x144, 503 plugin_unavailable x578, transport x1
- start / normal: 503 plugin_unavailable x4
- start / burst: 503 plugin_unavailable x86
- start / recovery: 503 plugin_unavailable x168
- ui_jobs / normal: 503 plugin_unavailable x8
- ui_jobs / burst: 503 plugin_unavailable x10
- ui_jobs / recovery: 503 plugin_unavailable x37, transport x3
- ui_overview / normal: 503 plugin_unavailable x9
- ui_overview / burst: 503 plugin_unavailable x9
- ui_overview / recovery: 503 plugin_unavailable x35, transport x3
- ui_runs / normal: 503 plugin_unavailable x8
- ui_runs / burst: 503 plugin_unavailable x11
- ui_runs / recovery: 503 plugin_unavailable x37, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r-rerun-run1000-db-1 | 180 | 448 | 612 | 668 | 430 | 473 | 367 |
| cronhub-ch14r-rerun-run1000-mailpit-1 | 180 | 1 | 10 | 15 | 6 | 7 | 6 |
| cronhub-ch14r-rerun-run1000-redis-1 | 180 | 4 | 12 | 15 | 4 | 8 | 4 |
| cronhub-ch14r-rerun-run1000-webkit-1 | 180 | 50 | 73 | 90 | 75 | 82 | 72 |
| cronhub-ch14r-rerun-run1000-webkit2-1 | 180 | 52 | 76 | 84 | 72 | 76 | 75 |

## Ledger

- executions 1942, targets 6801, attempts 6801, by status map[cancelled:37 failed:505 missed:405 skipped_overlap:103 succeeded:5714 unknown:37]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.14514189999999993 0.167293 1} {cronhub.dispatch succeeded 20 3.6137832000000003 3.897343 1} {cronhub.incidents succeeded 20 0.23719905000000002 0.267334 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{3224 22.5498495 50.598679849999996 59.987978} fanout:{716 19.9210735 50.70634125 59.621253} steady:{1696 18.077969 46.895593500000004 59.52999}]
- last claim after tick per tick (seconds): map[burst:{32 56.8619095 59.603301949999995 59.987978} fanout:{9 53.228743 59.522259 59.621253} steady:{1696 18.077969 46.895593500000004 59.52999}]
- unknown after start (seconds): {N:37 P50:150.061241 P95:154.02864439999993 Max:166.648422}
- top statements:
  - 4.0 ms mean, 41 ms max, 264924 calls: `SELECT core_api.machine_require($1)`
  - 9.2 ms mean, 100 ms max, 55206 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 1.1 ms mean, 23 ms max, 268179 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.6 ms mean, 23 ms max, 268200 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 3.0 ms mean, 26 ms max, 14582 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.0 ms mean, 19 ms max, 1666857 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.1 ms mean, 15 ms max, 264925 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 15 ms max, 138419 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `

## Chaos events

- +5m0s restart webkit2: issued 17:48:00, returned 17:48:01 
- +10m0s restart webkit: issued 17:53:00, returned 17:53:01 
