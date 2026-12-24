# base300: 300 hosts, 2 replica(s), poll 10s

Window 21:26:00 .. 21:34:00 (UTC). loadgen ch14-1, plugin d7213647c8f4, Webkit 76cd01513760eda734601e9965224473f2fd9528.

37 passed, 2 failed, 7 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1050 attempts=1050 non-final=0 extra-attempts=0 drained=true by-status=map[failed:76 missed:4 skipped_overlap:7 succeeded:955 unknown:8] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=32 refused=32 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=8 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=86 ms p99.9=134 max=182 n=8804 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=104 ms p99.9=266 max=299 n=4923 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=182 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=50 ms p99.9=108 max=130 n=4464 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=67 ms p99.9=226 max=251 n=2668 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=130 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=84 ms p99.9=187 max=187 n=558 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=143 ms p99.9=253 max=273 n=2097 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=187 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=85 ms p99.9=157 max=157 n=220 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=170 ms p99.9=273 max=273 n=460 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=157 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=23 ms max=34 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=25 ms max=37 n=180 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=23 ms max=37 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=26 ms max=29 n=180 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=20 ms max=28 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=21 ms max=37 n=180 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=6 p50=33.7s p95=39.9s max=40.6s (claim delay p95=27.9s; tick to execution created p95=2.4s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (940 of 940; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=8 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 24194 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-dbprof-base300-db-1 CPU mean | <= 60 % | mean=215% p95=346% max=541% n=96 rss-max=453 MiB | FAIL |
| R1-cronhub-dbprof-base300-webkit-1 | cronhub-dbprof-base300-webkit-1 CPU | mean <= 50 % | mean=25% p95=42% max=80% n=96 | PASS |
| R2-cronhub-dbprof-base300-webkit-1 | cronhub-dbprof-base300-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=54 MiB | NOT MEASURED |
| R1-cronhub-dbprof-base300-webkit2-1 | cronhub-dbprof-base300-webkit2-1 CPU | mean <= 50 % | mean=28% p95=55% max=76% n=96 | PASS |
| R2-cronhub-dbprof-base300-webkit2-1 | cronhub-dbprof-base300-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=53 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=33 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.5 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.0202026 0.020499 1} {cronhub.dispatch succeeded 11 1.131513 1.145414 1} {cronhub.incidents succeeded 11 0.09334400000000001 0.09445 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 4
- dropped_connections: 8
- enrolled: 300
- offers_claimed: 1039
- probes: 32
- probes_accepted: 0
- probes_refused: 32
- replica_failovers: 0
- requests_sent: 34141
- results_accepted: 1039
- results_rejected_by_server: 0
- simulated_executions: 1039
- results by status: map[failed:76 succeeded:955 unknown:8]
- incidents by kind: map[attempt_failed:22 attempt_unknown:3 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 339 | 0 | 37 | 53 | 72 | 187 | 187 |
| check | burst | 1598 | 0 | 38 | 72 | 129 | 240 | 273 |
| claim | normal | 8804 | 0 | 61 | 86 | 105 | 134 | 182 |
| claim | burst | 4923 | 0 | 66 | 104 | 149 | 266 | 299 |
| heartbeat | normal | 4464 | 0 | 34 | 50 | 70 | 108 | 130 |
| heartbeat | burst | 2668 | 0 | 35 | 67 | 142 | 226 | 251 |
| probe | normal | 14 | 0 | 19 | 46 | 54 | 54 | 54 |
| probe | burst | 8 | 0 | 14 | 35 | 35 | 35 | 35 |
| renew | normal | 10 | 0 | 39 | 48 | 48 | 48 | 48 |
| renew | burst | 59 | 0 | 41 | 56 | 74 | 77 | 77 |
| result | normal | 220 | 0 | 59 | 85 | 110 | 157 | 157 |
| result | burst | 460 | 0 | 66 | 170 | 233 | 273 | 273 |
| start | normal | 209 | 0 | 52 | 84 | 98 | 121 | 121 |
| start | burst | 440 | 0 | 61 | 143 | 238 | 253 | 253 |
| ui_jobs | normal | 300 | 0 | 15 | 23 | 28 | 34 | 34 |
| ui_jobs | burst | 180 | 0 | 16 | 25 | 28 | 37 | 37 |
| ui_overview | normal | 300 | 0 | 13 | 20 | 24 | 28 | 28 |
| ui_overview | burst | 180 | 0 | 14 | 21 | 23 | 37 | 37 |
| ui_runs | normal | 300 | 0 | 15 | 23 | 27 | 37 | 37 |
| ui_runs | burst | 180 | 0 | 17 | 26 | 29 | 29 | 29 |

## Non-2xx responses by operation, class and code

- probe / normal: 404 not_found x7, 422 validation_failed x7
- probe / burst: 404 not_found x4, 422 validation_failed x4

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-dbprof-base300-db-1 | 96 | 215 | 346 | 541 | 415 | 453 | 446 |
| cronhub-dbprof-base300-mailpit-1 | 96 | 1 | 15 | 17 | 6 | 6 | 6 |
| cronhub-dbprof-base300-redis-1 | 96 | 5 | 14 | 15 | 8 | 8 | 4 |
| cronhub-dbprof-base300-webkit-1 | 96 | 25 | 42 | 80 | 54 | 54 | 54 |
| cronhub-dbprof-base300-webkit2-1 | 96 | 28 | 55 | 76 | 51 | 53 | 53 |

## Ledger

- executions 311, targets 1050, attempts 1050, by status map[failed:76 missed:4 skipped_overlap:7 succeeded:955 unknown:8]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.0202026 0.020499 1} {cronhub.dispatch succeeded 11 1.131513 1.145414 1} {cronhub.incidents succeeded 11 0.09334400000000001 0.09445 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{510 9.912865499999999 27.8656293 40.580797} fanout:{130 6.944103500000001 17.66099275 27.953527} steady:{300 8.202428000000001 21.167180950000006 29.369899}]
- last claim after tick per tick (seconds): map[burst:{6 33.676896 39.92273175 40.580797} fanout:{5 18.151012 26.207438 27.953527} steady:{300 8.202428000000001 21.167180950000006 29.369899}]
- unknown after start (seconds): {N:8 P50:150.060469 P95:150.0772822 Max:150.081387}
- top statements:
  - 4.5 ms mean, 23 ms max, 50226 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 11 ms max, 51834 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 10 ms max, 51844 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.0 ms mean, 17 ms max, 14339 calls: `SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::t`
  - 0.0 ms mean, 8 ms max, 313374 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN `
  - 3.6 ms mean, 18 ms max, 2012 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 4 ms max, 50225 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.1 ms mean, 6 ms max, 50226 calls: `DELETE FROM core.machine_tx_proofs WHERE id = proof AND plugin_id = g.plugin_id AND transaction_id = txid_current() RETURNING *`
