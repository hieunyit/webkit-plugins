# rerun-run300: 300 hosts, 2 replica(s), poll 10s

Window 16:37:00 .. 16:47:00 (UTC). loadgen ch14-1, plugin a46e6adae1ca, Webkit 76cd01513760eda734601e9965224473f2fd9528.

41 passed, 2 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1500 attempts=1500 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:3 failed:110 missed:5 skipped_overlap:16 succeeded:1354 unknown:12] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=50 refused=50 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=12 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=139 ms p99.9=263 max=378 n=5264 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=216 ms p99.9=362 max=409 n=1597 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=137 ms p99.9=847 max=1175 n=10132 errors=52 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=378 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=91 ms p99.9=199 max=232 n=2653 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=127 ms p99.9=309 max=333 n=891 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=108 ms p99.9=652 max=789 n=5351 errors=23 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=232 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=148 ms p99.9=182 max=182 n=313 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=220 ms p99.9=374 max=374 n=1105 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=661 ms p99.9=1168 max=1191 n=2441 errors=28 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=182 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=143 ms p99.9=191 max=191 n=129 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=250 ms p99.9=369 max=369 n=322 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=605 ms p99.9=1193 max=1233 n=584 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=191 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=32 ms max=57 n=180 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=32 ms max=35 n=60 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=30 ms max=55 n=180 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=34 ms max=44 n=60 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=30 ms max=41 n=180 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=29 ms max=44 n=60 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=38.9s p95=47.3s max=47.3s (claim delay p95=33.0s; tick to execution created p95=8.6s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1337 of 1337; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=12 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 12274 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r-rerun-run300-db-1 CPU mean | <= 60 % | mean=192% p95=327% max=367% n=120 rss-max=396 MiB | FAIL |
| R1-cronhub-ch14r-rerun-run300-webkit-1 | cronhub-ch14r-rerun-run300-webkit-1 CPU | mean <= 50 % | mean=26% p95=44% max=81% n=120 | PASS |
| R2-cronhub-ch14r-rerun-run300-webkit-1 | cronhub-ch14r-rerun-run300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=57 MiB | NOT MEASURED |
| R1-cronhub-ch14r-rerun-run300-webkit2-1 | cronhub-ch14r-rerun-run300-webkit2-1 CPU | mean <= 50 % | mean=19% p95=40% max=84% n=120 | PASS |
| R2-cronhub-ch14r-rerun-run300-webkit2-1 | cronhub-ch14r-rerun-run300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=78 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=32 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.6 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0104603 0.010715 1} {cronhub.dispatch succeeded 15 1.3727096999999993 1.820737 1} {cronhub.incidents succeeded 15 0.1056665 0.105908 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 75
- dropped_connections: 12
- enrolled: 300
- offers_claimed: 1478
- probes: 50
- probes_accepted: 0
- probes_refused: 50
- replica_failovers: 103
- requests_sent: 46175
- results_accepted: 1478
- results_rejected_by_server: 0
- simulated_executions: 1478
- results by status: map[cancelled:2 failed:110 succeeded:1354 unknown:12]
- incidents by kind: map[attempt_failed:30 attempt_unknown:4 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 189 | 0 | 43 | 113 | 140 | 182 | 182 |
| check | burst | 734 | 0 | 47 | 157 | 232 | 331 | 344 |
| check | recovery | 1819 | 28 | 42 | 136 | 787 | 1020 | 1135 |
| claim | normal | 5264 | 0 | 68 | 139 | 198 | 263 | 378 |
| claim | burst | 1597 | 0 | 84 | 216 | 287 | 362 | 409 |
| claim | recovery | 10132 | 52 | 72 | 137 | 463 | 847 | 1175 |
| heartbeat | normal | 2653 | 0 | 41 | 91 | 146 | 199 | 232 |
| heartbeat | burst | 891 | 0 | 45 | 127 | 200 | 309 | 333 |
| heartbeat | recovery | 5351 | 23 | 39 | 108 | 464 | 652 | 789 |
| probe | normal | 12 | 0 | 21 | 46 | 96 | 96 | 96 |
| probe | recovery | 26 | 0 | 22 | 45 | 89 | 89 | 89 |
| renew | normal | 5 | 0 | 49 | 78 | 78 | 78 | 78 |
| renew | burst | 20 | 0 | 47 | 69 | 79 | 79 | 79 |
| renew | recovery | 63 | 0 | 45 | 125 | 127 | 131 | 131 |
| result | normal | 129 | 0 | 64 | 143 | 190 | 191 | 191 |
| result | burst | 322 | 0 | 84 | 250 | 290 | 369 | 369 |
| result | recovery | 584 | 0 | 66 | 605 | 1091 | 1193 | 1233 |
| start | normal | 119 | 0 | 66 | 148 | 163 | 178 | 178 |
| start | burst | 351 | 0 | 84 | 220 | 306 | 374 | 374 |
| start | recovery | 559 | 0 | 66 | 661 | 991 | 1168 | 1191 |
| ui_jobs | normal | 180 | 0 | 17 | 32 | 37 | 57 | 57 |
| ui_jobs | burst | 60 | 0 | 18 | 32 | 34 | 35 | 35 |
| ui_jobs | recovery | 360 | 3 | 18 | 29 | 38 | 57 | 57 |
| ui_overview | normal | 180 | 0 | 15 | 30 | 34 | 41 | 41 |
| ui_overview | burst | 60 | 0 | 17 | 29 | 33 | 44 | 44 |
| ui_overview | recovery | 360 | 3 | 15 | 27 | 37 | 42 | 42 |
| ui_runs | normal | 180 | 0 | 16 | 30 | 45 | 55 | 55 |
| ui_runs | burst | 60 | 0 | 18 | 34 | 43 | 44 | 44 |
| ui_runs | recovery | 360 | 3 | 17 | 28 | 37 | 41 | 41 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x28
- claim / recovery: transport x52
- heartbeat / recovery: transport x23
- probe / normal: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x13, 422 validation_failed x13
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r-rerun-run300-db-1 | 120 | 192 | 327 | 367 | 370 | 396 | 278 |
| cronhub-ch14r-rerun-run300-mailpit-1 | 120 | 1 | 2 | 14 | 6 | 6 | 6 |
| cronhub-ch14r-rerun-run300-redis-1 | 120 | 4 | 13 | 14 | 5 | 9 | 5 |
| cronhub-ch14r-rerun-run300-webkit-1 | 120 | 26 | 44 | 81 | 52 | 57 | 52 |
| cronhub-ch14r-rerun-run300-webkit2-1 | 120 | 19 | 40 | 84 | 51 | 78 | 48 |

## Ledger

- executions 406, targets 1500, attempts 1500, by status map[cancelled:3 failed:110 missed:5 skipped_overlap:16 succeeded:1354 unknown:12]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0104603 0.010715 1} {cronhub.dispatch succeeded 15 1.3727096999999993 1.820737 1} {cronhub.incidents succeeded 15 0.1056665 0.105908 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 14.929982 33.03282899999997 47.348812} fanout:{182 13.0834415 27.37562909999999 41.031525} steady:{390 12.447061 24.39794015 31.051665}]
- last claim after tick per tick (seconds): map[burst:{9 38.931212 47.3414572 47.348812} fanout:{7 26.136851 37.58895149999999 41.031525} steady:{390 12.447061 24.39794015 31.051665}]
- unknown after start (seconds): {N:12 P50:150.06543299999998 P95:150.07125 Max:150.072845}
- top statements:
  - 4.6 ms mean, 49 ms max, 67673 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 24 ms max, 69803 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 18 ms max, 69817 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.0 ms mean, 21 ms max, 19070 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 0.0 ms mean, 14 ms max, 424211 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 3.6 ms mean, 35 ms max, 3132 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 13 ms max, 67671 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.1 ms mean, 18 ms max, 67673 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +4m0s restart webkit2: issued 16:41:00, returned 16:41:02 
- +7m0s restart webkit: issued 16:44:00, returned 16:44:01 
