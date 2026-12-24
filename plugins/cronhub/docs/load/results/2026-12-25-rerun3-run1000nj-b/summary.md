# run1000nj-b: 1000 hosts, 2 replica(s), poll 5s

Window 14:30:00 .. 14:45:00 (UTC). loadgen ch14-2, plugin fe84b4fb6b8b, Webkit e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b.

42 passed, 3 failed, 1 not measured.

| ID | What | Limit | Observed | Verdict |
|---|---|---|---|---|
| C1 | processed == requested (every attempt of every tick is final or unknown) | 0 non-final; attempts == targets | targets=5700 attempts=5700 non-final=0 extra-attempts=0 drained=true by-status=map[cancelled:3 failed:455 missed:45 skipped_overlap:63 succeeded:5097 unknown:37] | PASS |
| C2 | no duplicate execution (ticks, targets, running events, client starts) | 0 | dup-ticks=0 dup-targets=0 multi-running=0 client-violations=0 | PASS |
| C3 | no lease double owner | 0 | multi-claim=0 unreleased-assignments>1=0 overlapping-assignments=0 max-hosts-with-2-live-leases(sampled/5s)=0 | PASS |
| C4 | no wrong target: cross-host probes always refused | 0 accepted, probes > 0 | probes=18 refused=18 accepted=0 inconclusive(5xx, timeout)=0 | PASS |
| C5 | tick coverage: every scheduled (job, minute) has an execution | <= 1 absent minute per job (replica stop) | jobs-with-gaps=0 total-missing=0 worst-per-job=0 gaps=[] | PASS |
| C6 | dropped attempts end unknown, no retry | all unknown, 0 extra attempts | dropped=37 not-unknown=0 extra-attempts=0 | PASS |
| L1-normal | claim p95 normal | <= 250 ms | p95=51 ms p99.9=344 max=496 n=81486 errors=0 | PASS |
| L1-burst | claim p95 burst | <= 1000 ms | p95=393 ms p99.9=748 max=791 n=20400 errors=0 | PASS |
| L1-recovery | claim p95 recovery | <= 2000 ms | p95=260 ms p99.9=767 max=899 n=63723 errors=513 | PASS |
| L1-max | claim worst request in normal class below the 8 s timeout | < 8000 ms | max=496 ms | PASS |
| L2-normal | heartbeat p95 normal | <= 250 ms | p95=57 ms p99.9=360 max=497 n=27377 errors=0 | PASS |
| L2-burst | heartbeat p95 burst | <= 1000 ms | p95=398 ms p99.9=685 max=714 n=7792 errors=0 | PASS |
| L2-recovery | heartbeat p95 recovery | <= 2000 ms | p95=318 ms p99.9=728 max=875 n=23986 errors=248 | PASS |
| L2-max | heartbeat worst request in normal class below the 8 s timeout | < 8000 ms | max=497 ms | PASS |
| L3-normal | start/renew/check p95 normal | <= 300 ms | p95=279 ms p99.9=488 max=496 n=2672 errors=0 | PASS |
| L3-burst | start/renew/check p95 burst | <= 1000 ms | p95=670 ms p99.9=765 max=769 n=5229 errors=0 | PASS |
| L3-recovery | start/renew/check p95 recovery | <= 2000 ms | p95=663 ms p99.9=868 max=907 n=11339 errors=8 | PASS |
| L3-max | start/renew/check worst request in normal class below the 8 s timeout | < 8000 ms | max=496 ms | PASS |
| L4-normal | result p95 normal | <= 300 ms | p95=275 ms p99.9=493 max=502 n=1139 errors=0 | PASS |
| L4-burst | result p95 burst | <= 1000 ms | p95=596 ms p99.9=722 max=732 n=1749 errors=0 | PASS |
| L4-recovery | result p95 recovery | <= 2000 ms | p95=475 ms p99.9=857 max=906 n=3855 errors=0 | PASS |
| L4-max | result worst request in normal class below the 8 s timeout | < 8000 ms | max=502 ms | PASS |
| U1-normal | ui_jobs p95 normal | <= 200 ms | p95=24 ms max=35 n=416 errors=0 | PASS |
| U1-burst | ui_jobs p95 burst | <= 200 ms | p95=27 ms max=33 n=120 errors=0 | PASS |
| U2-normal | ui_runs p95 normal | <= 300 ms | p95=17 ms max=33 n=416 errors=0 | PASS |
| U2-burst | ui_runs p95 burst | <= 300 ms | p95=18 ms max=23 n=120 errors=0 | PASS |
| U3-normal | ui_overview p95 normal | <= 500 ms | p95=17 ms max=35 n=416 errors=0 | PASS |
| U3-burst | ui_overview p95 burst | <= 500 ms | p95=19 ms max=29 n=120 errors=0 | PASS |
| D1 | burst queue drain (last claim of a synchronized tick, fast hosts) | <= 60 s | ticks=24 p50=50.2s p95=56.2s max=59.8s (claim delay p95=37.3s; tick to execution created p95=14.0s) | PASS |
| D2 | Central attempts of fast hosts claimed inside their minute | >= 99.5 % | 99.86 % (5108 of 5115; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job) | PASS |
| D3 | dropped attempt reads unknown within lease + 90 s | <= 210 s after start | n=37 p50=150s p95=150s max=150s | PASS |
| D4 | client timeouts (8 s) in normal and burst classes | <= 0.1 % of requests | 0 of 147844 requests | PASS |
| D5 | 5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes | 0 / 0 | 5xx+transport=1802 429=0 | FAIL |
| D6 | 401/403 outside the designed probe, and failing admin (UI) requests | 0 / 0 | 401/403=0 ui-errors=19 | FAIL |
| D7 | rejections by code are explained (409/404 with a stable code) | no other code | [result 409 invalid_state_transition x146] | PASS |
| R3-cpu | cronhub-ch14r3-run1000nj-b-db-1 CPU mean | <= 200 % | mean=239% p95=387% max=519% n=180 rss-max=522 MiB | FAIL |
| R1-cronhub-ch14r3-run1000nj-b-webkit-1 | cronhub-ch14r3-run1000nj-b-webkit-1 CPU | mean <= 150 %, p95 <= 300 % | mean=97% p95=158% max=178% n=180 | PASS |
| R2-cronhub-ch14r3-run1000nj-b-webkit-1 | cronhub-ch14r3-run1000nj-b-webkit-1 RSS | <= 1024 MiB | max=103 MiB | PASS |
| R1-cronhub-ch14r3-run1000nj-b-webkit2-1 | cronhub-ch14r3-run1000nj-b-webkit2-1 CPU | mean <= 150 %, p95 <= 300 % | mean=97% p95=161% max=172% n=180 | PASS |
| R2-cronhub-ch14r3-run1000nj-b-webkit2-1 | cronhub-ch14r3-run1000nj-b-webkit2-1 RSS | <= 1024 MiB | max=96 MiB | PASS |
| R2-growth | Webkit RSS growth after the last restart | <= 25 % | observation window shorter than 10 minutes | NOT MEASURED |
| R3-conns | PostgreSQL connections | <= 80 % of max_connections | max=36 of 200 | PASS |
| R4 | no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL | 0 | panics=0 deadlock-log=0 pg_stat_database-deadlocks=0 lock-timeouts=0 | PASS |
| R5 | mean time of the heaviest statements (top 8 by total time) | <= 50 ms | worst mean=1.9 ms over 8 statements | PASS |
| H3 | scheduler and incident pass single-owner: no minute with two runs of one cronhub job | 0 | duplicate (job, minute) pairs=0; core job runs=[{cronhub.archive_reconcile succeeded 4 0.02763605 0.028307 1} {cronhub.dispatch succeeded 20 3.0508547000000004 3.516653 1} {cronhub.incidents succeeded 20 0.20119075 0.226247 1}] | PASS |
| H4 | lease renewals through either replica are accepted (no lease_revoked for a live task) | 0 renewal 4xx | renew 4xx=0 | PASS |

## Client counters

- cycle_backoffs: 6667
- dropped_connections: 37
- enrolled: 1000
- offers_claimed: 6076
- probes: 18
- probes_accepted: 0
- probes_refused: 18
- replica_failovers: 769
- requests_sent: 322390
- results_accepted: 5589
- results_rejected_by_server: 487
- simulated_executions: 5589
- results by status: map[failed:455 succeeded:5097 unknown:37]
- incidents by kind: map[attempt_failed:150 attempt_unknown:9 tick_missed:5]

## Latency (ms) by operation and class

| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |
|---|---|---|---|---|---|---|---|---|
| check | normal | 1538 | 0 | 17 | 201 | 308 | 467 | 480 |
| check | burst | 3676 | 0 | 19 | 415 | 569 | 715 | 749 |
| check | recovery | 7940 | 8 | 19 | 329 | 477 | 750 | 907 |
| claim | normal | 81486 | 0 | 17 | 51 | 237 | 344 | 496 |
| claim | burst | 20400 | 0 | 17 | 393 | 662 | 748 | 791 |
| claim | recovery | 63723 | 513 | 17 | 260 | 521 | 767 | 899 |
| heartbeat | normal | 27377 | 0 | 16 | 57 | 240 | 360 | 497 |
| heartbeat | burst | 7792 | 0 | 18 | 398 | 606 | 685 | 714 |
| heartbeat | recovery | 23986 | 248 | 17 | 318 | 497 | 728 | 875 |
| probe | normal | 8 | 0 | 7 | 19 | 19 | 19 | 19 |
| probe | recovery | 8 | 0 | 8 | 96 | 96 | 96 | 96 |
| renew | normal | 42 | 0 | 22 | 33 | 36 | 36 | 36 |
| renew | burst | 125 | 0 | 22 | 55 | 74 | 92 | 92 |
| renew | recovery | 253 | 0 | 25 | 174 | 297 | 407 | 407 |
| result | normal | 1139 | 0 | 38 | 275 | 393 | 493 | 502 |
| result | burst | 1749 | 0 | 72 | 596 | 685 | 722 | 732 |
| result | recovery | 3855 | 0 | 54 | 475 | 724 | 857 | 906 |
| start | normal | 1092 | 0 | 45 | 279 | 394 | 488 | 496 |
| start | burst | 1428 | 0 | 247 | 670 | 711 | 765 | 769 |
| start | recovery | 3146 | 0 | 175 | 663 | 780 | 868 | 886 |
| ui_jobs | normal | 416 | 0 | 17 | 24 | 29 | 35 | 35 |
| ui_jobs | burst | 120 | 0 | 19 | 27 | 32 | 33 | 33 |
| ui_jobs | recovery | 364 | 3 | 17 | 25 | 33 | 40 | 40 |
| ui_overview | normal | 416 | 0 | 10 | 17 | 23 | 35 | 35 |
| ui_overview | burst | 120 | 0 | 11 | 19 | 27 | 29 | 29 |
| ui_overview | recovery | 364 | 3 | 10 | 20 | 29 | 41 | 41 |
| ui_runs | normal | 416 | 0 | 11 | 17 | 27 | 33 | 33 |
| ui_runs | burst | 120 | 0 | 11 | 18 | 20 | 23 | 23 |
| ui_runs | recovery | 364 | 3 | 11 | 21 | 27 | 32 | 32 |

## Non-2xx responses by operation, class and code

- check / normal: 503 plugin_unavailable x3
- check / burst: 503 plugin_unavailable x162
- check / recovery: 503 plugin_unavailable x364, transport x8
- claim / normal: 503 plugin_unavailable x77
- claim / burst: 503 plugin_unavailable x665
- claim / recovery: 503 plugin_unavailable x1593, transport x513
- heartbeat / normal: 503 plugin_unavailable x33
- heartbeat / burst: 503 plugin_unavailable x355
- heartbeat / recovery: 503 plugin_unavailable x1256, transport x248
- probe / normal: 404 not_found x4, 422 validation_failed x4
- probe / recovery: 404 not_found x4, 422 validation_failed x4
- result / normal: 409 invalid_state_transition x7, 503 plugin_unavailable x21
- result / burst: 409 invalid_state_transition x139, 503 plugin_unavailable x340
- result / recovery: 409 invalid_state_transition x331, 503 plugin_unavailable x724
- start / normal: 503 plugin_unavailable x7
- start / burst: 503 plugin_unavailable x139
- start / recovery: 503 plugin_unavailable x331
- ui_jobs / normal: 503 plugin_unavailable x1
- ui_jobs / burst: 503 plugin_unavailable x6
- ui_jobs / recovery: 503 plugin_unavailable x14, transport x3
- ui_overview / normal: 503 plugin_unavailable x1
- ui_overview / burst: 503 plugin_unavailable x5
- ui_overview / recovery: 503 plugin_unavailable x13, transport x3
- ui_runs / normal: 503 plugin_unavailable x1
- ui_runs / burst: 503 plugin_unavailable x5
- ui_runs / recovery: 503 plugin_unavailable x15, transport x3

## Resources (docker stats, 5 s samples, measured window)

| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |
|---|---|---|---|---|---|---|---|
| cronhub-ch14r3-run1000nj-b-db-1 | 180 | 239 | 387 | 519 | 498 | 522 | 377 |
| cronhub-ch14r3-run1000nj-b-mailpit-1 | 180 | 1 | 14 | 22 | 6 | 10 | 6 |
| cronhub-ch14r3-run1000nj-b-redis-1 | 180 | 4 | 14 | 17 | 4 | 8 | 7 |
| cronhub-ch14r3-run1000nj-b-webkit-1 | 180 | 97 | 158 | 178 | 78 | 103 | 68 |
| cronhub-ch14r3-run1000nj-b-webkit2-1 | 180 | 97 | 161 | 172 | 81 | 96 | 95 |

## Ledger

- executions 1833, targets 5700, attempts 5700, by status map[cancelled:3 failed:455 missed:45 skipped_overlap:63 succeeded:5097 unknown:37]
- core job runs: [{cronhub.archive_reconcile succeeded 4 0.02763605 0.028307 1} {cronhub.dispatch succeeded 20 3.0508547000000004 3.516653 1} {cronhub.incidents succeeded 20 0.20119075 0.226247 1}]
- claim delay after tick (fast hosts, seconds): map[burst:{2548 15.999105499999999 37.32589305000002 59.823477} fanout:{764 8.383319 31.949763550000018 56.918437} steady:{1796 7.417194 33.314963750000004 59.569654}]
- last claim after tick per tick (seconds): map[burst:{24 50.207737 56.190209849999995 59.823477} fanout:{9 20.253823 52.047487399999994 56.918437} steady:{1796 7.417194 33.314963750000004 59.569654}]
- unknown after start (seconds): {N:37 P50:150.035545 P95:150.06522 Max:150.111286}
- top statements:
  - 1.1 ms mean, 19 ms max, 260403 calls: `SELECT core_api.machine_require($1)`
  - 0.3 ms mean, 21 ms max, 524833 calls: `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE sc`
  - 0.5 ms mean, 75 ms max, 175400 calls: `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_id,e.job_id,e.created_at,e.scheduled_for_utc FROM c`
  - 0.2 ms mean, 14 ms max, 524854 calls: `(SELECT coalesce(CASE WHEN g.plugin_id IS NULL THEN session_user::text NOT LIKE 'webkit\_plugin\_%' -- a core role WHEN p.id IS NULL THEN false -- A2: no core.p`
  - 0.2 ms mean, 10 ms max, 266967 calls: `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM core.machine_credentials c WHERE c.token_hash=$1 `
  - 0.1 ms mean, 7 ms max, 260404 calls: `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,toke`
  - 1.9 ms mean, 17 ms max, 15677 calls: `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$23)`
  - 0.1 ms mean, 7 ms max, 260404 calls: `SELECT least(cred_expiry, rb.expires_at, p.expires_at) FROM core.role_bindings rb JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_cod`

## Chaos events

- +5m0s restart webkit2: issued 14:35:00, returned 14:35:02 
- +10m0s restart webkit: issued 14:40:00, returned 14:40:02 
