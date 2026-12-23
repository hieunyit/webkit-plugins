# run1000: 1000 hosts, 2 replica(s), poll 15s

Window 11:00:00 .. 11:15:00 (UTC). loadgen ch14-1, plugin 0655904c7095, Webkit 725e3a87eda68ae4b713ec78464a80d635b3ec37.

25 passed, 20 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=2200 attempts=2200 non-final=86 extra-attempts=0 drained=false by-status=map[cancelled:1 claimed:10 failed:137 missed:399 queued:44 running:32 skipped_overlap:62 succeeded:1503 unknown:12] | FAIL |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=32 refused=30 accepted=0 | FAIL |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=14 not-unknown=2 extra-attempts=0 | FAIL |
| L1-normal | claim p95 normal | <= 250 ms | p95=1992 ms p99.9=5106 max=6649 n=7226 errors=1 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=1340 ms p99.9=2716 max=3417 n=4655 errors=0 | FAIL |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=2204 ms p99.9=2204 max=2204 n=24 errors=18 | FAIL |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=6649 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=1806 ms p99.9=7610 max=7979 n=25833 errors=78 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=1513 ms p99.9=3156 max=3376 n=6592 errors=0 | FAIL |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=4281 ms p99.9=7802 max=7996 n=22796 errors=333 | FAIL |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=7979 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=1966 ms p99.9=6113 max=6113 n=1034 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1468 ms p99.9=3213 max=3394 n=3263 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=4780 ms p99.9=5187 max=5187 n=23 errors=4 | FAIL |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=6113 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=1820 ms p99.9=6037 max=6209 n=535 errors=1 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=1478 ms p99.9=3197 max=3313 n=1182 errors=0 | FAIL |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=2132 ms p99.9=2132 max=2132 n=8 errors=3 | FAIL |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=6209 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=71 ms max=4187 n=410 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=45 ms max=364 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=50 ms max=1653 n=410 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=40 ms max=58 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=44 ms max=514 n=410 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=45 ms max=77 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=8 p50=56.2s p95=59.8s max=59.8s (claim delay p95=51.7s; tick to execution created p95=4.4s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 79.90 % (1590 of 1990; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=12 p50=151s p95=165s max=174s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 80 of 50320 requests | FAIL |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=7011 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=15291 ui-errors=840 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x136] | PASS |
| R3-cpu | cronhub-ch14-run1000-db-1 CPU mean | <= 200 % | mean=504% p95=1201% max=1220% n=180 rss-max=682 MiB | FAIL |
| R1-cronhub-ch14-run1000-webkit-1 | cronhub-ch14-run1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=15% p95=44% max=60% n=180 | PASS |
| R2-cronhub-ch14-run1000-webkit-1 | cronhub-ch14-run1000-webkit-1 RSS | <= 1024 MiB | max=78 MiB | PASS |
| R1-cronhub-ch14-run1000-webkit2-1 | cronhub-ch14-run1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=17% p95=50% max=62% n=180 | PASS |
| R2-cronhub-ch14-run1000-webkit2-1 | cronhub-ch14-run1000-webkit2-1 RSS | <= 1024 MiB | max=75 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=8.1 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 5 0.1376368 0.157362 1} {cronhub.dispatch succeeded 8 4.4657518 4.600618 1} {cronhub.incidents queued 1 0 0 0} {cronhub.incidents succeeded 8 0.8337407499999999 0.853556 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 9867
- dropped_connections: 14
- enrolled: 1000
- offers_claimed: 1860
- probes: 32
- probes_accepted: 0
- probes_refused: 30
- replica_failovers: 438
- requests_sent: 129529
- results_accepted: 1652
- results_rejected_by_server: 175
- simulated_executions: 1684
- results by status: map[failed:137 succeeded:1503 unknown:12]
- incidents by kind: map[attempt_failed:53 attempt_unknown:8 runner_offline:1 tick_missed:25]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 565 | 0 | 537 | 1966 | 3990 | 4650 | 5806 |
| check | burst | 2134 | 0 | 530 | 1422 | 2195 | 3213 | 3394 |
| check | recovery | 23 | 4 | 2185 | 4780 | 5187 | 5187 | 5187 |
| claim | normal | 7226 | 1 | 819 | 1992 | 3526 | 5106 | 6649 |
| claim | burst | 4655 | 0 | 666 | 1340 | 1984 | 2716 | 3417 |
| claim | recovery | 24 | 18 | 2118 | 2204 | 2204 | 2204 | 2204 |
| heartbeat | normal | 25833 | 78 | 218 | 1806 | 3431 | 7610 | 7979 |
| heartbeat | burst | 6592 | 0 | 570 | 1513 | 2206 | 3156 | 3376 |
| heartbeat | recovery | 22796 | 333 | 234 | 4281 | 6924 | 7802 | 7996 |
| probe | normal | 4 | 0 | 132 | 212 | 212 | 212 | 212 |
| probe | burst | 2 | 0 | 74 | 890 | 890 | 890 | 890 |
| probe | recovery | 6 | 0 | 199 | 863 | 863 | 863 | 863 |
| renew | normal | 25 | 0 | 418 | 1932 | 6058 | 6058 | 6058 |
| renew | burst | 102 | 0 | 573 | 1468 | 1832 | 1951 | 1951 |
| result | normal | 535 | 1 | 441 | 1820 | 3896 | 6037 | 6209 |
| result | burst | 1182 | 0 | 639 | 1478 | 2280 | 3197 | 3313 |
| result | recovery | 8 | 3 | 713 | 2132 | 2132 | 2132 | 2132 |
| start | normal | 444 | 0 | 729 | 1592 | 2626 | 6113 | 6113 |
| start | burst | 1027 | 0 | 777 | 1366 | 2355 | 3189 | 3269 |
| ui_jobs | normal | 410 | 0 | 4 | 71 | 522 | 4187 | 4187 |
| ui_jobs | burst | 120 | 0 | 17 | 45 | 84 | 364 | 364 |
| ui_jobs | recovery | 311 | 3 | 2 | 15 | 1342 | 6706 | 6706 |
| ui_overview | normal | 410 | 0 | 2 | 44 | 164 | 514 | 514 |
| ui_overview | burst | 120 | 0 | 17 | 45 | 57 | 77 | 77 |
| ui_overview | recovery | 311 | 3 | 1 | 7 | 113 | 8015 | 8015 |
| ui_runs | normal | 410 | 0 | 2 | 50 | 348 | 1653 | 1653 |
| ui_runs | burst | 120 | 0 | 15 | 40 | 51 | 58 | 58 |
| ui_runs | recovery | 311 | 3 | 1 | 20 | 2474 | 27758 | 27758 |

## Non-2xx responses by operation, class and code

- check / normal: 403 permission_denied x1, 503 plugin_unavailable x92
- check / burst: 503 plugin_unavailable x340
- check / recovery: 401 unauthenticated x18, 403 permission_denied x1, timeout x1, transport x3
- claim / normal: 403 permission_denied x10, 503 plugin_unavailable x988, timeout x1
- claim / burst: 503 plugin_unavailable x544
- claim / recovery: 403 permission_denied x6, transport x18
- heartbeat / normal: 401 unauthenticated x15237, 403 permission_denied x42, 503 plugin_unavailable x3093, timeout x78
- heartbeat / burst: 503 plugin_unavailable x1521
- heartbeat / recovery: 401 unauthenticated x22430, 403 permission_denied x15, 503 plugin_unavailable x18, timeout x114, transport x219
- probe / normal: 401 unauthenticated x2, 422 validation_failed x1, 503 plugin_unavailable x1
- probe / burst: 404 not_found x1, 422 validation_failed x1
- probe / recovery: 401 unauthenticated x6
- renew / normal: 503 plugin_unavailable x2
- renew / burst: 503 plugin_unavailable x18
- result / normal: 403 permission_denied x1, 409 invalid_state_transition x37, 503 plugin_unavailable x97, timeout x1
- result / burst: 409 invalid_state_transition x99, 503 plugin_unavailable x177
- result / recovery: 401 unauthenticated x4, 403 permission_denied x1, transport x3
- start / normal: 503 plugin_unavailable x40
- start / burst: 503 plugin_unavailable x99
- ui_jobs / normal: 404 plugin_disabled x235, 503 plugin_unavailable x30
- ui_jobs / burst: 503 plugin_unavailable x12
- ui_jobs / recovery: 404 plugin_disabled x306, 503 plugin_unavailable x2, transport x3
- ui_overview / normal: 404 plugin_disabled x235, 503 plugin_unavailable x34
- ui_overview / burst: 503 plugin_unavailable x13
- ui_overview / recovery: 404 plugin_disabled x306, 503 plugin_unavailable x2, transport x3
- ui_runs / normal: 404 plugin_disabled x235, 503 plugin_unavailable x32
- ui_runs / burst: 503 plugin_unavailable x14
- ui_runs / recovery: 404 plugin_disabled x306, 503 plugin_unavailable x2, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14-run1000-db-1 | 180 | 504 | 1201 | 1220 | 646 | 682 | 546 |
| cronhub-ch14-run1000-mailpit-1 | 180 | 1 | 8 | 15 | 6 | 10 | 6 |
| cronhub-ch14-run1000-redis-1 | 180 | 3 | 10 | 14 | 4 | 8 | 4 |
| cronhub-ch14-run1000-webkit-1 | 180 | 15 | 44 | 60 | 78 | 78 | 63 |
| cronhub-ch14-run1000-webkit2-1 | 180 | 17 | 50 | 62 | 74 | 75 | 74 |

## Ledger

- executions 812, targets 2200, attempts 2200, by status map[cancelled:1 claimed:10 failed:137 missed:399 queued:44 running:32 skipped_overlap:62 succeeded:1503 unknown:12]
- core job runs: [{cronhub.archive_reconcile succeeded 5 0.1376368 0.157362 1} {cronhub.dispatch succeeded 8 4.4657518 4.600618 1} {cronhub.incidents queued 1 0 0 0} {cronhub.incidents succeeded 8 0.8337407499999999 0.853556 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{642 19.5107115 51.735369299999995 59.820822} fanout:{265 14.58005 49.485774199999994 59.899358} steady:{640 16.5177905 49.829526099999995 59.988844}]
- last claim after tick per tick (seconds): map[burst:{8 56.197126 59.773568850000004 59.820822} fanout:{4 59.5480515 59.86828115 59.899358} steady:{640 16.5177905 49.829526099999995 59.988844}]
- unknown after start (seconds): {N:12 P50:150.68168200000002 P95:164.99831375 Max:173.792866}
- top statements:
  - 8.1 ms mean, 85 ms max, 55792 calls: `SELECT core_api.machine_require($1)`
  - 1.2 ms mean, 48 ms max, 56948 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 47 ms max, 56961 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 77 ms max, 98125 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c JOIN core.plugins pl O`
  - 0.3 ms mean, 28 ms max, 55792 calls: `SELECT least(c.expires_at, rb.expires_at, p.expires_at) FROM core.machine_credentials c JOIN core.service_accounts sa ON sa.id = c.service_account_id AND sa.sta`
  - 1.1 ms mean, 138 ms max, 10348 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 2.9 ms mean, 29 ms max, 3973 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.0 ms mean, 21 ms max, 355986 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`

## Chaos events

- +5m0s restart webkit2: issued 11:05:00, returned 11:05:03 
- +10m0s restart webkit: issued 11:10:00, returned 11:10:01 
