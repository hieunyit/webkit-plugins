# base1000b: 1000 hosts, 2 replica(s), poll 15s

Window 21:52:00 .. 22:00:00 (UTC). loadgen ch14-1, plugin d7213647c8f4, Webkit 76cd01513760eda734601e9965224473f2fd9528.

32 passed, 9 failed, 5 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=3500 attempts=3500 non-final=0 extra-attempts=0 drained=true by-status=map[failed:256 missed:239 skipped_overlap:39 succeeded:2943 unknown:23] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=16 refused=16 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=23 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=745 ms p99.9=1064 max=1162 n=22834 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=944 ms p99.9=1124 max=1171 n=6096 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=1162 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=716 ms p99.9=1017 max=1101 n=23152 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=908 ms p99.9=1092 max=1161 n=7249 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=1101 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=899 ms p99.9=1095 max=1122 n=2508 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1012 ms p99.9=1114 max=1139 n=4050 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=1122 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=871 ms p99.9=1085 max=1087 n=1002 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=988 ms p99.9=1150 max=1160 n=1486 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=1087 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=29 ms max=37 n=360 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=29 ms max=35 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=28 ms max=40 n=360 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=28 ms max=34 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=28 ms max=45 n=360 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=26 ms max=42 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=16 p50=59.0s p95=59.8s max=59.9s (claim delay p95=54.9s; tick to execution created p95=12.9s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 93.09 % (2909 of 3125; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=23 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 68377 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=1575 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=17 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x98] | PASS |
| R3-cpu | cronhub-dbprof-base1000b-db-1 CPU mean | <= 200 % | mean=565% p95=640% max=686% n=96 rss-max=482 MiB | FAIL |
| R1-cronhub-dbprof-base1000b-webkit-1 | cronhub-dbprof-base1000b-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=64% p95=80% max=91% n=96 | PASS |
| R2-cronhub-dbprof-base1000b-webkit-1 | cronhub-dbprof-base1000b-webkit-1 RSS | <= 1024 MiB | max=76 MiB | PASS |
| R1-cronhub-dbprof-base1000b-webkit2-1 | cronhub-dbprof-base1000b-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=69% p95=94% max=98% n=96 | PASS |
| R2-cronhub-dbprof-base1000b-webkit2-1 | cronhub-dbprof-base1000b-webkit2-1 RSS | <= 1024 MiB | max=76 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=34 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=4.6 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 3 0.0302557 0.0308 1} {cronhub.dispatch succeeded 11 3.8411704999999996 4.159056 1} {cronhub.incidents succeeded 11 0.32099849999999996 0.378457 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 2254
- dropped_connections: 23
- enrolled: 1000
- offers_claimed: 3437
- probes: 16
- probes_accepted: 0
- probes_refused: 16
- replica_failovers: 0
- requests_sent: 101731
- results_accepted: 3222
- results_rejected_by_server: 215
- simulated_executions: 3222
- results by status: map[failed:256 succeeded:2943 unknown:23]
- incidents by kind: map[attempt_failed:81 attempt_unknown:9 tick_missed:19]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1550 | 0 | 175 | 824 | 930 | 1062 | 1111 |
| check | burst | 2675 | 0 | 606 | 892 | 969 | 1058 | 1103 |
| claim | normal | 22834 | 0 | 92 | 745 | 898 | 1064 | 1162 |
| claim | burst | 6096 | 0 | 285 | 944 | 1056 | 1124 | 1171 |
| heartbeat | normal | 23152 | 0 | 64 | 716 | 868 | 1017 | 1101 |
| heartbeat | burst | 7249 | 0 | 261 | 908 | 1016 | 1092 | 1161 |
| probe | normal | 10 | 0 | 17 | 687 | 687 | 687 | 687 |
| probe | burst | 6 | 0 | 19 | 830 | 830 | 830 | 830 |
| renew | normal | 58 | 0 | 143 | 787 | 837 | 875 | 875 |
| renew | burst | 104 | 0 | 598 | 792 | 928 | 1005 | 1005 |
| result | normal | 1002 | 0 | 339 | 871 | 987 | 1085 | 1087 |
| result | burst | 1486 | 0 | 669 | 988 | 1075 | 1150 | 1160 |
| start | normal | 900 | 0 | 406 | 899 | 1038 | 1095 | 1122 |
| start | burst | 1271 | 0 | 780 | 1012 | 1072 | 1114 | 1139 |
| ui_jobs | normal | 360 | 0 | 20 | 29 | 34 | 37 | 37 |
| ui_jobs | burst | 120 | 0 | 20 | 29 | 30 | 35 | 35 |
| ui_overview | normal | 360 | 0 | 18 | 28 | 36 | 45 | 45 |
| ui_overview | burst | 120 | 0 | 18 | 26 | 37 | 42 | 42 |
| ui_runs | normal | 360 | 0 | 18 | 28 | 32 | 40 | 40 |
| ui_runs | burst | 120 | 0 | 17 | 28 | 31 | 34 | 34 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x31
- check / burst: 503 plugin_unavailable x316
- claim / normal: 503 plugin_unavailable x31
- claim / burst: 503 plugin_unavailable x108
- heartbeat / normal: 503 plugin_unavailable x116
- heartbeat / burst: 503 plugin_unavailable x595
- probe / normal: 404 not_found x5, 422 validation_failed x5
- probe / burst: 404 not_found x3, 422 validation_failed x3
- renew / burst: 503 plugin_unavailable x2
- result / normal: 409 invalid_state_transition x12, 503 plugin_unavailable x39
- result / burst: 409 invalid_state_transition x86, 503 plugin_unavailable x239
- start / normal: 503 plugin_unavailable x12
- start / burst: 503 plugin_unavailable x86
- ui_jobs / burst: 503 plugin_unavailable x4
- ui_overview / burst: 503 plugin_unavailable x7
- ui_runs / burst: 503 plugin_unavailable x6

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-dbprof-base1000b-db-1 | 96 | 565 | 640 | 686 | 433 | 482 | 480 |
| cronhub-dbprof-base1000b-mailpit-1 | 96 | 1 | 0 | 17 | 6 | 6 | 6 |
| cronhub-dbprof-base1000b-redis-1 | 96 | 5 | 15 | 15 | 4 | 8 | 4 |
| cronhub-dbprof-base1000b-webkit-1 | 96 | 64 | 80 | 91 | 76 | 76 | 75 |
| cronhub-dbprof-base1000b-webkit2-1 | 96 | 69 | 94 | 98 | 73 | 76 | 74 |

## Ledger

- executions 1021, targets 3500, attempts 3500, by status map[failed:256 missed:239 skipped_overlap:39 succeeded:2943 unknown:23]
- core job runs: [{cronhub.archive_reconcile succeeded 3 0.0302557 0.0308 1} {cronhub.dispatch succeeded 11 3.8411704999999996 4.159056 1} {cronhub.incidents succeeded 11 0.32099849999999996 0.378457 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{1572 26.494502500000003 54.940845399999986 59.923233} fanout:{415 21.783927 41.253125899999986 57.367622} steady:{922 21.640994499999998 45.46179145 59.835631}]
- last claim after tick per tick (seconds): map[burst:{16 58.9559115 59.82049425 59.923233} fanout:{5 49.713124 56.5265406 57.367622} steady:{922 21.640994499999998 45.46179145 59.835631}]
- unknown after start (seconds): {N:23 P50:150.0948 P95:150.2317426 Max:150.289586}
- top statements:
  - 4.6 ms mean, 30 ms max, 140397 calls: `SELECT core_api.machine_require($1)`
  - 1.3 ms mean, 17 ms max, 142237 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 3.3 ms mean, 36 ms max, 30508 calls: `SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::t`
  - 0.7 ms mean, 14 ms max, 142252 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.0 ms mean, 13 ms max, 877167 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 3.5 ms mean, 16 ms max, 6367 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 7 ms max, 140398 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 0.2 ms mean, 12 ms max, 71834 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
