# ha300: 300 hosts, 2 replica(s), poll 5s

Window 13:50:00 .. 14:02:00 (UTC). loadgen ch14-2, plugin fe84b4fb6b8b, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

33 passed, 3 failed, 9 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1560 attempts=1560 non-final=0 extra-attempts=0 drained=true by-status=map[failed:102 missed:366 skipped_overlap:8 succeeded:1078 unknown:6] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=38 refused=38 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=6 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=18 ms p99.9=18 max=18 n=1 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=32 ms p99.9=696 max=773 n=12912 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=30 ms p99.9=466 max=549 n=32873 errors=335 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=18 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | no samples | NOT MEASURED |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=30 ms p99.9=666 max=687 n=3425 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=29 ms p99.9=460 max=512 n=8576 errors=93 | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=548 ms p99.9=724 max=724 n=1608 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=437 ms p99.9=524 max=524 n=2157 errors=20 | PASS |
| L4-normal | result p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L4-burst | result p95 burst | <= 1000 ms | p95=513 ms p99.9=720 max=720 n=411 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=418 ms p99.9=519 max=522 n=677 errors=1 | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | no samples | NOT MEASURED |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=20 ms max=27 n=206 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | no samples | NOT MEASURED |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=26 ms max=39 n=206 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | no samples | NOT MEASURED |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=15 ms max=18 n=206 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=6 p50=25.5s p95=31.7s max=32.8s (claim delay p95=23.3s; tick to execution created p95=66.5s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 77.74 % (1086 of 1397; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=6 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 18357 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r3-ha300-db-1 CPU mean | <= 60 % | mean=90% p95=186% max=462% n=144 rss-max=442 MiB | FAIL |
| R1-cronhub-ch14r3-ha300-webkit-1 | cronhub-ch14r3-ha300-webkit-1 CPU | mean <= 50 % | mean=35% p95=76% max=144% n=126 | PASS |
| R2-cronhub-ch14r3-ha300-webkit-1 | cronhub-ch14r3-ha300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=78 MiB | NOT MEASURED |
| R1-cronhub-ch14r3-ha300-webkit2-1 | cronhub-ch14r3-ha300-webkit2-1 CPU | mean <= 50 % | mean=45% p95=83% max=97% n=126 | PASS |
| R2-cronhub-ch14r3-ha300-webkit2-1 | cronhub-ch14r3-ha300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=78 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=33 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=2.0 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.025115600000000002 0.025205 1} {cronhub.dispatch succeeded 17 1.5306868 1.539958 1} {cronhub.incidents succeeded 17 0.14099299999999995 0.187301 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit2 killed at 13:52:00: 40.6 -> 82.2 req/s (x2.03) | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit killed at 13:56:00: 0.0 -> 81.7 req/s (x81667.49) | PASS |

## Client counters

- cycle_backoffs: 468
- dropped_connections: 6
- enrolled: 300
- offers_claimed: 1191
- probes: 38
- probes_accepted: 0
- probes_refused: 38
- replica_failovers: 449
- requests_sent: 85282
- results_accepted: 1186
- results_rejected_by_server: 5
- simulated_executions: 1186
- results by status: map[failed:102 succeeded:1078 unknown:6]
- incidents by kind: map[attempt_failed:35 attempt_unknown:3 tick_missed:9]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | burst | 1156 | 0 | 18 | 224 | 507 | 700 | 702 |
| check | recovery | 1460 | 20 | 17 | 80 | 442 | 502 | 504 |
| claim | normal | 1 | 0 | 18 | 18 | 18 | 18 | 18 |
| claim | burst | 12912 | 0 | 16 | 32 | 337 | 696 | 773 |
| claim | recovery | 32873 | 335 | 16 | 30 | 70 | 466 | 549 |
| heartbeat | burst | 3425 | 0 | 16 | 30 | 410 | 666 | 687 |
| heartbeat | recovery | 8576 | 93 | 16 | 29 | 75 | 460 | 512 |
| probe | burst | 8 | 0 | 10 | 40 | 40 | 40 | 40 |
| probe | recovery | 30 | 0 | 7 | 20 | 21 | 21 | 21 |
| renew | burst | 36 | 0 | 21 | 30 | 45 | 45 | 45 |
| renew | recovery | 42 | 0 | 21 | 34 | 49 | 49 | 49 |
| result | burst | 411 | 0 | 39 | 513 | 650 | 720 | 720 |
| result | recovery | 677 | 1 | 36 | 418 | 507 | 519 | 522 |
| start | burst | 416 | 0 | 45 | 548 | 685 | 724 | 724 |
| start | recovery | 655 | 0 | 40 | 437 | 504 | 524 | 524 |
| ui_jobs | burst | 206 | 0 | 13 | 20 | 22 | 27 | 27 |
| ui_jobs | recovery | 514 | 95 | 13 | 21 | 31 | 70 | 70 |
| ui_overview | burst | 206 | 0 | 9 | 15 | 18 | 18 | 18 |
| ui_overview | recovery | 514 | 95 | 9 | 16 | 21 | 34 | 34 |
| ui_runs | burst | 206 | 0 | 13 | 26 | 33 | 39 | 39 |
| ui_runs | recovery | 514 | 95 | 12 | 20 | 25 | 38 | 38 |

## Non-2xx responses by operation, class and code

- check / recovery: 503 plugin_unavailable x3, transport x20
- claim / recovery: 503 plugin_unavailable x18, transport x335
- heartbeat / recovery: 503 plugin_unavailable x5, transport x93
- probe / burst: 404 not_found x4, 422 validation_failed x4
- probe / recovery: 404 not_found x15, 422 validation_failed x15
- result / recovery: 409 invalid_state_transition x5, 503 plugin_unavailable x16, transport x1
- start / recovery: 503 plugin_unavailable x5
- ui_jobs / recovery: transport x95
- ui_overview / recovery: 503 plugin_unavailable x1, transport x95
- ui_runs / recovery: transport x95

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r3-ha300-db-1 | 144 | 90 | 186 | 462 | 423 | 442 | 330 |
| cronhub-ch14r3-ha300-mailpit-1 | 144 | 1 | 15 | 18 | 5 | 9 | 6 |
| cronhub-ch14r3-ha300-redis-1 | 144 | 5 | 14 | 17 | 4 | 8 | 4 |
| cronhub-ch14r3-ha300-webkit-1 | 126 | 35 | 76 | 144 | 56 | 78 | 42 |
| cronhub-ch14r3-ha300-webkit2-1 | 126 | 45 | 83 | 97 | 52 | 78 | 67 |

## Ledger

- executions 466, targets 1560, attempts 1560, by status map[failed:102 missed:366 skipped_overlap:8 succeeded:1078 unknown:6]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.025115600000000002 0.025205 1} {cronhub.dispatch succeeded 17 1.5306868 1.539958 1} {cronhub.incidents succeeded 17 0.14099299999999995 0.187301 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{510 12.903738 23.305534499999997 32.804425} fanout:{156 11.9482575 18.721413 24.932827} steady:{420 11.9081295 19.502602699999983 30.334913}]
- last claim after tick per tick (seconds): map[burst:{6 25.5004585 31.6827545 32.804425} fanout:{6 18.415731 24.000227 24.932827} steady:{420 11.9081295 19.502602699999983 30.334913}]
- unknown after start (seconds): {N:6 P50:150.042422 P95:150.06804025 Max:150.072545}
- top statements:
  - 1.1 ms mean, 118 ms max, 63811 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 13 ms max, 129710 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 108 ms max, 46782 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 8 ms max, 129726 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 5 ms max, 63901 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 8 ms max, 63811 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 2.0 ms mean, 21 ms max, 3232 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 9 ms max, 63812 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +2m0s kill webkit2: issued 13:52:00, returned 13:52:00 
- +3m30s start webkit2: issued 13:53:30, returned 13:53:33 
- +6m0s kill webkit: issued 13:56:00, returned 13:56:01 
- +7m30s start webkit: issued 13:57:30, returned 13:57:33 
