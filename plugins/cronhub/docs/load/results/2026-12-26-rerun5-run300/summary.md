# run300: 300 hosts, 2 replica(s), poll 5s

Window 07:12:00 .. 07:22:00 (UTC). loadgen ch14-2, plugin 36aee681f9cb, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

36 passed, 4 failed, 6 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1480 attempts=1480 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:10 failed:53 missed:547 skipped_overlap:3 succeeded:859 unknown:8] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=44 refused=44 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=8 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=24 ms p99.9=1850 max=7893 n=6305 errors=268 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=21 ms p99.9=96 max=168 n=11909 errors=153 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=7893 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=14 ms p99.9=2302 max=3327 n=6368 errors=30 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=6 ms p99.9=13 max=16 n=4010 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=13 ms p99.9=41 max=115 n=14468 errors=104 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=3327 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=29 ms p99.9=39 max=39 n=196 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=34 ms p99.9=50 max=50 n=1610 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=39 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=33 ms p99.9=36 max=36 n=92 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=39 ms p99.9=65 max=65 n=409 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=36 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=22 ms max=931 n=166 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=8 ms max=11 n=60 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=21 ms max=13458 n=166 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=4 ms max=7 n=60 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=16 ms max=1760 n=166 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=5 ms max=11 n=60 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=6 p50=17.3s p95=21.8s max=22.5s (claim delay p95=14.3s; tick to execution created p95=303.2s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 63.44 % (838 of 1321; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=8 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 298 of 16971 requests | FAIL |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=15 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=8828 ui-errors=399 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r6-run300-db-1 CPU mean | <= 60 % | mean=55% p95=113% max=396% n=117 rss-max=484 MiB | PASS |
| R1-cronhub-ch14r6-run300-webkit-1 | cronhub-ch14r6-run300-webkit-1 CPU | mean <= 50 % | mean=18% p95=35% max=81% n=117 | PASS |
| R2-cronhub-ch14r6-run300-webkit-1 | cronhub-ch14r6-run300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=80 MiB | NOT MEASURED |
| R1-cronhub-ch14r6-run300-webkit2-1 | cronhub-ch14r6-run300-webkit2-1 CPU | mean <= 50 % | mean=18% p95=45% max=118% n=117 | PASS |
| R2-cronhub-ch14r6-run300-webkit2-1 | cronhub-ch14r6-run300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=72 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=7.2 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.030653999999999997 0.030985 1} {cronhub.dispatch succeeded 10 2.8670068999999963 4.500587 1} {cronhub.incidents succeeded 10 0.13029124999999997 0.139703 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 572
- dropped_connections: 8
- enrolled: 300
- offers_claimed: 920
- probes: 44
- probes_accepted: 0
- probes_refused: 44
- replica_failovers: 555
- requests_sent: 73932
- results_accepted: 920
- results_rejected_by_server: 0
- simulated_executions: 920
- results by status: map[failed:53 succeeded:859 unknown:8]
- incidents by kind: map[attempt_failed:19 attempt_unknown:3 tick_missed:5]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 106 | 0 | 11 | 18 | 23 | 27 | 27 |
| check | recovery | 1158 | 0 | 11 | 17 | 25 | 34 | 38 |
| claim | normal | 6305 | 268 | 11 | 24 | 347 | 1850 | 7893 |
| claim | recovery | 11909 | 153 | 11 | 21 | 32 | 96 | 168 |
| heartbeat | normal | 6368 | 30 | 3 | 14 | 597 | 2302 | 3327 |
| heartbeat | burst | 4010 | 0 | 3 | 6 | 8 | 13 | 16 |
| heartbeat | recovery | 14468 | 104 | 3 | 13 | 19 | 41 | 115 |
| probe | normal | 12 | 0 | 6 | 18 | 2343 | 2343 | 2343 |
| probe | burst | 4 | 0 | 2 | 4 | 4 | 4 | 4 |
| probe | recovery | 12 | 0 | 6 | 16 | 18 | 18 | 18 |
| renew | normal | 1 | 0 | 19 | 19 | 19 | 19 | 19 |
| renew | recovery | 38 | 0 | 18 | 27 | 36 | 36 | 36 |
| result | normal | 92 | 0 | 22 | 33 | 36 | 36 | 36 |
| result | recovery | 409 | 0 | 23 | 39 | 53 | 65 | 65 |
| start | normal | 89 | 0 | 19 | 29 | 37 | 39 | 39 |
| start | recovery | 414 | 0 | 21 | 34 | 42 | 50 | 50 |
| ui_jobs | normal | 166 | 0 | 12 | 22 | 74 | 931 | 931 |
| ui_jobs | burst | 60 | 0 | 3 | 8 | 10 | 11 | 11 |
| ui_jobs | recovery | 360 | 3 | 11 | 23 | 33 | 71 | 71 |
| ui_overview | normal | 166 | 0 | 8 | 16 | 31 | 1760 | 1760 |
| ui_overview | burst | 60 | 0 | 2 | 5 | 7 | 11 | 11 |
| ui_overview | recovery | 360 | 3 | 7 | 16 | 21 | 33 | 33 |
| ui_runs | normal | 166 | 0 | 9 | 21 | 33 | 13458 | 13458 |
| ui_runs | burst | 60 | 0 | 2 | 4 | 4 | 7 | 7 |
| ui_runs | recovery | 360 | 3 | 10 | 20 | 24 | 40 | 40 |

## Non-2xx responses by operation, class and code

- claim / normal: 401 unauthenticated x1, 403 permission_denied x2, timeout x268
- claim / recovery: transport x153
- heartbeat / normal: 401 unauthenticated x4702, 403 permission_denied x113, 503 plugin_unavailable x15, timeout x30
- heartbeat / burst: 401 unauthenticated x4010
- heartbeat / recovery: 401 unauthenticated x11086, transport x104
- probe / normal: 401 unauthenticated x5, 404 not_found x4, 422 validation_failed x3
- probe / burst: 401 unauthenticated x4
- probe / recovery: 401 unauthenticated x2, 404 not_found x5, 422 validation_failed x5
- ui_jobs / normal: 404 plugin_disabled x73
- ui_jobs / burst: 404 plugin_disabled x60
- ui_jobs / recovery: 404 plugin_disabled x169, transport x3
- ui_overview / normal: 404 plugin_disabled x73
- ui_overview / burst: 404 plugin_disabled x60
- ui_overview / recovery: 404 plugin_disabled x169, transport x3
- ui_runs / normal: 404 plugin_disabled x72, 503 plugin_unavailable x1
- ui_runs / burst: 404 plugin_disabled x60
- ui_runs / recovery: 404 plugin_disabled x169, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r6-run300-db-1 | 117 | 55 | 113 | 396 | 480 | 484 | 320 |
| cronhub-ch14r6-run300-mailpit-1 | 117 | 1 | 13 | 17 | 6 | 18 | 17 |
| cronhub-ch14r6-run300-redis-1 | 117 | 4 | 14 | 16 | 6 | 11 | 9 |
| cronhub-ch14r6-run300-webkit-1 | 117 | 18 | 35 | 81 | 56 | 80 | 52 |
| cronhub-ch14r6-run300-webkit2-1 | 117 | 18 | 45 | 118 | 58 | 72 | 71 |

## Ledger

- executions 415, targets 1480, attempts 1480, by status map[cancelled:10 failed:53 missed:547 skipped_overlap:3 succeeded:859 unknown:8]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.030653999999999997 0.030985 1} {cronhub.dispatch succeeded 10 2.8670068999999963 4.500587 1} {cronhub.incidents succeeded 10 0.13029124999999997 0.139703 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{510 4.779344 14.2860719 22.542483} fanout:{78 3.822531 10.280132699999994 11.819262} steady:{240 3.5292814999999997 10.529383849999999 12.577427}]
- last claim after tick per tick (seconds): map[burst:{6 17.3337305 21.845024000000002 22.542483} fanout:{3 11.763132 11.813649 11.819262} steady:{240 3.5292814999999997 10.529383849999999 12.577427}]
- unknown after start (seconds): {N:8 P50:150.0276935 P95:150.02856275 Max:150.028673}
- top statements:
  - 1.3 ms mean, 761 ms max, 31567 calls: `SELECT core_api.machine_require($1)`
  - 0.4 ms mean, 792 ms max, 47342 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 0.4 ms mean, 34 ms max, 23134 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 2.1 ms mean, 19 ms max, 1546 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 28 ms max, 31697 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 9 ms max, 31567 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 0.1 ms mean, 10 ms max, 31569 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND (transaction_id = txid_current() OR (transaction_id IS NULL AND action = 're`
  - 7.2 ms mean, 61 ms max, 271 calls: `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plugin_backends()`

## Chaos events

- +4m0s restart webkit2: issued 07:16:00, returned 07:16:01 
- +7m0s restart webkit: issued 07:19:00, returned 07:19:01 
