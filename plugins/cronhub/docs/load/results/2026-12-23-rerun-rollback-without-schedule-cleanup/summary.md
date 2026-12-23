# rerun-rollback-without-schedule-cleanup: 20 hosts, 1 replica(s), poll 5s

Window 18:34:00 .. 18:43:00 (UTC). loadgen ch14-1, plugin a46e6adae1ca, Webkit 76cd01513760eda734601e9965224473f2fd9528.

31 passed, 1 failed, 11 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=44 attempts=44 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:2 failed:4 succeeded:38] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=48 refused=46 accepted=0 inconclusive(5xx, timeout)=2 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown | all unknown | no attempt was dropped in this run | NOT MEASURED |
| L1-normal | claim p95 normal | <= 250 ms | p95=79 ms p99.9=102 max=102 n=223 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=84 ms p99.9=126 max=131 n=1799 errors=15 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=102 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=43 ms p99.9=47 max=47 n=74 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=46 ms p99.9=83 max=91 n=636 errors=9 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=47 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=59 ms p99.9=59 max=59 n=33 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=62 ms p99.9=87 max=87 n=230 errors=2 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=59 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=65 ms p99.9=65 max=65 n=3 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=73 ms p99.9=94 max=94 n=38 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=65 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=16 ms max=19 n=60 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | no samples | NOT MEASURED |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=17 ms max=23 n=60 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | no samples | NOT MEASURED |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=5 ms max=5 n=60 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | no samples | NOT MEASURED |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=1 p50=11.4s p95=11.4s max=11.4s (claim delay p95=11.3s; tick to execution created p95=18.7s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (37 of 37; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s | no drop | NOT MEASURED |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 333 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=60 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r-rerun-rollback-without-schedule-cleanup-db-1 CPU mean | <= 60 % | mean=40% p95=73% max=107% n=107 rss-max=180 MiB | PASS |
| R1-cronhub-ch14r-rerun-rollback-without-schedule-cleanup-webkit-1 | cronhub-ch14r-rerun-rollback-without-schedule-cleanup-webkit-1 CPU | mean <= 50 % | mean=8% p95=16% max=22% n=107 | PASS |
| R2-cronhub-ch14r-rerun-rollback-without-schedule-cleanup-webkit-1 | cronhub-ch14r-rerun-rollback-without-schedule-cleanup-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=73 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=18 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=7.0 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.0088904 0.008943 1} {cronhub.dispatch succeeded 11 0.1696375 0.174455 1} {cronhub.incidents succeeded 2 0.04348005 0.04392 1}] | PASS |

## Client counters

- cycle_backoffs: 24
- dropped_connections: 0
- enrolled: 20
- offers_claimed: 44
- probes: 48
- probes_accepted: 0
- probes_refused: 46
- replica_failovers: 0
- requests_sent: 3888
- results_accepted: 44
- results_rejected_by_server: 0
- simulated_executions: 44
- results by status: map[cancelled:2 failed:4 succeeded:38]
- incidents by kind: map[attempt_failed:1]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 28 | 0 | 33 | 44 | 58 | 58 | 58 |
| check | recovery | 185 | 2 | 34 | 47 | 51 | 53 | 53 |
| claim | normal | 223 | 0 | 58 | 79 | 91 | 102 | 102 |
| claim | recovery | 1799 | 15 | 59 | 84 | 99 | 126 | 131 |
| heartbeat | normal | 74 | 0 | 31 | 43 | 46 | 47 | 47 |
| heartbeat | recovery | 636 | 9 | 33 | 46 | 62 | 83 | 91 |
| probe | normal | 4 | 0 | 15 | 26 | 26 | 26 | 26 |
| probe | recovery | 38 | 2 | 20 | 40 | 103 | 103 | 103 |
| renew | normal | 1 | 0 | 47 | 47 | 47 | 47 | 47 |
| renew | recovery | 7 | 0 | 36 | 40 | 40 | 40 | 40 |
| result | normal | 3 | 0 | 54 | 65 | 65 | 65 | 65 |
| result | recovery | 38 | 0 | 52 | 73 | 94 | 94 | 94 |
| start | normal | 4 | 0 | 48 | 59 | 59 | 59 | 59 |
| start | recovery | 38 | 0 | 42 | 62 | 87 | 87 | 87 |
| ui_jobs | normal | 60 | 0 | 11 | 16 | 17 | 19 | 19 |
| ui_jobs | recovery | 480 | 6 | 12 | 18 | 23 | 49 | 49 |
| ui_overview | normal | 60 | 0 | 2 | 5 | 5 | 5 | 5 |
| ui_overview | recovery | 480 | 6 | 3 | 14 | 17 | 25 | 25 |
| ui_runs | normal | 60 | 0 | 10 | 17 | 19 | 23 | 23 |
| ui_runs | recovery | 480 | 6 | 14 | 22 | 27 | 72 | 72 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x2
- claim / recovery: transport x15
- heartbeat / recovery: transport x9
- probe / normal: 404 not_found x2, 422 validation_failed x2
- probe / recovery: 404 not_found x18, 422 validation_failed x18, transport x2
- ui_jobs / recovery: transport x6
- ui_overview / normal: 404 not_found x60
- ui_overview / recovery: 404 not_found x343, transport x6
- ui_runs / recovery: transport x6

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r-rerun-rollback-without-schedule-cleanup-db-1 | 107 | 40 | 73 | 107 | 164 | 180 | 162 |
| cronhub-ch14r-rerun-rollback-without-schedule-cleanup-mailpit-1 | 107 | 1 | 15 | 17 | 6 | 6 | 6 |
| cronhub-ch14r-rerun-rollback-without-schedule-cleanup-redis-1 | 107 | 4 | 14 | 17 | 3 | 7 | 4 |
| cronhub-ch14r-rerun-rollback-without-schedule-cleanup-webkit-1 | 107 | 8 | 16 | 22 | 37 | 73 | 37 |

## Ledger

- executions 21, targets 44, attempts 44, by status map[cancelled:2 failed:4 succeeded:38]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.0088904 0.008943 1} {cronhub.dispatch succeeded 11 0.1696375 0.174455 1} {cronhub.incidents succeeded 2 0.04348005 0.04392 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{17 5.49806 11.273556399999999 11.376266} fanout:{4 4.4189675 7.627308999999999 8.071069} steady:{16 5.070539 20.49949275 23.313204}]
- last claim after tick per tick (seconds): map[burst:{1 11.376266 11.376266 11.376266} fanout:{4 4.4189675 7.627308999999999 8.071069} steady:{16 5.070539 20.49949275 23.313204}]
- unknown after start (seconds): {N:0 P50:0 P95:0 Max:0}
- top statements:
  - 4.0 ms mean, 29 ms max, 6273 calls: `SELECT core_api.machine_require($1)`
  - 2.2 ms mean, 11 ms max, 5716 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public UNION ALL SELECT historic.id,historic.name FROM (SELECT DISTINCT scope_id AS id, scope_id::text `
  - 0.6 ms mean, 6 ms max, 13322 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.3 ms mean, 9 ms max, 1889 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.0 ms mean, 2 ms max, 45577 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 1.8 ms mean, 10 ms max, 557 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.1 ms mean, 4 ms max, 6273 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 7.0 ms mean, 20 ms max, 113 calls: `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plugin_backends()`

## Chaos events

- +1m0s script /tmp/cronhub-load.Wp3qY0/steps/migrate-new.sh: issued 18:35:00, returned 18:35:03 
- +3m0s script /tmp/cronhub-load.Wp3qY0/steps/swap-new.sh: issued 18:37:00, returned 18:37:05 
- +5m0s pause jobs: issued 18:39:00, returned 18:39:00 
- +5m10s script /tmp/cronhub-load.Wp3qY0/steps/rollback-old.sh: issued 18:39:10, returned 18:39:18 
- +6m30s resume jobs: issued 18:40:30, returned 18:40:30 
