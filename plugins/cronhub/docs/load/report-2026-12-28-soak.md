# CronHub soak: 14 hours at pilot size (2026-12-25 22:42 to 2026-12-26 12:42 local +07; 15:42 to 05:42 UTC)

Run label `soak`, results in `results/2026-12-28-soak/` (the date in the names is the planned date; the run happened on 2026-12-25/26). Tools in `results/2026-12-28-soak-tools/`. Webkit pin `cab60665d1f3c365026df46d9708bd38b2e1e0de`, plugin tree `origin/master` 21295b8 (includes E1 `limits.db_pool: 8`), loadgen `ch14-3` (this branch). One run, n = 1. `summary.md` shows the plugin sha with `+dirty`: it covers only the uncommitted loadgen changes and docs of the worktree during the run (the Docker image stamp excludes `cmd/cronhub-loadgen` and `docs`), so the plugin and Webkit code under test are the committed 21295b8 / cab6066.

## 1. Verdict

1. **No leak in the Webkit replicas, the plugin or the connection count in 14 h.** Per replica (the plugin runs inside the Webkit process; `docker top` shows one `/webkit serve` process, nothing separate): `process_resident_memory_bytes` 94.2 to 96.0 MiB (wk1) and 91.6 to 92.9 MiB (wk2), slope +0.04 and +0.01 MiB/h with R2 0.03 and 0.00; goroutines 181-182 and 180-181, FDs 182-184, threads 10-11, heap in use 36-37 MiB, all flat. PostgreSQL client connections 32-33 mean, 42 max of 200 (summary.md R3-conns; 41 in the per-minute samples), slope 0. The plugin role held 14-16 connections (pool 8 x 2 replicas), acquired peak 14 of 16 (hour 1 and hour 10, the stall). No replica restart, no OOM (`replica-final-state.txt`, `soak-containers.csv` restart count 0 in 1 701 samples).
2. **Credential renewal works at the 13 h mark, and the loadgen did not implement it before this run.** Before: the fake runners ignored `expires_at` and never renewed; a 14 h run would have been green without ever testing it. I added renewal to the loadgen (`renew.go`, 4 unit tests). Result: **300 of 300 renewals succeeded at 04:38:42-04:39:18 UTC** (13 h 00 min after the 15:38 enrolment), `POST /api/v1/auth/machine-renewals` p50 14 ms, p95 about 100 ms (99.7 in `renewals.csv`), max 136 ms, no 4xx/5xx, the 300 runners went on claiming with the new certificate and token (0 401/403 in the 63 minutes between the renewal and the end of the window), server side `core.machine_credentials` generation 301..600 and `expires_at` 2026-12-27 04:38-04:39 (+24 h), 300 `auth.machine_issued` audit events at 15:00 and 300 at 04:00. All 300 renewed inside 36 seconds because they were enrolled within 5 seconds of each other; no harm at 300 hosts (not measured at 1 000).
3. **One real time-dependent problem: the claim statement oscillates between a cheap and an expensive plan, and DB cost per request doubles for hours.** `pg_stat_statements` shows the claim query (about 230 k calls/h, constant: 76 700 per 20-minute snapshot) going from 0.2 ms execution and 0.01-0.1 ms planning per call to 1.2-2.6 ms execution and 4-11 ms planning per call (the planner ran about once per call), then back, three times in 14 h. Claim statement time was 0.01-0.05 cores in hours 0-2, **0.70 cores in hour 6**, 0.02 cores in hour 12 and 0.57 cores in hour 13. DB CPU per request moved 6.6 ms to 14.5 ms and back (0.58 to 1.29 cores). Normal-class machine p95 followed it (18 to 29 ms). Details in 4.1. This is a bimodal plan/cost effect on top of a baseline that also roughly doubled in 14 h with ledger growth (in the cheap intervals blocks per call rose 42 at 16:18 to 100-113 at 03:18-04:38, execution 0.18 to 0.34-0.38 ms, and planning time climbed over hours 0-6). The cause (`plan_cache_mode=auto` re-planning after autoanalyze) is a hypothesis, not established.
4. **One 1-minute host stall produced the only errors of the run.** At 02:03 UTC (hour 10): 149 responses 503 `plugin_unavailable` (116 claim, 30 heartbeat = 146 machine requests for D5, plus 3 UI requests for D6), in-flight at the cap of 64 on one replica, 87 and 62 concurrency rejections, worst request 7.2 s, recovery in the next minute, no breaker trip, no failed job. The docker stats sampler shows a 7 s gap (the only gap of 7 s or more in 10 132 samples, 02:03:23) with the containers nearly idle and then a burst (db 17.7 % then 450 %). Most likely a host stall while a QEMU VM lab and Go builds of other sessions were running; a CronHub/Webkit cause is not excluded (section 4.2 lists the counter-evidence). D5 and D6 formally FAIL for this run because of it.
5. **Storage grows linearly and nothing prunes the ledger.** Database 56 MB after hour 0 to 465 MB at hour 13: +31.4 MB/h (R2 1.00), **5.3 GB per 7 days at this job mix** (88 628 attempts in 14 h, 5.2 KB per attempt in total; 61 % of it is core audit events and their PII rows, 34 % the cronhub ledger). `cronhub.job_executions`, `execution_targets`, `execution_attempts`, `execution_events`, `attempt_results`, `online_claims` have no deletion path in the plugin (only logs 30 d, renewal ledger 24 h, incident state 25 h are retained by rule); 14 h is shorter than every retention horizon, so **pruning was not exercised and cannot be called "keeps tables bounded"**. What is bounded and was observed: `core.machine_tx_proofs` (0 rows at rest, 846 autovacuums), `audit_plugin_pending` (0 backlog), `cronhub.runners`, `incident_pair_state`, dead tuples (max 18-20 % in `execution_attempts`, autovacuum 56 runs; table free space under 6 %).
6. **Incident and dispatch job durations: stable for dispatch, slowly rising for incidents, inside the thresholds.** dispatch p50 670 to 700 ms (p95 about 950 ms, max 4.3 s once in hour 1 under host load 12; 729 ms in the last hour); incidents p50 74 to 101 ms (slope +1.5 ms/h, R2 0.75), p95 124-160 ms, max 2.4 s once (hour 1). 845 runs each, 0 failed or skipped, 0 duplicate (job, minute) pairs. The incident pass reads a 24 h lookback, so its rise is expected to stop when the ledger has 24 h of data (not reached: 14 h).
7. **Correctness and the other gates held for 14 h:** C1-C6 PASS (88 628 attempts, 0 non-final, 0 duplicates, 0 double owners, 2 834 cross-host probes all refused, 15 dropped attempts all `unknown`), D1 max 25.1 s (limit 30 s at 300 hosts), **D2 100.00 % in every hour** (79 339 of 79 339), D3, D4 (0 timeouts of 4.48 M requests), D7, R1, R2 growth, R4, R5. FAIL: D5 and D6 (the stall, 4.2), R3 (DB CPU mean 91 % against the 60 % gate for 100 hosts, as in the 300-host runs of rerun5 and E1: 55-88 %; the claim-plan oscillation is most of the difference between hours).

Host: the 16-core host was shared. QEMU VM lab (coordinator, `cronhub-p3vm-*`, `--cpus=2`): qemu present in the host load log 15:39-19:19 UTC (25 Dec) and 01:56-03:45 UTC (26 Dec); the first hours of the run also had other agents building (load1 mean 9.8 in hour 0, max 16.9). Hourly load1 is in the table. No abort was needed.


## 2. What was run

```
SKIP_QUIET=1 run.sh soak run --hosts 300 --poll 5s --duration 14h --warmup 3m --chaos 15h:restart:webkit2     # GOMAXPROCS=4, nice -n 10, CRONHUB_LOAD_SESSION_ABSOLUTE=18h
```

300 hosts, poll 5 s, 2 replicas (3 CPU / 2 GB each), PostgreSQL 16 (12 CPU / 6 GB, `max_connections` 200), same job mix as run300 (34 jobs: burst every 5 minutes to every host, fan-out 10 % every 2 minutes, steady 10 % every minute; 85 % fast, 10 % slow, 5 % drop hosts; one operator polling job list, run history and overview every second). Ports random and verified with `docker port` (`ports-verified.txt`). The chaos step lies after the window, so the loadgen skipped it (`load.log`): **no restart of any replica**, the whole 14 h is one process lifetime, which is what the leak slopes need. Stack project `cronhub-soak-soak`, containers `cronhub-soak-soak-*`, removed at the end (`teardown.log`).

Dry run first (20 minutes, 300 hosts, project `cronhub-soak-dry`, not committed): confirmed the samplers, found and fixed four collector bugs (a wrong column name, `pgstattuple_approx` field names, an analysis defaultdict, a multi-network IP parse), and exercised the renewal path (3.2).

Deviations from the E1 harness (all in `results/2026-12-28-soak-tools/`): no chaos; `scripts/load.sh --keep` so the database can be read after the loadgen ends, then removal by the command load.sh prints; no `pkill` (helpers stopped by PID); sampler at 30 s with the statistics snapshot every 20 minutes (14 h of 5 s samples would be 100 MB compressed); per-minute collectors `soak-metrics.py` (every replica series incl. goroutines/FDs, kept once a minute with the in-minute maximum of gauges) and `soak-collector.py` (relation sizes, dead tuples, autovacuum counters, connections, core job durations, container state, bloat hourly); `run.sh` now takes its repository from `git rev-parse` and requires `S`, `CRONHUB_LOAD_CACHE` and `WEBKIT_REPO_URL` from the environment (the run used the same values from the scratch directory); the quiet-host gate was reduced to the foreign-stack check (`SKIP_QUIET=1`, the coordinator's VM lab runs for hours and must not be touched; host load is recorded instead, section 1); the Webkit policy `policies.session_absolute` (12 h default) was set to 18 h through a new optional variable in `docker-compose.load.yml` (default unchanged), otherwise the operator session of the loadgen would have expired at hour 12 and the final job pause would have failed; the loadgen got a per-minute latency/status file (`latency-by-minute.csv`, written while the run goes), a per-minute D2/D1 ledger file (`ledger-by-minute.csv`), `renew.go`, and `-renew-test-after`.

## 3. Results

### 3.1 Per hour

Hour k is [15:42 + k h, 15:42 + (k+1) h) UTC. Latency percentiles are the request-weighted mean of the per-minute percentiles of the six machine operations (an approximation; the minutes are in `latency-by-minute.csv.gz`); classes as in the earlier reports. DB cores are from the DB cgroup (`samples.jsonl.gz`); "claim stmt cores" is planning plus execution time of the claim statement from `pg_stat_statements` per hour ([claim-drift.md](results/2026-12-28-soak/claim-drift.md)). Memory, goroutines and FDs are the hourly means of the 1-minute values of `/metrics` (`soak-metrics.jsonl.gz`).

| h | req/s | p95 / p99 normal ms | p95 / p99 burst ms | 5xx | D2 % | DB cores | DB ms/req | claim stmt cores | RSS MiB wk1 / wk2 | goroutines wk1 / wk2 | FDs wk1 / wk2 | PG conns max | DB MB | dispatch p95 ms | incidents p95 ms | load1 mean / max |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 0 | 88.8 | 19 / 25 | 24 / 33 | 0 | 100.00 | 0.58 | 6.6 | 0.01 | 94.2 / 91.6 | 181 / 180 | 184 / 183 | 41 | 56 | 930 | 124 | 9.8 / 16.9 |
| 1 | 88.9 | 18 / 24 | 25 / 49 | 0 | 100.00 | 0.60 | 6.8 | 0.02 | 95.0 / 92.3 | 182 / 181 | 183 / 181 | 39 | 88 | 1033 | 111 | 7.6 / 12.3 |
| 2 | 88.9 | 19 / 26 | 23 / 31 | 0 | 100.00 | 0.62 | 7.0 | 0.05 | 95.3 / 92.4 | 182 / 180 | 182 / 180 | 37 | 119 | 943 | 122 | 7.5 / 11.1 |
| 3 | 88.8 | 23 / 30 | 25 / 33 | 0 | 100.00 | 0.78 | 8.8 | 0.16 | 95.7 / 92.8 | 182 / 180 | 182 / 182 | 37 | 150 | 880 | 130 | 5.2 / 9.0 |
| 4 | 88.8 | 24 / 29 | 26 / 33 | 0 | 100.00 | 0.98 | 11.0 | 0.35 | 95.8 / 92.5 | 182 / 180 | 182 / 180 | 34 | 181 | 856 | 123 | 3.1 / 6.9 |
| 5 | 88.8 | 29 / 37 | 30 / 38 | 0 | 100.00 | 1.21 | 13.6 | 0.60 | 96.2 / 92.9 | 182 / 181 | 182 / 181 | 38 | 212 | 988 | 153 | 5.9 / 9.7 |
| 6 | 88.7 | 28 / 36 | 29 / 38 | 0 | 100.00 | 1.29 | 14.5 | 0.70 | 96.2 / 93.0 | 182 / 181 | 183 / 180 | 36 | 244 | 850 | 129 | 5.1 / 8.6 |
| 7 | 88.8 | 24 / 30 | 26 / 33 | 0 | 100.00 | 1.07 | 12.1 | 0.45 | 96.4 / 93.2 | 182 / 181 | 183 / 181 | 36 | 276 | 947 | 131 | 2.9 / 4.1 |
| 8 | 88.7 | 22 / 28 | 25 / 33 | 0 | 100.00 | 1.04 | 11.8 | 0.49 | 96.0 / 93.2 | 182 / 181 | 182 / 180 | 35 | 307 | 918 | 119 | 3.0 / 5.6 |
| 9 | 88.8 | 22 / 28 | 26 / 33 | 0 | 100.00 | 0.99 | 11.1 | 0.41 | 96.2 / 93.0 | 182 / 181 | 182 / 180 | 37 | 339 | 940 | 121 | 4.3 / 8.8 |
| 10 | 88.7 | 74 / 141 | 23 / 31 | 146 | 100.00 | 0.70 | 7.9 | 0.12 | 95.3 / 92.4 | 182 / 180 | 183 / 181 | 40 | 370 | 980 | 160 | 6.9 / 13.5 |
| 11 | 88.8 | 18 / 24 | 23 / 31 | 0 | 100.00 | 0.69 | 7.8 | 0.09 | 95.2 / 92.1 | 182 / 181 | 183 / 181 | 36 | 401 | 955 | 148 | 4.7 / 6.5 |
| 12 | 88.9 | 15 / 21 | 20 / 31 | 0 | 100.00 | 0.66 | 7.4 | 0.02 | 95.3 / 92.4 | 182 / 180 | 184 / 181 | 41 | 433 | 1026 | 158 | 2.7 / 4.4 |
| 13 | 88.8 | 26 / 33 | 29 / 37 | 0 | 100.00 | 1.24 | 14.0 | 0.57 | 96.0 / 92.9 | 182 / 181 | 182 / 181 | 36 | 465 | 962 | 135 | 4.1 / 9.4 |

Not in the table (in `soak-analysis.md`): per-hour D6, 429 (0 everywhere), UI errors (3 in hour 10), D1 per hour (p50 of the last claim of a burst tick 18.4-21.0 s, max 25.1 s, no drift), pool waits (14-51 per hour, 0.4-2.1 s in total, no trend), audit backlog (0), `idle in transaction` max 6, lock waiters max 2, deadlocks 0, `machine_tx_proofs` max 14 rows. Totals: 4.50 M requests sent (88.8 per second), 4.48 M measured machine requests; D4 0 timeouts.

### 3.2 Credential renewal

- **Loadgen:** the fake runners did **not** implement renewal (`enroll` stored the token and certificate and ignored `expires_at`). Added in `renew.go`, the way `cmd/webkit-runner` does it: due when 11 h are left (`serverRenewWindow` 12 h minus 1 h skew margin), new P-256 key and CSR, `POST /api/v1/auth/machine-renewals` with the current client certificate and bearer token, swap of certificate and token, retry with a cooldown of 1 minute doubling to 15 minutes on failure (the real runner also retries in-call 5 times; not modelled). Unit tests (`renew_test.go`): due time 13 h after enrolment, swap and rescheduling against a fake issuer that signs the CSR, refusal keeps the old credential and backs off to the cap, test aid renews once. Renewal requests are recorded as the operation `credential_renew` (not part of L1-L4 or D5/D6).
- **Real server, dry run:** a credential is renewable only in its last 12 h, so in the dry run the credentials of the throwaway DB were moved to `expires_at = now()+11 h` and the loadgen renewed 4 minutes after enrolment (`-renew-test-after 4m`): 300 of 300 succeeded, the old certificate worked until then and the new one afterwards.
- **Soak:** 300 of 300 at 04:38:42-04:39:18 UTC, 0 failures (`renewals.csv`). Server side after the run: 300 credentials, generation 301..600, `expires_at` 2026-12-27 04:38:42-04:39:18; 300 `auth.machine_issued` events in hour 15:00 (enrolment) and 300 in hour 04:00 (renewal). Claims, heartbeats and results of all hosts continued without a 401/403 (D6 0 for the 1 h 4 min before the window ended). The second renewal (about 26 h later) and credential expiry at 24 h without renewal were not exercised.

### 3.3 Resource trends and verdicts

Least squares over the measured window (per-minute values, first 30 minutes excluded; hourly values for latency, DB and job series). "Growing" means a fitted rise above 10 % of the mean over the window with R2 >= 0.5; the 7 d column is the straight-line extension only. Full table: `soak-analysis.md`.

| series | first hours | last hour | slope per hour | R2 | +7 d (line) | verdict |
|---|---|---|---|---|---|---|
| wk1 process RSS (MiB) | 94.4 | 95.7 | +0.04 | 0.03 | +6.9 | bounded (noise) |
| wk2 process RSS (MiB) | 91.8 | 92.7 | +0.01 | 0.00 | +2.4 | bounded |
| container memory (docker stats MiB) wk1 / wk2 | 61.3 / 56.5 | 64.3 / 59.1 | +0.16 / +0.14 | 0.38 / 0.28 | +27 / +24 | small slow rise, not in the Go heap (see below) |
| heap in use (MiB) wk1 / wk2 | 36.3 / 34.0 | 37.5 / 35.1 | +0.04 / +0.04 | 0.01 | +7 | bounded |
| goroutines wk1 / wk2 | 181.5 / 180.4 | 181.8 / 180.7 | +0.003 / +0.012 | 0.00 | +0.5 / +2 | bounded |
| open FDs wk1 / wk2 | 182.2 / 181.1 | 182.2 / 180.9 | +0.03 / -0.02 | 0.01 | +5 / -3 | bounded |
| threads | 10 / 10 | 10 / 11 | 0 / +0.03 | 0.19 | +5 | bounded |
| PG client connections | 32.6 | 32.6 | +0.006 | 0.00 | +1 | bounded |
| machine p95 normal ms | 18.6 | 20.2 | +0.8 | 0.05 | - | no trend; hours 4-6 and 13 are the plan oscillation |
| machine p99 normal ms | 25.1 | 27.0 | +1.7 | 0.06 | - | no trend |
| machine p95 / p99 burst ms | 23.8 / 33.2 | 24.2 / 33.8 | -0.06 / -0.4 | 0.01 / 0.12 | - | flat |
| D1 last claim p50 s | 18.6 | 19.9 | +0.03 | 0.03 | - | flat |
| dispatch job p50 / p95 ms | 670 / 930 | 729 / 994 | +5.2 / +3.2 | 0.17 / 0.06 | - | flat to slightly rising |
| incident job p50 ms | 74 | 99 | +1.5 | 0.75 | +260 | rising (expected to plateau at 24 h lookback; unproven) |
| incident job p95 ms | 124 | 147 | +2.2 | 0.35 | - | rising, noisy |
| DB cores / DB ms per request | 0.59 / 6.6 | 0.95 / 10.7 (hour 13: 1.24 / 14.0) | oscillating, not linear | 0.10 | - | not a linear trend: a bimodal plan effect on a baseline that grows with the ledger (4.1, cause unproven) |
| database size (MB) | 56 | 440 (465 at end) | +31.4 | 1.00 | +5 277 | growing linearly (ledger, audit) |

The container memory number (docker stats, cgroup usage minus inactive file) rises a few tenths of a MiB per hour while the process RSS, heap, goroutines and FDs do not; it is page cache or kernel memory attributed to the cgroup, about +25 MiB per replica per week against a 2 GB limit. Not a leak of the plugin or of Webkit as far as 14 h can say.

### 3.4 Database growth, vacuum and bloat

| relation | MB at end | growth MB/h | 7 d at this rate MB | retention rule in code | observed |
|---|---|---|---|---|---|
| `core.audit_events_2026_12` (+ `audit_pii` 31 MB) | 253 | +17.9 | +3 000 | core, monthly partitions, none seen | linear |
| `cronhub.execution_events` | 54 | +3.8 | +638 | none | linear |
| `cronhub.execution_attempts` | 30 | +2.1 | +352 | none | linear, 56 autovacuums, dead tuples max 17 581 (18 %) |
| `cronhub.execution_targets` | 26 | +1.9 | +316 | none | linear |
| `cronhub.attempt_results` | 19 | +1.3 | +224 | none | linear |
| `cronhub.job_executions` | 19 | +1.4 | +226 | none | linear |
| `cronhub.online_claims` | 8 | +0.5 | +91 | none | linear |
| `cronhub.attempt_lease_renewals` | 2 | +0.1 | +19 | 24 h after the attempt finished | 7 473 rows, +531/h, horizon (24 h) not reached: **prune not exercised** |
| `cronhub.incident_events` / `incident_pair_state` | 0.2 / 0.2 | flat | - | 25 h state horizon | 200 / 350 rows, horizon not reached |
| `core.machine_tx_proofs`, `core.audit_plugin_pending`, `cronhub.runners` | under 1 MB | 0 | - | vacuumed by autovacuum | bounded: 846, 844 and 778 autovacuums, 0 rows at rest, 0 backlog |

Per attempt (all hosts, this job mix) the database gains about 5.2 KB. At 6 300 attempts per hour (150 000 per day) the 7-day volume is about 1.05 M attempts and 5.3 GB (3.4 GB of it audit and PII rows). The job mix is a stress mix (every host every 5 minutes); a real pilot with fewer ticks will grow proportionally less, but the shape (linear, no ledger pruning) is the same. Bloat (`pgstattuple_approx` hourly): ledger tables under 6 % free space, no dead-tuple build-up; the append-ordered audit indexes show 50 % leaf density and 99 % leaf fragmentation (`occurred_at` ordered, concurrent inserts), the primary keys 90 %. Autovacuum kept every table; `soak-bloat.csv` and `soak-relations.csv.gz` have the series. The only database error in the log is one `relation pg_stat_statements does not exist` at start (`db-log-summary.txt`); 0 deadlocks, 0 lock timeouts.

## 4. Findings

### 4.1 Claim statement plan oscillation (real, performance, needs reproduction)

Evidence: `pg_stat_statements` snapshots every 20 minutes (`samples.jsonl.gz`, [claim-drift.md](results/2026-12-28-soak/claim-drift.md)), same statement, calls constant at about 76 700 per 20 minutes:

| time UTC (end of the 20-min interval) | exec mean ms | plan mean ms | planner runs | blocks hit per call |
|---|---|---|---|---|
| 16:18 (hour 0) | 0.18 | 0.10 | 506 | 42 |
| 19:38 (hour 3) | 0.25 | 4.02 | 26 794 | 90 |
| 21:38 (hour 6) | 0.26 | 11.20 | 70 177 | 128 |
| 23:58 | 1.19 | 9.46 | 67 478 | 438 |
| 00:58 | 0.46 | 0.01 | 66 | 129 |
| 02:18 | 2.22 | 0.07 | 165 | 489 |
| 03:18 | 0.36 | 0.09 | 550 | 107 |
| 03:38 | 1.40 | 0.04 | 200 | 326 |
| 04:18 | 0.34 | 0.02 | 131 | 100 |
| 05:18 (hour 13) | 2.03 | 11.67 | 76 576 | 578 |
| 05:38 | 2.63 | 8.17 | 54 010 | 688 |

Two separate effects: (a) **planning**: for some hours the planner runs on about every call (about 10 ms each, 0.2-0.6 cores), for others almost never (generic plan in use). (b) **execution**: the same statement reads 100 blocks per call in some intervals and 400-690 in others (0.3 ms against 1.4-2.6 ms), which looks like a different plan rather than data growth (03:18 and 03:38 UTC, hour 11, differ 4x within 20 minutes at the same table sizes). Both flip on the scale of hours. Effect: DB CPU 0.58 to 1.29 cores, DB ms per request 6.6 to 14.5, machine p95 18 to 29 ms.

Likely mechanism (not proven; the database is gone, there was no auto_explain): `plan_cache_mode=auto` set per transaction by `autoPlanTx` (plan-cache-2026-12-24.md) re-plans the first five executions of each prepared statement on each pooled connection, then keeps the generic plan only if it is not costlier than the average custom plan. Autovacuum/autoanalyze invalidates the cached plans of the tables it touches (`execution_attempts` was analyzed 114 times, `execution_targets` 38, `runners` 846 times) and the estimates drift as the ledger grows, so the choice between "generic" and "custom every time" and between two join orders can flip. To settle it: reproduce on a copy with the same row counts, run with `auto_explain.log_min_duration=1ms` and `log_analyze` for the claim statement, compare plans in a good and a bad interval; check whether `ANALYZE` of `execution_attempts` right before the flip changes the generic cost estimate; candidate remedies are a plan-stable statement shape or per-table autovacuum/analyze settings for `execution_attempts`. At 300 hosts this costs up to about 0.7 cores of a 12-core database; at 1 000 hosts the claim rate is 3.3x higher, so it matters for R3 (already failing). Not run: a 1 000-host soak.

### 4.2 The 02:03 UTC stall (most likely a host event, formally D5 and D6 FAIL)

146 machine requests and 3 UI requests answered 503 `plugin_unavailable` (the concurrency cap: 87 and 62 rejections, in-flight 64 and 42, pool acquired at most 7 of 8 per replica, i.e. waiting in front of the gate, as in the pool-4 baseline of E1), worst request 7.2 s, 5 s-sampled docker stats show db 17.7 % and the replicas 2.5 % at 02:03:23 (gap of 7 s) and then db 450 % and replicas 100 % at 02:03:30-35, the PostgreSQL activity samples at 02:03:28 and 02:03:58 show no waiting backend (they were taken after the low-CPU interval), no checkpoint sync stall (`checkpoint_sync_time` in `pg_stat_bgwriter` moved 1098 to 1100 ms across the minute, `soak-activity.jsonl.gz`), `webkit_plugin_tripped` 0 throughout, `circuit breaker` absent in the server logs, the next minute is normal. The VM lab had started at 01:56 and other agents were compiling (host load1 13.5 at 02:04). Interpretation: most likely the whole host stalled for several seconds and all 300 runners hit a stalled server at once; the runners' `Retry-After` and backoff (`cycle_backoffs` 146) absorbed it. **Counter-evidence that keeps a CronHub/Webkit cause open:** the host load log (5 s vmstat once a minute) shows 54 % and 49 % idle at 02:03 and 02:04 and load1 13.5 is after the stall, not before it; the activity samples are after the low-CPU interval; a checkpoint write was in progress (`CheckpointWriteDelay` at 02:03:28); and the connections moved at 02:04 (core role 17 to 25, plugin role 13 to 15; replica goroutine peaks 247 and 222 in hour 10, against 185-201 elsewhere). The sampler gap is a docker-stats measurement and does not by itself prove a host-wide stall. The next soak should run a host-side lateness ticker (a 100 ms sleep loop logging overshoot) to settle it. One occurrence in 14 h; it shows that a host stall of this size turns into a minute of 503s with the E1 settings, and that it did not trip the breaker (why 146 rejections in a minute did not reach the default threshold of 20 per 1-minute window was not investigated; possibly the breaker counts plugin handler failures and not the host's concurrency rejections).

### 4.3 Harness artefacts (not product findings)

- 7 Webkit "security alert: bulk read over 20000 records/hour" messages and 1 174 `human_tx authorized` lines on one replica: the simulated operator polls three UI routes every second for 14 hours (30 237 + 20 160 requests per route class).
- 2 834 cross-host probes answered 404/422: designed (C4), 695-712 of each per class.
- awk `fflush ... is not an open file` warnings in `soak.out` (the server-log follower flushes before its first match): cosmetic; the logs were captured (2.34 M and 2.32 M lines streamed, filtered files hold the non-2xx lines).
- 8 attempts ended `cancelled` and 15 `unknown` (the 15 are the dropped hosts, C6); the 8 `cancelled` are not explained here (C1 counts them as final; no cancel was requested by the loadgen) and should be looked at in the next run.
- Early `soak-metrics.jsonl` lines carry scrape errors while the replicas start.
- Hour 0 had the highest host load (9.8 mean) and the first VM lab; its machine p95 (19 ms) is below hours 5-6 (28-29 ms) when the host was calmer (load1 3-6), so host load alone does not explain the claim oscillation.

## 5. Limits

Single host (16 cores, shared with other sessions and a VM lab during parts of the run), fake runners (no real runner process, systemd or scripts), n = 1 run, 300 hosts only, 14 h: nothing here shows what happens at 24 h (incident lookback, renewal ledger retention), 7 days, 30 days (log retention) or at the next audit partition month. The 7-day numbers are straight-line extensions of 14 h. Latencies are the loadgen's, taken on the same host. Hourly percentiles are averages of per-minute percentiles. Credential renewal was observed once per runner. The claim-plan cause is a hypothesis. Webkit-side series came from the 9090 metrics port at 5 s, kept once per minute.

## 6. Files

`results/2026-12-28-soak/`: `summary.md|json`, `soak-analysis.md`, `soak-hourly.csv`, `claim-drift.md`, `command.txt`, `host-before.txt`, `hostload.log.gz` (qemu column), `load.log`, `analysis.txt`, `groups.md`, `latency-by-minute.csv.gz`, `ledger-by-minute.csv`, `renewals.csv`, `soak-metrics.jsonl.gz` (per replica per minute), `soak-activity.jsonl.gz`, `soak-relations.csv.gz`, `soak-rowcounts.csv`, `soak-bloat.csv`, `soak-corejobs.csv.gz`, `soak-containers.csv.gz`, `resources.csv.gz` (docker stats 5 s), `samples.jsonl.gz` (sampler 30 s, pg_stat_statements every 20 min), `server-logs-webkit*.log.gz`, `server-logmsgs-*.txt`, `db-log-filtered.txt.gz`, `db-log-summary.txt`, `final-db.txt`, `replica-final-state.txt`, `ports-verified.txt`, `docker-top-*.txt`, `metric-names.txt`, `settings.txt`, `gucs-applied.txt`, `teardown.log`. `results/2026-12-28-soak-tools/`: `run.sh`, `soak-metrics.py`, `soak-collector.py`, `analyze-soak.py`, `claim-drift.py`, plus the unchanged `sampler.py`, `analyze.py`, `groups2.py`, `poolstat.py`. No secrets: the harness credentials are throwaway and no token, certificate, invitation or DSN is in the files (checked by grep over the compressed files too).
