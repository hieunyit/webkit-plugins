# rerun-run100b: 100 hosts, 2 replica(s), poll 5s

Window 18:49:00 .. 19:04:00 (UTC). loadgen ch14-1, plugin a46e6adae1ca, Webkit 76cd01513760eda734601e9965224473f2fd9528.

42 passed, 1 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=570 attempts=570 non-final=0 extra-attempts=0 drained=true by-status=map[failed:37 missed:3 skipped_overlap:2 succeeded:527 unknown:1] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=86 refused=86 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=1 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=75 ms p99.9=102 max=131 n=8160 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=69 ms p99.9=109 max=142 n=2159 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=81 ms p99.9=135 max=175 n=6750 errors=46 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=131 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=39 ms p99.9=60 max=63 n=2710 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=35 ms p99.9=52 max=61 n=729 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=41 ms p99.9=113 max=129 n=2378 errors=14 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=63 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=59 ms p99.9=86 max=86 n=236 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=61 ms p99.9=85 max=85 n=542 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=74 ms p99.9=124 max=127 n=1112 errors=0 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=86 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=60 ms p99.9=77 max=77 n=102 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=58 ms p99.9=87 max=87 n=128 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=78 ms p99.9=163 max=163 n=286 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=77 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=15 ms max=23 n=416 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=14 ms max=17 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=21 ms max=29 n=416 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=20 ms max=28 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=16 ms max=25 n=416 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=15 ms max=18 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=22.7s p95=28.0s max=28.5s (claim delay p95=21.9s; tick to execution created p95=9.2s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (516 of 516; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=1 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 14766 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r-rerun-run100b-db-1 CPU mean | <= 60 % | mean=124% p95=201% max=293% n=180 rss-max=374 MiB | FAIL |
| R1-cronhub-ch14r-rerun-run100b-webkit-1 | cronhub-ch14r-rerun-run100b-webkit-1 CPU | mean <= 50 % | mean=15% p95=27% max=56% n=180 | PASS |
| R2-cronhub-ch14r-rerun-run100b-webkit-1 | cronhub-ch14r-rerun-run100b-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=46 MiB | NOT MEASURED |
| R1-cronhub-ch14r-rerun-run100b-webkit2-1 | cronhub-ch14r-rerun-run100b-webkit2-1 CPU | mean <= 50 % | mean=13% p95=23% max=52% n=180 | PASS |
| R2-cronhub-ch14r-rerun-run100b-webkit2-1 | cronhub-ch14r-rerun-run100b-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=52 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.0 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0141335 0.014465 1} {cronhub.dispatch succeeded 19 0.38316059999999996 0.399708 1} {cronhub.incidents succeeded 19 0.07376279999999996 0.086487 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 61
- dropped_connections: 1
- enrolled: 100
- offers_claimed: 565
- probes: 86
- probes_accepted: 0
- probes_refused: 86
- replica_failovers: 60
- requests_sent: 32371
- results_accepted: 565
- results_rejected_by_server: 0
- simulated_executions: 565
- results by status: map[failed:37 succeeded:527 unknown:1]
- incidents by kind: map[attempt_failed:14 attempt_unknown:1 tick_missed:3]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 133 | 0 | 33 | 39 | 45 | 45 | 45 |
| check | burst | 401 | 0 | 29 | 37 | 46 | 66 | 66 |
| check | recovery | 798 | 0 | 33 | 44 | 65 | 119 | 127 |
| claim | normal | 8160 | 0 | 56 | 75 | 87 | 102 | 131 |
| claim | burst | 2159 | 0 | 49 | 69 | 79 | 109 | 142 |
| claim | recovery | 6750 | 46 | 60 | 81 | 98 | 135 | 175 |
| heartbeat | normal | 2710 | 0 | 30 | 39 | 47 | 60 | 63 |
| heartbeat | burst | 729 | 0 | 28 | 35 | 42 | 52 | 61 |
| heartbeat | recovery | 2378 | 14 | 31 | 41 | 56 | 113 | 129 |
| probe | normal | 36 | 0 | 15 | 30 | 31 | 31 | 31 |
| probe | burst | 10 | 0 | 12 | 24 | 24 | 24 | 24 |
| probe | recovery | 36 | 0 | 16 | 33 | 75 | 75 | 75 |
| renew | normal | 3 | 0 | 39 | 43 | 43 | 43 | 43 |
| renew | burst | 12 | 0 | 29 | 40 | 42 | 42 | 42 |
| renew | recovery | 28 | 0 | 34 | 45 | 51 | 51 | 51 |
| result | normal | 102 | 0 | 49 | 60 | 64 | 77 | 77 |
| result | burst | 128 | 0 | 44 | 58 | 86 | 87 | 87 |
| result | recovery | 286 | 0 | 48 | 78 | 122 | 163 | 163 |
| start | normal | 100 | 0 | 46 | 59 | 67 | 86 | 86 |
| start | burst | 129 | 0 | 43 | 61 | 73 | 85 | 85 |
| start | recovery | 286 | 0 | 47 | 74 | 114 | 124 | 124 |
| ui_jobs | normal | 416 | 0 | 11 | 15 | 19 | 23 | 23 |
| ui_jobs | burst | 120 | 0 | 10 | 14 | 17 | 17 | 17 |
| ui_jobs | recovery | 364 | 2 | 11 | 16 | 22 | 71 | 71 |
| ui_overview | normal | 416 | 0 | 12 | 16 | 20 | 25 | 25 |
| ui_overview | burst | 120 | 0 | 10 | 15 | 18 | 18 | 18 |
| ui_overview | recovery | 364 | 2 | 12 | 16 | 19 | 24 | 24 |
| ui_runs | normal | 416 | 0 | 15 | 21 | 25 | 29 | 29 |
| ui_runs | burst | 120 | 0 | 15 | 20 | 23 | 28 | 28 |
| ui_runs | recovery | 364 | 2 | 15 | 21 | 25 | 28 | 28 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x46
- heartbeat / recovery: transport x14
- probe / normal: 404 not_found x18, 422 validation_failed x18
- probe / burst: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x18, 422 validation_failed x18
- ui_jobs / recovery: transport x2
- ui_overview / recovery: transport x2
- ui_runs / recovery: transport x2

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r-rerun-run100b-db-1 | 180 | 124 | 201 | 293 | 348 | 374 | 280 |
| cronhub-ch14r-rerun-run100b-mailpit-1 | 180 | 1 | 7 | 17 | 6 | 8 | 6 |
| cronhub-ch14r-rerun-run100b-redis-1 | 180 | 4 | 14 | 15 | 5 | 8 | 4 |
| cronhub-ch14r-rerun-run100b-webkit-1 | 180 | 15 | 27 | 56 | 43 | 46 | 40 |
| cronhub-ch14r-rerun-run100b-webkit2-1 | 180 | 13 | 23 | 52 | 40 | 52 | 43 |

## Ledger

- executions 192, targets 570, attempts 570, by status map[failed:37 missed:3 skipped_overlap:2 succeeded:527 unknown:1]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0141335 0.014465 1} {cronhub.dispatch succeeded 19 0.38316059999999996 0.399708 1} {cronhub.incidents succeeded 19 0.07376279999999996 0.086487 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 10.922792 21.879566699999998 28.547837} fanout:{81 9.802636 13.908811 19.23185} steady:{180 9.6162815 14.158391399999987 21.058178}]
- last claim after tick per tick (seconds): map[burst:{3 22.683026 27.9613559 28.547837} fanout:{9 13.633591 17.1655972 19.23185} steady:{180 9.6162815 14.158391399999987 21.058178}]
- unknown after start (seconds): {N:1 P50:150.055846 P95:150.055846 Max:150.055846}
- top statements:
  - 4.0 ms mean, 28 ms max, 51616 calls: `SELECT core_api.machine_require($1)`
  - 1.1 ms mean, 10 ms max, 54523 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.6 ms mean, 5 ms max, 54535 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.0 ms mean, 4 ms max, 320557 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN `
  - 0.4 ms mean, 4 ms max, 17423 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 0.1 ms mean, 4 ms max, 51616 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 3.2 ms mean, 16 ms max, 1558 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.2 ms mean, 11 ms max, 25871 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `

## Chaos events

- +5m0s restart webkit2: issued 18:54:00, returned 18:54:01 
- +10m0s restart webkit: issued 18:59:00, returned 18:59:01 
