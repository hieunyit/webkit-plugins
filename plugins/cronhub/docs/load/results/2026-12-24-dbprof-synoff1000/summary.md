# synoff1000: 1000 hosts, 2 replica(s), poll 15s

Window 20:59:00 .. 21:07:00 (UTC). loadgen ch14-1, plugin d7213647c8f4, Webkit 76cd01513760eda734601e9965224473f2fd9528.

28 passed, 13 failed, 5 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=3639 attempts=3639 non-final=2 extra-attempts=0 drained=false by-status=map[cancelled:9 claimed:1 failed:288 missed:259 running:1 skipped_overlap:38 succeeded:3015 unknown:28] | FAIL |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=6 refused=6 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=28 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=673 ms p99.9=1038 max=1107 n=15265 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=1058 ms p99.9=1444 max=1508 n=11738 errors=0 | FAIL |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=1107 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=646 ms p99.9=986 max=1066 n=15451 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=1018 ms p99.9=1409 max=1472 n=14413 errors=0 | FAIL |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=1066 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=879 ms p99.9=1031 max=1088 n=1592 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1219 ms p99.9=1450 max=1501 n=8192 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=1088 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=882 ms p99.9=989 max=1007 n=656 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=1138 ms p99.9=1450 max=1471 n=2978 errors=0 | FAIL |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=1007 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=34 ms max=62 n=240 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=32 ms max=46 n=240 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=32 ms max=55 n=240 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=38 ms max=69 n=240 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=32 ms max=60 n=240 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=34 ms max=89 n=240 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=16 p50=58.6s p95=59.5s max=59.8s (claim delay p95=54.9s; tick to execution created p95=12.7s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 92.35 % (2886 of 3125; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=28 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 70285 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=3329 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=45 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x217] | PASS |
| R3-cpu | cronhub-dbprof-synoff1000-db-1 CPU mean | <= 200 % | mean=514% p95=609% max=664% n=96 rss-max=504 MiB | FAIL |
| R1-cronhub-dbprof-synoff1000-webkit-1 | cronhub-dbprof-synoff1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=61% p95=79% max=85% n=96 | PASS |
| R2-cronhub-dbprof-synoff1000-webkit-1 | cronhub-dbprof-synoff1000-webkit-1 RSS | <= 1024 MiB | max=78 MiB | PASS |
| R1-cronhub-dbprof-synoff1000-webkit2-1 | cronhub-dbprof-synoff1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=68% p95=85% max=91% n=96 | PASS |
| R2-cronhub-dbprof-synoff1000-webkit2-1 | cronhub-dbprof-synoff1000-webkit2-1 RSS | <= 1024 MiB | max=75 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.8 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.0562424 0.05788 1} {cronhub.dispatch succeeded 12 4.33918475 4.446377 1} {cronhub.incidents succeeded 12 0.2248074 0.236716 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 2552
- dropped_connections: 28
- enrolled: 1000
- offers_claimed: 3551
- probes: 6
- probes_accepted: 0
- probes_refused: 6
- replica_failovers: 0
- requests_sent: 111108
- results_accepted: 3330
- results_rejected_by_server: 219
- simulated_executions: 3332
- results by status: map[failed:288 succeeded:3015 unknown:27]
- incidents by kind: map[attempt_failed:80 attempt_unknown:8 tick_missed:19]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 959 | 0 | 119 | 730 | 902 | 964 | 1051 |
| check | burst | 5454 | 0 | 628 | 970 | 1160 | 1307 | 1417 |
| claim | normal | 15265 | 0 | 94 | 673 | 901 | 1038 | 1107 |
| claim | burst | 11738 | 0 | 273 | 1058 | 1290 | 1444 | 1508 |
| heartbeat | normal | 15451 | 0 | 65 | 646 | 860 | 986 | 1066 |
| heartbeat | burst | 14413 | 0 | 243 | 1018 | 1253 | 1409 | 1472 |
| probe | burst | 4 | 0 | 13 | 313 | 313 | 313 | 313 |
| renew | normal | 30 | 0 | 133 | 874 | 921 | 921 | 921 |
| renew | burst | 230 | 0 | 587 | 862 | 987 | 1109 | 1109 |
| result | normal | 656 | 0 | 256 | 882 | 937 | 989 | 1007 |
| result | burst | 2978 | 0 | 712 | 1138 | 1304 | 1450 | 1471 |
| start | normal | 603 | 0 | 356 | 879 | 967 | 1031 | 1088 |
| start | burst | 2508 | 0 | 807 | 1219 | 1363 | 1450 | 1501 |
| ui_jobs | normal | 240 | 0 | 18 | 34 | 39 | 62 | 62 |
| ui_jobs | burst | 240 | 0 | 19 | 32 | 35 | 46 | 46 |
| ui_overview | normal | 240 | 0 | 18 | 32 | 38 | 60 | 60 |
| ui_overview | burst | 240 | 0 | 19 | 34 | 58 | 89 | 89 |
| ui_runs | normal | 240 | 0 | 18 | 32 | 49 | 55 | 55 |
| ui_runs | burst | 240 | 0 | 19 | 38 | 59 | 69 | 69 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x11
- check / burst: 503 plugin_unavailable x698
- claim / normal: 503 plugin_unavailable x13
- claim / burst: 503 plugin_unavailable x265
- heartbeat / normal: 503 plugin_unavailable x74
- heartbeat / burst: 503 plugin_unavailable x1484
- probe / burst: 404 not_found x2, 422 validation_failed x2
- renew / burst: 503 plugin_unavailable x7
- result / normal: 409 invalid_state_transition x9, 503 plugin_unavailable x20
- result / burst: 409 invalid_state_transition x208, 503 plugin_unavailable x540
- start / normal: 503 plugin_unavailable x9
- start / burst: 503 plugin_unavailable x208
- ui_jobs / burst: 503 plugin_unavailable x15
- ui_overview / burst: 503 plugin_unavailable x14
- ui_runs / burst: 503 plugin_unavailable x16

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-dbprof-synoff1000-db-1 | 96 | 514 | 609 | 664 | 445 | 504 | 496 |
| cronhub-dbprof-synoff1000-mailpit-1 | 96 | 1 | 14 | 17 | 7 | 8 | 7 |
| cronhub-dbprof-synoff1000-redis-1 | 96 | 4 | 14 | 15 | 5 | 9 | 5 |
| cronhub-dbprof-synoff1000-webkit-1 | 96 | 61 | 79 | 85 | 77 | 78 | 75 |
| cronhub-dbprof-synoff1000-webkit2-1 | 96 | 68 | 85 | 91 | 73 | 75 | 74 |

## Ledger

- executions 1061, targets 3639, attempts 3639, by status map[cancelled:9 claimed:1 failed:288 missed:259 running:1 skipped_overlap:38 succeeded:3015 unknown:28]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.0562424 0.05788 1} {cronhub.dispatch succeeded 12 4.33918475 4.446377 1} {cronhub.incidents succeeded 12 0.2248074 0.236716 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{1565 26.670471 54.914777 59.754357} fanout:{396 22.176993 50.616170999999994 59.831797} steady:{922 20.4153725 47.280622599999994 59.496821}]
- last claim after tick per tick (seconds): map[burst:{16 58.640539 59.5296795 59.754357} fanout:{5 54.976522 59.071219400000004 59.831797} steady:{922 20.4153725 47.280622599999994 59.496821}]
- unknown after start (seconds): {N:28 P50:150.0571825 P95:150.1233265 Max:150.400042}
- top statements:
  - 4.8 ms mean, 48 ms max, 156701 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 24 ms max, 158820 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.7 ms mean, 21 ms max, 158835 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 3.6 ms mean, 35 ms max, 8800 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.0 ms mean, 17 ms max, 987440 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = 'array' THEN `
  - 0.9 ms mean, 47 ms max, 32212 calls: `SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::t`
  - 0.1 ms mean, 13 ms max, 156703 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 19 ms max, 81803 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
