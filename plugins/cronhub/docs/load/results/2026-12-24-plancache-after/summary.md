# after: 300 hosts, 2 replica(s), poll 10s

Window 23:34:00 .. 23:39:00 (UTC). loadgen ch14-1, plugin cbba7198f7d2, Webkit 76cd01513760eda734601e9965224473f2fd9528.

36 passed, 3 failed, 7 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=570 attempts=570 non-final=0 extra-attempts=0 drained=false by-status=map[failed:43 missed:2 succeeded:519 unknown:6] | FAIL |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=16 refused=16 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=6 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=51 ms p99.9=121 max=131 n=5276 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=63 ms p99.9=275 max=278 n=3238 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=131 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=51 ms p99.9=127 max=134 n=2641 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=68 ms p99.9=299 max=311 n=1704 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=134 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=72 ms p99.9=119 max=119 n=376 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=135 ms p99.9=310 max=310 n=1624 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=119 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=85 ms p99.9=126 max=126 n=153 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=156 ms p99.9=304 max=304 n=382 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=126 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=26 ms max=39 n=180 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=27 ms max=52 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=27 ms max=31 n=180 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=31 ms max=49 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=23 ms max=36 n=180 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=23 ms max=38 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=3 p50=38.3s p95=45.1s max=45.9s (claim delay p95=36.2s; tick to execution created p95=8.3s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (513 of 513; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=6 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 15394 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-plancache-after-db-1 CPU mean | <= 60 % | mean=108% p95=198% max=220% n=60 rss-max=442 MiB | FAIL |
| R1-cronhub-plancache-after-webkit-1 | cronhub-plancache-after-webkit-1 CPU | mean <= 50 % | mean=22% p95=49% max=56% n=60 | PASS |
| R2-cronhub-plancache-after-webkit-1 | cronhub-plancache-after-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=55 MiB | NOT MEASURED |
| R1-cronhub-plancache-after-webkit2-1 | cronhub-plancache-after-webkit2-1 CPU | mean <= 50 % | mean=26% p95=46% max=56% n=60 | PASS |
| R2-cronhub-plancache-after-webkit2-1 | cronhub-plancache-after-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=52 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=33 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=2.4 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.02553455 0.025711 1} {cronhub.dispatch succeeded 8 0.8207286 0.842157 1} {cronhub.incidents succeeded 8 0.14638784999999999 0.163002 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 1
- dropped_connections: 6
- enrolled: 300
- offers_claimed: 568
- probes: 16
- probes_accepted: 0
- probes_refused: 16
- replica_failovers: 0
- requests_sent: 24522
- results_accepted: 568
- results_rejected_by_server: 0
- simulated_executions: 568
- results by status: map[failed:43 succeeded:519 unknown:6]
- incidents by kind: map[attempt_failed:16 attempt_unknown:3 tick_missed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 220 | 0 | 32 | 49 | 61 | 87 | 87 |
| check | burst | 1197 | 0 | 30 | 54 | 83 | 243 | 262 |
| claim | normal | 5276 | 0 | 32 | 51 | 71 | 121 | 131 |
| claim | burst | 3238 | 0 | 31 | 63 | 153 | 275 | 278 |
| heartbeat | normal | 2641 | 0 | 32 | 51 | 86 | 127 | 134 |
| heartbeat | burst | 1704 | 0 | 32 | 68 | 199 | 299 | 311 |
| probe | normal | 6 | 0 | 17 | 34 | 34 | 34 | 34 |
| probe | burst | 6 | 0 | 20 | 154 | 154 | 154 | 154 |
| renew | normal | 6 | 0 | 33 | 39 | 39 | 39 | 39 |
| renew | burst | 39 | 0 | 31 | 49 | 50 | 50 | 50 |
| result | normal | 153 | 0 | 49 | 85 | 97 | 126 | 126 |
| result | burst | 382 | 0 | 49 | 156 | 257 | 304 | 304 |
| start | normal | 150 | 0 | 45 | 72 | 110 | 119 | 119 |
| start | burst | 388 | 0 | 50 | 135 | 265 | 310 | 310 |
| ui_jobs | normal | 180 | 0 | 17 | 26 | 36 | 39 | 39 |
| ui_jobs | burst | 120 | 0 | 16 | 27 | 32 | 52 | 52 |
| ui_overview | normal | 180 | 0 | 14 | 23 | 29 | 36 | 36 |
| ui_overview | burst | 120 | 0 | 15 | 23 | 29 | 38 | 38 |
| ui_runs | normal | 180 | 0 | 18 | 27 | 30 | 31 | 31 |
| ui_runs | burst | 120 | 0 | 18 | 31 | 44 | 49 | 49 |

## Non-2xx responses by operation, class and code

- probe / normal: 404 not_found x3, 422 validation_failed x3
- probe / burst: 404 not_found x3, 422 validation_failed x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-plancache-after-db-1 | 60 | 108 | 198 | 220 | 403 | 442 | 433 |
| cronhub-plancache-after-mailpit-1 | 60 | 1 | 9 | 9 | 6 | 9 | 6 |
| cronhub-plancache-after-redis-1 | 60 | 4 | 14 | 16 | 4 | 8 | 4 |
| cronhub-plancache-after-webkit-1 | 60 | 22 | 49 | 56 | 54 | 55 | 54 |
| cronhub-plancache-after-webkit2-1 | 60 | 26 | 46 | 56 | 51 | 52 | 52 |

## Ledger

- executions 186, targets 570, attempts 570, by status map[failed:43 missed:2 succeeded:519 unknown:6]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.02553455 0.025711 1} {cronhub.dispatch succeeded 8 0.8207286 0.842157 1} {cronhub.incidents succeeded 8 0.14638784999999999 0.163002 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{255 16.338858 36.2196552 45.895354} fanout:{78 13.2855025 26.009731999999993 33.864038} steady:{180 13.618894000000001 27.096924549999986 29.678103}]
- last claim after tick per tick (seconds): map[burst:{3 38.28882 45.134700599999995 45.895354} fanout:{3 26.665099 33.1441441 33.864038} steady:{180 13.618894000000001 27.096924549999986 29.678103}]
- unknown after start (seconds): {N:6 P50:150.0464545 P95:150.05480875 Max:150.054856}
- top statements:
  - 2.4 ms mean, 24 ms max, 38114 calls: `SELECT core_api.machine_require($1)`
  - 1.2 ms mean, 23 ms max, 39351 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 22 ms max, 39359 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.0 ms mean, 8 ms max, 238509 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.1 ms mean, 6 ms max, 38114 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 8 ms max, 19070 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 9 ms max, 38114 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`
  - 1.9 ms mean, 12 ms max, 1648 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
