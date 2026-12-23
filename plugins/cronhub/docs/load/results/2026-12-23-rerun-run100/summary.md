# rerun-run100: 100 hosts, 2 replica(s), poll 5s

Window 16:00:00 .. 16:15:00 (UTC). loadgen ch14-1, plugin a46e6adae1ca, Webkit 76cd01513760eda734601e9965224473f2fd9528.

41 passed, 2 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=570 attempts=570 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:39 missed:2 skipped_overlap:2 succeeded:525 unknown:1] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=98 refused=98 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=1 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=140 ms p99.9=326 max=439 n=8073 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=150 ms p99.9=266 max=332 n=2144 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=156 ms p99.9=511 max=600 n=6709 errors=42 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=439 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=82 ms p99.9=201 max=380 n=2715 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=93 ms p99.9=163 max=166 n=777 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=98 ms p99.9=335 max=536 n=2336 errors=18 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=380 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=166 ms p99.9=345 max=345 n=281 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=117 ms p99.9=186 max=186 n=545 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=287 ms p99.9=568 max=639 n=1141 errors=1 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=345 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=195 ms p99.9=304 max=304 n=110 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=108 ms p99.9=125 max=125 n=128 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=321 ms p99.9=630 max=630 n=287 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=304 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=25 ms max=55 n=418 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=27 ms max=44 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=37 ms max=102 n=418 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=43 ms max=69 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=27 ms max=55 n=418 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=26 ms max=52 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=31.1s p95=38.4s max=39.2s (claim delay p95=31.6s; tick to execution created p95=14.5s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (516 of 516; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=1 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 14773 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r-rerun-run100-db-1 CPU mean | <= 60 % | mean=90% p95=147% max=286% n=180 rss-max=380 MiB | FAIL |
| R1-cronhub-ch14r-rerun-run100-webkit-1 | cronhub-ch14r-rerun-run100-webkit-1 CPU | mean <= 50 % | mean=13% p95=23% max=45% n=180 | PASS |
| R2-cronhub-ch14r-rerun-run100-webkit-1 | cronhub-ch14r-rerun-run100-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=74 MiB | NOT MEASURED |
| R1-cronhub-ch14r-rerun-run100-webkit2-1 | cronhub-ch14r-rerun-run100-webkit2-1 CPU | mean <= 50 % | mean=9% p95=19% max=48% n=180 | PASS |
| R2-cronhub-ch14r-rerun-run100-webkit2-1 | cronhub-ch14r-rerun-run100-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=66 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.2 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.01653085 0.016927 1} {cronhub.dispatch succeeded 19 0.7667914999999996 0.917591 1} {cronhub.incidents succeeded 19 0.16445379999999982 0.247945 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 63
- dropped_connections: 1
- enrolled: 100
- offers_claimed: 566
- probes: 98
- probes_accepted: 0
- probes_refused: 98
- replica_failovers: 61
- requests_sent: 31296
- results_accepted: 566
- results_rejected_by_server: 0
- simulated_executions: 566
- results by status: map[cancelled:1 failed:39 succeeded:525 unknown:1]
- incidents by kind: map[attempt_failed:15 attempt_unknown:1 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 166 | 0 | 39 | 104 | 143 | 188 | 188 |
| check | burst | 404 | 0 | 40 | 78 | 125 | 139 | 139 |
| check | recovery | 825 | 1 | 47 | 116 | 275 | 568 | 639 |
| claim | normal | 8073 | 0 | 67 | 140 | 201 | 326 | 439 |
| claim | burst | 2144 | 0 | 70 | 150 | 218 | 266 | 332 |
| claim | recovery | 6709 | 42 | 72 | 156 | 252 | 511 | 600 |
| heartbeat | normal | 2715 | 0 | 39 | 82 | 123 | 201 | 380 |
| heartbeat | burst | 777 | 0 | 43 | 93 | 136 | 163 | 166 |
| heartbeat | recovery | 2336 | 18 | 42 | 98 | 174 | 335 | 536 |
| probe | normal | 42 | 0 | 22 | 50 | 94 | 94 | 94 |
| probe | burst | 12 | 0 | 19 | 34 | 102 | 102 | 102 |
| probe | recovery | 36 | 0 | 21 | 54 | 63 | 63 | 63 |
| renew | normal | 5 | 0 | 37 | 100 | 100 | 100 | 100 |
| renew | burst | 12 | 0 | 43 | 62 | 68 | 68 | 68 |
| renew | recovery | 29 | 0 | 54 | 100 | 116 | 116 | 116 |
| result | normal | 110 | 0 | 68 | 195 | 235 | 304 | 304 |
| result | burst | 128 | 0 | 63 | 108 | 123 | 125 | 125 |
| result | recovery | 287 | 0 | 71 | 321 | 556 | 630 | 630 |
| start | normal | 110 | 0 | 62 | 166 | 228 | 345 | 345 |
| start | burst | 129 | 0 | 60 | 117 | 136 | 186 | 186 |
| start | recovery | 287 | 0 | 71 | 287 | 483 | 536 | 536 |
| ui_jobs | normal | 418 | 0 | 13 | 25 | 38 | 55 | 55 |
| ui_jobs | burst | 120 | 0 | 13 | 27 | 35 | 44 | 44 |
| ui_jobs | recovery | 362 | 3 | 13 | 25 | 34 | 66 | 66 |
| ui_overview | normal | 418 | 0 | 13 | 27 | 40 | 55 | 55 |
| ui_overview | burst | 120 | 0 | 14 | 26 | 50 | 52 | 52 |
| ui_overview | recovery | 362 | 3 | 14 | 30 | 40 | 72 | 72 |
| ui_runs | normal | 418 | 0 | 17 | 37 | 55 | 102 | 102 |
| ui_runs | burst | 120 | 0 | 17 | 43 | 52 | 69 | 69 |
| ui_runs | recovery | 362 | 3 | 18 | 37 | 51 | 73 | 73 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x1
- claim / recovery: transport x42
- heartbeat / recovery: transport x18
- probe / normal: 404 not_found x21, 422 validation_failed x21
- probe / burst: 404 not_found x6, 422 validation_failed x6
- probe / recovery: 404 not_found x18, 422 validation_failed x18
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r-rerun-run100-db-1 | 180 | 90 | 147 | 286 | 358 | 380 | 286 |
| cronhub-ch14r-rerun-run100-mailpit-1 | 180 | 1 | 7 | 14 | 9 | 11 | 7 |
| cronhub-ch14r-rerun-run100-redis-1 | 180 | 3 | 11 | 15 | 5 | 8 | 5 |
| cronhub-ch14r-rerun-run100-webkit-1 | 180 | 13 | 23 | 45 | 45 | 74 | 41 |
| cronhub-ch14r-rerun-run100-webkit2-1 | 180 | 9 | 19 | 48 | 41 | 66 | 44 |

## Ledger

- executions 192, targets 570, attempts 570, by status map[cancelled:1 failed:39 missed:2 skipped_overlap:2 succeeded:525 unknown:1]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.01653085 0.016927 1} {cronhub.dispatch succeeded 19 0.7667914999999996 0.917591 1} {cronhub.incidents succeeded 19 0.16445379999999982 0.247945 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 14.554629 31.600985699999992 39.24584} fanout:{81 6.533802 11.981712 15.089002} steady:{180 6.351471999999999 14.8942232 25.579448}]
- last claim after tick per tick (seconds): map[burst:{3 31.135554 38.4348114 39.24584} fanout:{9 11.981712 14.183991599999999 15.089002} steady:{180 6.351471999999999 14.8942232 25.579448}]
- unknown after start (seconds): {N:1 P50:150.119572 P95:150.119572 Max:150.119572}
- top statements:
  - 4.2 ms mean, 67 ms max, 51628 calls: `SELECT core_api.machine_require($1)`
  - 1.2 ms mean, 37 ms max, 54554 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.6 ms mean, 36 ms max, 54567 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.6 ms mean, 56 ms max, 17350 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 0.0 ms mean, 23 ms max, 320809 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 3.5 ms mean, 32 ms max, 1590 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 11 ms max, 51628 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 35 ms max, 25885 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `

## Chaos events

- +5m0s restart webkit2: issued 16:05:00, returned 16:05:01 
- +10m0s restart webkit: issued 16:10:00, returned 16:10:01 
