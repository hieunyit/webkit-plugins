# rollback: 20 hosts, 1 replica(s), poll 5s

Window 12:43:00 .. 12:52:00 (UTC). loadgen ch14-1, plugin 78f4c4804ce4, Webkit 725e3a87eda68ae4b713ec78464a80d635b3ec37.

30 passed, 2 failed, 11 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=64 attempts=64 non-final=0 extra-attempts=0 drained=true by-status=map[failed:6 missed:1 succeeded:57] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=42 refused=40 accepted=0 inconclusive(5xx, timeout)=2 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown | all unknown | no attempt was dropped in this run | NOT MEASURED |
| L1-normal | claim p95 normal | <= 250 ms | p95=207 ms p99.9=263 max=263 n=224 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=224 ms p99.9=296 max=334 n=1732 errors=11 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=263 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=155 ms p99.9=202 max=202 n=80 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=188 ms p99.9=250 max=315 n=607 errors=8 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=202 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=152 ms p99.9=209 max=209 n=24 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=231 ms p99.9=266 max=266 n=277 errors=2 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=209 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=116 ms p99.9=116 max=116 n=3 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | no samples | NOT MEASURED |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=200 ms p99.9=232 max=232 n=58 errors=1 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=116 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=17 ms max=20 n=60 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | no samples | NOT MEASURED |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=19 ms max=23 n=60 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | no samples | NOT MEASURED |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=7 ms max=8 n=60 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | no samples | NOT MEASURED |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=2 p50=17.7s p95=21.3s max=21.7s (claim delay p95=17.9s; tick to execution created p95=18.8s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (54 of 54; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s | no drop | NOT MEASURED |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 331 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=60 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14-rollback-db-1 CPU mean | <= 60 % | mean=86% p95=163% max=258% n=108 rss-max=329 MiB | FAIL |
| R1-cronhub-ch14-rollback-webkit-1 | cronhub-ch14-rollback-webkit-1 CPU | mean <= 50 % | mean=8% p95=17% max=25% n=108 | PASS |
| R2-cronhub-ch14-rollback-webkit-1 | cronhub-ch14-rollback-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=74 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=18 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=7.6 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.01484905 0.014925 1} {cronhub.dispatch succeeded 11 0.2158855 0.239715 1} {cronhub.incidents succeeded 2 0.0556378 0.057111 1}] | PASS |

## Client counters

- cycle_backoffs: 21
- dropped_connections: 0
- enrolled: 20
- offers_claimed: 63
- probes: 42
- probes_accepted: 0
- probes_refused: 40
- replica_failovers: 0
- requests_sent: 3661
- results_accepted: 63
- results_rejected_by_server: 0
- simulated_executions: 63
- results by status: map[failed:6 succeeded:57]
- incidents by kind: map[attempt_failed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 21 | 0 | 100 | 152 | 209 | 209 | 209 |
| check | recovery | 212 | 2 | 122 | 190 | 220 | 242 | 242 |
| claim | normal | 224 | 0 | 142 | 207 | 245 | 263 | 263 |
| claim | recovery | 1732 | 11 | 149 | 224 | 257 | 296 | 334 |
| heartbeat | normal | 80 | 0 | 103 | 155 | 200 | 202 | 202 |
| heartbeat | recovery | 607 | 8 | 123 | 188 | 215 | 250 | 315 |
| probe | recovery | 40 | 2 | 110 | 191 | 208 | 208 | 208 |
| renew | normal | 1 | 0 | 83 | 83 | 83 | 83 | 83 |
| renew | recovery | 8 | 0 | 122 | 231 | 231 | 231 | 231 |
| result | normal | 3 | 0 | 103 | 116 | 116 | 116 | 116 |
| result | recovery | 58 | 1 | 145 | 200 | 210 | 232 | 232 |
| start | normal | 2 | 0 | 79 | 114 | 114 | 114 | 114 |
| start | recovery | 57 | 0 | 138 | 225 | 234 | 266 | 266 |
| ui_jobs | normal | 60 | 0 | 12 | 17 | 20 | 20 | 20 |
| ui_jobs | recovery | 480 | 6 | 12 | 18 | 27 | 44 | 44 |
| ui_overview | normal | 60 | 0 | 2 | 7 | 8 | 8 | 8 |
| ui_overview | recovery | 480 | 6 | 2 | 13 | 17 | 23 | 23 |
| ui_runs | normal | 60 | 0 | 11 | 19 | 22 | 23 | 23 |
| ui_runs | recovery | 480 | 6 | 14 | 22 | 27 | 37 | 37 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x2
- claim / recovery: transport x11
- heartbeat / recovery: transport x8
- probe / recovery: 404 not_found x19, 422 validation_failed x19, transport x2
- result / recovery: transport x1
- ui_jobs / recovery: transport x6
- ui_overview / normal: 404 not_found x60
- ui_overview / recovery: 404 not_found x343, transport x6
- ui_runs / recovery: transport x6

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14-rollback-db-1 | 108 | 86 | 163 | 258 | 283 | 329 | 315 |
| cronhub-ch14-rollback-mailpit-1 | 108 | 1 | 9 | 15 | 6 | 10 | 6 |
| cronhub-ch14-rollback-redis-1 | 108 | 4 | 14 | 18 | 3 | 7 | 4 |
| cronhub-ch14-rollback-webkit-1 | 108 | 8 | 17 | 25 | 39 | 74 | 39 |

## Ledger

- executions 22, targets 64, attempts 64, by status map[failed:6 missed:1 succeeded:57]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.01484905 0.014925 1} {cronhub.dispatch succeeded 11 0.2158855 0.239715 1} {cronhub.incidents succeeded 2 0.0556378 0.057111 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{34 9.461612500000001 17.89347549999999 21.708233} fanout:{4 12.089247499999999 18.224034699999997 18.791908} steady:{16 11.0251205 20.172979249999997 21.599519}]
- last claim after tick per tick (seconds): map[burst:{2 17.6876325 21.30617295 21.708233} fanout:{4 12.089247499999999 18.224034699999997 18.791908} steady:{16 11.0251205 20.172979249999997 21.599519}]
- unknown after start (seconds): {N:0 P50:0 P95:0 Max:0}
- top statements:
  - 7.6 ms mean, 66 ms max, 6200 calls: `SELECT core_api.machine_require($1)`
  - 2.4 ms mean, 38 ms max, 5668 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public UNION ALL SELECT historic.id,historic.name FROM (SELECT DISTINCT scope_id AS id, scope_id::text `
  - 0.6 ms mean, 15 ms max, 13192 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.3 ms mean, 9 ms max, 1855 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.2 ms mean, 7 ms max, 6200 calls: `SELECT least(c.expires_at, rb.expires_at, p.expires_at) FROM core.machine_credentials c JOIN core.service_accounts sa ON sa.id = c.service_account_id AND sa.sta`
  - 0.0 ms mean, 3 ms max, 45342 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 1.9 ms mean, 10 ms max, 554 calls: `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS attempt_id, a.version,a.status,e.trigger_kind,e.cre`
  - 0.3 ms mean, 4 ms max, 3130 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c JOIN core.plugins pl O`

## Chaos events

- +1m0s script /tmp/cronhub-load.uh3TjS/steps/migrate-new.sh: issued 12:44:00, returned 12:44:05 
- +3m0s script /tmp/cronhub-load.uh3TjS/steps/swap-new.sh: issued 12:46:00, returned 12:46:04 
- +5m0s pause jobs: issued 12:48:00, returned 12:48:00 
- +5m10s script /tmp/cronhub-load.uh3TjS/steps/rollback-old.sh: issued 12:48:10, returned 12:48:19 
- +6m30s resume jobs: issued 12:49:30, returned 12:49:30 
