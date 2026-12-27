# soak: 300 hosts, 2 replica(s), poll 5s

Window 14:29:00 .. 04:29:00 (UTC). loadgen ch14-3, plugin 5690e48622c8, Webkit cab60665d1f3c365026df46d9708bd38b2e1e0de.

39 passed, 2 failed, 6 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=90847 attempts=90847 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:7 failed:6976 missed:801 skipped_overlap:2859 succeeded:80189 unknown:15] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=2736 refused=2736 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=15 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=11 ms p99.9=25 max=667 n=1991049 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=15 ms p99.9=44 max=883 n=1239116 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=667 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=11 ms p99.9=21 max=234 n=503915 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=11 ms p99.9=56 max=736 n=340019 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=234 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=21 ms p99.9=40 max=116 n=57285 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=25 ms p99.9=87 max=567 n=265912 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=116 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=23 ms p99.9=50 max=117 n=22462 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=26 ms p99.9=87 max=289 n=62546 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=117 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=15 ms max=336 n=30240 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=15 ms max=203 n=20160 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=14 ms max=53 n=30240 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=15 ms max=100 n=20160 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=12 ms max=68 n=30240 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=13 ms max=82 n=20160 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=504 p50=15.1s p95=19.3s max=23.0s (claim delay p95=12.3s; tick to execution created p95=1.0s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 99.64 % (79109 of 79394; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=15 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 4482304 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-soak2-soak-db-1 CPU mean | <= 60 % | mean=60% p95=169% max=1120% n=10079 rss-max=5466 MiB | FAIL |
| R1-cronhub-soak2-soak-webkit-1 | cronhub-soak2-soak-webkit-1 CPU | mean <= 50 % | mean=22% p95=31% max=81% n=10079 | PASS |
| R2-cronhub-soak2-soak-webkit-1 | cronhub-soak2-soak-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=64 MiB | NOT MEASURED |
| R1-cronhub-soak2-soak-webkit2-1 | cronhub-soak2-soak-webkit2-1 CPU | mean <= 50 % | mean=22% p95=39% max=90% n=10079 | PASS |
| R2-cronhub-soak2-soak-webkit2-1 | cronhub-soak2-soak-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=62 MiB | NOT MEASURED |
| R2-growth-cronhub-soak2-soak-webkit-1 | cronhub-soak2-soak-webkit-1 RSS growth from end of last restart (+3 min) to end of window | <= 25 % | 4.7 % (61 -> 63 MiB) | PASS |
| R2-growth-cronhub-soak2-soak-webkit2-1 | cronhub-soak2-soak-webkit2-1 RSS growth from end of last restart (+3 min) to end of window | <= 25 % | 3.8 % (58 -> 60 MiB) | PASS |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=44 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=720.3 ms over 8 statements | FAIL |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 169 10.3782166 10.487005 1} {cronhub.dispatch succeeded 845 0.8970927999999999 3.286196 1} {cronhub.incidents succeeded 845 0.1260916 2.328086 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- credential_renew_failed: 0
- credential_renewed: 300
- cycle_backoffs: 1
- dropped_connections: 15
- enrolled: 300
- offers_claimed: 87180
- probes: 2736
- probes_accepted: 0
- probes_refused: 2736
- replica_failovers: 0
- requests_sent: 4628507
- results_accepted: 87180
- results_rejected_by_server: 0
- simulated_executions: 87180
- results by status: map[failed:6976 succeeded:80189 unknown:15]
- incidents by kind: map[attempt_failed:1974 attempt_unknown:4 tick_missed:22]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 33935 | 0 | 8 | 11 | 15 | 26 | 110 |
| check | burst | 196906 | 0 | 8 | 12 | 16 | 35 | 219 |
| claim | normal | 1991049 | 0 | 8 | 11 | 16 | 25 | 667 |
| claim | burst | 1239116 | 0 | 8 | 15 | 22 | 44 | 883 |
| credential_renew | normal | 300 | 0 | 9 | 78 | 128 | 155 | 155 |
| heartbeat | normal | 503915 | 0 | 8 | 11 | 13 | 21 | 234 |
| heartbeat | burst | 340019 | 0 | 8 | 11 | 15 | 56 | 736 |
| probe | normal | 1304 | 0 | 7 | 13 | 16 | 23 | 23 |
| probe | burst | 1422 | 0 | 6 | 14 | 18 | 26 | 26 |
| renew | normal | 996 | 0 | 10 | 15 | 20 | 27 | 36 |
| renew | burst | 6351 | 0 | 11 | 15 | 19 | 27 | 44 |
| result | normal | 22462 | 0 | 16 | 23 | 30 | 50 | 117 |
| result | burst | 62546 | 0 | 16 | 26 | 35 | 87 | 289 |
| start | normal | 22354 | 0 | 14 | 21 | 28 | 40 | 116 |
| start | burst | 62655 | 0 | 14 | 25 | 36 | 87 | 567 |
| ui_jobs | normal | 30240 | 0 | 10 | 15 | 18 | 27 | 336 |
| ui_jobs | burst | 20160 | 0 | 10 | 15 | 19 | 30 | 203 |
| ui_overview | normal | 30240 | 0 | 8 | 12 | 15 | 21 | 68 |
| ui_overview | burst | 20160 | 0 | 8 | 13 | 17 | 24 | 82 |
| ui_runs | normal | 30240 | 0 | 9 | 14 | 18 | 26 | 53 |
| ui_runs | burst | 20160 | 0 | 9 | 15 | 18 | 28 | 100 |

## Non-2xx responses by operation, class and code

- probe / normal: 404 not_found x652, 422 validation_failed x652
- probe / burst: 404 not_found x711, 422 validation_failed x711

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-soak2-soak-db-1 | 10079 | 60 | 169 | 1120 | 1802 | 5466 | 1534 |
| cronhub-soak2-soak-mailpit-1 | 10079 | 1 | 10 | 18 | 6 | 12 | 7 |
| cronhub-soak2-soak-redis-1 | 10079 | 4 | 12 | 26 | 4 | 9 | 4 |
| cronhub-soak2-soak-webkit-1 | 10079 | 22 | 31 | 81 | 61 | 64 | 63 |
| cronhub-soak2-soak-webkit2-1 | 10079 | 22 | 39 | 90 | 58 | 62 | 60 |

## Ledger

- executions 26909, targets 90847, attempts 90847, by status map[cancelled:7 failed:6976 missed:801 skipped_overlap:2859 succeeded:80189 unknown:15]
- core job runs: [{cronhub.archive_reconcile succeeded 169 10.3782166 10.487005 1} {cronhub.dispatch succeeded 845 0.8970927999999999 3.286196 1} {cronhub.incidents succeeded 845 0.1260916 2.328086 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{42840 4.3502515 12.32506765 22.972456} fanout:{10972 3.922682 11.437228049999991 21.647105} steady:{25290 3.1153135 9.507572249999996 14.020105}]
- last claim after tick per tick (seconds): map[burst:{504 15.0672255 19.2994636 22.972456} fanout:{422 11.233876500000001 17.86906105 21.647105} steady:{25290 3.1153135 9.507572249999996 14.020105}]
- unknown after start (seconds): {N:15 P50:150.030383 P95:150.0905462 Max:150.144764}
- top statements:
  - 0.9 ms mean, 219 ms max, 4489336 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 28 ms max, 4333650 calls: `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials `
  - 139.7 ms mean, 678 ms max, 4906 calls: `DELETE FROM cronhub.execution_attempts WHERE id = ANY($1)`
  - 720.3 ms mean, 1383 ms max, 842 calls: `SELECT (SELECT count(*) FROM cronhub.job_executions WHERE created_at < now() - interval $1), (SELECT count(*) FROM cronhub.job_executions), (SELECT count(*) FRO`
  - 1.5 ms mean, 68 ms max, 255068 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 25 ms max, 3235723 calls: `WITH mine AS MATERIALIZED ( SELECT id,target_id,status,lease_until,not_after FROM cronhub.execution_attempts WHERE runner_id=$1 AND finished_at IS NULL UNION AL`
  - 0.1 ms mean, 16 ms max, 4490698 calls: `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id WHERE r.id=$1 AND r.scope_id`
  - 0.1 ms mean, 27 ms max, 4489336 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
