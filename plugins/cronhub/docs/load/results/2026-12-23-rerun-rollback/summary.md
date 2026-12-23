# rerun-rollback: 20 hosts, 1 replica(s), poll 5s

Window 18:21:00 .. 18:30:00 (UTC). loadgen ch14-1, plugin a46e6adae1ca, Webkit 76cd01513760eda734601e9965224473f2fd9528.

27 passed, 1 failed, 11 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=64 attempts=64 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:6 missed:1 succeeded:56] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=62 refused=60 accepted=0 inconclusive(5xx, timeout)=2 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown | all unknown | no attempt was dropped in this run | NOT MEASURED |
| L1-normal | claim p95 normal | <= 250 ms | no samples | NOT MEASURED |
| L1-burst | claim p95 burst | <= 1000 ms | p95=89 ms p99.9=230 max=230 n=216 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=88 ms p99.9=152 max=163 n=1813 errors=11 | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | no samples | NOT MEASURED |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=48 ms p99.9=63 max=63 n=78 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=47 ms p99.9=106 max=123 n=628 errors=10 | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=68 ms p99.9=68 max=68 n=52 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=66 ms p99.9=89 max=89 n=186 errors=0 | PASS |
| L4-normal | result p95 normal | <= 300 ms | no samples | NOT MEASURED |
| L4-burst | result p95 burst | <= 1000 ms | p95=78 ms p99.9=78 max=78 n=4 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=64 ms p99.9=67 max=67 n=38 errors=0 | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | no samples | NOT MEASURED |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=23 ms max=31 n=60 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | no samples | NOT MEASURED |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=25 ms max=31 n=60 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | no samples | NOT MEASURED |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=6 ms max=8 n=61 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=2 p50=16.1s p95=17.6s max=17.7s (claim delay p95=15.5s; tick to execution created p95=18.7s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (54 of 54; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s | no drop | NOT MEASURED |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 350 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=61 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14r-rerun-rollback-db-1 CPU mean | <= 60 % | mean=37% p95=72% max=87% n=108 rss-max=197 MiB | PASS |
| R1-cronhub-ch14r-rerun-rollback-webkit-1 | cronhub-ch14r-rerun-rollback-webkit-1 CPU | mean <= 50 % | mean=8% p95=14% max=19% n=107 | PASS |
| R2-cronhub-ch14r-rerun-rollback-webkit-1 | cronhub-ch14r-rerun-rollback-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=61 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=16 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.2 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0104488 0.01057 1} {cronhub.dispatch succeeded 11 0.2120255 0.237689 1} {cronhub.incidents succeeded 2 0.058866749999999995 0.059696 1}] | PASS |

## Client counters

- cycle_backoffs: 21
- dropped_connections: 0
- enrolled: 20
- offers_claimed: 63
- probes: 62
- probes_accepted: 0
- probes_refused: 60
- replica_failovers: 0
- requests_sent: 3653
- results_accepted: 63
- results_rejected_by_server: 0
- simulated_executions: 63
- results by status: map[cancelled:1 failed:6 succeeded:56]
- incidents by kind: map[attempt_failed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | burst | 48 | 0 | 35 | 49 | 57 | 57 | 57 |
| check | recovery | 144 | 0 | 36 | 48 | 57 | 64 | 64 |
| claim | burst | 216 | 0 | 59 | 89 | 115 | 230 | 230 |
| claim | recovery | 1813 | 11 | 63 | 88 | 107 | 152 | 163 |
| heartbeat | burst | 78 | 0 | 34 | 48 | 55 | 63 | 63 |
| heartbeat | recovery | 628 | 10 | 35 | 47 | 55 | 106 | 123 |
| probe | burst | 6 | 0 | 35 | 52 | 52 | 52 | 52 |
| probe | recovery | 48 | 2 | 19 | 53 | 60 | 60 | 60 |
| renew | burst | 2 | 0 | 30 | 36 | 36 | 36 | 36 |
| renew | recovery | 4 | 0 | 39 | 42 | 42 | 42 | 42 |
| result | burst | 4 | 0 | 61 | 78 | 78 | 78 | 78 |
| result | recovery | 38 | 0 | 55 | 64 | 67 | 67 | 67 |
| start | burst | 2 | 0 | 52 | 68 | 68 | 68 | 68 |
| start | recovery | 38 | 0 | 50 | 66 | 89 | 89 | 89 |
| ui_jobs | burst | 60 | 0 | 15 | 23 | 29 | 31 | 31 |
| ui_jobs | recovery | 480 | 5 | 14 | 23 | 29 | 65 | 65 |
| ui_overview | burst | 61 | 0 | 3 | 6 | 7 | 8 | 8 |
| ui_overview | recovery | 479 | 6 | 3 | 16 | 20 | 51 | 51 |
| ui_runs | burst | 60 | 0 | 16 | 25 | 29 | 31 | 31 |
| ui_runs | recovery | 480 | 5 | 17 | 27 | 32 | 51 | 51 |

## Non-2xx responses by operation, class and code

- claim / recovery: transport x11
- heartbeat / recovery: transport x10
- probe / burst: 404 not_found x3, 422 validation_failed x3
- probe / recovery: 404 not_found x23, 422 validation_failed x23, transport x2
- ui_jobs / recovery: transport x5
- ui_overview / burst: 404 not_found x61
- ui_overview / recovery: 404 not_found x342, transport x6
- ui_runs / recovery: transport x5

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r-rerun-rollback-db-1 | 108 | 37 | 72 | 87 | 176 | 197 | 148 |
| cronhub-ch14r-rerun-rollback-mailpit-1 | 108 | 1 | 16 | 18 | 6 | 9 | 6 |
| cronhub-ch14r-rerun-rollback-redis-1 | 108 | 4 | 15 | 16 | 3 | 8 | 4 |
| cronhub-ch14r-rerun-rollback-webkit-1 | 107 | 8 | 14 | 19 | 37 | 61 | 38 |

## Ledger

- executions 22, targets 64, attempts 64, by status map[cancelled:1 failed:6 missed:1 succeeded:56]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0104488 0.01057 1} {cronhub.dispatch succeeded 11 0.2120255 0.237689 1} {cronhub.incidents succeeded 2 0.058866749999999995 0.059696 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{34 9.625377 15.505852449999994 17.720818} fanout:{4 14.0944595 19.634485249999997 20.104847} steady:{16 10.2686535 21.819148 23.719804}]
- last claim after tick per tick (seconds): map[burst:{2 16.0694725 17.55568345 17.720818} fanout:{4 14.0944595 19.634485249999997 20.104847} steady:{16 10.2686535 21.819148 23.719804}]
- unknown after start (seconds): {N:0 P50:0 P95:0 Max:0}
- top statements:
  - 4.2 ms mean, 28 ms max, 6223 calls: `SELECT core_api.machine_require($1)`
  - 2.4 ms mean, 14 ms max, 5585 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public UNION ALL SELECT historic.id,historic.name FROM (SELECT DISTINCT scope_id AS id, scope_id::text `
  - 0.7 ms mean, 7 ms max, 13155 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.5 ms mean, 10 ms max, 1985 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 2.7 ms mean, 11 ms max, 556 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.0 ms mean, 4 ms max, 45140 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.1 ms mean, 3 ms max, 6223 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 4 ms max, 3152 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `

## Chaos events

- +1m0s script /tmp/cronhub-load.tnYBvW/steps/migrate-new.sh: issued 18:22:00, returned 18:22:03 
- +3m0s script /tmp/cronhub-load.tnYBvW/steps/swap-new.sh: issued 18:24:00, returned 18:24:04 
- +5m0s pause jobs: issued 18:26:00, returned 18:26:00 
- +5m10s script /tmp/cronhub-load.tnYBvW/steps/rollback-old.sh: issued 18:26:10, returned 18:26:18 
- +6m30s resume jobs: issued 18:27:30, returned 18:27:30 
