# autoplan1000: 1000 hosts, 2 replica(s), poll 15s

Window 22:33:00 .. 22:41:00 (UTC). loadgen ch14-1, plugin d7213647c8f4, Webkit 76cd01513760eda734601e9965224473f2fd9528.

36 passed, 5 failed, 5 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=3500 attempts=3500 non-final=12 extra-attempts=0 drained=false by-status=map[cancelled:19 failed:252 missed:11 running:12 skipped_overlap:22 succeeded:3168 unknown:16] | FAIL |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=4 refused=4 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=27 not-unknown=11 extra-attempts=0 | FAIL |
| L1-normal | claim p95 normal | <= 250 ms | p95=46 ms p99.9=102 max=148 n=19635 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=591 ms p99.9=718 max=757 n=10434 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=148 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=39 ms p99.9=94 max=150 n=19731 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=560 ms p99.9=692 max=709 n=11290 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=150 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=73 ms p99.9=106 max=113 n=1833 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=648 ms p99.9=724 max=742 n=8343 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=113 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=69 ms p99.9=141 max=144 n=729 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=645 ms p99.9=725 max=756 n=2484 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=144 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=24 ms max=42 n=300 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=23 ms max=31 n=180 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=18 ms max=29 n=300 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=20 ms max=25 n=180 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=18 ms max=29 n=300 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=18 ms max=29 n=179 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=16 p50=54.0s p95=57.2s max=58.3s (claim delay p95=41.0s; tick to execution created p95=12.1s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 99.87 % (3121 of 3125; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=16 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 74479 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=467 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=3 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x37] | PASS |
| R3-cpu | cronhub-dbprof-autoplan1000-db-1 CPU mean | <= 200 % | mean=289% p95=482% max=502% n=96 rss-max=526 MiB | FAIL |
| R1-cronhub-dbprof-autoplan1000-webkit-1 | cronhub-dbprof-autoplan1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=73% p95=117% max=137% n=96 | PASS |
| R2-cronhub-dbprof-autoplan1000-webkit-1 | cronhub-dbprof-autoplan1000-webkit-1 RSS | <= 1024 MiB | max=77 MiB | PASS |
| R1-cronhub-dbprof-autoplan1000-webkit2-1 | cronhub-dbprof-autoplan1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=80% p95=125% max=135% n=96 | PASS |
| R2-cronhub-dbprof-autoplan1000-webkit2-1 | cronhub-dbprof-autoplan1000-webkit2-1 RSS | <= 1024 MiB | max=73 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=33 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.0 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.02348975 0.023569 1} {cronhub.dispatch succeeded 12 2.6901098999999995 2.989014 1} {cronhub.incidents succeeded 12 0.1477118 0.157614 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 858
- dropped_connections: 27
- enrolled: 1000
- offers_claimed: 3492
- probes: 4
- probes_accepted: 0
- probes_refused: 4
- replica_failovers: 0
- requests_sent: 106846
- results_accepted: 3436
- results_rejected_by_server: 44
- simulated_executions: 3448
- results by status: map[failed:252 succeeded:3168 unknown:16]
- incidents by kind: map[attempt_failed:80 attempt_unknown:8 tick_missed:4]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1100 | 0 | 25 | 42 | 66 | 94 | 113 |
| check | burst | 5691 | 0 | 39 | 581 | 646 | 693 | 710 |
| claim | normal | 19635 | 0 | 27 | 46 | 65 | 102 | 148 |
| claim | burst | 10434 | 0 | 34 | 591 | 669 | 718 | 757 |
| heartbeat | normal | 19731 | 0 | 24 | 39 | 57 | 94 | 150 |
| heartbeat | burst | 11290 | 0 | 29 | 560 | 641 | 692 | 709 |
| probe | normal | 4 | 0 | 9 | 28 | 28 | 28 | 28 |
| renew | normal | 38 | 0 | 29 | 47 | 83 | 83 | 83 |
| renew | burst | 161 | 0 | 31 | 92 | 169 | 210 | 210 |
| result | normal | 729 | 0 | 41 | 69 | 96 | 141 | 144 |
| result | burst | 2484 | 0 | 197 | 645 | 693 | 725 | 756 |
| start | normal | 695 | 0 | 38 | 73 | 91 | 106 | 112 |
| start | burst | 2491 | 0 | 300 | 648 | 697 | 724 | 742 |
| ui_jobs | normal | 300 | 0 | 16 | 24 | 29 | 42 | 42 |
| ui_jobs | burst | 180 | 0 | 16 | 23 | 30 | 31 | 31 |
| ui_overview | normal | 300 | 0 | 11 | 18 | 22 | 29 | 29 |
| ui_overview | burst | 179 | 0 | 12 | 18 | 23 | 29 | 29 |
| ui_runs | normal | 300 | 0 | 11 | 18 | 25 | 29 | 29 |
| ui_runs | burst | 180 | 0 | 12 | 20 | 21 | 25 | 25 |

## Non-2xx responses by operation, class and code

- check / burst: 503 plugin_unavailable x94
- claim / burst: 503 plugin_unavailable x35
- heartbeat / burst: 503 plugin_unavailable x176
- probe / normal: 404 not_found x2, 422 validation_failed x2
- result / burst: 409 invalid_state_transition x37, 503 plugin_unavailable x125
- start / burst: 503 plugin_unavailable x37
- ui_jobs / burst: 503 plugin_unavailable x1
- ui_overview / burst: 503 plugin_unavailable x1
- ui_runs / burst: 503 plugin_unavailable x1

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-dbprof-autoplan1000-db-1 | 96 | 289 | 482 | 502 | 466 | 526 | 526 |
| cronhub-dbprof-autoplan1000-mailpit-1 | 96 | 2 | 16 | 20 | 6 | 6 | 6 |
| cronhub-dbprof-autoplan1000-redis-1 | 96 | 5 | 15 | 18 | 4 | 9 | 4 |
| cronhub-dbprof-autoplan1000-webkit-1 | 96 | 73 | 117 | 137 | 76 | 77 | 73 |
| cronhub-dbprof-autoplan1000-webkit2-1 | 96 | 80 | 125 | 135 | 72 | 73 | 73 |

## Ledger

- executions 1021, targets 3500, attempts 3500, by status map[cancelled:19 failed:252 missed:11 running:12 skipped_overlap:22 succeeded:3168 unknown:16]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.02348975 0.023569 1} {cronhub.dispatch succeeded 12 2.6901098999999995 2.989014 1} {cronhub.incidents succeeded 12 0.1477118 0.157614 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{1697 21.033135 40.98453059999999 58.334898} fanout:{424 22.8447785 50.42790904999997 57.662558} steady:{994 21.220855 43.87725904999999 59.591171}]
- last claim after tick per tick (seconds): map[burst:{16 53.950497999999996 57.216585 58.334898} fanout:{5 54.112072 57.1740876 57.662558} steady:{994 21.220855 43.87725904999999 59.591171}]
- unknown after start (seconds): {N:16 P50:150.0439675 P95:150.05447999999998 Max:150.060738}
- top statements:
  - 2.6 ms mean, 21 ms max, 172407 calls: `SELECT core_api.machine_require($1)`
  - 0.9 ms mean, 10 ms max, 174349 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 4.0 ms mean, 26 ms max, 35164 calls: `SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::t`
  - 0.7 ms mean, 10 ms max, 174363 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.0 ms mean, 10 ms max, 1085256 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN `
  - 0.1 ms mean, 12 ms max, 172405 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 2.0 ms mean, 16 ms max, 9555 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.2 ms mean, 7 ms max, 86691 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
