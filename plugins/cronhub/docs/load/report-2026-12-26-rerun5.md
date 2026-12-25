# CronHub CH14 re-run 5 at poll 5 s against Webkit cab6066 (2026-12-25/26)

Webkit pin `cab60665d1f3c365026df46d9708bd38b2e1e0de` (master after PR #183 per-job lease and PR #184 two-transaction machine request) and the 20 s lease on `cronhub.dispatch` / `cronhub.incidents`
(commit 36aee68 of this branch; no other product change). Baselines: [report-2026-12-25-rerun4.md](report-2026-12-25-rerun4.md) (Webkit 3433d0d) and
[report-2026-12-25-recheck-c20e969.md](report-2026-12-25-recheck-c20e969.md) (Webkit c20e969, 300/100/HA runs only). Thresholds unchanged ([thresholds.md](thresholds.md)); 300-host runs use the 100-host gates.
Results are in `results/2026-12-26-rerun5-*` (the runs happened on 2026-12-25 from 12:26 to 17:15 local time +07, which is 2026-12-25 05:26 to 10:15 UTC; the date in the names is the planned date).

## 1. Verdict

1. **The Webkit machine-request change works as designed and shows in the numbers.** Commits per request 5.1-5.3 -> **2.2** at 1000 hosts (2.0-2.9 at 100-300), statements per request 12.9-13.4 -> **9.1-9.3**, DB CPU per request 7.3 -> **6.5 ms** at 1000 hosts, `machine_require` is still called once per request.
   The scope-provider lookup and the proof insert are gone from the request path (0.01-0.1 scope lookups per request, was 1.0). WAL per request is unchanged (about 530-600 B).
2. **R3 at 1000 hosts is on the limit, not clearly under it: 200 % (run1000) and 203 % (run1000x) against 200 %** (rerun4: 206 %, 226 %; rerun3 245-256 %). The cgroup numbers are 1.91 cores at 293 req/s for both runs. R3 passes in run1000 only through rounding; call it open at 1000 hosts.
3. **D5 and D6 still fail at 1000 hosts** (588 and 2 653 5xx; 3 and 7 UI failures), all 503 `concurrency` rejections (cap 64 on each replica) in the minute of the synchronized 5-minute tick. No improvement in kind; the counts (588, 2 653) are in the range of rerun4 (482, 7 261), n = 2. **The two counts are not comparable:** run1000x's 2 653 comes from bursts rejected by one replica only, because of the loadgen's sticky failover after a chaos restart; run1000's 588 matches a burst spread over both replicas (section 5, "D5 in run1000x"). The FAIL verdict stands. The cap of 64 is the symptom, not the cause (section 5, "Cap 64").
4. **D2 is 100 % in every undisturbed run ("undisturbed" means the plugin circuit breaker did not trip; see section 7), including 1000 hosts** (run1000 5 195 of 5 195, run1000x 6 031 of 6 031; rerun4 58 % and 98 %), and in HA 300 (100.00 %, recheck 98.05 %). No `cronhub.dispatch`, `incidents` or `archive_reconcile` job started late in any run with a core.jobs dump (0 of 232 runs of the three jobs; the one run killed by ha300t is counted in section 6).
5. **The 20 s lease works: a replica killed in the middle of `cronhub.dispatch` now loses 30 s, not 5 minutes** (run `ha300t`, section 6). The killed run was taken over 30.15 s after it started (29.4 s after the kill), the minute's executions were created 30.9 s after the tick, D2 100 %, C1-C6 and H3/H4 pass.
6. **The `cronhub.dispatch` "attempt 2" retries seen in earlier runs are explained**: they are the chaos restart of a replica that hits the minute boundary. The harness restarts `webkit` at a whole minute (window start + 7 or 10 minutes) while a dispatch is running; the shutdown cancels the handler and Webkit logs `"job failed" ... "context canceled"`, then the job retries about 2 s later (section 5).
7. **A host stall of 10-20 s trips the plugin circuit breaker for 5 minutes** (two disturbed runs, section 7). This is not new in cab6066 and not caused by the plugin, but it is the largest availability finding of this series and is a Webkit question.
8. Of the 8 runs, 6 are undisturbed (run1000, run1000x, ha300, run100, run300b, and ha300t as a kill test) and 2 are disturbed by a host stall from outside the stack (run1000b, run300). "Undisturbed" has one rule: the plugin circuit breaker did not trip. It does not mean a quiet host: ha300 had load1 up to 72 from other agents and still counts as undisturbed because the breaker held; run1000b and run300 are disturbed because the breaker tripped. **At 300 hosts (pilot profile) the clean run300b passes everything but R3: 42 / 1 / 3, D2 100 % (1 342 of 1 342), D5/D6 0, R3 78 %** (rerun4 73 %, re-check 70 %); ha300 on the same code had 62 %, so R3 at 300 hosts spreads 55-78 % between runs and does not show a trend either way.

## 2. Identity, Webkit changes, commands

| Item | Value |
|---|---|
| Plugin | worktree `/home/sysadmin/plugins/cronhub-pin5`, branch `chore/cronhub-pin-webkit-cab6066`, commit 1 = 36aee68 (pin bump + lease + `TestJobLeasesArePinned`) on master 360b3b4 |
| Webkit | `cab60665d1f3c365026df46d9708bd38b2e1e0de` built from `/home/sysadmin/webkit`; `WEBKIT_REF` = the full SHA. Image `cronhub-webkit-load:cab6066...` (strict config is the new default; the harness config has no unknown key, a 3-minute smoke run passed 37/0 first) |
| Lab | 16 vCPU / 31 GB host, replicas 3 CPU / 2 GB, PostgreSQL 16 12 CPUs / 6 GB, project `cronhub-ch14r6-<label>`, random free ports 54748 / 48184 / 48582 / 48034 verified with `docker port` (`ports-verified.txt`), `pg_stat_statements.track=all`, 5 s sampler, plugin + `webkit_audit_*` metrics scraper, `core.audit_plugin_pending` count every 2 s |
| Tools | `results/2026-12-26-rerun5-tools/`: `run.sh` (driver: waits for load1 < 3 for 15 checks of 20 s, no qemu, no `cronhub-vm-*`, no foreign stack; filtered replica log capture; audit queue sampler; core.jobs dump), `chain.sh`, `chain2.sh`, `chain3.sh`, `killer.sh`, `logs.py`, `latency.py`, `compare.py` (adds statements per request), `metrics.py`, `groups2.py`, `jobs_lag.py`, `extract.py`, `hoststat.py`, `rejects.py`, `execdump.sh` |

Webkit c20e969..cab6066 (16 commits) as it touches the plugin:
- `module.JobHandler.Lease` (#183): 0 = `jobs.lease_duration` (5 m), under 5 s raised to 5 s, renewed every Lease/3. The plugin sets `Lease: 20 * time.Second` on `cronhub.dispatch` and `cronhub.incidents` (incidents p95 is about 2.4 s at 1000 runners, dispatch run time p50 1.9-2.1 s, max 2.8 s at 1000 hosts, so renewals every 6.7 s are never missed) and leaves `cronhub.archive_reconcile` on the default (it talks to the object store, runs every 5 minutes). In run1000 the dump shows `lease_until` = start + 20 s on running rows.
- Single-transaction machine request (#184, migration `202612291000`, applied by the harness migrate step): 2 transactions / 4 round trips for the auth part. Post-commit audit drain moved to a background loop, with backpressure (a machine request waits for one drain) when the estimate of pending rows exceeds 200.
- `config.strict` now defaults to true; `http.max_body_bytes`, `seed.roles` removed. The plugin and harness use none of them. No change to the router, testkit or manifest rules that the plugin uses. The generated clients (`frontend/api/schema.d.ts`, `schema.zod.ts`) regenerate byte-identical with the generator at cab6066.
- Tests on commit 1: `go vet ./...` clean; `go test -p 1 ./...` against a `cronhub-pin5-db` container (Postgres 16, `WEBKIT_TEST_ALLOW_DROP=1`, random port verified): all packages ok; `scripts/test-webkit-host.sh` with `WEBKIT_REF` = full SHA and `WEBKIT_REPO_URL` = local webkit: passed (lint, typecheck, i18n, budget, 329 frontend tests, host build and tests).

```
JOBDUMP=1 scripts/load.sh run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"   # run1000, run1000b (x: no dump)
JOBDUMP=1 scripts/load.sh run --hosts 300  --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"      # run300, run300b
JOBDUMP=1 scripts/load.sh run --hosts 300  --poll 5s --duration 12m --warmup 3m --chaos "2m:kill:webkit2,3m30s:start:webkit2,6m:kill:webkit,7m30s:start:webkit"   # ha300
KILLDISPATCH=1 JOBDUMP=1 scripts/load.sh run --hosts 300 --poll 5s --duration 10m --warmup 3m                                          # ha300t (killer.sh)
scripts/load.sh run --hosts 100 --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"                  # run100
```
Jitter on (loadgen default) in all runs. The first run (`run1000x`) was started without a working core.jobs dump (a SQL error in my dump query, `last_error` is jsonb); it is a complete valid run and is kept as the second 1000-host run, the key run `run1000` was repeated with the fixed dump.

## 3. Per-run verdict

| Run | Pass / fail / n.m. | Failed gates | Condition |
|---|---|---|---|
| **run1000** (1000 hosts, dump) | 43 / 2 / 1 | D5 588, D6 3 UI | clean (load1 1.0 before, 6.3 mean, no qemu) |
| **run1000x** (1000 hosts, no dump) | 42 / 3 / 1 | D5 2 653, D6 7 UI, R3 203 % | clean (same) |
| run1000b (1000 hosts, dump) | 39 / 6 / 1 | C5, D2 98.14 %, D4, D5 2 651, D6 (401 x 20 913 + 308 UI) | **disturbed**: foreign host stall at 06:46 UTC (load1 42, idle 0 %), breaker tripped |
| run300 (300 hosts, dump) | 36 / 4 / 6 | D2 63.4 %, D4, D5 15, D6 (401/403 x 8 828 + 399 UI) | **disturbed**: foreign stall at 07:13 UTC, breaker tripped |
| **run300b** (300 hosts, repeat, dump) | **42 / 1 / 3** | R3 78 % (limit 60 %) | clean (load1 0.67 before, 3.3 mean) |
| **ha300** (replica kill and start, dump) | 37 / 1 / 10 | R3 62 % (limit 60 %) | busy host (load1 mean 23.6, max 72 from other agents), all other gates pass incl. D2 100 % |
| **ha300t** (kill of the replica running dispatch) | 36 / 3 / 7 | D5 450, D6 279 UI, R3 78 % | the lease test; D5/D6/R3 come from my kill timing (section 6): `webkit2` was down 95 s, then restarted 25 s before the second kill |
| **run100** (100 hosts) | **43 / 0 / 3** | none | clean (load1 1.8 before, 5.2 mean) |

"Not measured" rows are the same as in earlier reports (R2 growth, burst class in HA, rollback drill, 30-minute windows, poll 2 s).

## 4. What the Webkit maintainers asked for

R3 is the docker-stats mean of the DB container (limit 200 % at 1000 hosts, 60 % at 100/300); cgroup cores from `analysis.txt`. Commits = `pg_stat_database.xact_commit` per HTTP request; statements = top-level `pg_stat_statements` calls per request (BEGIN/COMMIT included; for a round trip count this is the number of statements the pool sends, the harness has no per-request trace). Latency is the machine ops (claim, heartbeat, start, renew, check, result) merged with the n-weighted mean of the per-op percentiles (an approximation); per-op values are in `latency.txt`.

| Run | R3 docker / cores | req/s | DB ms/req | commits/req | statements/req | WAL B/req | D2 | D5 | machine p95 / p99 normal (ms) | burst | recovery | audit backpressure |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| run1000 | **200 %** / 1.91 | 293.4 | 6.5 | **2.22** | 9.2 | 533 | **100.00 %** | 588 | 21 / 35 | 151 / 337 | 130 / 307 | none (max pending 6) |
| run1000x | **203 %** / 1.91 | 293.0 | 6.5 | 2.22 | 9.1 | 546 | **100.00 %** | 2 653 | 21 / 32 | 209 / 310 | 32 / 139 | none (max 7) |
| run1000b (disturbed) | 139 % / 1.29 | 254.2 | 5.1 | 1.92 | 6.9 | 426 | 98.14 % | 2 651 | 21 / 33 | 205 / 557 (max 9.9 s) | 25 / 564 | **no 200-row trip** (max sampled 5); 23 `plugin audit entries not chained yet` warnings in the stall |
| run300 (disturbed) | 55 % / 0.54 | 75.7 | 7.1 | 1.88 | 5.8 | 384 | 63.4 % | 15 | 19 / 463 (max 7.9 s) | 6 / 8 | 17 / 26 | none (max 3); 4 not-chained warnings in the stall |
| run300b | 78 % / 0.75 | 88.3 | 8.5 | 2.40 | 9.4 | 566 | **100.00 %** | 0 | 13 / 19 | 30 / 45 | 17 / 26 | none (max 3) |
| ha300 | 62 % / 0.63 | 87.5 | 7.2 | 2.34 | 9.3 | 576 | **100.00 %** | 0 | 18 / 28 | n.m. | 23 / 38 | none (max 3) |
| ha300t | 78 % / 0.74 | 88.2 | 8.4 | 2.34 | 9.4 | 545 | 100.00 % | 450 | 14 / 21 | 22 / 47 | n.m. | none (max 3) |
| run100 | 45 % / 0.41 | 29.5 | 13.9 | 2.88 | 9.9 | 604 | **100.00 %** | 0 | 17 / 23 | 21 / 28 | 20 / 48 | none (max 1) |

**Audit-drain backpressure: the 200-row threshold never tripped in any run.** `core.audit_plugin_pending` was sampled every 2 s (390-540 samples per run): at 1000 hosts mean 0.2, p99 3-4, max 6-7; at 100-300 hosts max 1-3. (The count is a per-pod estimate in Webkit; the sampled queue is the shared table, so it bounds the estimate from above only in sum.)
The only audit messages in the server logs are 23 and 4 `plugin audit entries not chained yet ... context deadline exceeded` warnings, all inside the two host-stall windows of section 7 (the 3 s drain bound expired while the database did not answer). The audit append/drain share of DB statement time is 10 % at 1000 hosts and is still the largest WAL source (42 MB of 119 MB per 15 minutes).

## 5. Comparison with rerun4 (Webkit 3433d0d) and the c20e969 re-check

| | rerun4 run1000 / run1000b (3433d0d) | **rerun5 run1000 / run1000x (cab6066)** |
|---|---|---|
| R3 docker mean (limit 200 %) | 206 % / 226 % | **200 % / 203 %** |
| DB cores, req/s | 1.97 @ 282, 2.10 @ 288 | **1.91 @ 293, 1.91 @ 293** |
| DB ms per request | 7.0 / 7.3 | **6.5 / 6.5** |
| commits per request | 5.14 / 5.07 | **2.22 / 2.22** |
| statements per request | 12.9 (run1000b) | **9.2 / 9.1** |
| `machine_require` share of statement time | 41 % / 36 % | 46 % / 48 % (same 1.2 ms mean, now the biggest group at 0.36 core-equivalents) |
| scope lookups per request | 1.0 | **0.01** |
| D2 | 58.4 % / 98.3 % | **100 % / 100 %** |
| D5 / D6 UI | 482 / 6 and 7 261 / 39 | 588 / 3 and 2 653 / 7 |
| L3-normal p95 | 318 / 313 ms (FAIL) | **56 / 47 ms (PASS)**; burst 348 / 332 ms |
| claim p95 normal / burst / recovery | 35 / 47 / 160 and 25 / 299 / 126 | 21 / 94 / 85 and 20 / 189 / 27 |
| D1 drain p95 (limit 60 s) | 55.5 / 56.3 s | **33.1 / 30.9 s** |

| 300 / 100 hosts | rerun4 (3433d0d) | re-check (c20e969) | **rerun5 (cab6066)** |
|---|---|---|---|
| 300 hosts R3 / D2 | 73 % / 52.25 % | 70 % / 100 % | 55 % / 63.4 % (run300, disturbed); **78 % / 100.00 %** (run300b, clean) |
| HA 300 R3 / D2 | 79 % / 96.04 % | 72 % / 98.05 % | **62 % / 100.00 %** (ha300) |
| 100 hosts R3 / D2 | 39 % / 100 % | 32 % / 100 % | 45 % / 100 % (busy host; 13.9 ms per request against 10.5-12.9) |
| commits per request, 300 hosts | 5.48 | 5.34 | 1.88-2.34 |

Reading:
- **What PR #184 delivered.** The auth path now costs 2 transactions, as designed. The remaining 2.2 commits per request are the plugin's own work (claim or ledger write, last-seen update) plus the background audit drain. Cost per request fell 11 % at 1000 hosts (7.3 -> 6.5 ms), the same order as after PR #176 (-13 %), and again less than the commit count (-56 %): the statement count fell 29 %, and most remaining CPU is per statement and per round trip.
- **R3 at 1000 hosts is now within 0-2 % of the 200 % line** (from 3-13 % over). The next 2 % need about 0.13 ms per request; the largest remaining item is `machine_require` itself (1.2 ms, 0.36 core-equivalents, was 0.29 at 1.05 ms: it is slightly slower per call now because it also consumes the request ticket) and the audit append (0.08).
- **D5/D6 at 1000 hosts did not improve** because they are not driven by cost per request: the cap of 64 concurrent plugin requests per replica is reached in the 5-minute synchronized burst, and 4 408 requests (run1000) or 3 175 (run1000x) were answered 503 `concurrency`. With the faster request path the burst drains sooner (D1 31-33 s against 56 s) but still peaks over the cap.
- **D2 and late job starts.** Rerun4 (3433d0d) lost minutes to a one-tick-late job start (7 of 21 incidents jobs); the c20e969 re-check removed that at 100-300 hosts. At cab6066 and at 1000 hosts it holds too: dispatch created at minute + 0.255 s (max 0.30) and started 0.015 s later (p95 0.036-0.047 s) in run1000, run1000b, ha300, ha300t, run300, run300b (run100 and run1000x have no dump); 0 late.
- **D5 in run1000x.** The 05:40 and 05:45 bursts were rejected by one replica only, about 1 557 on `webkit` and then about 956 on `webkit2`, because of the loadgen's sticky failover after a chaos restart: a fake runner that failed over to the other endpoint never went back, so the whole fleet sat on one replica. Bursts spread over both replicas gave about 150-590, and run1000's D5 of 588 matches its 06:10 burst. So 588 against 2 653 compares a spread run with a one-sided one. The FAIL verdict stands. The failover is fixed in the loadgen (a runner returns to its home replica after 20 answered requests on the fallback); nothing was re-run.
- **Cap 64 is the symptom, not the cause.** Every runner request goes through the plugin's own `hostTx` gate (`backend/txgate.go`), which admits pool - 1 = 3 transactions per replica on the default plugin pool of 4. At 06:10:02 in run1000 there were 59 requests in flight, 3 DB connections in use and zero pool waits, so the gate, not the cap of 64, limited admission. Proposed fix: `limits.db_pool: 8`, which gives 7 slots, optionally with `limits.concurrency` 96-128. Pending an owner decision; not applied or measured.
- **Per-run `cronhub.dispatch` run time grows with hosts**: p50 0.6 s at 300, 1.9-2.1 s at 1000 (max 2.8 s), still far inside the 20 s lease; `cronhub.incidents` 0.1 s.

### Dispatch retries: what the server logs show

Earlier runs had one `cronhub.dispatch` on attempt 2 after a roughly 2 s backoff (recheck report section 1, rerun4 section 7) and `compose.log` was not kept. This time the replica logs were kept for every run (`server-logs.log.gz`, `server-logsummary.txt`).
- Every `"job failed"` line of the series (3): run1000x 05:41:00.58, run100 08:27:00.47 and run300b 10:34:00.53, both `cronhub.dispatch` attempt 1, error `context canceled` (run1000x: `timeout: context already done: context canceled`). Each is the restart of `webkit` (the second chaos step, window start + 10 min in run1000x and + 7 min in run100 and run300b; `replica-startedat.log` shows the new process 1 s after each failure), which the harness issues on a whole minute; the graceful shutdown cancels the handler's context, Webkit logs the failure and the retry runs about 2 s later on the other replica inside the same minute, so D2 was unaffected.
- No `"job panicked"`, no `"job lease lost"`, no `plugin_unavailable` string (a 503 `plugin_unavailable` is logged as an ERROR `http request` with `"status":503`, counted below), in any run.
- run1000: 0 retries in 21 dispatch runs, although its restarts were also issued on a whole minute (webkit2 at 06:14:00, webkit at 06:19:00; `replica-startedat.log`): a run is only cut when the restarted replica is the one running that minute's dispatch (about 0.3-2 s of each minute), so a retry shows up in roughly half of the chaos runs. The retries are therefore a property of the chaos timing (a restart at second :00 of the minute), not of the job queue or the plugin.
- The ha300t kill in the middle of a run produced the other kind of line (`job lease expired: its worker is gone`, section 6).

## 6. HA: lease test (ha300 and ha300t)

**ha300** (kill `webkit2` at 07:40:00 and `webkit` at 07:44:00, as in recheck/rerun4): the kills landed on the replica that did not own `cronhub.dispatch` that minute (dispatch of 07:40 ran on `webkit`, of 07:44 on `webkit2`), so the lease was not exercised. Result: D2 **100.00 %** (1 415 of 1 415; recheck 98.05 %, rerun4 96.04 %), C1-C6 pass, 0 absent ticks, H2 (survivor x1.87 on the first kill, 0 -> 77.5 req/s on the second), H3 0 duplicates, H4 0 renewal 4xx; only R3 62 % fails (host load1 mean 23.6, max 72).

**ha300t** exercises it: `killer.sh` found that worker prefix `1784ac8b` belongs to `webkit` (Webkit worker ids are random per process, not the container hostname; a first kill of `webkit2` at 10:06:01 therefore missed), then `docker kill` of `webkit` at **10:08:00.99** hit the running `cronhub.dispatch` (started 10:08:00.263, normal run time 0.65 s; `kill-log.txt`).
- Webkit on `webkit2` logged `job lease expired: its worker is gone` (attempt 1, status queued) at **10:08:30.41**, i.e. 29.4 s after the kill (30.15 s after the run started at 10:08:00.263); attempt 2 (`worker-eebf6977`) started at once and finished at **10:08:30.94**.
- The minute's executions were created up to 30.93 s after the tick (`exec-lag-by-minute.csv`, lag_max 30.93); attempts of 10:08: 59 ran, 1 `missed`. Before the lease change the same collision lost 5 minutes (recheck: attempt 2 at 01:32:20 for a 01:27 tick; the 5 m lease plus 15 s reclaim).
- 30.15 s from the run start = the 20 s lease (last renewal at start) plus the sweeper interval of up to 15 s (`jobs.go`, reclaim every 15 s). A shorter takeover needs a shorter lease or a faster sweeper; the 5 s floor of the lease would give about 20 s.
- **H6 / loss below one minute: yes (30.9 s).** D2 100.00 %, C1-C6 pass, 0 duplicates (H3), 0 renewal 4xx (H4), D3 pass.
- The failing D5 (450), D6 (279 UI) and R3 (78 %) of this run are mine: the first (missed) kill took `webkit2` down for 95 s (its restart job died with the killer script and I started it by hand at 10:07:35), so `webkit` carried the whole load alone, and the second kill came 25 s after `webkit2` restarted; the rejections are `concurrency` and dependency-unavailable 503s of that window. A clean ha300t with both kills on the owner would need the killer to kill earlier than the 0.7 s a `docker kill` takes at this load; not repeated.

## 7. Host stalls and the circuit breaker (run1000b, run300)

Both disturbed runs show the same sequence (compare `server-logs.log.gz`):
1. A host-wide stall that is not in the stack: `hostload.log` has load1 up to 42 (run1000b, 06:46 UTC, system CPU 82 %, idle 0 %, I/O wait 16-19 %) and 22.5 (run300, 07:13 UTC); `resources.csv` has a 19 s gap in the 5 s docker-stats sampler. Another agent was running a Webkit frontend build and Go tests at the time.
2. Webkit: `plugin audit entries not chained yet ... context deadline exceeded` (the 3 s drain bound), `plugin state refresh failed ... context deadline exceeded`, 503 `dependency_unavailable ... waiting for a transaction slot`, then **`plugin circuit breaker tripped` (cause `http_5xx`, duration 5 m)** and `machine_tx denied ... reason=database`.
3. For 5 minutes every runner request is refused (401 and 503), hosts are not served, scheduled attempts are `missed` (D2 63 % at 300 hosts, 98 % at 1000), and the breaker `recovered: plugin returned to service` exactly 5 m after it tripped (07:13:48 -> 07:18:48).
This follows the design (a breaker needs a cooldown) but a single 10-20 s database or host pause costs a 5-minute outage, at every size. Whether the cooldown should probe earlier or whether `http_5xx` caused by dependency timeouts should count is a Webkit question; the plugin cannot influence it. run1000b and run300 are not used for the gate verdicts of section 3 beyond their rows; the repeat of run300 is run300b (clean), run1000 and run1000x serve as the 1000-host pair (run1000b was not repeated because two clean 1000-host runs exist).

## 8. Host conditions

| Run | load1 / idle before (waited) | load1 mean / max during | idle mean / min | qemu |
|---|---|---|---|---|
| run1000x | 1.03 / 86 % (4 520 s) | 6.5 / 8.6 | 66 % / 45 % | none |
| run1000 | 1.02 / 97 % (320 s) | 6.3 / 8.8 | 66 % / 45 % | none |
| run1000b | 0.56 / 97 % (360 s) | 11.9 / **42.0** | 55 % / **0 %** | none (foreign build) |
| run300 | 3.04 / 90 % (780 s) | 7.5 / 22.5 | 71 % / 58 % | none |
| ha300 | 0.48 / 97 % (560 s) | 23.6 / **72.0** | 49 % / **0 %** | none |
| ha300t | 0.41 / 97 % (300 s) | 4.0 / 5.9 | 82 % / 66 % | none |
| run100 | 1.80 / 84 % (1 420 s) | 5.2 / 10.9 | 73 % / 56 % | none |
| run300b | 0.67 / 96 % (300 s) | 3.3 / 6.1 | 80 % / 20 % | none |

The driver waited for load1 < 3 for 5 minutes with no qemu and no `cronhub-vm-*` container before every run (the VM lab was off during all of them); the "during" load includes the stack itself and the load generator, as in rerun4 (7.0-8.2 mean at 1000 hosts). Several runs were nevertheless disturbed from the outside after starting; the host is shared with other agents.

## 9. Deviations (honest record)

1. First 1000-host run had a broken core.jobs dump (`last_error` is jsonb, I used `encode(bytea)`); the chain was stopped during the second run, the SQL fixed and the 1000-host runs restarted. The first run is kept as `run1000x` (no dump, but server logs, per-minute execution lag and everything else); the aborted second run was removed.
2. `ha300t` was started with an `killer.sh` that matched the wrong `measured window` line and later with a worker-id mapping that did not exist (worker ids are not container hostnames); the first attempt of the run was abandoned (its directory removed), the second run needed a hand-started `webkit2` and a direct `docker kill`; see section 6 and `kill-log.txt`. The kill itself is real and complete in `core-jobs.csv`.
3. `run1000c` (a third 1000-host run, planned to repeat the disturbed `run1000b`) was not run: two clean 1000-host runs exist and the host did not become quiet in time.
4. Server logs: the live capture (filtered `docker logs -f`) and `docker compose logs` (written by `scripts/load.sh` only when a threshold fails) were merged by `logs.py`; the full compose logs (about 150 MB each) were not kept, only the filtered lines (WARN/ERROR/5xx/job/audit) and per-message counts. The capture of `run1000x` and `run1000` ran with an earlier filter that did not include `"status":503` lines; their `compose.log` (failed thresholds) was used instead, so all counts are complete.
5. The 100-host run has no core.jobs dump (my chain did not request it); its job-lag numbers are not reported.

## 10. Not covered / next steps

- R2 RSS growth, rollback drill, 30-minute windows, poll 2 s, jitter off, concurrency 128: not run.
- D5/D6 at 1000 hosts: the burst is the load generator's synchronized 5-minute tick, and the admission limit is the `hostTx` gate (section 5; `limits.db_pool: 8` is pending an owner decision); options already listed in rerun4 section 10 (per-job start offset, a slot queue instead of 503 above the cap). R3 at 1000 hosts needs about 2 % more.
- Breaker behaviour on a short dependency stall (section 7) for Webkit.
- A clean HA run with both kills on the dispatch owner, and a lease below 20 s, are open; the 30.15 s takeover (29.4 s after the kill) is the lease plus the sweeper interval.

## 11. Files

`results/2026-12-26-rerun5-{run1000,run1000x,run1000b,run300,run300b,ha300,ha300t,run100}/`: `summary.md|json`, `command.txt`, `host-before.txt`, `hostload.log`, `load.log`, `resources.csv`, `analysis.txt`, `groups.md`, `plugin-metrics.jsonl` (cronhub plugin series plus `webkit_audit_plugin_*`), `audit-pending.csv` (epoch, `core.audit_plugin_pending` count, every 2 s), `server-logs.log.gz` and `server-logsummary.txt` (filtered replica lines and message counts), `ports-verified.txt`, `samples.jsonl.gz`, `settings.txt`, `gucs-applied.txt`; with the dump also `core-jobs.csv` (adds `lease_until` and `last_error`), `job-schedules.csv`, `replica-startedat.log`, `exec-lag-by-minute.csv`; `ha300t` also `kill-log.txt`.
`results/2026-12-26-rerun5-tools/`: the scripts above plus `compare.md` and `latency.txt`. No secrets in any file (the harness credentials are throwaway values of the test stack and appear in none of them).
