# base300: 300 hosts, 2 replica(s), poll 5s

Window 13:30:00 .. 13:40:00 (UTC). loadgen ch14-2, plugin 575e564fdc36+dirty, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

42 passed, 1 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1175 attempts=1175 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:5 failed:103 missed:5 skipped_overlap:8 succeeded:1046 unknown:8] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=42 refused=42 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=8 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=14 ms p99.9=33 max=53 n=7888 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=37 ms p99.9=129 max=162 n=7307 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=17 ms p99.9=45 max=135 n=22896 errors=127 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=53 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=13 ms p99.9=22 max=26 n=2008 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=22 ms p99.9=89 max=101 n=2075 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=14 ms p99.9=31 max=86 n=5986 errors=42 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=26 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=27 ms p99.9=29 max=29 n=222 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=79 ms p99.9=102 max=102 n=1575 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=32 ms p99.9=50 max=62 n=2008 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=29 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=26 ms p99.9=32 max=32 n=91 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=66 ms p99.9=121 max=121 n=384 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=33 ms p99.9=64 max=77 n=563 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=32 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=18 ms max=22 n=120 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=19 ms max=29 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=16 ms max=20 n=120 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=26 ms max=40 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=13 ms max=26 n=120 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=13 ms max=18 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=6 p50=14.8s p95=19.6s max=20.6s (claim delay p95=12.6s; tick to execution created p95=2.7s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (1061 of 1061; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=8 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 21550 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-e1-base300-db-1 CPU mean | <= 60 % | mean=83% p95=160% max=293% n=120 rss-max=473 MiB | FAIL |
| R1-cronhub-e1-base300-webkit-1 | cronhub-e1-base300-webkit-1 CPU | mean <= 50 % | mean=28% p95=45% max=106% n=120 | PASS |
| R2-cronhub-e1-base300-webkit-1 | cronhub-e1-base300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=94 MiB | NOT MEASURED |
| R1-cronhub-e1-base300-webkit2-1 | cronhub-e1-base300-webkit2-1 CPU | mean <= 50 % | mean=28% p95=51% max=69% n=120 | PASS |
| R2-cronhub-e1-base300-webkit2-1 | cronhub-e1-base300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=101 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.2 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0181305 0.018263 1} {cronhub.dispatch succeeded 15 1.384779999999998 2.803148 2} {cronhub.incidents succeeded 15 0.09448919999999998 0.101436 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 170
- dropped_connections: 8
- enrolled: 300
- offers_claimed: 1157
- probes: 42
- probes_accepted: 0
- probes_refused: 42
- replica_failovers: 169
- requests_sent: 78136
- results_accepted: 1157
- results_rejected_by_server: 0
- simulated_executions: 1157
- results by status: map[failed:103 succeeded:1046 unknown:8]
- incidents by kind: map[attempt_failed:28 attempt_unknown:4 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 129 | 0 | 10 | 14 | 17 | 17 | 17 |
| check | burst | 1154 | 0 | 10 | 17 | 58 | 94 | 102 |
| check | recovery | 1402 | 0 | 10 | 15 | 21 | 30 | 39 |
| claim | normal | 7888 | 0 | 10 | 14 | 20 | 33 | 53 |
| claim | burst | 7307 | 0 | 10 | 37 | 89 | 129 | 162 |
| claim | recovery | 22896 | 127 | 10 | 17 | 27 | 45 | 135 |
| heartbeat | normal | 2008 | 0 | 9 | 13 | 15 | 22 | 26 |
| heartbeat | burst | 2075 | 0 | 9 | 22 | 62 | 89 | 101 |
| heartbeat | recovery | 5986 | 42 | 10 | 14 | 20 | 31 | 86 |
| probe | normal | 4 | 0 | 10 | 13 | 13 | 13 | 13 |
| probe | burst | 10 | 0 | 5 | 16 | 16 | 16 | 16 |
| probe | recovery | 18 | 0 | 9 | 13 | 14 | 14 | 14 |
| renew | normal | 4 | 0 | 15 | 20 | 20 | 20 | 20 |
| renew | burst | 36 | 0 | 13 | 18 | 21 | 21 | 21 |
| renew | recovery | 43 | 0 | 14 | 21 | 22 | 22 | 22 |
| result | normal | 91 | 0 | 20 | 26 | 30 | 32 | 32 |
| result | burst | 384 | 0 | 21 | 66 | 100 | 121 | 121 |
| result | recovery | 563 | 0 | 20 | 33 | 48 | 64 | 77 |
| start | normal | 89 | 0 | 18 | 27 | 29 | 29 | 29 |
| start | burst | 385 | 0 | 23 | 79 | 97 | 102 | 102 |
| start | recovery | 563 | 0 | 19 | 32 | 42 | 50 | 62 |
| ui_jobs | normal | 120 | 0 | 12 | 18 | 20 | 22 | 22 |
| ui_jobs | burst | 120 | 0 | 13 | 19 | 25 | 29 | 29 |
| ui_jobs | recovery | 360 | 2 | 12 | 20 | 23 | 78 | 78 |
| ui_overview | normal | 120 | 0 | 9 | 13 | 17 | 26 | 26 |
| ui_overview | burst | 120 | 0 | 9 | 13 | 16 | 18 | 18 |
| ui_overview | recovery | 360 | 2 | 8 | 14 | 19 | 33 | 33 |
| ui_runs | normal | 120 | 0 | 10 | 16 | 19 | 20 | 20 |
| ui_runs | burst | 120 | 0 | 12 | 26 | 35 | 40 | 40 |
| ui_runs | recovery | 360 | 2 | 11 | 19 | 24 | 70 | 70 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x127
- heartbeat / recovery: transport x42
- probe / normal: 404 not_found x2, 422 validation_failed x2
- probe / burst: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x9, 422 validation_failed x9
- ui_jobs / recovery: transport x2
- ui_overview / recovery: transport x2
- ui_runs / recovery: transport x2

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-e1-base300-db-1 | 120 | 83 | 160 | 293 | 448 | 473 | 297 |
| cronhub-e1-base300-mailpit-1 | 120 | 1 | 1 | 16 | 6 | 6 | 6 |
| cronhub-e1-base300-redis-1 | 120 | 5 | 15 | 15 | 4 | 8 | 4 |
| cronhub-e1-base300-webkit-1 | 120 | 28 | 45 | 106 | 55 | 94 | 56 |
| cronhub-e1-base300-webkit2-1 | 120 | 28 | 51 | 69 | 53 | 101 | 57 |

## Ledger

- executions 407, targets 1175, attempts 1175, by status map[cancelled:5 failed:103 missed:5 skipped_overlap:8 succeeded:1046 unknown:8]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0181305 0.018263 1} {cronhub.dispatch succeeded 15 1.384779999999998 2.803148 2} {cronhub.incidents succeeded 15 0.09448919999999998 0.101436 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{510 4.4898885 12.6444087 20.634705} fanout:{156 3.458182 9.1909615 13.266058} steady:{390 3.624416 9.38614645 14.318033}]
- last claim after tick per tick (seconds): map[burst:{6 14.791905 19.56181225 20.634705} fanout:{6 10.287335500000001 12.982884499999999 13.266058} steady:{390 3.624416 9.38614645 14.318033}]
- unknown after start (seconds): {N:8 P50:150.03053799999998 P95:150.03637345 Max:150.036763}
- top statements:
  - 1.0 ms mean, 28 ms max, 59535 calls: `SELECT core_api.machine_require($1)`
  - 0.6 ms mean, 77 ms max, 43331 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.3 ms mean, 8 ms max, 57130 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 1.9 ms mean, 21 ms max, 3146 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 6 ms max, 59555 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 3 ms max, 59535 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.1 ms mean, 4 ms max, 59535 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 4.2 ms mean, 35 ms max, 679 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`

## Chaos events

- +4m0s restart webkit2: issued 13:34:00, returned 13:34:01 
- +7m0s restart webkit: issued 13:37:00, returned 13:37:01 
