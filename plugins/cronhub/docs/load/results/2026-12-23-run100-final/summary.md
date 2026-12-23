# run100-final: 100 hosts, 2 replica(s), poll 5s

Window 13:14:00 .. 13:29:00 (UTC). loadgen ch14-1, plugin 78f4c4804ce4, Webkit 725e3a87eda68ae4b713ec78464a80d635b3ec37.

41 passed, 2 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=570 attempts=570 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:43 skipped_overlap:3 succeeded:522 unknown:1] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=94 refused=94 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=1 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=220 ms p99.9=370 max=518 n=7904 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=216 ms p99.9=335 max=381 n=2095 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=237 ms p99.9=550 max=662 n=6533 errors=18 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=518 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=206 ms p99.9=356 max=452 n=2574 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=200 ms p99.9=387 max=451 n=748 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=246 ms p99.9=568 max=660 n=2360 errors=24 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=452 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=189 ms p99.9=285 max=285 n=304 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=234 ms p99.9=332 max=332 n=551 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=382 ms p99.9=576 max=576 n=1104 errors=2 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=285 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=193 ms p99.9=219 max=219 n=110 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=234 ms p99.9=345 max=345 n=129 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=278 ms p99.9=644 max=644 n=287 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=219 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=20 ms max=43 n=416 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=20 ms max=28 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=26 ms max=40 n=416 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=25 ms max=29 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=19 ms max=39 n=416 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=22 ms max=29 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=29.4s p95=30.0s max=30.1s (claim delay p95=23.9s; tick to execution created p95=7.8s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (516 of 516; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=1 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 14415 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14-run100-final-db-1 CPU mean | <= 60 % | mean=362% p95=707% max=951% n=180 rss-max=680 MiB | FAIL |
| R1-cronhub-ch14-run100-final-webkit-1 | cronhub-ch14-run100-final-webkit-1 CPU | mean <= 50 % | mean=17% p95=38% max=68% n=180 | PASS |
| R2-cronhub-ch14-run100-final-webkit-1 | cronhub-ch14-run100-final-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=45 MiB | NOT MEASURED |
| R1-cronhub-ch14-run100-final-webkit2-1 | cronhub-ch14-run100-final-webkit2-1 CPU | mean <= 50 % | mean=15% p95=29% max=36% n=180 | PASS |
| R2-cronhub-ch14-run100-final-webkit2-1 | cronhub-ch14-run100-final-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=75 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=8.3 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0162087 0.016684 1} {cronhub.dispatch succeeded 19 0.4778952999999998 0.559564 1} {cronhub.incidents succeeded 19 0.08649059999999976 0.18663 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 45
- dropped_connections: 1
- enrolled: 100
- offers_claimed: 567
- probes: 94
- probes_accepted: 0
- probes_refused: 94
- replica_failovers: 44
- requests_sent: 31167
- results_accepted: 567
- results_rejected_by_server: 0
- simulated_executions: 567
- results by status: map[cancelled:1 failed:43 succeeded:522 unknown:1]
- incidents by kind: map[attempt_failed:14 attempt_unknown:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 187 | 0 | 121 | 180 | 220 | 285 | 285 |
| check | burst | 408 | 0 | 125 | 199 | 267 | 297 | 297 |
| check | recovery | 789 | 2 | 127 | 190 | 258 | 519 | 546 |
| claim | normal | 7904 | 0 | 152 | 220 | 272 | 370 | 518 |
| claim | burst | 2095 | 0 | 151 | 216 | 270 | 335 | 381 |
| claim | recovery | 6533 | 18 | 158 | 237 | 348 | 550 | 662 |
| heartbeat | normal | 2574 | 0 | 124 | 206 | 299 | 356 | 452 |
| heartbeat | burst | 748 | 0 | 125 | 200 | 287 | 387 | 451 |
| heartbeat | recovery | 2360 | 24 | 131 | 246 | 449 | 568 | 660 |
| probe | normal | 40 | 0 | 98 | 153 | 182 | 182 | 182 |
| probe | burst | 12 | 0 | 100 | 177 | 198 | 198 | 198 |
| probe | recovery | 36 | 0 | 100 | 150 | 164 | 164 | 164 |
| renew | normal | 7 | 0 | 126 | 170 | 170 | 170 | 170 |
| renew | burst | 13 | 0 | 143 | 155 | 161 | 161 | 161 |
| renew | recovery | 28 | 0 | 125 | 162 | 246 | 246 | 246 |
| result | normal | 110 | 0 | 144 | 193 | 203 | 219 | 219 |
| result | burst | 129 | 0 | 145 | 234 | 328 | 345 | 345 |
| result | recovery | 287 | 0 | 143 | 278 | 489 | 644 | 644 |
| start | normal | 110 | 0 | 139 | 189 | 215 | 247 | 247 |
| start | burst | 130 | 0 | 135 | 234 | 286 | 332 | 332 |
| start | recovery | 287 | 0 | 155 | 382 | 527 | 576 | 576 |
| ui_jobs | normal | 416 | 0 | 13 | 20 | 26 | 43 | 43 |
| ui_jobs | burst | 120 | 0 | 13 | 20 | 27 | 28 | 28 |
| ui_jobs | recovery | 364 | 3 | 13 | 20 | 26 | 40 | 40 |
| ui_overview | normal | 416 | 0 | 12 | 19 | 24 | 39 | 39 |
| ui_overview | burst | 120 | 0 | 13 | 22 | 24 | 29 | 29 |
| ui_overview | recovery | 364 | 3 | 13 | 21 | 25 | 28 | 28 |
| ui_runs | normal | 416 | 0 | 17 | 26 | 33 | 40 | 40 |
| ui_runs | burst | 120 | 0 | 18 | 25 | 28 | 29 | 29 |
| ui_runs | recovery | 364 | 3 | 18 | 28 | 35 | 144 | 144 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x2
- claim / recovery: transport x18
- heartbeat / recovery: transport x24
- probe / normal: 404 not_found x20, 422 validation_failed x20
- probe / burst: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x18, 422 validation_failed x18
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14-run100-final-db-1 | 180 | 362 | 707 | 951 | 631 | 680 | 638 |
| cronhub-ch14-run100-final-mailpit-1 | 180 | 1 | 8 | 19 | 6 | 9 | 6 |
| cronhub-ch14-run100-final-redis-1 | 180 | 4 | 14 | 17 | 4 | 7 | 4 |
| cronhub-ch14-run100-final-webkit-1 | 180 | 17 | 38 | 68 | 42 | 45 | 43 |
| cronhub-ch14-run100-final-webkit2-1 | 180 | 15 | 29 | 36 | 41 | 75 | 43 |

## Ledger

- executions 192, targets 570, attempts 570, by status map[cancelled:1 failed:43 skipped_overlap:3 succeeded:522 unknown:1]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0162087 0.016684 1} {cronhub.dispatch succeeded 19 0.4778952999999998 0.559564 1} {cronhub.incidents succeeded 19 0.08649059999999976 0.18663 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 9.384514 23.925813799999997 30.100856} fanout:{81 5.401784 10.290789 12.140789} steady:{180 5.645613 14.985575699999998 18.034794}]
- last claim after tick per tick (seconds): map[burst:{3 29.398916 30.030662 30.100856} fanout:{9 9.484011 12.1240526 12.140789} steady:{180 5.645613 14.985575699999998 18.034794}]
- unknown after start (seconds): {N:1 P50:150.14003 P95:150.14003 Max:150.14003}
- top statements:
  - 8.3 ms mean, 47 ms max, 50617 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 22 ms max, 53539 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 21 ms max, 53550 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 14 ms max, 50618 calls: `SELECT least(c.expires_at, rb.expires_at, p.expires_at) FROM core.machine_credentials c JOIN core.service_accounts sa ON sa.id = c.service_account_id AND sa.sta`
  - 0.4 ms mean, 7 ms max, 25376 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c JOIN core.plugins pl O`
  - 0.0 ms mean, 7 ms max, 314755 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN `
  - 0.6 ms mean, 22 ms max, 16961 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 0.1 ms mean, 5 ms max, 50617 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`

## Chaos events

- +5m0s restart webkit2: issued 13:19:00, returned 13:19:01 
- +10m0s restart webkit: issued 13:24:00, returned 13:24:01 
