# ha300: 300 hosts, 2 replica(s), poll 5s

Window 01:25:00 .. 01:37:00 (UTC). loadgen ch14-2, plugin 1f3c2a53ad99, Webkit c20e9696dc9c291afe0ee60f8227e7035c794ea0.

32 passed, 2 failed, 10 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1606 attempts=1606 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:16 failed:134 missed:34 skipped_overlap:23 succeeded:1389 unknown:10] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=52 refused=52 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=10 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | no samples | NOT MEASURED |
| L1-burst | claim p95 burst | <= 1000 ms | p95=27 ms p99.9=104 max=150 n=12621 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=28 ms p99.9=388 max=495 n=32464 errors=274 | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | no samples | NOT MEASURED |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=21 ms p99.9=83 max=117 n=3358 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=29 ms p99.9=397 max=473 n=8672 errors=145 | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=74 ms p99.9=134 max=134 n=2245 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=368 ms p99.9=484 max=490 n=3095 errors=28 | PASS |
| L4-normal | result p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L4-burst | result p95 burst | <= 1000 ms | p95=81 ms p99.9=145 max=145 n=468 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=377 ms p99.9=489 max=491 n=937 errors=3 | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | no samples | NOT MEASURED |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=22 ms max=30 n=206 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | no samples | NOT MEASURED |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=24 ms max=46 n=206 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | no samples | NOT MEASURED |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=16 ms max=24 n=206 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=17.8s p95=20.1s max=20.8s (claim delay p95=12.7s; tick to execution created p95=60.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 98.05 % (1411 of 1439; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=10 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 18692 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r5-ha300-db-1 CPU mean | <= 60 % | mean=72% p95=134% max=227% n=144 rss-max=430 MiB | FAIL |
| R1-cronhub-ch14r5-ha300-webkit-1 | cronhub-ch14r5-ha300-webkit-1 CPU | mean <= 50 % | mean=29% p95=65% max=117% n=125 | PASS |
| R2-cronhub-ch14r5-ha300-webkit-1 | cronhub-ch14r5-ha300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=73 MiB | NOT MEASURED |
| R1-cronhub-ch14r5-ha300-webkit2-1 | cronhub-ch14r5-ha300-webkit2-1 CPU | mean <= 50 % | mean=40% p95=77% max=134% n=125 | PASS |
| R2-cronhub-ch14r5-ha300-webkit2-1 | cronhub-ch14r5-ha300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=95 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.9 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.029155099999999996 0.03057 1} {cronhub.dispatch succeeded 17 64.96721779999977 320.155273 2} {cronhub.incidents succeeded 17 0.14602579999999998 0.169429 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit2 killed at 01:27:00: 39.2 -> 81.2 req/s (x2.07) | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit killed at 01:31:00: 0.0 -> 81.3 req/s (x81331.73) | PASS |

## Client counters

- cycle_backoffs: 458
- dropped_connections: 10
- enrolled: 300
- offers_claimed: 1537
- probes: 52
- probes_accepted: 0
- probes_refused: 52
- replica_failovers: 450
- requests_sent: 89785
- results_accepted: 1533
- results_rejected_by_server: 4
- simulated_executions: 1533
- results by status: map[failed:134 succeeded:1389 unknown:10]
- incidents by kind: map[attempt_failed:36 attempt_unknown:4 tick_missed:6]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | burst | 1728 | 0 | 14 | 23 | 45 | 109 | 123 |
| check | recovery | 2103 | 28 | 14 | 183 | 360 | 450 | 481 |
| claim | burst | 12621 | 0 | 14 | 27 | 51 | 104 | 150 |
| claim | recovery | 32464 | 274 | 14 | 28 | 170 | 388 | 495 |
| heartbeat | burst | 3358 | 0 | 13 | 21 | 28 | 83 | 117 |
| heartbeat | recovery | 8672 | 145 | 14 | 29 | 269 | 397 | 473 |
| probe | burst | 12 | 0 | 10 | 16 | 27 | 27 | 27 |
| probe | recovery | 34 | 0 | 7 | 13 | 18 | 18 | 18 |
| renew | burst | 69 | 0 | 18 | 25 | 33 | 36 | 36 |
| renew | recovery | 52 | 0 | 19 | 34 | 39 | 45 | 45 |
| result | burst | 468 | 0 | 34 | 81 | 119 | 145 | 145 |
| result | recovery | 937 | 3 | 40 | 377 | 470 | 489 | 491 |
| start | burst | 448 | 0 | 32 | 74 | 118 | 134 | 134 |
| start | recovery | 940 | 0 | 50 | 368 | 466 | 484 | 490 |
| ui_jobs | burst | 206 | 0 | 14 | 22 | 25 | 30 | 30 |
| ui_jobs | recovery | 514 | 95 | 14 | 24 | 30 | 109 | 109 |
| ui_overview | burst | 206 | 0 | 9 | 16 | 20 | 24 | 24 |
| ui_overview | recovery | 514 | 95 | 9 | 17 | 25 | 30 | 30 |
| ui_runs | burst | 206 | 0 | 12 | 24 | 31 | 46 | 46 |
| ui_runs | recovery | 514 | 95 | 12 | 19 | 26 | 34 | 34 |

## Non-2xx responses by operation, class and code

- check / recovery: 503 plugin_unavailable x6, transport x28
- claim / recovery: 503 plugin_unavailable x16, transport x274
- heartbeat / recovery: 503 plugin_unavailable x4, transport x145
- probe / burst: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x17, 422 validation_failed x17
- result / recovery: 409 invalid_state_transition x4, 503 plugin_unavailable x15, transport x3
- start / recovery: 503 plugin_unavailable x4
- ui_jobs / recovery: transport x95
- ui_overview / recovery: transport x95
- ui_runs / recovery: 503 plugin_unavailable x1, transport x95

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r5-ha300-db-1 | 144 | 72 | 134 | 227 | 422 | 430 | 307 |
| cronhub-ch14r5-ha300-mailpit-1 | 144 | 1 | 9 | 15 | 7 | 7 | 7 |
| cronhub-ch14r5-ha300-migrate-1 | 2 | 0 | 0 | 0 | 0 | 0 | 0 |
| cronhub-ch14r5-ha300-redis-1 | 144 | 4 | 14 | 16 | 4 | 8 | 4 |
| cronhub-ch14r5-ha300-webkit-1 | 125 | 29 | 65 | 117 | 58 | 73 | 39 |
| cronhub-ch14r5-ha300-webkit2-1 | 125 | 40 | 77 | 134 | 55 | 95 | 70 |

## Ledger

- executions 483, targets 1606, attempts 1606, by status map[cancelled:16 failed:134 missed:34 skipped_overlap:23 succeeded:1389 unknown:10]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.029155099999999996 0.03057 1} {cronhub.dispatch succeeded 17 64.96721779999977 320.155273 2} {cronhub.incidents succeeded 17 0.14602579999999998 0.169429 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 4.145587 12.665519399999999 20.80032} fanout:{208 4.084770499999999 11.186074099999997 21.247622} steady:{422 3.532657 10.85427985 16.053475}]
- last claim after tick per tick (seconds): map[burst:{9 17.824094 20.0595444 20.80032} fanout:{8 11.282157999999999 19.119396599999998 21.247622} steady:{422 3.532657 10.85427985 16.053475}]
- unknown after start (seconds): {N:10 P50:150.0346835 P95:150.04589705 Max:150.048809}
- top statements:
  - 1.1 ms mean, 25 ms max, 70095 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 18 ms max, 72337 calls: `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id,name FROM g UNION ALL SELECT scope_id AS id,scope`
  - 0.4 ms mean, 51 ms max, 50139 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 10 ms max, 70197 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.2 ms mean, 9 ms max, 72353 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.1 ms mean, 10 ms max, 70095 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.9 ms mean, 22 ms max, 4189 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 7 ms max, 70126 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`

## Chaos events

- +2m0s kill webkit2: issued 01:27:00, returned 01:27:01 
- +3m30s start webkit2: issued 01:28:30, returned 01:28:33 
- +6m0s kill webkit: issued 01:31:00, returned 01:31:00 
- +7m30s start webkit: issued 01:32:30, returned 01:32:33 
