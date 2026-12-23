# rollback: 20 hosts, 1 replica(s), poll 5s

Window 12:29:00 .. 12:38:00 (UTC). loadgen ch14-1, plugin ec0513bbd0e2, Webkit 725e3a87eda68ae4b713ec78464a80d635b3ec37.

30 passed, 2 failed, 11 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=38 attempts=38 non-final=0 extra-attempts=0 drained=true by-status=map[failed:3 missed:1 succeeded:34] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=52 refused=45 accepted=0 inconclusive(5xx, timeout)=7 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=2 total-missing=2 worst-per-job=1 gaps=[{steady-0000 1 2026-12-23T12:37:00Z} {steady-0001 1 2026-12-23T12:37:00Z}] | PASS |
| C6 | dropped attempts end unknown | all unknown | no attempt was dropped in this run | NOT MEASURED |
| L1-normal | claim p95 normal | <= 250 ms | p95=210 ms p99.9=257 max=257 n=217 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=209 ms p99.9=282 max=293 n=1652 errors=32 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=257 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=181 ms p99.9=234 max=234 n=79 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=180 ms p99.9=268 max=297 n=645 errors=88 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=234 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=156 ms p99.9=175 max=175 n=22 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=207 ms p99.9=269 max=269 n=140 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=175 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=151 ms p99.9=151 max=151 n=3 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=189 ms p99.9=211 max=211 n=31 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=151 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=16 ms max=23 n=60 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | no samples | NOT MEASURED |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=23 n=60 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | no samples | NOT MEASURED |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=4 ms max=7 n=60 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | no samples | NOT MEASURED |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=1 p50=15.0s p95=15.0s max=15.0s (claim delay p95=13.4s; tick to execution created p95=18.8s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (32 of 32; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s | no drop | NOT MEASURED |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 321 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=60 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14-rollback-db-1 CPU mean | <= 60 % | mean=77% p95=184% max=265% n=106 rss-max=309 MiB | FAIL |
| R1-cronhub-ch14-rollback-webkit-1 | cronhub-ch14-rollback-webkit-1 CPU | mean <= 50 % | mean=8% p95=16% max=28% n=98 | PASS |
| R2-cronhub-ch14-rollback-webkit-1 | cronhub-ch14-rollback-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=78 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=16 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=7.9 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 1 0.00818 0.00818 1} {cronhub.dispatch succeeded 7 0.18443739999999997 0.187159 1} {cronhub.incidents succeeded 2 0.07966379999999999 0.082408 1}] | PASS |

## Client counters

- cycle_backoffs: 140
- dropped_connections: 0
- enrolled: 20
- offers_claimed: 37
- probes: 52
- probes_accepted: 0
- probes_refused: 45
- replica_failovers: 0
- requests_sent: 3459
- results_accepted: 37
- results_rejected_by_server: 0
- simulated_executions: 37
- results by status: map[failed:3 succeeded:34]
- incidents by kind: map[attempt_failed:1 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 19 | 0 | 123 | 156 | 175 | 175 | 175 |
| check | recovery | 105 | 0 | 122 | 176 | 210 | 231 | 231 |
| claim | normal | 217 | 0 | 149 | 210 | 238 | 257 | 257 |
| claim | recovery | 1652 | 32 | 148 | 209 | 242 | 282 | 293 |
| heartbeat | normal | 79 | 0 | 119 | 181 | 229 | 234 | 234 |
| heartbeat | recovery | 645 | 88 | 121 | 180 | 216 | 268 | 297 |
| probe | recovery | 48 | 5 | 102 | 174 | 185 | 185 | 185 |
| renew | normal | 1 | 0 | 117 | 117 | 117 | 117 | 117 |
| renew | recovery | 4 | 0 | 123 | 143 | 143 | 143 | 143 |
| result | normal | 3 | 0 | 129 | 151 | 151 | 151 | 151 |
| result | recovery | 31 | 0 | 148 | 189 | 211 | 211 | 211 |
| start | normal | 2 | 0 | 87 | 127 | 127 | 127 | 127 |
| start | recovery | 31 | 0 | 148 | 207 | 269 | 269 | 269 |
| ui_jobs | normal | 60 | 0 | 12 | 16 | 17 | 23 | 23 |
| ui_jobs | recovery | 480 | 46 | 12 | 18 | 23 | 71 | 71 |
| ui_overview | normal | 60 | 0 | 2 | 4 | 5 | 7 | 7 |
| ui_overview | recovery | 480 | 46 | 3 | 13 | 19 | 21 | 21 |
| ui_runs | normal | 60 | 0 | 11 | 18 | 22 | 23 | 23 |
| ui_runs | recovery | 480 | 46 | 14 | 19 | 24 | 96 | 96 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x32
- heartbeat / recovery: transport x88
- probe / recovery: 404 not_found x22, 422 validation_failed x21, transport x5
- ui_jobs / recovery: transport x46
- ui_overview / normal: 404 not_found x60
- ui_overview / recovery: 404 not_found x303, transport x46
- ui_runs / recovery: transport x46

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14-rollback-db-1 | 106 | 77 | 184 | 265 | 266 | 309 | 77 |
| cronhub-ch14-rollback-mailpit-1 | 106 | 1 | 15 | 17 | 6 | 10 | 6 |
| cronhub-ch14-rollback-redis-1 | 106 | 5 | 14 | 15 | 3 | 8 | 4 |
| cronhub-ch14-rollback-webkit-1 | 98 | 8 | 16 | 28 | 39 | 78 | 0 |

## Ledger

- executions 16, targets 38, attempts 38, by status map[failed:3 missed:1 succeeded:34]
- core job runs: [{cronhub.archive_reconcile succeeded 1 0.00818 0.00818 1} {cronhub.dispatch succeeded 7 0.18443739999999997 0.187159 1} {cronhub.incidents succeeded 2 0.07966379999999999 0.082408 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{17 6.733381 13.351853799999999 15.014897} fanout:{3 7.206274 20.985298299999997 22.516301} steady:{12 5.8991285 21.744530499999996 23.589918}]
- last claim after tick per tick (seconds): map[burst:{1 15.014897 15.014897 15.014897} fanout:{3 7.206274 20.985298299999997 22.516301} steady:{12 5.8991285 21.744530499999996 23.589918}]
- unknown after start (seconds): {N:0 P50:0 P95:0 Max:0}
- top statements:
  - 7.9 ms mean, 102 ms max, 5364 calls: `SELECT core_api.machine_require($1)`
  - 2.4 ms mean, 12 ms max, 4740 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public UNION ALL SELECT historic.id,historic.name FROM (SELECT DISTINCT scope_id AS id, scope_id::text `
  - 0.7 ms mean, 6 ms max, 11303 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.3 ms mean, 9 ms max, 1821 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.2 ms mean, 9 ms max, 5364 calls: `SELECT least(c.expires_at, rb.expires_at, p.expires_at) FROM core.machine_credentials c JOIN core.service_accounts sa ON sa.id = c.service_account_id AND sa.sta`
  - 0.0 ms mean, 2 ms max, 38823 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 1.7 ms mean, 5 ms max, 494 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.3 ms mean, 2 ms max, 2714 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c JOIN core.plugins pl O`

## Chaos events

- +1m0s script /tmp/cronhub-load.S1YsjS/steps/migrate-new.sh: issued 12:30:00, returned 12:30:04 
- +3m0s script /tmp/cronhub-load.S1YsjS/steps/swap-new.sh: issued 12:32:00, returned 12:32:04 
- +5m0s pause jobs: issued 12:34:00, returned 12:34:00 
- +5m10s script /tmp/cronhub-load.S1YsjS/steps/rollback-old.sh: issued 12:34:10, returned 12:34:18 
- +6m30s resume jobs: issued 12:35:30, returned 12:35:30 
