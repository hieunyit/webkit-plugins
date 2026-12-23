# ha: 100 hosts, 2 replica(s), poll 5s

Window 11:43:00 .. 11:53:00 (UTC). loadgen ch14-1, plugin 6e4b8b9250ae, Webkit 725e3a87eda68ae4b713ec78464a80d635b3ec37.

30 passed, 6 failed, 10 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=500 attempts=500 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:42 missed:2 skipped_overlap:2 succeeded:452 unknown:1] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=76 refused=76 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=1 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=494 ms p99.9=997 max=1016 n=2253 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=412 ms p99.9=789 max=877 n=8658 errors=85 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=1016 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=489 ms p99.9=907 max=932 n=779 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=503 ms p99.9=770 max=811 n=3047 errors=64 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=932 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=885 ms p99.9=1211 max=1211 n=65 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=531 ms p99.9=772 max=772 n=1169 errors=1 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=1211 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=536 ms p99.9=582 max=582 n=31 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=482 ms p99.9=773 max=773 n=316 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=582 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=32 ms max=39 n=120 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | no samples | NOT MEASURED |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=33 ms max=92 n=120 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | no samples | NOT MEASURED |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=46 ms max=80 n=120 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | no samples | NOT MEASURED |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=31.4s p95=39.0s max=39.9s (claim delay p95=26.3s; tick to execution created p95=5.6s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (448 of 448; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=1 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 3128 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14-ha-db-1 CPU mean | <= 60 % | mean=300% p95=496% max=520% n=120 rss-max=664 MiB | FAIL |
| R1-cronhub-ch14-ha-webkit-1 | cronhub-ch14-ha-webkit-1 CPU | mean <= 50 % | mean=14% p95=30% max=38% n=102 | PASS |
| R2-cronhub-ch14-ha-webkit-1 | cronhub-ch14-ha-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=72 MiB | NOT MEASURED |
| R1-cronhub-ch14-ha-webkit2-1 | cronhub-ch14-ha-webkit2-1 CPU | mean <= 50 % | mean=15% p95=33% max=39% n=102 | PASS |
| R2-cronhub-ch14-ha-webkit2-1 | cronhub-ch14-ha-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=78 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=8.6 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.015326200000000002 0.015779 1} {cronhub.dispatch succeeded 14 0.46863974999999997 0.497659 1} {cronhub.incidents succeeded 14 0.14808729999999998 0.166689 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 153
- dropped_connections: 1
- enrolled: 100
- offers_claimed: 496
- probes: 76
- probes_accepted: 0
- probes_refused: 76
- replica_failovers: 150
- requests_sent: 22431
- results_accepted: 496
- results_rejected_by_server: 0
- simulated_executions: 496
- results by status: map[cancelled:1 failed:42 succeeded:452 unknown:1]
- incidents by kind: map[attempt_failed:12 attempt_unknown:1 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 34 | 0 | 125 | 288 | 572 | 572 | 572 |
| check | recovery | 824 | 1 | 124 | 441 | 640 | 715 | 723 |
| claim | normal | 2253 | 0 | 156 | 494 | 792 | 997 | 1016 |
| claim | recovery | 8658 | 85 | 148 | 412 | 669 | 789 | 877 |
| heartbeat | normal | 779 | 0 | 130 | 489 | 735 | 907 | 932 |
| heartbeat | recovery | 3047 | 64 | 128 | 503 | 692 | 770 | 811 |
| probe | normal | 12 | 0 | 114 | 167 | 176 | 176 | 176 |
| probe | recovery | 46 | 0 | 103 | 357 | 715 | 715 | 715 |
| renew | normal | 1 | 0 | 106 | 106 | 106 | 106 | 106 |
| renew | recovery | 28 | 0 | 117 | 154 | 235 | 235 | 235 |
| result | normal | 31 | 0 | 146 | 536 | 582 | 582 | 582 |
| result | recovery | 316 | 0 | 152 | 482 | 705 | 773 | 773 |
| start | normal | 30 | 0 | 275 | 885 | 1211 | 1211 | 1211 |
| start | recovery | 317 | 0 | 152 | 531 | 709 | 772 | 772 |
| ui_jobs | normal | 120 | 0 | 14 | 32 | 38 | 39 | 39 |
| ui_jobs | recovery | 480 | 93 | 13 | 29 | 36 | 77 | 77 |
| ui_overview | normal | 120 | 0 | 13 | 46 | 79 | 80 | 80 |
| ui_overview | recovery | 480 | 94 | 12 | 23 | 58 | 77 | 77 |
| ui_runs | normal | 120 | 0 | 20 | 33 | 58 | 92 | 92 |
| ui_runs | recovery | 480 | 94 | 17 | 34 | 45 | 103 | 103 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x1
- claim / recovery: transport x85
- heartbeat / recovery: transport x64
- probe / normal: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x23, 422 validation_failed x23
- ui_jobs / recovery: transport x93
- ui_overview / recovery: transport x94
- ui_runs / recovery: transport x94

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14-ha-db-1 | 120 | 300 | 496 | 520 | 648 | 664 | 424 |
| cronhub-ch14-ha-mailpit-1 | 120 | 1 | 0 | 16 | 6 | 10 | 6 |
| cronhub-ch14-ha-redis-1 | 120 | 4 | 14 | 15 | 4 | 7 | 4 |
| cronhub-ch14-ha-webkit-1 | 102 | 14 | 30 | 38 | 44 | 72 | 36 |
| cronhub-ch14-ha-webkit2-1 | 102 | 15 | 33 | 39 | 42 | 78 | 48 |

## Ledger

- executions 140, targets 500, attempts 500, by status map[cancelled:1 failed:42 missed:2 skipped_overlap:2 succeeded:452 unknown:1]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.015326200000000002 0.015779 1} {cronhub.dispatch succeeded 14 0.46863974999999997 0.497659 1} {cronhub.incidents succeeded 14 0.14808729999999998 0.166689 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 11.941432 26.277224599999997 39.864589} fanout:{63 8.242945 12.7097956 15.422062} steady:{130 8.975216 16.15166735 19.77285}]
- last claim after tick per tick (seconds): map[burst:{3 31.432227 39.0213528 39.864589} fanout:{7 12.600424 15.058816 15.422062} steady:{130 8.975216 16.15166735 19.77285}]
- unknown after start (seconds): {N:1 P50:150.161292 P95:150.161292 Max:150.161292}
- top statements:
  - 8.6 ms mean, 118 ms max, 33538 calls: `SELECT core_api.machine_require($1)`
  - 1.4 ms mean, 61 ms max, 35251 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.8 ms mean, 60 ms max, 35261 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.3 ms mean, 59 ms max, 33540 calls: `SELECT least(c.expires_at, rb.expires_at, p.expires_at) FROM core.machine_credentials c JOIN core.service_accounts sa ON sa.id = c.service_account_id AND sa.sta`
  - 0.4 ms mean, 61 ms max, 16821 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c JOIN core.plugins pl O`
  - 0.0 ms mean, 56 ms max, 208426 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.4 ms mean, 52 ms max, 11276 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 3.8 ms mean, 62 ms max, 1054 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`

## Chaos events

- +2m0s kill webkit2: issued 11:45:00, returned 11:45:01 
- +3m30s start webkit2: issued 11:46:30, returned 11:46:33 
- +6m0s kill webkit: issued 11:49:00, returned 11:49:01 
- +7m30s start webkit: issued 11:50:30, returned 11:50:33 
