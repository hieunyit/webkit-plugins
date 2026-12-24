# observeroff1000: 1000 hosts, 2 replica(s), poll 15s

Window 22:05:00 .. 22:13:00 (UTC). loadgen ch14-1, plugin d7213647c8f4, Webkit 76cd01513760eda734601e9965224473f2fd9528.

30 passed, 10 failed, 6 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=3615 attempts=3615 non-final=0 extra-attempts=0 drained=false by-status=map[cancelled:2 failed:272 missed:205 skipped_overlap:39 succeeded:3070 unknown:27] | FAIL |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=10 refused=10 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | 0 absent minutes | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=27 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=644 ms p99.9=921 max=949 n=15283 errors=0 | FAIL |
| L1-burst | claim p95 burst | <= 1000 ms | p95=951 ms p99.9=1121 max=1194 n=12206 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=949 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=615 ms p99.9=885 max=920 n=15460 errors=0 | FAIL |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=907 ms p99.9=1097 max=1148 n=14490 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=920 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=850 ms p99.9=920 max=943 n=1718 errors=0 | FAIL |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=1000 ms p99.9=1146 max=1175 n=8293 errors=0 | FAIL |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=943 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=830 ms p99.9=918 max=932 n=668 errors=0 | FAIL |
| L4-burst | result p95 burst | <= 1000 ms | p95=985 ms p99.9=1158 max=1178 n=2968 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | no samples | NOT MEASURED |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=932 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=29 ms max=53 n=240 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=29 ms max=59 n=240 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=25 ms max=34 n=240 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=26 ms max=54 n=240 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=26 ms max=46 n=240 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=27 ms max=37 n=240 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=16 p50=58.4s p95=59.7s max=60.0s (claim delay p95=54.7s; tick to execution created p95=12.1s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 94.14 % (2942 of 3125; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | FAIL |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=27 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 71086 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=2700 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=48 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x186] | PASS |
| R3-cpu | cronhub-dbprof-observeroff1000-db-1 CPU mean | <= 200 % | mean=567% p95=638% max=669% n=96 rss-max=494 MiB | FAIL |
| R1-cronhub-dbprof-observeroff1000-webkit-1 | cronhub-dbprof-observeroff1000-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=67% p95=87% max=109% n=96 | PASS |
| R2-cronhub-dbprof-observeroff1000-webkit-1 | cronhub-dbprof-observeroff1000-webkit-1 RSS | <= 1024 MiB | max=77 MiB | PASS |
| R1-cronhub-dbprof-observeroff1000-webkit2-1 | cronhub-dbprof-observeroff1000-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=75% p95=93% max=110% n=96 | PASS |
| R2-cronhub-dbprof-observeroff1000-webkit2-1 | cronhub-dbprof-observeroff1000-webkit2-1 RSS | <= 1024 MiB | max=75 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=33 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements | <= 50 ms | pg_stat_statements unavailable | NOT MEASURED |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 2 0.016047250000000002 0.016088 1} {cronhub.dispatch succeeded 12 3.5575118 3.731809 1} {cronhub.incidents succeeded 12 0.16470859999999998 0.187659 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 2064
- dropped_connections: 27
- enrolled: 1000
- offers_claimed: 3559
- probes: 10
- probes_accepted: 0
- probes_refused: 10
- replica_failovers: 0
- requests_sent: 110678
- results_accepted: 3369
- results_rejected_by_server: 190
- simulated_executions: 3369
- results by status: map[failed:272 succeeded:3070 unknown:27]
- incidents by kind: map[attempt_failed:79 attempt_unknown:9 tick_missed:13]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1083 | 0 | 122 | 749 | 847 | 899 | 908 |
| check | burst | 5517 | 0 | 562 | 894 | 994 | 1070 | 1128 |
| claim | normal | 15283 | 0 | 79 | 644 | 851 | 921 | 949 |
| claim | burst | 12206 | 0 | 243 | 951 | 1042 | 1121 | 1194 |
| heartbeat | normal | 15460 | 0 | 52 | 615 | 820 | 885 | 920 |
| heartbeat | burst | 14490 | 0 | 219 | 907 | 996 | 1097 | 1148 |
| probe | normal | 2 | 0 | 22 | 183 | 183 | 183 | 183 |
| renew | normal | 39 | 0 | 82 | 736 | 886 | 886 | 886 |
| renew | burst | 230 | 0 | 564 | 766 | 823 | 907 | 907 |
| result | normal | 668 | 0 | 360 | 830 | 894 | 918 | 932 |
| result | burst | 2968 | 0 | 635 | 985 | 1047 | 1158 | 1178 |
| start | normal | 596 | 0 | 463 | 850 | 886 | 920 | 943 |
| start | burst | 2546 | 0 | 764 | 1000 | 1064 | 1146 | 1175 |
| ui_jobs | normal | 240 | 0 | 20 | 29 | 39 | 53 | 53 |
| ui_jobs | burst | 240 | 0 | 20 | 29 | 41 | 59 | 59 |
| ui_overview | normal | 240 | 0 | 17 | 26 | 36 | 46 | 46 |
| ui_overview | burst | 240 | 0 | 17 | 27 | 31 | 37 | 37 |
| ui_runs | normal | 240 | 0 | 17 | 25 | 29 | 34 | 34 |
| ui_runs | burst | 240 | 0 | 17 | 26 | 34 | 54 | 54 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x11
- check / burst: 503 plugin_unavailable x542
- claim / normal: 503 plugin_unavailable x10
- claim / burst: 503 plugin_unavailable x239
- heartbeat / normal: 503 plugin_unavailable x54
- heartbeat / burst: 503 plugin_unavailable x1151
- probe / normal: 404 not_found x1, 422 validation_failed x1
- renew / burst: 503 plugin_unavailable x8
- result / normal: 409 invalid_state_transition x8, 503 plugin_unavailable x16
- result / burst: 409 invalid_state_transition x178, 503 plugin_unavailable x483
- start / normal: 503 plugin_unavailable x8
- start / burst: 503 plugin_unavailable x178
- ui_jobs / burst: 503 plugin_unavailable x17
- ui_overview / burst: 503 plugin_unavailable x14
- ui_runs / burst: 503 plugin_unavailable x17

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-dbprof-observeroff1000-db-1 | 96 | 567 | 638 | 669 | 432 | 494 | 484 |
| cronhub-dbprof-observeroff1000-mailpit-1 | 96 | 1 | 0 | 16 | 6 | 10 | 6 |
| cronhub-dbprof-observeroff1000-redis-1 | 96 | 5 | 15 | 16 | 5 | 8 | 4 |
| cronhub-dbprof-observeroff1000-webkit-1 | 96 | 67 | 87 | 109 | 77 | 77 | 76 |
| cronhub-dbprof-observeroff1000-webkit2-1 | 96 | 75 | 93 | 110 | 73 | 75 | 74 |

## Ledger

- executions 1037, targets 3615, attempts 3615, by status map[cancelled:2 failed:272 missed:205 skipped_overlap:39 succeeded:3070 unknown:27]
- core job runs: [{cronhub.archive_reconcile succeeded 2 0.016047250000000002 0.016088 1} {cronhub.dispatch succeeded 12 3.5575118 3.731809 1} {cronhub.incidents succeeded 12 0.16470859999999998 0.187659 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{1613 25.008427 54.73086739999999 59.963613} fanout:{394 22.5076715 49.21739974999999 59.680814} steady:{935 20.874919 45.97103899999997 58.473005}]
- last claim after tick per tick (seconds): map[burst:{16 58.4231915 59.69439675 59.963613} fanout:{5 52.048459 58.490141799999996 59.680814} steady:{935 20.874919 45.97103899999997 58.473005}]
- unknown after start (seconds): {N:27 P50:150.072909 P95:150.1253345 Max:150.218627}
- top statements:
