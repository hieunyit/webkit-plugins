# CronHub CH14 re-run 4 at the approved profile (poll 5 s) against Webkit 3433d0d (2026-12-24/25)

Compares with [report-2026-12-24-rerun3.md](report-2026-12-24-rerun3.md). Thresholds: [thresholds.md](thresholds.md), owner-approved, **values not changed**; 300-host runs use the 100-host gates (owner: no new
300-host thresholds). The only edit to `thresholds.md` is the recorded owner decision of 2026-12-24 that **I3 applies to the per-minute incident pass only**; the hourly reconcile timing is informational.
No product code, `go.mod`/`go.sum`, compose file or loadgen was changed; additions are results, tools and this report. Result directories are `results/2026-12-25-rerun4-*`
(the runs happened on 2026-12-24 from 20:40 to 22:35 UTC, which is 2026-12-25 in local time +07; the date in the name is the local date).

## 1. Verdict

**Not all release blockers clear at 1000 hosts / poll 5 s, and the 300 / 5 s pilot profile does not fully clear either.** The Webkit change (PR #176, machine-auth DB cost) works as designed on the cost it targeted:
**commits per request 7.2 -> 5.1, WAL per request 937 B -> 436-539 B, scope lookups per request 1.95 -> 1.0, DB CPU per request 8.1-8.4 ms -> 7.0-7.3 ms (-13 %)**.
That is not enough for R3, D5 and D6 at 1000 hosts, and it exposed a different problem: **the core job queue starts the per-minute `cronhub.dispatch` job a minute (or more) late in some minutes**, which fails D2 at 300 and 1000 hosts.

What is new and good: D1 passes at every size (p95: 100 hosts 19.9 s, 300 hosts 18.6-21.5 s, 1000 hosts 55.5-56.3 s), the constant 10 s scheduler phase of rerun3 is gone (tick to execution created 0.4-1.0 s at 100 hosts), the 66 s dispatch delay after a
replica kill is gone, and D5/D6 are 0 at 300 hosts (45 in rerun3). Incidents I1, I3 (per-minute pass) and I4 pass.

| Gate | 1000 / 5 s run1000 | 1000 / 5 s run1000b (repeat, core.jobs dump) | 300 / 5 s (100-host gates) | 100 / 5 s | HA 300 / 5 s |
|---|---|---|---|---|---|
| C1-C6 | PASS | PASS | PASS | PASS | PASS (0 absent ticks) |
| L1-L4 normal / burst / recovery | **L3-normal 318 ms, L4-normal 307 ms FAIL** (limit 300); burst <= 387 ms | **L3-normal 313 ms FAIL**; burst <= 598 ms | PASS (<= 79 ms) | PASS (<= 66 ms) | PASS for normal and recovery; burst NOT MEASURED (the 5-minute ticks fall in the chaos windows, class recovery) |
| UI U1-U3 | PASS | PASS | PASS | PASS | PASS (normal) |
| D1 drain, p95 (60 s at 1000, 30 s at 100/300) | PASS 55.5 s | PASS 56.3 s | PASS 18.6 s | **PASS 19.9 s** (rerun3 31.7 s FAIL) | PASS 21.5 s (rerun3 31.7 s FAIL) |
| **D2** in-minute claim >= 99.5 % | **FAIL 58.42 %** | **FAIL 98.30 %** | **FAIL 52.25 %** | PASS 100 % | **FAIL 96.04 %** |
| D3, D4 | PASS, PASS | PASS, PASS | PASS | PASS | PASS |
| **D5** 5xx + transport in normal + burst (0) | **FAIL 482** (rerun3 1 510 / 3 061) | **FAIL 7 261** | PASS 0 (rerun3 45) | PASS 0 | PASS 0 |
| **D6** 401/403 (0), UI failures (0) | **FAIL** 0 / 6 UI | **FAIL** 0 / 39 UI | PASS | PASS | PASS |
| D7 | PASS (409 `invalid_state_transition`) | PASS | PASS | PASS | PASS |
| R1 Webkit CPU | PASS (mean 89-90 %, p95 <= 158 %) | PASS (88-93 %, p95 <= 178 %) | PASS | PASS | PASS |
| R2 RSS | PASS <= 106 MiB; growth NOT MEASURED (< 10 min after the last restart) | PASS <= 114 MiB; growth NOT MEASURED | n.m. | n.m. | n.m. |
| **R3** DB CPU, docker stats mean (200 % at 1000, 60 % at 100) | **FAIL 206 %** (cgroup 1.97 cores) | **FAIL 226 %** (2.10 cores) | **FAIL 73 %** vs 60 % (rerun3 89 %) | PASS 39 % | **FAIL 79 %** (rerun3 90 %) |
| R3 connections, R4, R5 | PASS (<= 35 of 200; no panic/deadlock; slowest mean 1.1 ms) | PASS (<= 36; 1.9 ms) | PASS | PASS | PASS |
| H2-H4 | - | - | - | - | PASS (survivor x1.85; 0 -> 76.8 req/s; single owner; 0 renewal 4xx) |
| Totals | 39 passed / 6 failed / 1 n.m. | 40 / 5 / 1 | 41 / 2 / 3 | 43 / 0 / 3 | 36 / 2 / 10 |

**run1000 flatters the 1000-host numbers.** Dispatch was late in many of its minutes, so 2 407 of its 5 600 attempts ended `missed` and only 2 869 succeeded (3 174 executed, i.e. succeeded + failed + unknown); run1000b had 5 879 succeeded (6 448 executed) and is the representative run
(the same request rate, 282 vs 288 req/s, but 2x the executions, results, starts and checks, and 15x the burst 503s). Judge 1000 hosts by run1000b; both fail D5, D6, R3.

## 2. Identity, commands, host

| Item | Value |
|---|---|
| Plugin | **Note: the run used 9d71e23. Master 10afb42 differs only in making `dispatchSkewTolerance` a `var` for tests, with identical behaviour, so the results stand.** CronHub 0.5.0, worktree `/home/sysadmin/plugins/cronhub-rerun4`, branch `docs/cronhub-ch14-rerun4` at 9d71e23 (= PR #40: master + the dispatch clock-skew fix; plugin summary `9d71e23d9a38`) |
| Webkit | pin 3433d0d2cffc (full SHA `3433d0d2cffce9cf8a6bcb7a66a236db3d235179`, from `go.mod`), built from `/home/sysadmin/webkit`. Contains PR #176 (machine-auth cost) and PR #171 (TickSchedules aligned to the minute + 250 ms, Redis claim takeover after 5 s). `WEBKIT_REF` is set to the full SHA because the harness cannot fetch a short SHA from a local repository; it is the same commit |
| Lab | 16 vCPU / 31 GB host, replicas 3 CPU / 2 GB, PostgreSQL 16 12 CPUs / 6 GB, compose project `cronhub-ch14r4-<label>`, ports 59732/59743/59744/59725, private image cache, `pg_stat_statements.track=all`, 5 s sampler, plugin metrics scraper (as rerun3) |
| Tools | `results/2026-12-25-rerun4-tools/`: `run.sh` (driver; waits for load1 < 3 three times in a row, no qemu, no foreign CronHub stack), `chain.sh`, `chain2.sh`, `metrics.py`, `rejects.py`, `groups2.py`, `extract.py` (from rerun3), `compare.py`, `hoststat.py`, `jobs_lag.py`, `execdump.sh` |

```
scripts/load.sh run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit" --label run1000      # and run1000b (with JOBDUMP=1)
scripts/load.sh run --hosts 300  --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"                     --label run300
JOBDUMP=1 scripts/load.sh run --hosts 100 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"            --label run100
JOBDUMP=1 scripts/load.sh run --hosts 300 --poll 5s --duration 12m --warmup 3m --chaos "2m:kill:webkit2,3m30s:start:webkit2,6m:kill:webkit,7m30s:start:webkit" --label ha300
scripts/load.sh incidents                                                                                                                  --label incidents
```
Same windows as rerun3. Jitter is on (the loadgen default). Not run: rollback drill, 30-minute windows, poll 2 s, jitter-off, concurrency 128.

**Host load (the host was quiet, unlike rerun3).** No qemu process at any time; the only foreign workload was another agent's `golang:1.26` test container (about 1 core), which I waited out (`run1000` waited 300 s, `run300`/`run100` 160 s). Other containers on the host
(`webkit-db-1`, `webkit-redis-1`, `webkit-mailpit-1`) were idle and untouched. `hostload.log` and `host-before.txt` of each run; `results/2026-12-25-rerun4-tools/hoststat.txt`. The "during" load includes my own stack and load generator.

| Run | load1 / idle before | load1 mean / max during | idle CPU mean / min during | qemu |
|---|---|---|---|---|
| run1000 | 1.36 / 95 % (waited 300 s) | 8.2 / 12.4 | 61 % / 48 % | none |
| run300 | 2.12 / 92 % (160 s) | 5.5 / 7.9 | 78 % / 67 % | none |
| run100 | 1.73 / 97 % (160 s) | 3.0 / 6.4 | 85 % / 52 % | none |
| ha300 | 0.89 / 95 % (60 s) | 2.9 / 5.9 | 84 % / 75 % | none |
| incidents | 0.92 / 97 % (60 s) | 1.7 / 4.7 | 92 % / 80 % | none |
| run1000b | 0.64 / 97 % (60 s) | 7.0 / 9.4 | 67 % / 55 % | none |

Rerun3 had load1 mean 8.8-12.3 and idle 54-59 % at 1000 hosts with a qemu VM; this run was at 7.0-8.2 and 61-67 % with the load being the stack itself, so the per-request comparison below is cleaner than rerun3's.

**Deviations and incidents (honest record).**
1. The first launch failed within 3 minutes at image staging (`cannot fetch '3433d0d2cffc'` from a local repository, short SHA); fixed by setting `WEBKIT_REF` to the full SHA. Its two empty result directories and a duplicate chain that I started and killed before any load was driven were removed; no data of those attempts is used.
2. `run1000` and `run300` were run without the `core.jobs` dump (it was requested only for the 100-host and HA runs). I added the dump to `run1000b` (a 20 s `psql` COPY and `docker inspect` in the driver; the added load is two small queries per 20 s) and a per-minute execution-lag query every 30 s to `ha300` and `run1000b` (`exec-lag-by-minute.csv`, read-only on my own stack).
3. The 1000-host repeat (`run1000b`) was run because the first 1000-host run failed R3 and D5 (owner rule).
4. Rows marked NOT MEASURED stay so (R2 growth, burst class of ha300, rollback drill, 30-minute windows, poll 2 s).

## 3. Comparison with rerun3 (cost per request)

`results/2026-12-25-rerun4-tools/compare.md` (generated from each run's `analysis.txt`, `groups.md`, `summary.md`). Rerun3 values are the same files of `results/2026-12-25-rerun3-*`.

| run | req/s | DB cores (cgroup) | DB ms / request | commits / request | WAL B / request | `machine_require` calls / request | its mean ms | its share of statement time | scope lookups / request | R3 docker mean |
|---|---|---|---|---|---|---|---|---|---|---|
| rerun3 run1000 | 289.1 | 2.44 | 8.4 | 7.27 | 936 | 0.97 | 1.21 | 35 % | 1.96 | 256 % |
| rerun3 run1000b | 286.6 | 2.32 | 8.1 | 7.21 | 937 | 0.96 | 1.11 | 33 % | 1.93 | 245 % |
| **rerun4 run1000** | 282.4 | 1.97 | **7.0** | **5.14** | **436** | 0.99 | 1.14 | 41 % | **1.00** | **206 %** |
| **rerun4 run1000b** | 288.3 | 2.10 | **7.3** | **5.07** | **539** | 0.96 | 1.05 | 36 % | **0.97** | **226 %** |
| rerun3 run300 | 87.9 | 0.84 | 9.6 | 7.61 | 955 | 1.00 | 1.05 | 28 % | 2.03 | 89 % |
| **rerun4 run300** | 84.2 | 0.72 | **8.6** | **5.48** | **421** | 1.00 | 1.12 | 38 % | 1.03 | **73 %** |
| rerun3 run100 | 29.5 | 0.36 | 12.2 | 8.15 | 1 008 | 0.99 | 1.07 | 28 % | 2.10 | 37 % |
| **rerun4 run100** | 29.5 | 0.38 | 12.9 | 6.30 | 620 | 0.99 | 1.10 | 30 % | 1.10 | 39 % |
| rerun3 ha300 | 87.1 | 0.85 | 9.8 | 7.52 | 979 | 0.99 | 1.14 | 31 % | 2.01 | 90 % |
| **rerun4 ha300** | 87.3 | 0.77 | **8.8** | **5.35** | **552** | 0.99 | 1.06 | 38 % | 1.02 | **79 %** |

Reading:
- **What PR #176 delivered.** Commits per request fell 30 % (7.2 -> 5.1) and WAL per request 42-53 % (937 -> 436-539 B); `machine_require` WAL fell from 112 MB to 14 MB per 15-minute window; the scope lookup runs once per request instead of twice (its group went from 494 k to 250 k calls, 17 % to 11 % of statement time); the audit drain poll + append group from 353 k to 49-89 k calls.
- **What it did not change.** `machine_require` is still called once per request at the same 1.05-1.14 ms mean, so its **share of statement time went up** (33-35 % -> 36-41 %, 0.29-0.32 core-equivalents). Total DB CPU fell 13 % per request, not by the amount the commit count did, because most of the CPU is not in statement time (section 4).
- 100 hosts: no change in CPU per request (12.9 vs 12.2 ms); at this load the fixed per-request cost dominates and the run is pass-pass either way.
- At 1000 hosts the same 285-289 req/s costs 1.97-2.10 cores against 2.32-2.44: R3 moves from 245-256 % to 206-226 %, **still over 200 %**; to pass at 288 req/s the cost has to reach about 6.9 ms per request in docker-stats terms (run1000b is 12 % above that).

## 4. Where the DB time goes now (1000 hosts, run1000b: `groups.md`, `analysis.txt`)

DB container 2.10 cores for 288 req/s = 7.3 ms per request; `pg_stat_statements` accounts for **0.80 core-equivalents (38 %)**. Per request: 5.07 commits, 12.7 statements, 1.04 fsyncs, 539 B WAL.

| Group (share of statement time) | calls | core-eq | WAL MB / 15 min |
|---|---|---|---|
| `core_api.machine_require` (Webkit) | 246 k (0.96 / request), 1.05 ms mean | 0.29 (36 %) | 14.0 |
| CronHub claim query | 175 k | 0.09 (12 %) | 1.7 |
| scope provider lookup (`groups_public` + runners) | 250 k (1.0 / request) | 0.09 (11 %) | 0 |
| audit queue drain poll + chain append (Webkit) | 89 k | 0.08 (10 %) | 41.6 (the largest WAL source now) |
| machine credential lookup | 256 k | 0.06 (7 %) | 0 |
| CronHub ledger (start/result/renew/check) | 130 k | 0.04 (5 %) | 26.6 |
| runner/binding FOR UPDATE + heartbeat updates | 344 k | 0.03 (4 %) | 20.4 |
| machine proof insert (own commit), permission check, BEGIN/COMMIT, other | | 0.10 | 11.3 |

- The CronHub-owned part (claim, ledger, runner updates) is about 21 % of statement time, 8 % of the DB CPU. The Webkit machine-auth path (machine_require, credential, proof, scope, permission, audit) is about 70 % of statement time.
- **About 62 % of DB CPU is outside statement time**: backend processes sampled in state `idle` carry 1.63 of the 1.95 backend cores (rerun3: 1.87 of 2.21), `COMMIT` 0.03. By inference (the same as rerun3, not measured) this is per-round-trip and per-transaction overhead of about 13 statements and 5 commits per request.
  That is why a 30 % cut in commits bought a 13 % cut in CPU, and why the next gain has to come from fewer round trips per request (one transaction for `machine_require` + proof + credential/scope/permission + the plugin's own statement), not from cheaper statements.
- WAL: audit 30 %, ledger 19 %, runner updates 15 %, `machine_require` 10 %.

## 5. 1000 hosts / poll 5 s

**D5, D6 and R3 still fail, in both runs.** The 503 `plugin_unavailable` are all `reason=concurrency` (cap 64 reached on both replicas: in-flight 61-64), in run1000b 99.9 % of them in the burst class (the minute of a synchronized tick and the next), in run1000 about 70 %:

| | run1000 | run1000b |
|---|---|---|
| D5 (normal + burst) | 482 | 7 261 (normal 9) |
| UI 503 (D6) | 6 | 39 |
| plugin `concurrency` rejections, whole run | 2 777 | 10 829 |
| claim p95 normal / burst / recovery (ms) | 35 / 47 / 160 | 25 / 299 / 126 |
| D1 p95 (limit 60 s) | 55.5 s | 56.3 s |
| executed attempts (succeeded + failed + unknown) | 3 174 | 6 448 |

Rerun3, same profile and jitter on: D5 1 510 and 3 061, D6 12 and 20 UI, R3 256 % and 245 %. **No D5 improvement at 1000 hosts (n=2, 3-15x run-to-run spread)**: 7 261 is worse than any rerun3 run, 482 is better, and the spread follows how many minutes the dispatch ran on time (section 7), not the per-request cost.
Why run1000b is worse than rerun3 is not established. An untested alternative to the per-request cost is the load itself: all 503s fall in the burst minutes, and the loadgen starts its synchronized activity at :00. The runner jitter and Retry-After from rerun3 stay on and do not prevent it (the burst is the offer, not the poll phase; rerun3 section 3).

L3-normal (start/renew/check p95 313-318 ms) and L4-normal in run1000 (307 ms) fail by 4-6 %: 900 and 2 200 samples respectively, rerun3 had the same marginal fails (303-327 ms).

R3 in cgroup terms is 1.97 and 2.10 cores; the gate is the docker-stats mean (206 %, 226 %).

## 6. 300 hosts (pilot profile), 100 hosts, HA 300

**300 / 5 s (`run300`, 100-host gates): 41 passed, 2 failed (D2, R3), 3 not measured.** D5 0 (rerun3: 45), D6 0, no concurrency rejections at all (in-flight peak 10 of 64), latency <= 79 ms at the p95 in every class (rerun3 burst claim p95 660 ms), D1 18.6 s.
Failures: **R3 73 % vs the 100-host 60 %** (0.72 cores for 84 req/s = 8.6 ms/request; rerun3 89 %), and **D2 52.25 %** which is the dispatch delay of section 7 (720 of 1 470 attempts `missed`, the 62 s tick-to-created p95), not a load effect: at 100 hosts the same code has D2 100 %.

**100 / 5 s (`run100`): 43 passed, 0 failed, 3 not measured.** D1 passes, 19.9 s p95 (20.3 s max) (rerun3 31.7 s). The core.jobs dump (`core-jobs.csv`, `replica-startedat.log`, `jobs_lag.md`) shows why:
`cronhub.dispatch` is created at the minute **+0.255 s** (min 0.254, max 0.285), started **0.012 s** later (p95 0.019 s), runs 0.28 s (p50, p95 0.37 s), so the executions exist 0.4-1.0 s after the tick (`tick to execution created` p95 0.6 s; rerun3 10.0-10.3 s constant). Tick-to-execution-created is therefore
about 0.25 s plus the dispatch run time, as expected; the D1 time left is the claim drain (poll 5 s plus one request each, claim delay p95 13.9 s). Replica `StartedAt` (UTC): webkit 21:21:40.84 and webkit2 21:21:44.59 at start, webkit2 21:31:01.07 and webkit 21:36:01.05 after the chaos restarts.
R3 39 % (limit 60 %), D5/D6 0, latency <= 66 ms.

**HA 300 / 5 s (`ha300`, replica kill and restart): 36 passed, 2 failed (D2, R3), 10 not measured.** H1-H4 pass: survivor x1.85 on the first kill and 0 -> 76.8 req/s on the second, 0 duplicates, single owner of dispatch and incidents (core job runs 17 / 17, 0 duplicates), 0 renewal 4xx, C1-C6 hold, 0 absent ticks.
**The rerun3 66 s dispatch delay after a replica kill is gone**: the dispatch of the two kill minutes (21:50, 21:54) ran 0.34-1.2 s after the tick (`exec-lag-by-minute.csv`), tick-to-created p50 0.4 s, and no `cronhub.dispatch` started late because of a kill (rerun3: 66.5 s p95 and 366 missed attempts).
The remaining D2 miss (96.04 %, 56 of 1 415 attempts) is one minute (21:58, 60 attempts `missed`): the dispatch job created at 21:58:00.253 was started at 21:59:00.275 (section 7), with no replica event in that minute. R3 79 % vs 60 % (rerun3 90 %). D1 21.5 s (rerun3 31.7 s). Burst-class latency is NOT MEASURED because both 5-minute ticks fall inside the chaos windows and are classed recovery.

## 7. New finding: the core job queue starts a minute's job one tick late

`core-jobs.csv` (`results/2026-12-25-rerun4-{run100,ha300,run1000b}/`, `jobs_lag.md`): both jobs are always **created on time** (minute + 0.254-0.285 s), and then a share of them is **started exactly one scheduler tick late** (60.0 s, a few 60.5 s, one 120 s):

| Run | `cronhub.incidents` started > 1 s late | `cronhub.dispatch` started > 1 s late |
|---|---|---|
| run100 (21 minutes) | 7 of 21 (60 s x6, 120 s x1) | 0 of 21 (1 retry at a restart) |
| ha300 (17) | 3 of 17 | 1 of 17 (60 s) |
| run1000b (21) | 6 of 20 | 2 of 21 (60 s; **181 s**) |

In every late case the job starts at the next minute's tick (for example created 21:47:00.253, started 21:48:00.266); `cronhub.archive_reconcile` (every 5 minutes) was also late twice (60.5 s in ha300 and in run1000b). Some `redis_published_at` values are about 55 s before the start, see below.

**Root cause (verified by reading Webkit 3433d0d; high confidence in the mechanism, medium-high that PR #171's confirm race is the main trigger; not reproduced with a test here).** This is Webkit core, nothing in CronHub is involved:
- `ProcessRedisOnce` (`jobs.go:619-629`) acknowledges the stream entry even when `ProcessJob` returned worked=false.
- `ClaimDueJob` uses `FOR UPDATE SKIP LOCKED` even for a named job (`queries/jobs.sql:40-49`), so a row that is locked at that instant is skipped. A job can also be skipped by the worker cap (`job_workers` 2 per replica on the standard tier, `isolate.go:536-551`).
- The PR #171 trigger: `ConfirmJobRedisDispatch` runs after the publish (`jobs.go:545-548`) and holds the row lock while the worker's `SKIP LOCKED` claim runs. The worker gets nothing, acks, and the job waits out `redis_redispatch_after` (1 minute) before it is published again. That gives the +60.0 s starts, and +60.5 s through the 500 ms `idleWait` poll.
- The 120 s and 181 s chains are likely the cap skip again (3 CronHub jobs against a cap of 2); that path is older than #171.
- The `redis_published_at` values about 55 s before the start come from `claimRedisDispatch` back-dating the claim stamp (`jobs.go:561`) when the confirm is a no-op.
- The 181 s dispatch (run1000b, created 22:19:00.255, started 22:22:01.274) started in the same second the restarted `webkit2` came up (22:22:01.28).
- Rerun3 had D2 99.98 / 99.46 % at 1000 hosts with Webkit e13b58b, so this is a regression since then, most likely from #171.

The effect on CronHub: when `cronhub.dispatch` of minute M starts late, the next dispatch run records M as a catch-up tick and **every attempt of that minute is recorded `missed`** (correct and visible, C1-C6 hold, no tick is lost, but the minute's scheduled tasks do not run). Proportion of such minutes: 1 of 17 to 2 of 21 in the dump runs (D2 96-98 %);
**run300 (D2 52 %) and run1000 (58 %) had no dump but tick-to-created p95 of 62 s and 122 s, which means about half their minutes were late**, so the rate varies from 5 % to 50 % between identical runs. A late `cronhub.incidents` costs only a one-minute delay of incident detection (I1 passes).

## 8. Incident pass (I1-I4, `results/2026-12-25-rerun4-incidents/incident-bench.txt`; host load1 mean 1.7)

1 000 runners, 109 jobs, 503 800 attempts seeded (503 455 in the last 24 h).

| Row | Threshold | Measured | Verdict |
|---|---|---|---|
| I1 pass p95 <= 5 s, max <= 15 s | per-minute pass | warm passes (n=10) p50 0.01 s, p95 0.02 s, max 0.02 s; cold pass 20 ms; the real `cronhub.incidents` job over 6 min (n=6) p95 2.42 s, max 2.60 s | **PASS** |
| I2 no overlap | - | H3 in every run: 0 minutes with two runs of a job. Skipped-pass counts NOT MEASURED | H3 PASS; I2 NOT MEASURED |
| **I3** (per-minute pass only, owner decision 2026-12-24) | no seq scan over `execution_attempts`, <= 1 s | EXPLAIN execution **6.0 ms**, planning 9.9 ms, **0 sequential scans** of `execution_attempts` (the old CH12 full derivation, for comparison: p50 2.05 s) | **PASS** |
| I3, informational: hourly state reconciliation | not gated | n=10 p50 **1.10 s**, p95 1.51 s, max 1.51 s; EXPLAIN execution 1 128 ms with a seq scan over `execution_attempts` (503 455 rows, 91 % of the table, the planner is right); first build 1.47 s (rerun3: 0.96 s p50, 1.04 s p95, 1.06 s EXPLAIN) | informational (about 15 % slower than rerun3 at 0.2 % more attempts, a run-to-run difference this size is plausible; far below the 15 s I1 maximum, runs once an hour) |
| I4 dispatch p95 <= 10 s | real job | p95 0.15 s, max 0.15 s (n=6) | **PASS** |

## 9. Release blockers

| Blocker | At 1000 / 5 s | At the 300 / 5 s pilot profile (cap 300 hosts) |
|---|---|---|
| D5 (HTTP 5xx = 0) | **OPEN**: 482 and 7 261 (all `concurrency`, burst minutes) | **CLEARED**: 0 (rerun3: 45); HA 0 |
| D6 (no UI request fails for lack of a slot) | **OPEN**: 6 and 39 UI 503 | **CLEARED**: 0 |
| R3 (DB CPU) | **OPEN**: 206 % and 226 % (limit 200 %); rerun3 245-256 % | **OPEN** by the 100-host gate: 73 % (run300) and 79 % (ha300) vs 60 %; rerun3 89-90 %. Absolute: 0.72-0.77 cores for 84-87 req/s |
| D1 (drain, p95) | **CLEARED**: 55.5 and 56.3 s of 60 s (max 55.7 and 57.6 s) | **CLEARED**: 18.6-21.5 s of 30 s; 100 hosts 19.9 s (rerun3 31.7 s) |
| D2 (>= 99.5 % in own minute) | **OPEN, new**: 58.4 % and 98.3 % | **OPEN, new**: 52.3 % (run300) and 96.0 % (ha300); 100 hosts 100 % |
| D2 in HA, 66 s delay after a kill | - | **CLEARED** (the kill minutes dispatched at +0.3-1.2 s); the D2 miss left is the section 7 delay |
| I3 per-minute pass; I1; I4 | **CLEARED** | - |
| Latency L3/L4 normal at 1000 | marginal: 313-318 ms and 307 ms vs 300 | PASS (<= 79 ms) |
| Correctness C1-C6, H1-H4, R1, R2 RSS, R4, R5 | **CLEARED** | **CLEARED** |
| Not measured | R2 growth, rollback drill, 30-minute windows, poll 2 s, burst class in HA | same |

**Statement for the owner.**
- **1000 hosts at poll 5 s: not releasable on this evidence.** D5, D6 and R3 remain open, and D2 is open because of the Webkit job-queue delay. The remaining gap in R3 is a further 6-12 % of cost per request (about 0.5 ms), that in D5/D6 is the 64-slot concurrency queue saturated by a synchronized, now minute-aligned, burst.
- **300 hosts at poll 5 s (pilot cap): D5, D6, D1 and the HA delay clear. Two items stay open:** D2, which is the Webkit job publish delay and not a CronHub defect (it makes 1 in 17 to 1 in 2 minutes' scheduled tasks `missed`), and R3 at 73-79 % against the 60 % that the owner chose to keep.
  Whether 73-79 % is acceptable at 300 hosts is the owner's call: it is 0.72-0.77 cores with no latency or error symptoms, but it is over the approved number.

## 10. Where the remaining cost is, and next steps (not done here)

1. **Webkit core, the job queue (blocks D2 at every size above 100 hosts); the fix has been sent to Webkit:** (a) a named-job claim without `SKIP LOCKED` (`FOR UPDATE`, with the EvalPlanQual recheck); (b) clear `redis_published_at` on a non-claimed entry before the ack, then wake the dispatcher; plus regression tests for both. Verify with `core-jobs.csv`-style dumps at 100 hosts (7 of 21 late incidents jobs are a quick reproduction). Plugin-side mitigation, an owner decision: `limits.job_workers: 3` in `plugin.yaml`; it only removes the cap-triggered drops (the 120/181 s chains), not the confirm race.
2. **Webkit core, the machine request path (R3, D5, D6 at 1000):** 5 commits and 13 statements per request, 62 % of DB CPU outside statement time. Fold the credential lookup, `machine_require`, the proof insert, the scope lookup and the permission check into one round trip and one transaction (the next lever after PR #176); the audit append is now the largest WAL source (30 %).
3. **Plugin, optional:** the CronHub claim query (12 % of statement time) and the heartbeat `UPDATE cronhub.runners SET last_seen_at` (0.52 ms mean, about 49 k calls per window, 4 %) are the only CronHub-side costs of size; neither is a lever for R3 on its own.
4. Burst shape (untested idea): a per-job start offset inside the minute (the loadgen already spreads the poll phase, the server does not spread the offer) would lower the peak in-flight; needs a decision on tick semantics.
5. Re-run 300 hosts after item 1 to confirm D2; decide whether R3 at 300 hosts stays on the 100-host 60 %.

## 11. Files

`results/2026-12-25-rerun4-{run1000,run1000b,run300,run100,ha300,incidents}/`: `summary.md|json`, `command.txt`, `host-before.txt`, `hostload.log`, `load.log`, `resources.csv`, `analysis.txt`, `groups.md`, `plugin-metrics.jsonl`, `samples.jsonl.gz`, `settings.txt`, `gucs-applied.txt`;
`run100`, `ha300`, `run1000b` also `core-jobs.csv` (core.jobs rows of `cronhub.*`: created_at, run_at, redis_published_at, started_at, finished_at, worker_id, attempt), `job-schedules.csv`, `replica-startedat.log`; `ha300` and `run1000b` also `exec-lag-by-minute.csv`; `incidents/` has `incident-bench.txt`.
`results/2026-12-25-rerun4-tools/`: the scripts above plus `compare.md`, `hoststat.txt`, `jobs_lag.md`. Compose logs of failed-threshold runs removed; no secrets in any file.
