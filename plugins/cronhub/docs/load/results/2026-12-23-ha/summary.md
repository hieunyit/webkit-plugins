# ha: 100 hosts, 2 replica(s), poll 5s

Window 13:35:00 .. 13:45:00 (UTC). loadgen ch14-1, plugin 78f4c4804ce4+dirty, Webkit 725e3a87eda68ae4b713ec78464a80d635b3ec37.

33 passed, 1 failed, 10 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=400 attempts=400 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:29 skipped_overlap:1 succeeded:368 unknown:1] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=64 refused=64 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=1 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | no samples | NOT MEASURED |
| L1-burst | claim p95 burst | <= 1000 ms | p95=208 ms p99.9=286 max=301 n=2096 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=219 ms p99.9=349 max=460 n=8859 errors=68 | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | no samples | NOT MEASURED |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=173 ms p99.9=226 max=262 n=711 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=191 ms p99.9=331 max=375 n=3077 errors=72 | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=214 ms p99.9=283 max=283 n=551 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=289 ms p99.9=429 max=429 n=751 errors=10 | PASS |
| L4-normal | result p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L4-burst | result p95 burst | <= 1000 ms | p95=211 ms p99.9=254 max=254 n=129 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=273 ms p99.9=356 max=356 n=220 errors=0 | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | no samples | NOT MEASURED |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=20 ms max=25 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | no samples | NOT MEASURED |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=30 ms max=43 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | no samples | NOT MEASURED |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=21 ms max=25 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=2 p50=24.7s p95=25.5s max=25.6s (claim delay p95=20.0s; tick to execution created p95=6.5s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (363 of 363; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=1 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 3487 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14-ha-db-1 CPU mean | <= 60 % | mean=374% p95=549% max=643% n=120 rss-max=658 MiB | FAIL |
| R1-cronhub-ch14-ha-webkit-1 | cronhub-ch14-ha-webkit-1 CPU | mean <= 50 % | mean=21% p95=46% max=99% n=102 | PASS |
| R2-cronhub-ch14-ha-webkit-1 | cronhub-ch14-ha-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=71 MiB | NOT MEASURED |
| R1-cronhub-ch14-ha-webkit2-1 | cronhub-ch14-ha-webkit2-1 CPU | mean <= 50 % | mean=18% p95=41% max=49% n=101 | PASS |
| R2-cronhub-ch14-ha-webkit2-1 | cronhub-ch14-ha-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=60 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=8.1 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0180445 0.018106 1} {cronhub.dispatch succeeded 14 0.46860589999999996 0.511489 1} {cronhub.incidents succeeded 14 0.074663 0.086909 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit2 killed at 13:37:00: 12.7 -> 25.4 req/s (x2.00) | PASS |
| H2 | hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more) | >= 1.7 x the pre-kill rate | webkit killed at 13:41:00: 0.0 -> 25.1 req/s (x25100.57) | PASS |

## Client counters

- cycle_backoffs: 142
- dropped_connections: 1
- enrolled: 100
- offers_claimed: 399
- probes: 64
- probes_accepted: 0
- probes_refused: 64
- replica_failovers: 150
- requests_sent: 23090
- results_accepted: 399
- results_rejected_by_server: 0
- simulated_executions: 399
- results by status: map[cancelled:1 failed:29 succeeded:368 unknown:1]
- incidents by kind: map[attempt_failed:12 attempt_unknown:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | burst | 408 | 0 | 125 | 168 | 198 | 283 | 283 |
| check | recovery | 515 | 10 | 125 | 207 | 286 | 342 | 362 |
| claim | burst | 2096 | 0 | 151 | 208 | 246 | 286 | 301 |
| claim | recovery | 8859 | 68 | 151 | 219 | 271 | 349 | 460 |
| heartbeat | burst | 711 | 0 | 123 | 173 | 202 | 226 | 262 |
| heartbeat | recovery | 3077 | 72 | 124 | 191 | 251 | 331 | 375 |
| probe | burst | 10 | 0 | 102 | 133 | 133 | 133 | 133 |
| probe | recovery | 48 | 0 | 108 | 168 | 225 | 225 | 225 |
| renew | burst | 13 | 0 | 133 | 154 | 159 | 159 | 159 |
| renew | recovery | 17 | 0 | 132 | 168 | 174 | 174 | 174 |
| result | burst | 129 | 0 | 151 | 211 | 253 | 254 | 254 |
| result | recovery | 220 | 0 | 149 | 273 | 341 | 356 | 356 |
| start | burst | 130 | 0 | 143 | 214 | 234 | 269 | 269 |
| start | recovery | 219 | 0 | 152 | 289 | 336 | 429 | 429 |
| ui_jobs | burst | 120 | 0 | 12 | 20 | 22 | 25 | 25 |
| ui_jobs | recovery | 480 | 95 | 13 | 20 | 27 | 30 | 30 |
| ui_overview | burst | 120 | 0 | 13 | 21 | 24 | 25 | 25 |
| ui_overview | recovery | 480 | 95 | 14 | 22 | 25 | 74 | 74 |
| ui_runs | burst | 120 | 0 | 18 | 30 | 42 | 43 | 43 |
| ui_runs | recovery | 480 | 95 | 18 | 28 | 36 | 62 | 62 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x10
- claim / recovery: transport x68
- heartbeat / recovery: transport x72
- probe / burst: 404 not_found x5, 422 validation_failed x5
- probe / recovery: 404 not_found x24, 422 validation_failed x24
- ui_jobs / recovery: transport x95
- ui_overview / recovery: transport x95
- ui_runs / recovery: transport x95

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14-ha-db-1 | 120 | 374 | 549 | 643 | 629 | 658 | 402 |
| cronhub-ch14-ha-mailpit-1 | 120 | 1 | 14 | 17 | 6 | 7 | 6 |
| cronhub-ch14-ha-redis-1 | 120 | 5 | 15 | 16 | 4 | 5 | 4 |
| cronhub-ch14-ha-webkit-1 | 102 | 21 | 46 | 99 | 44 | 71 | 36 |
| cronhub-ch14-ha-webkit2-1 | 101 | 18 | 41 | 49 | 41 | 60 | 45 |

## Ledger

- executions 139, targets 400, attempts 400, by status map[cancelled:1 failed:29 skipped_overlap:1 succeeded:368 unknown:1]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0180445 0.018106 1} {cronhub.dispatch succeeded 14 0.46860589999999996 0.511489 1} {cronhub.incidents succeeded 14 0.074663 0.086909 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{170 10.0287315 19.951737399999985 25.618589} fanout:{63 6.344132 12.267039299999999 15.022155} steady:{130 6.8355485 12.831024149999998 17.302707}]
- last claim after tick per tick (seconds): map[burst:{2 24.701255 25.5268556 25.618589} fanout:{7 7.94636 14.317560599999998 15.022155} steady:{130 6.8355485 12.831024149999998 17.302707}]
- unknown after start (seconds): {N:1 P50:150.150835 P95:150.150835 Max:150.150835}
- top statements:
  - 8.1 ms mean, 195 ms max, 33749 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 15 ms max, 35453 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 14 ms max, 35460 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 7 ms max, 33750 calls: `SELECT least(c.expires_at, rb.expires_at, p.expires_at) FROM core.machine_credentials c JOIN core.service_accounts sa ON sa.id = c.service_account_id AND sa.sta`
  - 0.4 ms mean, 4 ms max, 16925 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c JOIN core.plugins pl O`
  - 0.0 ms mean, 10 ms max, 209710 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.1 ms mean, 3 ms max, 33750 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.4 ms mean, 37 ms max, 11335 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`

## Chaos events

- +2m0s kill webkit2: issued 13:37:00, returned 13:37:00 
- +3m30s start webkit2: issued 13:38:30, returned 13:38:34 
- +6m0s kill webkit: issued 13:41:00, returned 13:41:00 
- +7m30s start webkit: issued 13:42:30, returned 13:42:33 
