# nopgss1000: 1000 hosts, 2 replica(s), poll 15s

Window 21:38:00 .. 21:46:00 (UTC). loadgen ch14-1, plugin d7213647c8f4, Webkit 76cd01513760eda734601e9965224473f2fd9528.

27 passed, 14 failed, 5 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=3522 attempts=3522 non-final=53 extra-attempts=0 drained=false by-status=map[cancelled:107 claimed:39 failed:269 missed:130 running:14 skipped_overlap:21 succeeded:2928 unknown:14] | FAIL |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=12 refused=11 accepted=0 inconclusive(5xx, timeout)=1 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=28 not-unknown=14 extra-attempts=0 | FAIL |
| L1-normal | claim p95 normal | <= 250 ms | p95=741 ms p99.9=1057 max=1093 n=19032 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=1059 ms p99.9=1214 max=1263 n=8487 errors=0 | FAIL |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=1093 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=713 ms p99.9=1020 max=1052 n=19316 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=1008 ms p99.9=1158 max=1225 n=10700 errors=0 | FAIL |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=1052 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=961 ms p99.9=1047 max=1059 n=1993 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1087 ms p99.9=1191 max=1231 n=6479 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=1059 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=920 ms p99.9=1056 max=1059 n=848 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=1067 ms p99.9=1183 max=1203 n=2683 errors=0 | FAIL |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=1059 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=30 ms max=52 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=32 ms max=45 n=180 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=29 ms max=43 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=28 ms max=44 n=180 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=28 ms max=43 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=28 ms max=41 n=180 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=16 p50=53.3s p95=59.8s max=59.9s (claim delay p95=48.5s; tick to execution created p95=6.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 96.66 % (3042 of 3147; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=14 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 69538 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=3060 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=45 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x169] | PASS |
| R3-cpu | cronhub-dbprof-nopgss1000-db-1 CPU mean | <= 200 % | mean=563% p95=637% max=682% n=96 rss-max=520 MiB | FAIL |
| R1-cronhub-dbprof-nopgss1000-webkit-1 | cronhub-dbprof-nopgss1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=65% p95=85% max=89% n=96 | PASS |
| R2-cronhub-dbprof-nopgss1000-webkit-1 | cronhub-dbprof-nopgss1000-webkit-1 RSS | <= 1024 MiB | max=78 MiB | PASS |
| R1-cronhub-dbprof-nopgss1000-webkit2-1 | cronhub-dbprof-nopgss1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=69% p95=93% max=108% n=96 | PASS |
| R2-cronhub-dbprof-nopgss1000-webkit2-1 | cronhub-dbprof-nopgss1000-webkit2-1 RSS | <= 1024 MiB | max=75 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.6 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.02401525 0.024086 1} {cronhub.dispatch succeeded 12 3.9405315499999998 4.040477 1} {cronhub.incidents succeeded 12 0.18843244999999997 0.198069 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 2382
- dropped_connections: 28
- enrolled: 1000
- offers_claimed: 3421
- probes: 12
- probes_accepted: 0
- probes_refused: 11
- replica_failovers: 0
- requests_sent: 103893
- results_accepted: 3215
- results_rejected_by_server: 192
- simulated_executions: 3225
- results by status: map[cancelled:4 failed:269 succeeded:2928 unknown:14]
- incidents by kind: map[attempt_failed:83 attempt_unknown:7 tick_missed:23]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1152 | 0 | 165 | 820 | 964 | 1022 | 1035 |
| check | burst | 4026 | 0 | 594 | 958 | 1061 | 1142 | 1217 |
| claim | normal | 19032 | 0 | 96 | 741 | 958 | 1057 | 1093 |
| claim | burst | 8487 | 0 | 468 | 1059 | 1143 | 1214 | 1263 |
| heartbeat | normal | 19316 | 0 | 66 | 713 | 923 | 1020 | 1052 |
| heartbeat | burst | 10700 | 0 | 407 | 1008 | 1084 | 1158 | 1225 |
| probe | normal | 6 | 0 | 15 | 57 | 57 | 57 | 57 |
| probe | burst | 2 | 0 | 12 | 17 | 17 | 17 | 17 |
| renew | normal | 41 | 0 | 93 | 830 | 886 | 886 | 886 |
| renew | burst | 143 | 0 | 540 | 862 | 917 | 946 | 946 |
| result | normal | 848 | 0 | 443 | 920 | 1023 | 1056 | 1059 |
| result | burst | 2683 | 0 | 695 | 1067 | 1142 | 1183 | 1203 |
| start | normal | 800 | 0 | 472 | 961 | 1023 | 1047 | 1059 |
| start | burst | 2310 | 0 | 810 | 1087 | 1148 | 1191 | 1231 |
| ui_jobs | normal | 300 | 0 | 20 | 30 | 41 | 52 | 52 |
| ui_jobs | burst | 180 | 0 | 21 | 32 | 35 | 45 | 45 |
| ui_overview | normal | 300 | 0 | 18 | 28 | 33 | 43 | 43 |
| ui_overview | burst | 180 | 0 | 18 | 28 | 32 | 41 | 41 |
| ui_runs | normal | 300 | 0 | 18 | 29 | 34 | 43 | 43 |
| ui_runs | burst | 180 | 0 | 18 | 28 | 30 | 44 | 44 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x29
- check / burst: 503 plugin_unavailable x614
- claim / normal: 503 plugin_unavailable x20
- claim / burst: 503 plugin_unavailable x237
- heartbeat / normal: 503 plugin_unavailable x142
- heartbeat / burst: 503 plugin_unavailable x1270
- probe / normal: 404 not_found x3, 422 validation_failed x3
- probe / burst: 422 validation_failed x1, 503 plugin_unavailable x1
- renew / burst: 503 plugin_unavailable x4
- result / normal: 409 invalid_state_transition x6, 503 plugin_unavailable x28
- result / burst: 409 invalid_state_transition x163, 503 plugin_unavailable x533
- start / normal: 503 plugin_unavailable x6
- start / burst: 503 plugin_unavailable x177
- ui_jobs / burst: 503 plugin_unavailable x18
- ui_overview / burst: 503 plugin_unavailable x13
- ui_runs / burst: 503 plugin_unavailable x14

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-dbprof-nopgss1000-db-1 | 96 | 563 | 637 | 682 | 458 | 520 | 518 |
| cronhub-dbprof-nopgss1000-mailpit-1 | 96 | 1 | 13 | 17 | 6 | 6 | 6 |
| cronhub-dbprof-nopgss1000-redis-1 | 96 | 4 | 14 | 16 | 4 | 8 | 4 |
| cronhub-dbprof-nopgss1000-webkit-1 | 96 | 65 | 85 | 89 | 72 | 78 | 78 |
| cronhub-dbprof-nopgss1000-webkit2-1 | 96 | 69 | 93 | 108 | 74 | 75 | 74 |

## Ledger

- executions 1043, targets 3522, attempts 3522, by status map[cancelled:107 claimed:39 failed:269 missed:130 running:14 skipped_overlap:21 succeeded:2928 unknown:14]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.02401525 0.024086 1} {cronhub.dispatch succeeded 12 3.9405315499999998 4.040477 1} {cronhub.incidents succeeded 12 0.18843244999999997 0.198069 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{1618 18.790190000000003 48.49231459999999 59.912624} fanout:{404 15.9338005 47.45411444999997 58.370447} steady:{933 15.782492 44.88475599999998 59.976818}]
- last claim after tick per tick (seconds): map[burst:{16 53.2887085 59.758029500000006 59.912624} fanout:{5 50.080856 56.7173466 58.370447} steady:{933 15.782492 44.88475599999998 59.976818}]
- unknown after start (seconds): {N:14 P50:150.07723299999998 P95:150.1757305 Max:150.237344}
- top statements:
  - 4.6 ms mean, 28 ms max, 156553 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 18 ms max, 158619 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 12 ms max, 158634 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 2.5 ms mean, 56 ms max, 32476 calls: `SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::t`
  - 3.6 ms mean, 15 ms max, 8919 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.0 ms mean, 10 ms max, 987091 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.1 ms mean, 7 ms max, 156554 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 11 ms max, 81497 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
