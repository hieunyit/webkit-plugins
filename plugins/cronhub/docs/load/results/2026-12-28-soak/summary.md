# soak: 300 hosts, 2 replica(s), poll 5s

Window 15:42:00 .. 05:42:00 (UTC). loadgen ch14-3, plugin 21295b83f1ad+dirty, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

38 passed, 3 failed, 6 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=88628 attempts=88628 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:8 failed:6865 missed:384 skipped_overlap:2785 succeeded:78571 unknown:15] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=2834 refused=2834 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=15 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=28 ms p99.9=52 max=7200 n=1986643 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=31 ms p99.9=68 max=1303 n=1236345 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=7200 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=15 ms p99.9=32 max=5392 n=503033 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=15 ms p99.9=41 max=1248 n=339639 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=5392 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=30 ms p99.9=2428 max=4065 n=57922 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=34 ms p99.9=72 max=904 n=266445 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=4065 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=32 ms p99.9=63 max=274 n=22477 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=35 ms p99.9=94 max=247 n=62567 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=274 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=21 ms max=862 n=30237 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=21 ms max=1292 n=20160 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=1026 n=30237 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=23 ms max=238 n=20160 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=15 ms max=2863 n=30237 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=16 ms max=240 n=20160 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=507 p50=16.9s p95=21.3s max=25.1s (claim delay p95=13.6s; tick to execution created p95=1.0s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (79339 of 79339; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=15 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 4475071 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=146 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=3 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-soak-soak-db-1 CPU mean | <= 60 % | mean=91% p95=169% max=486% n=10078 rss-max=937 MiB | FAIL |
| R1-cronhub-soak-soak-webkit-1 | cronhub-soak-soak-webkit-1 CPU | mean <= 50 % | mean=27% p95=39% max=113% n=10078 | PASS |
| R2-cronhub-soak-soak-webkit-1 | cronhub-soak-soak-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=66 MiB | NOT MEASURED |
| R1-cronhub-soak-soak-webkit2-1 | cronhub-soak-soak-webkit2-1 CPU | mean <= 50 % | mean=28% p95=51% max=114% n=10078 | PASS |
| R2-cronhub-soak-soak-webkit2-1 | cronhub-soak-soak-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=61 MiB | NOT MEASURED |
| R2-growth-cronhub-soak-soak-webkit-1 | cronhub-soak-soak-webkit-1 RSS growth from end of last restart (+3 min) to end of window | <= 25 % | 8.1 % (60 -> 65 MiB) | PASS |
| R2-growth-cronhub-soak-soak-webkit2-1 | cronhub-soak-soak-webkit2-1 RSS growth from end of last restart (+3 min) to end of window | <= 25 % | 5.5 % (56 -> 59 MiB) | PASS |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=42 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.6 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 169 0.03881259999999999 0.067897 1} {cronhub.dispatch succeeded 845 0.939952 4.338432 1} {cronhub.incidents succeeded 845 0.13033899999999995 2.369401 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- credential_renew_failed: 0
- credential_renewed: 300
- cycle_backoffs: 146
- dropped_connections: 15
- enrolled: 300
- offers_claimed: 85451
- probes: 2834
- probes_accepted: 0
- probes_refused: 2834
- replica_failovers: 0
- requests_sent: 4502582
- results_accepted: 85451
- results_rejected_by_server: 0
- simulated_executions: 85451
- results by status: map[failed:6865 succeeded:78571 unknown:15]
- incidents by kind: map[attempt_failed:1896 attempt_unknown:4 tick_missed:44]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 34514 | 0 | 10 | 16 | 21 | 31 | 4065 |
| check | burst | 197385 | 0 | 10 | 17 | 23 | 37 | 904 |
| claim | normal | 1986643 | 0 | 12 | 28 | 35 | 52 | 7200 |
| claim | burst | 1236345 | 0 | 13 | 31 | 42 | 68 | 1303 |
| credential_renew | normal | 300 | 0 | 12 | 98 | 125 | 134 | 134 |
| heartbeat | normal | 503033 | 0 | 10 | 15 | 20 | 32 | 5392 |
| heartbeat | burst | 339639 | 0 | 10 | 15 | 20 | 41 | 1248 |
| probe | normal | 1390 | 0 | 8 | 19 | 28 | 66 | 414 |
| probe | burst | 1424 | 0 | 8 | 18 | 26 | 46 | 53 |
| renew | normal | 1028 | 0 | 14 | 23 | 29 | 2428 | 2515 |
| renew | burst | 6405 | 0 | 14 | 21 | 27 | 35 | 39 |
| result | normal | 22477 | 0 | 21 | 32 | 41 | 63 | 274 |
| result | burst | 62567 | 0 | 21 | 35 | 45 | 94 | 247 |
| start | normal | 22380 | 0 | 20 | 30 | 39 | 56 | 150 |
| start | burst | 62655 | 0 | 20 | 34 | 45 | 72 | 390 |
| ui_jobs | normal | 30237 | 0 | 13 | 21 | 26 | 37 | 862 |
| ui_jobs | burst | 20160 | 0 | 13 | 21 | 27 | 38 | 1292 |
| ui_overview | normal | 30237 | 0 | 9 | 15 | 20 | 31 | 2863 |
| ui_overview | burst | 20160 | 0 | 9 | 16 | 22 | 33 | 240 |
| ui_runs | normal | 30237 | 0 | 11 | 18 | 24 | 35 | 1026 |
| ui_runs | burst | 20160 | 0 | 13 | 23 | 29 | 43 | 238 |

## Non-2xx responses by operation, class and code

- claim / normal: 503 plugin_unavailable x116
- heartbeat / normal: 503 plugin_unavailable x30
- probe / normal: 404 not_found x695, 422 validation_failed x695
- probe / burst: 404 not_found x712, 422 validation_failed x712
- ui_jobs / normal: 503 plugin_unavailable x2
- ui_overview / normal: 503 plugin_unavailable x1

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-soak-soak-db-1 | 10078 | 91 | 169 | 486 | 524 | 937 | 851 |
| cronhub-soak-soak-mailpit-1 | 10078 | 1 | 14 | 21 | 6 | 12 | 8 |
| cronhub-soak-soak-redis-1 | 10078 | 5 | 15 | 51 | 4 | 9 | 4 |
| cronhub-soak-soak-webkit-1 | 10078 | 27 | 39 | 113 | 60 | 66 | 65 |
| cronhub-soak-soak-webkit2-1 | 10078 | 28 | 51 | 114 | 56 | 61 | 59 |

## Ledger

- executions 26226, targets 88628, attempts 88628, by status map[cancelled:8 failed:6865 missed:384 skipped_overlap:2785 succeeded:78571 unknown:15]
- core job runs: [{cronhub.archive_reconcile succeeded 169 0.03881259999999999 0.067897 1} {cronhub.dispatch succeeded 845 0.939952 4.338432 1} {cronhub.incidents succeeded 845 0.13033899999999995 2.369401 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{43095 4.742942 13.6381161 25.063666} fanout:{10946 3.2120905 8.92433025 16.874423} steady:{25290 3.327489 9.952150099999999 19.376116}]
- last claim after tick per tick (seconds): map[burst:{507 16.940968 21.2802519 25.063666} fanout:{421 9.852292 13.324982 16.874423} steady:{25290 3.327489 9.952150099999999 19.376116}]
- unknown after start (seconds): {N:15 P50:150.029906 P95:150.04147469999998 Max:150.043889}
- top statements:
  - 1.1 ms mean, 373 ms max, 4481898 calls: `SELECT core_api.machine_require($1)`
  - 0.7 ms mean, 578 ms max, 3228446 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.4 ms mean, 507 ms max, 4344690 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 1.9 ms mean, 46 ms max, 255148 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 204 ms max, 4483309 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 135 ms max, 4481898 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.1 ms mean, 196 ms max, 4481898 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 4.6 ms mean, 50 ms max, 50478 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
