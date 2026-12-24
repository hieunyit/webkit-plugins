# CronHub CH14 re-run 2 against Webkit e13b58b (2026-12-24)

Compares against [report-2026-12-23-rerun.md](report-2026-12-23-rerun.md) (Webkit 76cd015) and the baseline of [db-profile-2026-12-24.md](db-profile-2026-12-24.md) (same Webkit 76cd015,
`plan_cache_mode=force_custom_plan`). Thresholds: [thresholds.md](thresholds.md), owner-approved, **not changed**. No product code, `go.mod`/`go.sum`, loadgen or compose
file was changed; the only additions are results and this report.

## 1. Result in six lines

1. **1000 hosts at poll 15 s now passes every measured threshold: 45 passed, 0 failed, 1 not measured** (R2 growth). Claim p95 23 / 45 / 38 ms (normal / burst / recovery) against 250 / 1000 / 2000 ms;
   0 x 5xx, 0 timeouts, 0 x 401/403, 0 UI errors; Postgres 136 % CPU against the 200 % gate. The 2026-12-23 re-run failed 10 rows of this run (latency 0.9-1.0 s, D2 94 %, D5 2 202 x 503, D6, R3 448 %).
2. **R3 (database CPU) is cleared at 100 hosts (33 % vs 60 %) and at 1000 hosts / 15 s (136 % vs 200 %).** At 300 hosts the loadgen's encoded 60 % gate is missed narrowly (63 %); thresholds.md defines no 300-host value (see 3).
3. **1000 hosts at poll 5 s was run because 15 s passed: 42 passed, 3 failed.** Latency passes (claim p95 24 / 122 / 110 ms), but D5 (648 x 503 `plugin_unavailable` in burst, 0 x 500), D6 (4 UI requests 503) and R3 (203 % vs 200 %, 3 points over) fail. That is the new ceiling.
4. Correctness C1-C6 pass in every run, with 2 replicas and with replica kills (`ha`, `ha300`): H1-H5 pass; no breaker trip, no 500, no deadlock, RSS 46-100 MiB.
5. Database cost per request fell from 37.7 ms of CPU (db-profile baseline, 1000 hosts) to 8.1 ms (4.6x); statement time per request from 32.6 ms to 3.1 ms; planning is no longer visible (0.00-0.09 ms mean on every hot statement).
6. Remaining open items: D1 at 300 hosts (43-50 s against the 30 s the loadgen applies), I3 for the hourly reconciliation statement (2.25 s, sequential scan), the plugin 503 ceiling at poll 5 s, and R2 growth / rollback / 30-minute durations (not measured).

## 2. Identity and method

| Item | Value |
|---|---|
| Plugin | CronHub 0.5.0, worktree `/home/sysadmin/plugins/cronhub-rerun2`, branch `docs/cronhub-ch14-rerun2` at `origin/master` 09183e3 (summaries record plugin `09183e34b8b0`): Webkit pin e13b58b, split claim query, `plan_cache_mode` SET LOCAL, single `machine_require` gate, B3 overlap, B6 scripts, R1/R2, F7 incremental incident pass (migration 00017) |
| Webkit | e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b = Webkit #143 (breaker auto-recover) + #159 (machine-auth DB cost: pools default `plan_cache_mode=auto`, `plugin_approved_list` plpgsql, `machine_tx_proofs` UNLOGGED), built from source: `WEBKIT_REF=<full sha> WEBKIT_REPO_URL=/home/sysadmin/webkit` (`git fetch origin` done, its checkout untouched) |
| Loadgen / harness | `cmd/cronhub-loadgen` ch14-1, `scripts/load.sh`, `docker-compose.load.yml`, profiles and thresholds unchanged |
| Lab | 16 vCPU / 31 GB shared host, replicas 3 CPU / 2 GB each, PostgreSQL 16.15 `CRONHUB_LOAD_DB_CPUS=12` / 6 GB, Compose project prefix `cronhub-ch14r2-`, ports 49632/49643/49644/49625, private image cache |
| DB profiling | `pg_stat_statements.track=all` and `track_planning=on` (set by `results/2026-12-24-dbprof-tools/sampler.py`, 5 s sidecar sampler outside the DB cgroup), cgroup CPU of the DB container, `pg_stat_wal`. **The loadgen resets `pg_stat_statements` at the start of the measured window, so statement totals are divided by the window actually covered (the last snapshot inside the window minus the window start: 899 / 596 / 890 / 895 s), not by the run length.** Container CPU is the cgroup figure; the loadgen's R3 gate is docker stats (the two agree: 1.26 cores = 126 %, docker mean 136 %) |

Common prefix: `export PATH=/usr/local/go/bin:$PATH GOWORK=off WEBKIT_REF=e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b WEBKIT_REPO_URL=/home/sysadmin/webkit CRONHUB_LOAD_PROJECT=cronhub-ch14r2 CRONHUB_LOAD_DB_CPUS=12`.
Each run is `results/2026-12-24-rerun2-tools/run.sh <label> <args>` = the sampler plus `scripts/load.sh <args> --label <label> --out <dir>` (`command.txt` in every result directory has the exact line):

```
scripts/load.sh run --hosts 100  --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"                                   --label run100
scripts/load.sh run --hosts 300  --poll 10s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"                       --label run300
scripts/load.sh run --hosts 1000 --poll 15s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"                      --label run1000
scripts/load.sh run --hosts 1000 --poll 5s  --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"                      --label run1000p5
scripts/load.sh ha                                                                                                                          --label ha       # 100 hosts, 10 min, kill+start of each replica
scripts/load.sh run --hosts 300  --poll 10s --duration 12m --warmup 3m --chaos "2m:kill:webkit2,3m30s:start:webkit2,6m:kill:webkit,7m30s:start:webkit" --label ha300
scripts/load.sh incidents                                                                                                                   --label incidents # 1000 runners, 503 800 attempts
```

Same profiles as the previous re-run (15-minute 100/1000-host windows, not the 30 of thresholds.md). Not run: rollback drill (B1-B3, not in this task), 30-minute windows, poll 2 s.

### Host contention (honest record)

I waited for a quiet host before every run (load1 below 6 three times 20 s apart, no e2e/ch14/dbprof containers) and ran one stack at a time. Another agent's lab containers (`cronhub-lab-r3r4-*`, `cronhub-lab-r34rev-pg`, `cronhub-r3r4-srv-pg`)
were up during some runs; they were idle-to-light (list in each `host-before.txt`). Load1 at start / end of each run (`host-before.txt`): run100 1.6 / 3.5, run300 0.8 / 9.3, run1000 3.6 (15 min 8.2, waited 520 s) / 7.5, run1000p5 2.1 / 5.5, ha 2.2 / 1.4, ha300 0.9 / 2.7, incidents 1.7 / 2.7.
The loadgen itself is part of that load. The 1000-host runs are therefore lab capacity numbers, not clean-room ones; the db-profile found CPU per request varies about 1.6 % between repeats at load 10-11 but 25 % at load 29, and no run here was above load 10.
Orchestration: my first queued `run300` start was aborted while still waiting (my quiet-host filter wrongly matched the other agent's lab container); no stack had been created, its empty result directory was deleted, and the chain was restarted
with a corrected filter. No run was repeated to improve a number.

## 3. Before -> after, per threshold

Old = `report-2026-12-23-rerun.md` (Webkit 76cd015, 12 CPU database). New = this report. `-` = not run then.

| Threshold | 100 old (quiet `run100b`) | 100 new | 300 old | 300 new | 1000 / 15 s old | 1000 / 15 s new | 1000 / 5 s new |
|---|---|---|---|---|---|---|---|
| C1-C6 | PASS | **PASS** (570 == 570, 1 dropped -> unknown) | PASS | **PASS** (1 200 == 1 200, 9 unknown) | PASS | **PASS** (5 700 == 5 700, 33 unknown) | **PASS** (5 700 == 5 700, 34 unknown) |
| L1 claim p95 normal / burst / recovery (ms; limits 250 / 1000 / 2000) | 75 / 69 / 81 | **21 / 35 / 24** | 139 / 216 / 137 | **28 / 34 / 37** | 892 FAIL / 1006 FAIL / 1103 | **23 / 45 / 38 PASS** | **24 / 122 / 110 PASS** |
| L2 heartbeat p95 normal / burst | 39 / - | 20 / 21 | 91 / - | 18 / 19 | 856 FAIL | **20 / 27 PASS** | 23 / 224 PASS |
| L3 start/renew/check p95 normal / burst | 59 / 61 | 36 / 41 | 148 / 220 | 34 / 35 | 964 / 1029 FAIL | **37 / 85 PASS** | 78 / 462 PASS |
| L4 result p95 normal / burst | 60 / - | 40 / 43 | 143 / 250 | 40 / 40 | 939 FAIL | **39 / 89 PASS** | 75 / 418 PASS |
| L max normal (< 8 s) | 131 ms | 52 ms | 378 ms | 69 ms | 1268 ms | 98 ms PASS | 173 ms PASS |
| UI p95 (U1-U3; 200 / 300 / 500 ms) | <= 21 | <= 17 | <= 40 | PASS | <= 31 PASS | <= 21 PASS | <= 19 PASS |
| D1 queue drain (30 s at 100, 60 s at 1000) | PASS 28.5 s | **PASS 23.8 s** (p95) | FAIL 47.3 s | **FAIL 43.0 s p95** (limit as encoded 30 s) | PASS 60.0 s | **PASS 53.1 s** | **PASS 30.5 s** |
| D2 claimed in own minute >= 99.5 % | 100 % | 100 % | 100 % | 100 % | FAIL 94.4 % | **PASS 99.98 %** | PASS 100 % |
| D3 unknown within 210 s | 150 s | 150 s | 150 s | 150 s | 150-167 s | 150 s | 150 s |
| D4 client timeouts | 0 | 0 | 0 | 0 | PASS 0 of 76 461 | PASS 0 of 79 987 | PASS 0 of 149 602 |
| D5 5xx + transport / 429 in normal+burst | 0 / 0 | 0 / 0 | 0 / 0 | 0 / 0 | **FAIL 2 202** x 503 | **PASS 0 / 0** | **FAIL 648** x 503 `plugin_unavailable`, 0 x 500, 0 x 429 |
| D6 401/403, UI failures | PASS | PASS | PASS | PASS | FAIL 55 UI (503) | **PASS 0 / 0** | FAIL 4 UI (503) |
| D7 rejections explained | PASS | PASS | PASS | PASS | PASS (409 x114) | PASS (none) | PASS (409 `invalid_state_transition` x70, the designed late result) |
| R1 Webkit CPU mean (150 % at 1000; 50 % at 100) | 15 % | 12 % | 26 % | 20-25 % | 50-52 % | 51 / 57 % PASS (p95 89 / 95 %) | 88 / 73 % PASS (p95 130 / 125 %) |
| R2 RSS (<= 1 GiB at 1000) | 74 MiB | 46-48 | 78 | n/a (<= 1000 gate) | 76-82 | **80-84 MiB PASS** | 86-100 MiB PASS |
| R2 growth <= 25 % | - | NOT MEASURED (window after last restart < 10 min) | - | NOT MEASURED | - | NOT MEASURED | NOT MEASURED |
| **R3 PostgreSQL CPU mean** (60 % at 100, 200 % at 1000) | **124 % FAIL** | **33 % PASS** (p95 67 %) | **192 % FAIL** | **63 % FAIL** vs the encoded 60 % (p95 130 %, max 410 %) | **448 % FAIL** | **136 % PASS** (p95 293 %, max 418 %) | **203 % FAIL** by 3 points (p95 346 %) |
| R3 connections (<= 160) | 34 | 34 | 32 | 35 | 34 | 35 | 35 |
| R4 panic / deadlock / lock timeout | PASS | PASS | PASS | PASS | PASS | PASS | PASS |
| R5 slowest statement mean <= 50 ms | 4.0 ms | 4.4 ms | 4.6 ms | 2.2 ms | 9.2 ms | **1.6 ms** | 1.5 ms |
| Breaker | - | - | - | - | not tripped | not tripped, 0 x 500 | not tripped, 0 x 500 |
| Totals | 100 hosts: 43 pass | **43 pass, 0 fail, 3 not measured** | - | 41 pass, **2 fail (D1, R3)**, 3 n.m. | - | **45 pass, 0 fail, 1 n.m.** | 42 pass, **3 fail (D5, D6, R3)**, 1 n.m. |

Notes on the 300-host column: thresholds.md fixes D1 at 30 s (100 hosts) and 60 s (1000 hosts, poll 5 s) and R3 at 60 % (100) and 200 % (1000), and says nothing about 300; the loadgen applies the 100-host values below 1000 hosts, as in the previous re-run, and
this report keeps that reading so the comparison is like for like. D1 fails because a host with a burst, a fan-out and a steady job due in the same minute needs several polls and one claim per poll (poll 10 s); tick to execution created p95 was 12.6 s
(core job queue) and claim delay p95 22.9 s. It is the protocol property recorded as F8, not a defect; 300 hosts at poll 10 s is not a gate in thresholds.md.
The 300-host R3 mean (63 %) includes the two planned replica restarts (max 410 %); the cgroup mean over the window is 0.58 cores.

Absolute per-request database cost (cgroup cores / requests per second in the window, 2xx and 503 answers of the six machine operations):

| Fleet | db-profile baseline (76cd015) | rerun 1 report (docker stats) | this report |
|---|---|---|---|
| 100 hosts / 5 s | - | 124 % at about 28 req/s = 44 ms per request | 0.34 cores at 28.6 req/s = **11.9 ms** |
| 300 hosts / 10 s | 2.22 cores at 50 req/s = 44 ms | 192 % | 0.58 cores at 51.6 req/s = **11.2 ms** |
| 1000 hosts / 15 s | 5.43 cores at 142 req/s = 38 ms (3.73 cores at load 29) | 448 % | 1.26 cores at 155.7 req/s = **8.1 ms** |
| 1000 hosts / 5 s | - | not run | 1.98 cores at 282.4 req/s = **7.0 ms** |
| db-profile diagnostic (`plan_cache_mode=auto` via DSN) | 2.73 cores at 155 req/s = 17.6 ms | - | the new build is 2.2x cheaper than that diagnostic |

WAL: 1 241 B per request (193 kB/s) and 1.13 fsync per request at 1000 hosts / 15 s, against 2 093 B and 2.97 in the baseline (UNLOGGED `machine_tx_proofs`, #159).

## 4. High availability (`ha`: 100 hosts, `ha300`: 300 hosts, both with `docker kill` of each replica)

| Row | `ha` (100 hosts, 10 min) | `ha300` (300 hosts, 12 min) |
|---|---|---|
| H1 C1-C6 across kill and restart | **PASS** (506 == 506, 0 duplicates, 0 absent ticks, 1 dropped -> unknown) | **PASS** (1 590 == 1 590, 0 duplicates, 0 absent ticks, 12 dropped -> unknown) |
| H2 survivor takes over within 30 s | **PASS**: `webkit2` killed 09:08:00 13.1 -> 26.4 req/s (x2.01); `webkit` killed 09:12:00 0 -> 26.2 req/s | **PASS**: `webkit2` 22.4 -> 42.1 req/s (x1.88); `webkit` 0 -> 40.5 req/s |
| H3 single owner | PASS, 0 duplicate (job, minute); dispatch and incidents ran 16 times in 16 minutes | PASS |
| H4 renewals through either replica | PASS, 0 renewal 4xx | PASS |
| H5 open attempts of the killed replica end final or `unknown` | PASS by C1 (drained) | PASS by C1 |
| Latency in the recovery class (claim p95, limit 2000 ms) | 23 ms (old: 90 ms) | 41 ms (p99.9 1 828 ms, max 2 044 ms) |
| D1 | **PASS** 28.6 s p95 (old 30.8 s FAIL) | **FAIL** 49.6 s p95, same cause as `run300` |
| D5/D6 outside recovery | 0 / 0 | 0 / 0 (in recovery: 503 `plugin_unavailable` x166, transport x450 while the replica restarts, as designed for the class) |
| R3 | **PASS** 34 % (old 129 %) | **FAIL** 63 % vs the encoded 60 % |
| Totals | 45 pass, 0 fail, 3 n.m. | 41 pass, 2 fail (D1, R3) |

## 5. Incident pass at 1000 runners (F7 incremental; `results/2026-12-24-rerun2-incidents/incident-bench.txt`)

`scripts/load.sh incidents`: 1 000 runners, 109 jobs, 503 800 attempts seeded (503 397 finished inside the last 24 h), the statements extracted from `backend/incidents.go`.

| Row | Threshold | Old (2026-12-23, full pass) | New | Verdict |
|---|---|---|---|---|
| I1 pass p95 <= 5 s, max <= 15 s | `reconcileIncidents` | 3.05 s p95 / 3.08 s max (real job n=6) | warm passes p50 0.01 s, p95 0.02 s, max 0.02 s (n=10); the real `cronhub.incidents` job over 6 minutes n=6: p95 2.22 s, max 2.27 s (includes a state reconciliation; not instrumented per pass) | **PASS** |
| I2 no overlap, no pass skipped > 2 min | - | NOT MEASURED | H3 (`ha`) shows no minute with two runs; skipped passes not counted | NOT MEASURED (H3 only) |
| I3 EXPLAIN of the heaviest statement: no seq scan over `execution_attempts`, <= 1 s | seq scan, 2.1 s FAIL | **the per-minute incremental statement: 3.7 ms, 0 sequential scans of `execution_attempts` PASS.** The hourly state reconciliation (the heaviest statement of the pass family) takes 2.25 s with `Seq Scan on execution_attempts` (458 198 rows), run n=10 p50 1.65 s p95 1.93 s | **PASS for the minute pass; the hourly reconciliation does not meet I3 as literally written** (once an hour by design, never on a request path; the owner should decide whether I3 covers it) |
| I4 dispatch p95 <= 10 s | 4.6 s max | real job n=6 p95 0.13 s, max 0.13 s | **PASS** |

The full CH12 derivation for comparison: p50 2.51 s, p95 3.74 s. F7 is fixed for the steady state (warm pass 0.02 s against 3.05 s, 150x).

## 6. Where the database time goes now (`groups.md` and `analysis.txt` per run)

Toplevel statements, counters of the measured window (window start reset), 1000 hosts / 15 s (890 s covered): 440 s = **0.49 core-equivalents of 1.26 cores**, planning 3 % (it was 74-76 % of 4.6 core-equivalents in the baseline).

| Statement group | calls | plan s | exec s | share | core-eq |
|---|---|---|---|---|---|
| `core_api.machine_require` (incl. nested statements) | 138 576 | 0 | 136 | 31 % | 0.15 |
| audit queue drain poll + `audit_append` chain | 246 096 | 22 | 50 | 16 % | 0.08 |
| scope provider lookup (`groups_public` UNION `cronhub.runners`) | 279 850 | 0 | 70 | 16 % | 0.08 |
| ledger (start / result / renew / check) | 130 761 | 5 | 28 | 7 % | 0.04 |
| **CronHub claim query** (`WITH cand AS MATERIALIZED`) | 56 556 | 3 | 26 | 7 % | 0.03 |
| machine credential lookup | 138 593 | 0 | 24 | 6 % | 0.03 |
| runner/binding lock + heartbeat updates | 254 310 | 0 | 21 | 5 % | 0.02 |
| `machine_tx_proofs` insert | 138 575 | 0 | 13 | 3 % | 0.02 |
| everything else | | | 56 | 9 % | 0.06 |

| Hot statement | baseline (db-profile, 1000 hosts) | now |
|---|---|---|
| claim query planning | 28.2 ms x 4 928 calls (47 % of planning time) | **0.06 ms mean**, execution 0.47 ms mean, p95 claim 23 ms |
| `machine_require` | planning 0.02 ms, execution 4.5 ms (at force_custom_plan, nested statements re-planned) | planning 0, execution **0.98 ms mean** |
| credential lookup | planning 1.9 ms | planning 0.00 ms, execution 0.17 ms |
| `audit_append` | - | 1.58 ms mean, 15 346 calls; its companion `SELECT e.id FROM core.audit_events ... unnest(...)` 1.49 ms planning mean, 14 481 calls = 22 s |

At 5 s poll (895 s covered): 687 s = 0.77 core-equivalents of 1.98 cores; `machine_require` 0.27, scope lookup 0.13, claim query 0.08 (166 668 calls, 71 s, planning 3 s), audit 0.08.

## 7. Remaining bottlenecks (with evidence)

1. **Plugin concurrency / rate ceiling at poll 5 s (D5, D6).** At 282 req/s (2 replicas) the plugin answers 648 x `503 plugin_unavailable` in the burst class (claim 246, result 155, heartbeat 112, start 70, check 65), plus about 2 100 x 503 and 520 transport failures in the recovery class during the planned restarts; 0 x HTTP 500, no breaker event. Webkit documents this code as
   "plugin concurrency/rate ceiling hit" (`go/internal/platform/errors/errors.go`). The database is not the cause: latency passes, DB 203 % mean, Webkit CPU 73-88 %, statement time 0.77 of 1.98 cores. Which of the two limits (64 in flight, 500 req/s rate) is hit is **not instrumented** (the plugin does not log the 503). The burst minute of a synchronized
   tick (all 1 000 hosts at once) is where it fires. Next step: count 503 by reason in Webkit, then decide the burst allowance or jitter the runner poll.
2. **R3 at poll 5 s is on the line (203 % vs 200 %).** About 40 % of DB CPU is attributed to statements (0.49-0.77 of 1.26-1.98 cores); the rest is not in `pg_stat_statements` (protocol, bind, commit, 175-300 fsync/s, `machine_require` plpgsql call overhead). Candidates: the audit append and its `audit_events` lookup (16 % of statement time and the only statement with
   non-trivial planning left, 1.5 ms), the scope-provider lookup run twice per request (54 002 calls at 100 hosts = 2.1 per request), per-request commit of `machine_tx_proofs`. Not attributed further here.
3. **D1 at 300 hosts and in `ha300` (43-50 s against the 30 s the loadgen applies).** Poll interval times polls needed per tick (F8) plus 10-13 s from tick to execution created (the core job queue); not a CronHub defect and not a gate in thresholds.md.
4. **I3 for the hourly state reconciliation (2.25 s, sequential scan of 458 k attempts).** Steady state is fine; it is a once-an-hour job statement that grows linearly with the 24 h attempt volume (about 4.9 ms per 1 000 attempts) and would cross the 15 s I1 maximum around 3 million attempts per 24 h, i.e. about 6x this volume.
5. **Not measured / not re-run:** R2 growth (windows have 5 minutes after the last restart; the gate needs 10), rollback drill B1-B3, I2 per-pass skip counts, 30-minute windows, poll 2 s, 1000 hosts with a 5 CPU database.

## 8. Release blockers

| Blocker | Status |
|---|---|
| R3 database CPU | **Cleared** at 100 hosts (33 % vs 60 %) and at 1000 hosts / 15 s (136 % vs 200 %); `ha` 34 %. Narrowly missed at 300 hosts (63 % vs an encoded 60 % that thresholds.md does not define for 300) and at 1000 hosts / 5 s (203 % vs 200 %). |
| 1000-host latency | **Cleared** at poll 15 s (L1-L4 normal 20-39 ms against 250-300 ms, burst 27-89 ms against 1000 ms, UI 21 ms) and at poll 5 s (normal <= 78 ms, burst <= 462 ms). Whole-run result at 15 s: 45 of 45 measured rows pass. |
| Still open (not blockers per this data) | D5/D6 and R3 at 1000 hosts / poll 5 s (the plugin 503 ceiling, 7.1); D1 at 300 hosts (F8 property); I3 hourly reconciliation; R2 growth. |

## 9. Attribution

| Change | Cause |
|---|---|
| DB CPU per request 38 -> 8 ms (-79 %), statement time 32.6 -> 3.1 ms per request, planning 74 % -> 3 % | pools default `plan_cache_mode=auto` and the plpgsql `plugin_approved_list` (#159), plus the CronHub claim split and `SET LOCAL plan_cache_mode`; claim planning 28 ms -> 0.06 ms |
| fsync per request 2.97 -> 1.13, WAL per request 2 093 -> 1 241 B | UNLOGGED `machine_tx_proofs` (#159) |
| 1000 hosts / 15 s: 503s 2 202 -> 0, D2 94 % -> 99.98 %, latency 0.9 s -> 23-45 ms | the above; the plugin concurrency ceiling is no longer reached at 142-156 req/s |
| Incident pass 3.05 s -> 0.02 s | F7 incremental pass (migration 00017) |
| Breaker | no trip in any run, 0 x 500 (#143 not exercised: nothing tripped it) |

## 10. Files

`results/2026-12-24-rerun2-{run100,run300,run1000,run1000p5,ha,ha300,incidents}/`: `summary.md|json`, `command.txt`, `host-before.txt` (load, containers), `load.log`, `resources.csv`, `analysis.txt` (cgroup CPU, WAL, `pg_stat_database`),
`groups.md` (statement groups and top 10 statements, window-divided), `samples.jsonl.gz` (5 s sampler output), `settings.txt`, `gucs-applied.txt`, `incident-bench.txt`. `results/2026-12-24-rerun2-tools/`: `run.sh`, `groups2.py` (the db-profile `groups.py`
with the claim-query pattern updated for the split query and a top-10 table), `chain2.sh`, `chain3.sh`. Compose logs were removed (gitignored). `groups.md` of the first 100-host run was regenerated with `groups2.py`.
