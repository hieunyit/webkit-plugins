# run100: 100 hosts, 2 replica(s), poll 5s

Window 09:55:00 .. 10:25:00 (UTC). loadgen ch14-1, plugin 93b24b1a2a00, Webkit 725e3a87eda68ae4b713ec78464a80d635b3ec37.

35 passed, 8 failed, 3 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=1100 attempts=1100 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:1 failed:88 missed:2 skipped_overlap:8 succeeded:997 unknown:4] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=174 refused=174 accepted=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=4 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=489 ms p99.9=1723 max=2478 n=17872 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=869 ms p99.9=1963 max=2096 n=8087 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=1175 ms p99.9=1998 max=2102 n=6200 errors=44 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=2478 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=408 ms p99.9=1721 max=2016 n=5999 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=805 ms p99.9=1854 max=2074 n=2898 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=1092 ms p99.9=1868 max=2011 n=2187 errors=15 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=2016 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=602 ms p99.9=1306 max=1306 n=651 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1386 ms p99.9=1924 max=1994 n=2015 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=1591 ms p99.9=2031 max=2080 n=1035 errors=1 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=1306 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=630 ms p99.9=964 max=964 n=253 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=1300 ms p99.9=1841 max=1847 n=509 errors=0 | FAIL |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=1179 ms p99.9=2100 max=2100 n=278 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=964 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=25 ms max=228 n=956 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=34 ms max=191 n=480 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=35 ms max=214 n=956 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=91 ms max=206 n=480 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=66 ms max=406 n=956 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=86 ms max=202 n=480 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 30 s | ticks=6 p50=35.4s p95=40.5s max=41.6s (claim delay p95=30.0s; tick to execution created p95=5.0s) | FAIL |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 100.00 % (993 of 993; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=4 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | 0 | 0 of 38284 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=0 429=0 | PASS |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=0 | PASS |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [] | PASS |
| R3-cpu | cronhub-ch14-run100-db-1 CPU mean | <= 60 % | mean=391% p95=514% max=533% n=360 rss-max=709 MiB | FAIL |
| R1-cronhub-ch14-run100-webkit-1 | cronhub-ch14-run100-webkit-1 CPU | mean <= 50 % | mean=18% p95=29% max=39% n=360 | PASS |
| R2-cronhub-ch14-run100-webkit-1 | cronhub-ch14-run100-webkit-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=56 MiB | NOT MEASURED |
| R1-cronhub-ch14-run100-webkit2-1 | cronhub-ch14-run100-webkit2-1 CPU | mean <= 50 % | mean=16% p95=26% max=42% n=360 | PASS |
| R2-cronhub-ch14-run100-webkit2-1 | cronhub-ch14-run100-webkit2-1 RSS (reported; the 1 GiB gate applies at 1 000 hosts) | - | max=61 MiB | NOT MEASURED |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=35 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=11.4 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 7 0.04273179999999997 0.054031 1} {cronhub.dispatch succeeded 34 0.89537515 1.399623 1} {cronhub.incidents succeeded 34 0.17847914999999992 0.29663 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 63
- dropped_connections: 4
- enrolled: 100
- offers_claimed: 1090
- probes: 174
- probes_accepted: 0
- probes_refused: 174
- replica_failovers: 60
- requests_sent: 54037
- results_accepted: 1090
- results_rejected_by_server: 0
- simulated_executions: 1090
- results by status: map[cancelled:1 failed:88 succeeded:997 unknown:4]
- incidents by kind: map[attempt_failed:26 attempt_unknown:1 tick_missed:2]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 387 | 0 | 139 | 419 | 668 | 1009 | 1009 |
| check | burst | 1450 | 0 | 166 | 794 | 1454 | 1895 | 1904 |
| check | recovery | 731 | 1 | 185 | 822 | 1619 | 1995 | 2080 |
| claim | normal | 17872 | 0 | 166 | 489 | 866 | 1723 | 2478 |
| claim | burst | 8087 | 0 | 186 | 869 | 1423 | 1963 | 2096 |
| claim | recovery | 6200 | 44 | 205 | 1175 | 1701 | 1998 | 2102 |
| heartbeat | normal | 5999 | 0 | 137 | 408 | 783 | 1721 | 2016 |
| heartbeat | burst | 2898 | 0 | 154 | 805 | 1376 | 1854 | 2074 |
| heartbeat | recovery | 2187 | 15 | 168 | 1092 | 1616 | 1868 | 2011 |
| probe | normal | 88 | 0 | 124 | 252 | 337 | 502 | 502 |
| probe | burst | 46 | 0 | 131 | 417 | 801 | 801 | 801 |
| probe | recovery | 36 | 0 | 201 | 522 | 1098 | 1098 | 1098 |
| renew | normal | 14 | 0 | 162 | 265 | 636 | 636 | 636 |
| renew | burst | 52 | 0 | 160 | 255 | 316 | 324 | 324 |
| renew | recovery | 27 | 0 | 152 | 890 | 898 | 898 | 898 |
| result | normal | 253 | 0 | 185 | 630 | 915 | 964 | 964 |
| result | burst | 509 | 0 | 367 | 1300 | 1721 | 1841 | 1847 |
| result | recovery | 278 | 0 | 336 | 1179 | 2007 | 2100 | 2100 |
| start | normal | 250 | 0 | 211 | 602 | 824 | 1306 | 1306 |
| start | burst | 513 | 0 | 357 | 1386 | 1879 | 1924 | 1994 |
| start | recovery | 277 | 0 | 401 | 1591 | 1750 | 2031 | 2031 |
| ui_jobs | normal | 956 | 0 | 15 | 25 | 98 | 207 | 228 |
| ui_jobs | burst | 480 | 0 | 15 | 34 | 108 | 191 | 191 |
| ui_jobs | recovery | 364 | 3 | 16 | 77 | 206 | 400 | 400 |
| ui_overview | normal | 956 | 0 | 15 | 66 | 90 | 105 | 406 |
| ui_overview | burst | 480 | 0 | 16 | 86 | 170 | 202 | 202 |
| ui_overview | recovery | 364 | 3 | 16 | 88 | 187 | 304 | 304 |
| ui_runs | normal | 956 | 0 | 19 | 35 | 101 | 181 | 214 |
| ui_runs | burst | 480 | 0 | 21 | 91 | 115 | 206 | 206 |
| ui_runs | recovery | 364 | 3 | 21 | 96 | 209 | 283 | 283 |

## Non-2xx responses by operation, class and code

- check / recovery: transport x1
- claim / recovery: transport x44
- heartbeat / recovery: transport x15
- probe / normal: 404 not_found x44, 422 validation_failed x44
- probe / burst: 404 not_found x23, 422 validation_failed x23
- probe / recovery: 404 not_found x18, 422 validation_failed x18
- ui_jobs / recovery: transport x3
- ui_overview / recovery: transport x3
- ui_runs / recovery: transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14-run100-db-1 | 360 | 391 | 514 | 533 | 626 | 709 | 698 |
| cronhub-ch14-run100-mailpit-1 | 360 | 1 | 14 | 19 | 6 | 10 | 6 |
| cronhub-ch14-run100-redis-1 | 360 | 5 | 14 | 16 | 4 | 9 | 4 |
| cronhub-ch14-run100-webkit-1 | 360 | 18 | 29 | 39 | 43 | 56 | 45 |
| cronhub-ch14-run100-webkit2-1 | 360 | 16 | 26 | 42 | 41 | 61 | 42 |

## Ledger

- executions 353, targets 1100, attempts 1100, by status map[cancelled:1 failed:88 missed:2 skipped_overlap:8 succeeded:997 unknown:4]
- core job runs: [{cronhub.archive_reconcile succeeded 7 0.04273179999999997 0.054031 1} {cronhub.dispatch succeeded 34 0.89537515 1.399623 1} {cronhub.incidents succeeded 34 0.17847914999999992 0.29663 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{510 15.7804745 30.032086299999992 41.592934} fanout:{153 7.346133 16.668751800000003 19.903333} steady:{330 7.104361 10.7184275 19.923472}]
- last claim after tick per tick (seconds): map[burst:{6 35.3757295 40.49506725 41.592934} fanout:{17 16.607574 19.7456394 19.903333} steady:{330 7.104361 10.7184275 19.923472}]
- unknown after start (seconds): {N:4 P50:150.200627 P95:150.29229625 Max:150.305071}
- top statements:
  - 11.4 ms mean, 106 ms max, 97129 calls: `SELECT core_api.machine_require($1)`
  - 4.1 ms mean, 80 ms max, 102876 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public UNION ALL SELECT historic.id,historic.name FROM (SELECT DISTINCT scope_id AS id, scope_id::text `
  - 1.0 ms mean, 74 ms max, 205772 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 1.3 ms mean, 91 ms max, 32556 calls: `SELECT e.id,t.id,a.id,r.id,r.catalog_id,r.catalog_version,r.policy_id,r.policy_version,a.lease_until FROM cronhub.execution_attempts a JOIN cronhub.execution_ta`
  - 0.0 ms mean, 68 ms max, 707239 calls: `SELECT coalesce(( SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (SELECT $3 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(approved) = $4 THEN appr`
  - 0.3 ms mean, 67 ms max, 97129 calls: `SELECT least(c.expires_at, rb.expires_at, p.expires_at) FROM core.machine_credentials c JOIN core.service_accounts sa ON sa.id = c.service_account_id AND sa.sta`
  - 0.6 ms mean, 71 ms max, 48696 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c JOIN core.plugins pl O`
  - 6.9 ms mean, 88 ms max, 3133 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`

## Chaos events

- +10m0s restart webkit2: issued 10:05:00, returned 10:05:02 
- +20m0s restart webkit: issued 10:15:00, returned 10:15:02 
