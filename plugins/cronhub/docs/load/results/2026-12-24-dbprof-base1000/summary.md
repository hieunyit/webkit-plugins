# base1000: 1000 hosts, 2 replica(s), poll 15s

Window 20:40:00 .. 20:48:00 (UTC). loadgen ch14-1, plugin d7213647c8f4, Webkit 76cd01513760eda734601e9965224473f2fd9528.

29 passed, 12 failed, 5 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=3580 attempts=3580 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:247 missed:236 skipped_overlap:52 succeeded:3023 unknown:21] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=14 refused=11 accepted=0 inconclusive(5xx, timeout)=3 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=21 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=1464 ms p99.9=2043 max=2240 n=13823 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=1118 ms p99.9=1442 max=1553 n=11461 errors=0 | FAIL |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=2240 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=1418 ms p99.9=1981 max=2141 n=14880 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=1063 ms p99.9=1404 max=1519 n=14301 errors=0 | FAIL |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=2141 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=1491 ms p99.9=1915 max=1936 n=1558 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1147 ms p99.9=1504 max=1532 n=8285 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=1936 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=1391 ms p99.9=1716 max=1753 n=702 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=1113 ms p99.9=1476 max=1529 n=2989 errors=0 | FAIL |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=1753 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=38 ms max=63 n=240 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=39 ms max=80 n=240 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=35 ms max=79 n=240 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=40 ms max=78 n=240 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=41 ms max=67 n=240 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=42 ms max=106 n=240 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=16 p50=56.6s p95=59.6s max=60.0s (claim delay p95=52.1s; tick to execution created p95=10.7s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 92.70 % (2897 of 3125; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=21 p50=150s p95=168s max=168s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 67999 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=4715 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=101 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x169] | PASS |
| R3-cpu | cronhub-dbprof-base1000-db-1 CPU mean | <= 200 % | mean=388% p95=503% max=602% n=96 rss-max=510 MiB | FAIL |
| R1-cronhub-dbprof-base1000-webkit-1 | cronhub-dbprof-base1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=47% p95=66% max=77% n=96 | PASS |
| R2-cronhub-dbprof-base1000-webkit-1 | cronhub-dbprof-base1000-webkit-1 RSS | <= 1024 MiB | max=78 MiB | PASS |
| R1-cronhub-dbprof-base1000-webkit2-1 | cronhub-dbprof-base1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=51% p95=69% max=73% n=96 | PASS |
| R2-cronhub-dbprof-base1000-webkit2-1 | cronhub-dbprof-base1000-webkit2-1 RSS | <= 1024 MiB | max=77 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.5 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.02197275 0.022297 1} {cronhub.dispatch succeeded 11 4.6360165 4.825634 1} {cronhub.incidents succeeded 11 0.375737 0.401274 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 4666
- dropped_connections: 21
- enrolled: 1000
- offers_claimed: 3464
- probes: 14
- probes_accepted: 0
- probes_refused: 11
- replica_failovers: 0
- requests_sent: 102383
- results_accepted: 3291
- results_rejected_by_server: 172
- simulated_executions: 3291
- results by status: map[failed:247 succeeded:3023 unknown:21]
- incidents by kind: map[attempt_failed:88 attempt_unknown:7 tick_missed:19]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 925 | 0 | 324 | 1491 | 1746 | 1915 | 1936 |
| check | burst | 5569 | 0 | 622 | 1044 | 1180 | 1487 | 1532 |
| claim | normal | 13823 | 0 | 235 | 1464 | 1737 | 2043 | 2240 |
| claim | burst | 11461 | 0 | 437 | 1118 | 1339 | 1442 | 1553 |
| heartbeat | normal | 14880 | 0 | 192 | 1418 | 1673 | 1981 | 2141 |
| heartbeat | burst | 14301 | 0 | 385 | 1063 | 1262 | 1404 | 1519 |
| probe | normal | 6 | 0 | 17 | 1488 | 1488 | 1488 | 1488 |
| probe | burst | 4 | 0 | 24 | 342 | 342 | 342 | 342 |
| renew | normal | 38 | 0 | 431 | 1462 | 1690 | 1690 | 1690 |
| renew | burst | 226 | 0 | 670 | 1099 | 1216 | 1296 | 1296 |
| result | normal | 702 | 0 | 594 | 1391 | 1612 | 1716 | 1753 |
| result | burst | 2989 | 0 | 650 | 1113 | 1325 | 1476 | 1529 |
| start | normal | 595 | 0 | 723 | 1429 | 1581 | 1757 | 1807 |
| start | burst | 2490 | 0 | 780 | 1147 | 1387 | 1504 | 1517 |
| ui_jobs | normal | 240 | 0 | 19 | 38 | 50 | 63 | 63 |
| ui_jobs | burst | 240 | 0 | 19 | 39 | 52 | 80 | 80 |
| ui_overview | normal | 240 | 0 | 19 | 41 | 52 | 67 | 67 |
| ui_overview | burst | 240 | 0 | 16 | 42 | 62 | 106 | 106 |
| ui_runs | normal | 240 | 0 | 18 | 35 | 61 | 79 | 79 |
| ui_runs | burst | 240 | 0 | 17 | 40 | 59 | 78 | 78 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x75
- check / burst: 503 plugin_unavailable x946
- claim / normal: 503 plugin_unavailable x143
- claim / burst: 503 plugin_unavailable x259
- heartbeat / normal: 503 plugin_unavailable x890
- heartbeat / burst: 503 plugin_unavailable x1616
- probe / normal: 404 not_found x2, 422 validation_failed x2, 503 plugin_unavailable x2
- probe / burst: 404 not_found x2, 422 validation_failed x2
- renew / burst: 503 plugin_unavailable x8
- result / normal: 409 invalid_state_transition x14, 503 plugin_unavailable x67
- result / burst: 409 invalid_state_transition x155, 503 plugin_unavailable x541
- start / normal: 503 plugin_unavailable x14
- start / burst: 503 plugin_unavailable x156
- ui_jobs / normal: 503 plugin_unavailable x11
- ui_jobs / burst: 503 plugin_unavailable x23
- ui_overview / normal: 503 plugin_unavailable x12
- ui_overview / burst: 503 plugin_unavailable x21
- ui_runs / normal: 503 plugin_unavailable x14
- ui_runs / burst: 503 plugin_unavailable x20

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-dbprof-base1000-db-1 | 96 | 388 | 503 | 602 | 451 | 510 | 502 |
| cronhub-dbprof-base1000-mailpit-1 | 96 | 1 | 6 | 15 | 6 | 10 | 6 |
| cronhub-dbprof-base1000-redis-1 | 96 | 3 | 12 | 13 | 4 | 7 | 4 |
| cronhub-dbprof-base1000-webkit-1 | 96 | 47 | 66 | 77 | 75 | 78 | 76 |
| cronhub-dbprof-base1000-webkit2-1 | 96 | 51 | 69 | 73 | 72 | 77 | 74 |

## Ledger

- executions 1101, targets 3580, attempts 3580, by status map[cancelled:1 failed:247 missed:236 skipped_overlap:52 succeeded:3023 unknown:21]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.02197275 0.022297 1} {cronhub.dispatch succeeded 11 4.6360165 4.825634 1} {cronhub.incidents succeeded 11 0.375737 0.401274 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{1605 23.077176 52.1013106 59.979115} fanout:{395 22.348984 49.588215199999965 59.805424} steady:{897 21.530953 49.35166459999999 59.734549}]
- last claim after tick per tick (seconds): map[burst:{16 56.6212595 59.55638275 59.979115} fanout:{5 58.467074 59.728812600000005 59.805424} steady:{897 21.530953 49.35166459999999 59.734549}]
- unknown after start (seconds): {N:21 P50:150.176721 P95:167.569599 Max:167.808717}
- top statements:
  - 4.5 ms mean, 58 ms max, 135861 calls: `SELECT core_api.machine_require($1)`
  - 1.2 ms mean, 33 ms max, 137718 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 29 ms max, 137736 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.1 ms mean, 78 ms max, 27242 calls: `SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::t`
  - 3.2 ms mean, 24 ms max, 8860 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.0 ms mean, 20 ms max, 862441 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.1 ms mean, 24 ms max, 135863 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 19 ms max, 72740 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
