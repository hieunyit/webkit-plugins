# ha300t: 300 hosts, 2 replica(s), poll 5s

Window 10:04:00 .. 10:14:00 (UTC). loadgen ch14-2, plugin 36aee681f9cb, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

36 passed, 3 failed, 7 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1180 attempts=1180 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:10 failed:89 missed:6 skipped_overlap:7 succeeded:1060 unknown:8] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=30 refused=30 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=8 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=14 ms p99.9=37 max=148 n=23489 errors=265 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=21 ms p99.9=95 max=135 n=14476 errors=98 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=148 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=13 ms p99.9=31 max=69 n=6184 errors=35 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=15 ms p99.9=93 max=118 n=3909 errors=33 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=69 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=28 ms p99.9=48 max=48 n=713 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=59 ms p99.9=114 max=116 n=3114 errors=17 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=48 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=30 ms p99.9=51 max=51 n=277 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=56 ms p99.9=112 max=115 n=762 errors=2 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=51 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=19 ms max=77 n=360 errors=93 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=20 ms max=34 n=240 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=28 n=360 errors=93 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=22 ms max=38 n=240 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=13 ms max=30 n=360 errors=93 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=15 ms max=25 n=240 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=6 p50=17.3s p95=20.6s max=21.1s (claim delay p95=12.8s; tick to execution created p95=30.6s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1066 of 1066; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=8 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 52924 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=450 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=279 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r6-ha300t-db-1 CPU mean | <= 60 % | mean=78% p95=147% max=283% n=120 rss-max=456 MiB | FAIL |
| R1-cronhub-ch14r6-ha300t-webkit-1 | cronhub-ch14r6-ha300t-webkit-1 CPU | mean <= 50 % | mean=20% p95=58% max=93% n=102 | PASS |
| R2-cronhub-ch14r6-ha300t-webkit-1 | cronhub-ch14r6-ha300t-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=82 MiB | NOT MEASURED |
| R1-cronhub-ch14r6-ha300t-webkit2-1 | cronhub-ch14r6-ha300t-webkit2-1 CPU | mean <= 50 % | mean=42% p95=61% max=141% n=101 | PASS |
| R2-cronhub-ch14r6-ha300t-webkit2-1 | cronhub-ch14r6-ha300t-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=72 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=32 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.2 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.056979100000000005 0.060808 1} {cronhub.dispatch succeeded 15 9.775272199999968 30.677681 2} {cronhub.incidents succeeded 15 0.11708219999999998 0.125751 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 433
- dropped_connections: 8
- enrolled: 300
- offers_claimed: 1157
- probes: 30
- probes_accepted: 0
- probes_refused: 30
- replica_failovers: 450
- requests_sent: 79745
- results_accepted: 1157
- results_rejected_by_server: 0
- simulated_executions: 1157
- results by status: map[failed:89 succeeded:1060 unknown:8]
- incidents by kind: map[attempt_failed:35 attempt_unknown:3 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 433 | 0 | 10 | 14 | 18 | 35 | 35 |
| check | burst | 2274 | 17 | 10 | 17 | 38 | 95 | 106 |
| claim | normal | 23489 | 265 | 9 | 14 | 21 | 37 | 148 |
| claim | burst | 14476 | 98 | 10 | 21 | 45 | 95 | 135 |
| heartbeat | normal | 6184 | 35 | 9 | 13 | 18 | 31 | 69 |
| heartbeat | burst | 3909 | 33 | 9 | 15 | 40 | 93 | 118 |
| probe | normal | 8 | 0 | 8 | 16 | 16 | 16 | 16 |
| probe | burst | 18 | 0 | 7 | 14 | 19 | 19 | 19 |
| renew | normal | 13 | 0 | 17 | 18 | 19 | 19 | 19 |
| renew | burst | 70 | 0 | 14 | 19 | 22 | 23 | 23 |
| result | normal | 277 | 0 | 19 | 30 | 36 | 51 | 51 |
| result | burst | 762 | 2 | 21 | 56 | 100 | 112 | 115 |
| start | normal | 267 | 0 | 17 | 28 | 38 | 48 | 48 |
| start | burst | 770 | 0 | 18 | 59 | 95 | 114 | 116 |
| ui_jobs | normal | 360 | 93 | 13 | 19 | 22 | 77 | 77 |
| ui_jobs | burst | 240 | 0 | 13 | 20 | 25 | 34 | 34 |
| ui_overview | normal | 360 | 93 | 8 | 13 | 18 | 30 | 30 |
| ui_overview | burst | 240 | 0 | 8 | 15 | 23 | 25 | 25 |
| ui_runs | normal | 360 | 93 | 11 | 18 | 20 | 28 | 28 |
| ui_runs | burst | 240 | 0 | 12 | 22 | 32 | 38 | 38 |

## Non-2xx responses by operation, class and code

- check / burst: transport x17
- claim / normal: transport x265
- claim / burst: transport x98
- heartbeat / normal: transport x35
- heartbeat / burst: transport x33
- probe / normal: 404 not_found x4, 422 validation_failed x4
- probe / burst: 404 not_found x9, 422 validation_failed x9
- result / burst: transport x2
- ui_jobs / normal: transport x93
- ui_overview / normal: transport x93
- ui_runs / normal: transport x93

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r6-ha300t-db-1 | 120 | 78 | 147 | 283 | 435 | 456 | 295 |
| cronhub-ch14r6-ha300t-mailpit-1 | 120 | 1 | 14 | 17 | 5 | 9 | 6 |
| cronhub-ch14r6-ha300t-redis-1 | 120 | 5 | 15 | 18 | 4 | 8 | 4 |
| cronhub-ch14r6-ha300t-webkit-1 | 102 | 20 | 58 | 93 | 56 | 82 | 40 |
| cronhub-ch14r6-ha300t-webkit2-1 | 101 | 42 | 61 | 141 | 55 | 72 | 66 |

## Ledger

- executions 412, targets 1180, attempts 1180, by status map[cancelled:10 failed:89 missed:6 skipped_overlap:7 succeeded:1060 unknown:8]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.056979100000000005 0.060808 1} {cronhub.dispatch succeeded 15 9.775272199999968 30.677681 2} {cronhub.incidents succeeded 15 0.11708219999999998 0.125751 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{510 4.417242 12.8089199 21.068794} fanout:{156 3.9992025 10.88007975 16.132298} steady:{390 3.8132175 32.35701244999999 35.174799}]
- last claim after tick per tick (seconds): map[burst:{6 17.299809 20.64253725 21.068794} fanout:{6 10.9892255 15.920433 16.132298} steady:{390 3.8132175 32.35701244999999 35.174799}]
- unknown after start (seconds): {N:8 P50:150.02358850000002 P95:150.02594455 Max:150.026479}
- top statements:
  - 1.0 ms mean, 27 ms max, 59139 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 8 ms max, 54078 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.3 ms mean, 62 ms max, 42965 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 1.9 ms mean, 19 ms max, 3145 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 3 ms max, 59151 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 4 ms max, 59140 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.1 ms mean, 5 ms max, 59140 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 4.2 ms mean, 27 ms max, 588 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
