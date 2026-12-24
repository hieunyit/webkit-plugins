# ha300: 300 hosts, 2 replica(s), poll 10s

Window 09:23:00 .. 09:35:00 (UTC). loadgen ch14-1, plugin 09183e34b8b0, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

36 passed, 2 failed, 10 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1590 attempts=1590 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:125 missed:10 skipped_overlap:14 succeeded:1428 unknown:12] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=58 refused=57 accepted=0 inconclusive(5xx, timeout)=1 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=12 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=22 ms p99.9=44 max=54 n=6146 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=41 ms p99.9=1828 max=2044 n=14187 errors=172 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=54 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=18 ms p99.9=26 max=40 n=3093 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=27 ms p99.9=1017 max=1599 n=7726 errors=272 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=40 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=33 ms p99.9=47 max=47 n=366 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=1506 ms p99.9=1897 max=1909 n=3572 errors=5 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=47 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=37 ms p99.9=44 max=44 n=148 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=673 ms p99.9=1730 max=1873 n=1015 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=44 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=17 ms max=23 n=206 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | no samples | NOT MEASURED |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=14 ms max=19 n=206 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | no samples | NOT MEASURED |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=13 ms max=17 n=206 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | no samples | NOT MEASURED |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=9 p50=41.5s p95=49.6s max=51.0s (claim delay p95=30.9s; tick to execution created p95=10.2s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1423 of 1423; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=12 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 9753 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r2-ha300-db-1 CPU mean | <= 60 % | mean=63% p95=148% max=293% n=144 rss-max=443 MiB | FAIL |
| R1-cronhub-ch14r2-ha300-webkit-1 | cronhub-ch14r2-ha300-webkit-1 CPU | mean <= 50 % | mean=21% p95=58% max=115% n=126 | PASS |
| R2-cronhub-ch14r2-ha300-webkit-1 | cronhub-ch14r2-ha300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=83 MiB | NOT MEASURED |
| R1-cronhub-ch14r2-ha300-webkit2-1 | cronhub-ch14r2-ha300-webkit2-1 CPU | mean <= 50 % | mean=29% p95=77% max=89% n=126 | PASS |
| R2-cronhub-ch14r2-ha300-webkit2-1 | cronhub-ch14r2-ha300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=84 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=2.3 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.027282799999999996 0.028856 1} {cronhub.dispatch succeeded 17 0.8258681999999998 0.993973 1} {cronhub.incidents succeeded 17 0.13143359999999996 0.165908 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit2 killed at 09:25:00: 22.4 -> 42.1 req/s (x1.88) | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit killed at 09:29:00: 0.0 -> 40.5 req/s (x40516.76) | PASS |

## Client counters

- cycle_backoffs: 582
- dropped_connections: 12
- enrolled: 300
- offers_claimed: 1570
- probes: 58
- probes_accepted: 0
- probes_refused: 57
- replica_failovers: 450
- requests_sent: 51908
- results_accepted: 1565
- results_rejected_by_server: 5
- simulated_executions: 1565
- results by status: map[failed:125 succeeded:1428 unknown:12]
- incidents by kind: map[attempt_failed:37 attempt_unknown:3 tick_missed:3]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 212 | 0 | 14 | 20 | 21 | 22 | 22 |
| check | recovery | 2520 | 5 | 15 | 101 | 599 | 1593 | 1895 |
| claim | normal | 6146 | 0 | 14 | 22 | 33 | 44 | 54 |
| claim | recovery | 14187 | 172 | 15 | 41 | 731 | 1828 | 2044 |
| heartbeat | normal | 3093 | 0 | 14 | 18 | 22 | 26 | 40 |
| heartbeat | recovery | 7726 | 272 | 15 | 27 | 566 | 1017 | 1599 |
| probe | normal | 12 | 0 | 7 | 11 | 13 | 13 | 13 |
| probe | recovery | 38 | 1 | 9 | 14 | 30 | 30 | 30 |
| renew | normal | 5 | 0 | 19 | 25 | 25 | 25 | 25 |
| renew | recovery | 78 | 0 | 19 | 26 | 27 | 27 | 27 |
| result | normal | 148 | 0 | 28 | 37 | 42 | 44 | 44 |
| result | recovery | 1015 | 0 | 31 | 673 | 1546 | 1730 | 1873 |
| start | normal | 149 | 0 | 25 | 33 | 38 | 47 | 47 |
| start | recovery | 974 | 0 | 31 | 1506 | 1742 | 1897 | 1909 |
| ui_jobs | normal | 206 | 0 | 12 | 17 | 20 | 23 | 23 |
| ui_jobs | recovery | 514 | 94 | 12 | 18 | 23 | 69 | 69 |
| ui_overview | normal | 206 | 0 | 8 | 13 | 16 | 17 | 17 |
| ui_overview | recovery | 514 | 94 | 8 | 14 | 19 | 22 | 22 |
| ui_runs | normal | 206 | 0 | 10 | 14 | 16 | 19 | 19 |
| ui_runs | recovery | 514 | 94 | 11 | 19 | 28 | 38 | 38 |

## Non-2xx responses by operation, class and code

- check / recovery: 503 plugin_unavailable x25, transport x5
- claim / recovery: 503 plugin_unavailable x50, transport x172
- heartbeat / recovery: 503 plugin_unavailable x47, transport x272
- probe / normal: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x18, 422 validation_failed x19, transport x1
- result / recovery: 409 invalid_state_transition x5, 503 plugin_unavailable x39
- start / recovery: 503 plugin_unavailable x5
- ui_jobs / recovery: transport x94
- ui_overview / recovery: transport x94
- ui_runs / recovery: transport x94

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r2-ha300-db-1 | 144 | 63 | 148 | 293 | 434 | 443 | 287 |
| cronhub-ch14r2-ha300-mailpit-1 | 144 | 2 | 14 | 19 | 6 | 10 | 6 |
| cronhub-ch14r2-ha300-redis-1 | 144 | 4 | 15 | 16 | 4 | 8 | 4 |
| cronhub-ch14r2-ha300-webkit-1 | 126 | 21 | 58 | 115 | 56 | 83 | 40 |
| cronhub-ch14r2-ha300-webkit2-1 | 126 | 29 | 77 | 89 | 54 | 84 | 66 |

## Ledger

- executions 467, targets 1590, attempts 1590, by status map[cancelled:1 failed:125 missed:10 skipped_overlap:14 succeeded:1428 unknown:12]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.027282799999999996 0.028856 1} {cronhub.dispatch succeeded 17 0.8258681999999998 0.993973 1} {cronhub.incidents succeeded 17 0.13143359999999996 0.165908 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{765 16.410008 30.87189159999999 50.974297} fanout:{208 16.0583745 34.484083049999995 47.570318} steady:{450 13.3757525 29.15848229999996 38.552198}]
- last claim after tick per tick (seconds): map[burst:{9 41.541139 49.5646842 50.974297} fanout:{8 30.37884 44.11928474999999 47.570318} steady:{450 13.3757525 29.15848229999996 38.552198}]
- unknown after start (seconds): {N:12 P50:150.0323255 P95:150.03818855 Max:150.039552}
- top statements:
  - 2.3 ms mean, 245 ms max, 21692 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 1.1 ms mean, 132 ms max, 38042 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 12 ms max, 78306 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.2 ms mean, 8 ms max, 78322 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 5 ms max, 38265 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 1.9 ms mean, 23 ms max, 3391 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 3 ms max, 38044 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.1 ms mean, 6 ms max, 38044 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +2m0s kill webkit2: issued 09:25:00, returned 09:25:00 
- +3m30s start webkit2: issued 09:26:30, returned 09:26:33 
- +6m0s kill webkit: issued 09:29:00, returned 09:29:00 
- +7m30s start webkit: issued 09:30:30, returned 09:30:33 
