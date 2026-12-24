# CronHub CH14 re-run 3 at the approved profile (poll 5 s) against Webkit e13b58b (2026-12-24/25)

Compares with [report-2026-12-24-rerun2.md](report-2026-12-24-rerun2.md). Thresholds: [thresholds.md](thresholds.md), owner-approved, **not changed**; 300-host runs use the 100-host gates as
before (owner: no new 300-host thresholds). No product code, `go.mod`/`go.sum`, compose file, loadgen or threshold was changed; additions are results, tools and this report.
Result directories are `results/2026-12-25-rerun3-*` (every run happened on 2026-12-24, in both local time and UTC; the 2026-12-25 tag is a naming artifact).

## 1. Verdict

**Not all release blockers are cleared at the approved profile.** At 1000 hosts / poll 5 s, **D5, D6 and R3 still fail in all five runs** (jitter on x2, jitter off x2, and a diagnostic with `limits.concurrency` 128).
The runner burst smoothing (jitter + Retry-After) did **not** reduce them in any measurable way, and raising `limits.concurrency` to 128 made D5/D6/latency worse. The remaining cost is the
Webkit per-request path (about 7.4 database commits and 8 ms of database CPU per machine request), not the concurrency cap.

| Gate | 1000 / 5 s, jitter on (run1000, run1000b) | 1000 / 5 s, jitter off (run1000nj, run1000nj-b) | 300 / 5 s | 100 / 5 s | HA 300 / 5 s |
|---|---|---|---|---|---|
| C1-C6 | PASS, PASS | PASS, PASS | PASS | PASS | PASS (1560 == 1560, 0 duplicates, 0 absent ticks) |
| L1-L4 normal / burst / recovery | PASS except L3-normal 303 ms FAIL (run1000); L3-normal 327 and L4-normal 317 ms FAIL (run1000b); burst <= 659 ms | PASS, PASS (normal <= 279 ms, burst <= 670 ms) | PASS (burst claim p95 660 ms, L3-burst 983 ms of 1000) | PASS (<= 48 ms) | burst and recovery PASS; **normal NOT MEASURED** (no normal-class samples in the 12-minute window) |
| UI U1-U3 | PASS | PASS | PASS | PASS | burst and recovery PASS; **normal NOT MEASURED** (no normal-class samples in the 12-minute window) |
| D1 drain | PASS 58.7 s, 59.7 s (limit 60) | PASS 54.7 s, 56.2 s | PASS 26.2 s | **FAIL 31.7 s** (limit 30) | **FAIL 31.7 s** |
| D2 in-minute claim | PASS 99.98 %, **FAIL 99.46 %** | PASS 99.69 %, 99.86 % | PASS 100 % | PASS 100 % | **FAIL 77.7 %** |
| D3, D4 | PASS (150 s; 0 timeouts) | PASS | PASS | PASS | PASS |
| **D5** 5xx + transport in normal+burst (0) | **FAIL 1 510, 3 061** (503 `plugin_unavailable`; 0 x 500, 0 x 429) | **FAIL 1 168, 1 802** | **FAIL 45** (all burst) | PASS 0 | PASS 0 |
| **D6** 401/403 (0), UI failures (0) | **FAIL** 0 / 12 and 0 / 20 UI | **FAIL** 0 / 9 and 0 / 19 UI | PASS 0 / 0 | PASS | PASS |
| D7 | PASS (409 `invalid_state_transition`, the designed late result) | PASS | PASS | PASS | PASS |
| R1 Webkit CPU (150 % mean / 300 % p95 at 1000) | PASS (mean 99-104 %, p95 <= 162 %) | PASS (85-110 %) | PASS (34-38 %) | PASS (15-16 %) | PASS |
| R2 RSS | PASS <= 105 MiB; growth NOT MEASURED (< 10 min after last restart) | same | n.m. growth | n.m. growth | n.m. |
| **R3** DB CPU mean (docker stats; 200 % at 1000, 60 % at 100) | **FAIL 256 %, 245 %** | **FAIL 248 %, 239 %** | **FAIL 89 %** vs the 100-host 60 % (cgroup 0.84 cores) | PASS 37 % | **FAIL 90 %** |
| R3 connections / R4 / R5 | PASS (<= 36 of 200; no panic/deadlock; slowest mean <= 1.9 ms) | PASS | PASS | PASS (R5 5.8 ms) | PASS |
| H1-H4 | - | - | - | - | PASS: survivor x2.03 and 0 -> 81.7 req/s, single owner, 0 renewal 4xx |
| Totals | 41 / 4 failed, 39 / 6 failed | 42 / 3 failed, 42 / 3 failed | 41 / 2 failed | 42 / 1 failed | 33 / 3 failed, 9 n.m. |

Against rerun2 (same Webkit e13b58b, plugin 09183e3, 1000 / 5 s, one run): D5 648, D6 4 UI, R3 203 %, claim p95 24 / 122 / 110 ms, D1 30.5 s. Rerun3 is **worse on every one of those**, in all four jitter-on/off runs
(D5 1.2-3.1 k, R3 239-256 %, burst claim p95 259-393 ms, D1 55-60 s). Section 6 says how much of that is the shared host and how much is not.

## 2. Identity, commands, host (honest record)

| Item | Value |
|---|---|
| Plugin | CronHub 0.5.0, worktree `/home/sysadmin/plugins/cronhub-rerun3`, branch `docs/cronhub-ch14-rerun3` at `origin/master` fe84b4f (summary: plugin `fe84b4fb6b8b`): Webkit pin e13b58b, runner jitter + Retry-After, loadgen ch14-2, cheaper hourly incident reconciliation, R3/R4 |
| Webkit | e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b, built from source (`WEBKIT_REF` + `WEBKIT_REPO_URL=/home/sysadmin/webkit`) |
| Lab | 16 vCPU / 31 GB host, replicas 3 CPU / 2 GB, PostgreSQL 16 `CRONHUB_LOAD_DB_CPUS=12` / 6 GB, project prefix `cronhub-ch14r3-`, ports 59632/59643/59644/59625, private image cache |
| Measuring | `pg_stat_statements.track=all`, `track_planning=on`, 5 s sampler (`results/2026-12-24-dbprof-tools/sampler.py`), cgroup CPU of the DB container; statement totals divided by the window actually covered (893-896 s; 586 s for run300 and 714 s for ha300, which are shorter windows after the loadgen's reset). New: `results/2026-12-25-rerun3-tools/metrics.py` scrapes Webkit's ops port (`/metrics`, 9090) from the host every 5 s for `webkit_plugin_rejected_total{reason}` and `webkit_plugin_inflight`; `rejects.py` totals them across restarts |

Common prefix: `export PATH=/usr/local/go/bin:$PATH GOWORK=off WEBKIT_REF=e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b WEBKIT_REPO_URL=/home/sysadmin/webkit CRONHUB_LOAD_PROJECT=cronhub-ch14r3 CRONHUB_LOAD_DB_CPUS=12`. Each run is
`results/2026-12-25-rerun3-tools/run.sh <label> <args>` (sampler + metrics scraper + `scripts/load.sh`; `command.txt` in each directory); orchestration in `chain.sh`/`chain2.sh`:

```
scripts/load.sh run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit" --label run1000      # jitter on (default)   -> also run1000b (repeat)
CRONHUB_LOAD_LOADGEN_ARGS="-runner-jitter=false" scripts/load.sh <same args> --label run1000nj                                              # jitter off           -> also run1000nj-b (repeat)
scripts/load.sh run --hosts 300  --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"                       --label run300
scripts/load.sh run --hosts 100  --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"                      --label run100
scripts/load.sh incidents                                                                                                                  --label incidents   # 1000 runners, 502 900 attempts
scripts/load.sh run --hosts 300  --poll 5s --duration 12m --warmup 3m --chaos "2m:kill:webkit2,3m30s:start:webkit2,6m:kill:webkit,7m30s:start:webkit" --label ha300
LOAD_REPO=<scratch copy with plugin.yaml limits.concurrency: 128> scripts/load.sh <1000 / 5 s args> --label run1000-conc128                   # diagnostic only
```
Same 15-minute windows as rerun2 (not the 30 of thresholds.md). Not run: rollback drill, 30-minute windows, poll 2 s.

**The host was not quiet and not under my control.** A QEMU/TCG VM lab of another agent (`cronhub-vm-*`, one qemu process at 1.4-4 cores) ran during every run, and another agent's Webkit test stack and Go container were active at times.
`hostload.log` of each run: load1 mean 6.4-12.3 (run300 mean 6.4, max 9.1; ha300 mean 7.6, max 10.8; the 1000-host runs 8.8-12.3, max 11-26), system CPU idle mean 54-59 % (min 1-32 %) measured in only three runs (run1000b, run1000nj-b, run1000-conc128); rerun2 was at load below 10 with no VM. I did not wait for a quiet host because the VM lab never went idle, and I recorded the load instead.
The first two runs' load log only watched the VM container by a name that had changed (`ubuntu2004` -> `rocky8`), so their `vm=` column is empty or partial; the system-wide `vmstat`/load columns exist from run1000b on, and `host-before.txt` lists the containers.
Orchestration incident: I edited `run.sh` while the `ha300` run was executing; bash re-read the shifted script after `load.sh` had finished, so the chain log shows `rc=127` for ha300 although the run completed
(`summary.md` is complete; only the 25 s host-load logger of that run kept the old format). A coordinator-reported API login interruption left `run1000b` running; it finished on its own and is included.

## 3. Jitter A/B at 1000 hosts / poll 5 s (two runs each)

| Metric | jitter on (run1000 / run1000b) | jitter off (run1000nj / run1000nj-b) | Reading |
|---|---|---|---|
| D5 503 in normal + burst (the gate counts 1 510 / 3 061 / 1 168 / 1 802; 503 split normal + burst shown) | 1 524 (195 + 1 329) / 3 081 (341 + 2 740) | 1 177 (13 + 1 164) / 1 821 (144 + 1 677) | no benefit; the spread between repeats (2x) is larger than any difference |
| D6 UI 503 | 12 / 20 | 9 / 19 | same |
| Plugin `concurrency` rejections, whole run (metrics, both replicas) | 6 368 / 10 481 | 5 671 / 7 018 | all `reason=concurrency`; **no `rate_limit`** series ever appeared |
| Claim p95 normal / burst / recovery (ms) | 62 / 293 / 275 ; 126 / 259 / 273 | 61 / 329 / 272 ; 51 / 393 / 260 | indistinguishable |
| Requests/s in the window (6 machine ops) | 289 / 287 | 279 / 279 | jitter +3 % (the theoretical +11 % is absorbed because rejected polls back off) |
| DB cgroup cores / per request | 2.44 / 8.4 ms ; 2.32 / 8.1 ms | 2.28 / 8.2 ms ; 2.29 / 8.2 ms | same |
| R3 mean (docker) | 256 % / 245 % | 248 % / 239 % | jitter slightly higher (+3 %), inside noise |
| D1 p95 | 58.7 / 59.7 s | 54.7 / 56.2 s | jitter +3-5 s, close to the 60 s limit; the shortened poll does not speed drain |
| Peak in-flight (5 s scrapes) | 64 and 64 | 64 and 64 | cap reached in both |

Why jitter cannot help here: the burst is not the poll phase. At a synchronized tick every one of the 1 000 hosts receives an offer in the same minute and then sends start, heartbeats, checks and result
reports as a group; Retry-After only delays the polls that were rejected. 87-99 % of the D5 503s fall in the burst class (the ticks), and they hit every operation (claim, result, heartbeat, start, check).

## 4. `limits.concurrency` and where the cost is

Webkit documents the ceiling as `limits.concurrency` (standard tier 64, host ceiling 256) and `plugin_unavailable` as host-side (`reason` concurrency | rate_limit). The metrics confirm the source: **every rejection is `reason=concurrency`**,
none is `rate_limit`, and the in-flight gauge reaches the cap (64) on both replicas.

**Diagnostic run `run1000-conc128`** (plugin.yaml `limits.concurrency: 128` in a scratchpad copy of the repo; worktree untouched; `plugin-yaml.diff`, `NOTE.txt` in the result directory; same build otherwise): in-flight reached 128 on both
replicas, and the result was **not better (and nominally worse)**: D5 7 121 (burst 6 954), D6 51 UI failures, 11 416 concurrency rejections, claim p95 burst 831 ms (293-393 at 64), L3/L4 burst 1 299 / 1 003 ms (**FAIL**, limit 1 000), L3/L4 normal 554 ms (FAIL),
R3 231 % (FAIL, DB cores 2.23). Host load was higher in that run (mean 12.3; qemu about 1.6 cores), which inflates it, so "not better" is solid (64 and 128 both fail, and D5/D6 do not improve) but "worse" is confounded: this run had the highest host load of the five. The mechanism (a larger cap only lets more requests queue inside the plugin) is an inference: a larger cap only lets more requests queue inside the plugin
(the standard tier also gives the plugin a **DB pool of 4 per replica**), so latency of the accepted ones grows and the overload moves, it does not disappear. **No `limits.concurrency` value up to the 256 ceiling is expected to clear D5/D6**:
64 and 128 both fail, 128 is worse, and 256 was not run. The concurrency cap is a symptom (a queue in front of a saturated per-request path), not the bottleneck.

**What dominates the cost** (per-run `groups.md`, `analysis.txt`; the five 1000-host runs agree within 10 %):

| Item | value |
|---|---|
| DB CPU (cgroup) | 2.23-2.44 cores for 279-289 req/s = **7.9-8.4 ms per request** (rerun2: 1.98 cores, 282 req/s, 7.0 ms) |
| Commits | **7.4 per HTTP request** (2 100 commits/s), 1.05 fsync per request, 936 B WAL per request |
| Statement time | only 0.89-0.98 core-equivalents of the 2.3 cores (about 40 %); the rest (about 60 %) is attributed to protocol, bind, commit and fsync overhead of the many small transactions **by inference, not measurement** (it is the CPU not seen in `pg_stat_statements`) |
| `core_api.machine_require` (Webkit) | 33-35 % of statement time: 242-252 k calls, 1.07-1.20 ms mean, 0.29-0.34 cores, 111-116 MB WAL |
| Scope provider lookup (`groups_public` UNION `cronhub.runners`) | 17-18 %, 2.0 calls per request, 0.15-0.17 cores |
| Audit queue drain + `audit_append` chain (+ its 1.8 ms planning-heavy `audit_events` lookup) | 11-12 %, 0.10 cores |
| CronHub claim query | 10-12 %, 0.09-0.11 cores (0.53 ms mean execution, 0.02 ms planning) |
| CronHub ledger / runner locks | 8 %, about 0.08 cores |

So the part CronHub owns (claim, ledger, runner updates) is about 20 % of statement time. **The remaining cost is the Webkit machine-auth path** (`machine_require`, the duplicated scope lookup, the proof insert and the audit chain, each in its own transaction), and
it is what sets both R3 and the per-replica service rate behind the 64-slot queue. `limits.concurrency` would not remove it. A Webkit-side change (fewer transactions per machine request, merge the scope lookup into `machine_require`) is where a gain would come from; that is a Webkit core PR, not done here.

## 5. Other rows

**300 hosts / 5 s (`run300`, 100-host gates):** 41 passed, 2 failed (D5, R3), 3 not measured. D1 now passes (26.2 s, rerun2 at poll 10 s: 43 s FAIL). D5: 45 x 503 `plugin_unavailable`, all in burst
(concurrency rejections 45; scrape peak 31 of 64, the cap is reached for sub-5-second peaks); recovery class also has 235 transport failures during the planned restarts. R3 89 % docker mean / 0.84 cores for 87.9 req/s (9.6 ms per request), over the 60 % the loadgen applies
(rerun2 at poll 10: 63 %, 51.6 req/s). Burst latency is high: claim p95 660 ms, L3 burst 983 ms of 1000 (rerun2: 34 ms), still PASS.

**100 hosts / 5 s (`run100`):** 42 passed, 1 failed, 3 not measured. R3 37 % PASS (0.36 cores, 29.5 req/s = 12.2 ms), D5/D6 0, latency <= 48 ms. **D1 FAIL 31.7 s p95 (limit 30 s; rerun2 23.8 s).** The drain is claim delay 21.4 s plus
**tick to execution created p95 10.2 s with p50 = p95 = max = 10.0-10.3 s**; rerun2 had 2.4-2.7 s with the same Webkit. A constant offset like that is a phase of the core job queue (stack start time) rather than load; the value
differs between runs (3.9-14 s: run300 p95 3.9 s, run1000 p50 4 s / p95 14 s).
Root cause found in review (not by me, by reading Webkit): the core `TickSchedules` runs on a 15 s ticker anchored to process start, not to the minute, so `cronhub.dispatch` for minute M is queued at the first tick of either replica
after M:00. D1 minus tick-to-created is 21.2 s in rerun2 and 21.5 s in rerun3, so the claim drain itself did not change; the 7.6 s difference is the scheduler phase. The dispatch code and the job schedule are unchanged between 09183e3 and fe84b4f, and the
job run times are unchanged. **This is not a plugin regression**; it costs D1 up to 15 s depending on the stack start phase.

**HA 300 hosts / 5 s (`ha300`, replica kill + restart):** H1-H4 PASS (C1-C6 hold, 0 duplicates, survivor takes over x2.03 and from 0 to 81.7 req/s; single owner of dispatch/incidents; 0 renewal 4xx). D5/D6 0 outside recovery. D1 FAIL 31.7 s; R3 FAIL 90 % vs 60 %.
**D2 FAIL 77.7 %: 366 attempts recorded `missed` (rerun2: 10)**, because tick to execution created p95 was **66.5 s** in this run (rerun2 10.2 s), i.e. ticks were created after their own minute. C5 holds (no absent ticks, `missed` is a recorded outcome),
but D2 is a threshold. Rerun2's HA300 also failed D1 (49.6 s). Hypothesis for the 66.5 s tick-to-created and the 366 missed attempts, **medium confidence, not verified**: a replica killed at :00 had already claimed that minute's dispatch for Redis publishing, and core re-dispatches only after
`redisDispatchRecovery` = 1 min, so those ticks were created after their own minute. `core.jobs` rows were not captured, so this is unconfirmed. It is one run; I would want a repeat with the dump before calling it a regression.

## 6. How much is the host, how much is not

Per-request database cost was 7.9-8.4 ms here against 7.0 ms in rerun2 (+13-20 %), with statement means up the same amount (`machine_require` 1.20 ms against 0.98 ms), and system idle CPU averaged 54-59 %. So part of the regression is the shared host.
Even at rerun2's cost, 7.0 ms x 285 req/s = 2.0 cores = **200 %**: R3 sits on the gate with zero margin, and D5/D6 failed in rerun2 as well (648 x 503) with a quieter host. Repeat variance is large (D5 1 524 vs 3 081 with identical config; D2 99.98 % vs 99.46 %), so a single run
decides nothing; the claim here rests on five 1000-host runs that all fail the same three rows. What this data does **not** show is a gain from the burst smoothing (fe84b4f) or from raising the cap.
The only 1000-host profile that passed everything measured in rerun2 is poll 15 s (155 req/s, DB 136 %); at poll 5 s the offered load is 1.8x that and the per-request path above is saturated by the synchronized tick. Where between 5 s and 15 s the gates pass was not measured here.

## 7. Incident pass (I1-I4, `results/2026-12-25-rerun3-incidents/incident-bench.txt`; host load 2-9 during it)

1 000 runners, 109 jobs, 502 900 attempts seeded (502 553 in the last 24 h).

| Row | Threshold | Measured | Verdict |
|---|---|---|---|
| I1 pass p95 <= 5 s, max <= 15 s | per-minute pass | warm passes (n=10) p50 0.01 s, p95 0.02 s, max 0.02 s; cold pass 17 ms; the real `cronhub.incidents` job over 6 min (n=6): p95 2.35 s, max 2.46 s | **PASS** |
| I2 no overlap | - | H3 (ha300 and every run): 0 minutes with two runs | NOT MEASURED for skipped-pass counts (H3 only) |
| **I3** heaviest statement: no seq scan over `execution_attempts`, <= 1 s | **hourly state reconciliation** (the heaviest statement, once an hour) | n=10: **p50 0.96 s, p95 1.04 s, max 1.04 s**; `EXPLAIN ANALYZE` execution **1 060 ms**, planning 1.3 ms; `Seq Scan on execution_attempts` (457 682 rows of 502 900, the window matches 91 % of the table so the planner is right) | **FAIL as literally written** (1.06 s vs 1.0 s, 6 % over, and a seq scan); before the change 2.25 s (rerun2), a 2.1x improvement. First build of the state tables 1.39 s |
| I3 | the per-minute incremental statement | EXPLAIN execution **6.9 ms**, planning 9.1 ms, 0 sequential scans of `execution_attempts`; the old full derivation of CH12: p50 1.92 s | **PASS** |
| I4 dispatch p95 <= 10 s | real job | p95 0.12 s, max 0.12 s | **PASS** |

The hourly statement runs once an hour off the request path and has 15x headroom to the 15 s I1 maximum; whether I3 applies to it is for the owner (rerun2 raised the same question). It is now 0.96 s median, so a threshold reading of "the per-minute pass" passes and "heaviest statement" misses by 6 %.

## 8. Release blockers at the approved profile

| Blocker | Status |
|---|---|
| D5 (HTTP 5xx = 0 at poll 5 s) at 1000 hosts | **OPEN**: 1.2-3.1 k failures in normal+burst in 4 runs (648 in rerun2); 45 at 300 hosts; 0 at 100 hosts and in the HA run |
| D6 (UI requests failing for lack of a slot) at 1000 hosts | **OPEN**: 9-20 UI 503s (4 in rerun2); the UI shares the plugin's 64 slots |
| R3 (DB CPU <= 200 % at 1000 hosts) | **OPEN**: 239-256 % here, 203 % in rerun2; cleared at 100 hosts (37 %) |
| R3 at 300 hosts (100-host gate 60 %) | OPEN by the as-before reading: 89-90 % |
| D1 at 100 hosts | **OPEN, marginal**: 31.7 s vs 30 s, caused by a constant 10 s core job-queue phase (rerun2 23.8 s) |
| D2 in HA at 300 hosts | OPEN: 77.7 % after a 66 s scheduler delay around the kill; not diagnosed |
| I3 hourly reconciliation | 1.06 s with a seq scan, 6 % over; the owner decides whether it is in scope |
| Latency, correctness (C1-C6), H1-H4, R1, R2 RSS, R4, R5 | cleared (latency L3/L4 normal and burst are marginal at 1000 hosts, 303-327 ms against 300 in three of the four jitter runs and above 1000 ms with cap 128) |
| Not measured | R2 growth, rollback drill, 30-minute windows, poll 2 s |

## 9. Next steps (not done here)

1. Webkit core: cut the machine request to fewer transactions (`machine_require` + scope lookup + proof insert + audit), the dominant per-request cost; that moves R3, the per-replica service rate and D5/D6 together. Needs the Webkit session.
2. Decide the supported poll for 1000 hosts: 15 s passes everything measured (rerun2); 5 s does not; find the knee (for example 10 s) with a quiet host.
3. A 100-host run on a quiet host, recording each replica's `StartedAt` and a `core.jobs` dump for `cronhub.dispatch`, to confirm the 15 s ticker phase explains D1.
4. A repeat of HA300 with the same `core.jobs` dump, to confirm or refute the `redisDispatchRecovery` hypothesis for the 66.5 s delay and the 366 missed attempts.
5. A Webkit core proposal: align `TickSchedules` to the minute or shorten its tick, and shorten the Redis re-dispatch for due jobs.
6. Optionally, have the loadgen offset chaos events from :00 so a kill does not coincide with the dispatch claim.
7. Repeat the 1000 / 5 s runs on a quiet host once the VM lab is gone, to separate the +13-20 % contention from the code.

## 10. Files

`results/2026-12-25-rerun3-{run1000,run1000b,run1000nj,run1000nj-b,run1000-conc128,run300,run100,ha300,incidents}/`: `summary.md|json`, `command.txt`, `host-before.txt`, `hostload.log`, `load.log`, `resources.csv`, `analysis.txt`,
`groups.md` (window-divided statement groups), `plugin-metrics.jsonl` (Webkit `/metrics` scrapes), `samples.jsonl.gz`, `settings.txt`, `gucs-applied.txt`, `incident-bench.txt`. `run1000-conc128/` also holds `plugin-yaml.diff` and `NOTE.txt`.
`results/2026-12-25-rerun3-tools/`: `run.sh`, `chain.sh`, `chain2.sh`, `metrics.py`, `rejects.py`, `extract.py`, `groups2.py`. Compose logs removed.
