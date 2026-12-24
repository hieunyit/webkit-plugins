# autoplan300: 300 hosts, 2 replica(s), poll 10s

Window 22:46:00 .. 22:54:00 (UTC). loadgen ch14-1, plugin d7213647c8f4, Webkit 76cd01513760eda734601e9965224473f2fd9528.

36 passed, 3 failed, 7 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1050 attempts=1050 non-final=0 extra-attempts=0 drained=true by-status=map[failed:50 missed:333 succeeded:661 unknown:6] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=10 refused=10 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=6 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=36 ms p99.9=77 max=162 n=8835 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=41 ms p99.9=88 max=183 n=5038 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=162 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=33 ms p99.9=52 max=60 n=4431 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=34 ms p99.9=61 max=177 n=2631 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=60 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=48 ms p99.9=64 max=64 n=536 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=58 ms p99.9=81 max=120 n=1754 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=64 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=55 ms p99.9=68 max=68 n=221 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=57 ms p99.9=97 max=97 n=436 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=68 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=18 ms max=33 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=18 ms max=25 n=180 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=19 ms max=34 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=26 ms max=37 n=180 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=17 ms max=33 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=16 ms max=24 n=180 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=43.3s p95=46.8s max=47.2s (claim delay p95=36.5s; tick to execution created p95=71.7s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 69.68 % (655 of 940; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=6 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 23882 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-dbprof-autoplan300-db-1 CPU mean | <= 60 % | mean=93% p95=141% max=308% n=96 rss-max=475 MiB | FAIL |
| R1-cronhub-dbprof-autoplan300-webkit-1 | cronhub-dbprof-autoplan300-webkit-1 CPU | mean <= 50 % | mean=26% p95=45% max=90% n=96 | PASS |
| R2-cronhub-dbprof-autoplan300-webkit-1 | cronhub-dbprof-autoplan300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=54 MiB | NOT MEASURED |
| R1-cronhub-dbprof-autoplan300-webkit2-1 | cronhub-dbprof-autoplan300-webkit2-1 CPU | mean <= 50 % | mean=28% p95=47% max=83% n=96 | PASS |
| R2-cronhub-dbprof-autoplan300-webkit2-1 | cronhub-dbprof-autoplan300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=52 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=32 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=2.4 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.0234288 0.024028 1} {cronhub.dispatch succeeded 11 1.2958235 1.546851 1} {cronhub.incidents succeeded 11 0.0832875 0.084539 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 1
- dropped_connections: 6
- enrolled: 300
- offers_claimed: 717
- probes: 10
- probes_accepted: 0
- probes_refused: 10
- replica_failovers: 0
- requests_sent: 33009
- results_accepted: 717
- results_rejected_by_server: 0
- simulated_executions: 717
- results by status: map[failed:50 succeeded:661 unknown:6]
- incidents by kind: map[attempt_failed:18 attempt_unknown:3 tick_missed:5]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 317 | 0 | 22 | 32 | 39 | 58 | 58 |
| check | burst | 1266 | 0 | 23 | 35 | 50 | 78 | 120 |
| claim | normal | 8835 | 0 | 23 | 36 | 49 | 77 | 162 |
| claim | burst | 5038 | 0 | 24 | 41 | 57 | 88 | 183 |
| heartbeat | normal | 4431 | 0 | 24 | 33 | 40 | 52 | 60 |
| heartbeat | burst | 2631 | 0 | 23 | 34 | 45 | 61 | 177 |
| probe | normal | 2 | 0 | 9 | 18 | 18 | 18 | 18 |
| probe | burst | 8 | 0 | 9 | 25 | 25 | 25 | 25 |
| renew | normal | 9 | 0 | 27 | 30 | 30 | 30 | 30 |
| renew | burst | 41 | 0 | 26 | 39 | 48 | 48 | 48 |
| result | normal | 221 | 0 | 39 | 55 | 61 | 68 | 68 |
| result | burst | 436 | 0 | 39 | 57 | 77 | 97 | 97 |
| start | normal | 210 | 0 | 34 | 48 | 60 | 64 | 64 |
| start | burst | 447 | 0 | 36 | 58 | 70 | 81 | 81 |
| ui_jobs | normal | 300 | 0 | 12 | 18 | 21 | 33 | 33 |
| ui_jobs | burst | 180 | 0 | 12 | 18 | 24 | 25 | 25 |
| ui_overview | normal | 300 | 0 | 9 | 17 | 25 | 33 | 33 |
| ui_overview | burst | 180 | 0 | 9 | 16 | 17 | 24 | 24 |
| ui_runs | normal | 300 | 0 | 11 | 19 | 26 | 34 | 34 |
| ui_runs | burst | 180 | 0 | 13 | 26 | 33 | 37 | 37 |

## Non-2xx responses by operation, class and code

- probe / normal: 404 not_found x1, 422 validation_failed x1
- probe / burst: 404 not_found x4, 422 validation_failed x4

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-dbprof-autoplan300-db-1 | 96 | 93 | 141 | 308 | 431 | 475 | 467 |
| cronhub-dbprof-autoplan300-mailpit-1 | 96 | 1 | 11 | 16 | 6 | 10 | 6 |
| cronhub-dbprof-autoplan300-redis-1 | 96 | 5 | 15 | 17 | 4 | 8 | 4 |
| cronhub-dbprof-autoplan300-webkit-1 | 96 | 26 | 45 | 90 | 53 | 54 | 54 |
| cronhub-dbprof-autoplan300-webkit2-1 | 96 | 28 | 47 | 83 | 52 | 52 | 51 |

## Ledger

- executions 311, targets 1050, attempts 1050, by status map[failed:50 missed:333 succeeded:661 unknown:6]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.0234288 0.024028 1} {cronhub.dispatch succeeded 11 1.2958235 1.546851 1} {cronhub.incidents succeeded 11 0.0832875 0.084539 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 18.815363 36.46850759999998 47.162307} fanout:{130 16.148232999999998 25.662176549999998 37.929094} steady:{270 17.202697 29.710829149999995 39.446564}]
- last claim after tick per tick (seconds): map[burst:{3 43.263932 46.7724695 47.162307} fanout:{5 28.726589 36.3048176 37.929094} steady:{270 17.202697 29.710829149999995 39.446564}]
- unknown after start (seconds): {N:6 P50:150.04263650000001 P95:150.04626775 Max:150.046606}
- top statements:
  - 2.4 ms mean, 20 ms max, 49615 calls: `SELECT core_api.machine_require($1)`
  - 0.9 ms mean, 8 ms max, 51200 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 8 ms max, 51207 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.3 ms mean, 21 ms max, 14485 calls: `SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::t`
  - 0.0 ms mean, 5 ms max, 309647 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.1 ms mean, 4 ms max, 49616 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 4 ms max, 24814 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 7 ms max, 49615 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
