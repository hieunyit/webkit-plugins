# CronHub database profile under load (2026-12-24)

Follow-up of the CH14 re-run (`report-2026-12-23-rerun.md`, section 5), which left "about 3 of the 5.1 database cores outside `pg_stat_statements`" unexplained.
Webkit `76cd01513760eda734601e9965224473f2fd9528` (the `go.mod` pin), plugin tree of `docs/cronhub-ch14-rerun`, PostgreSQL 16.15, harness `scripts/load.sh` unchanged
(2 Webkit replicas, 1 PostgreSQL limited to 12 CPUs, 1 Redis, `cmd/cronhub-loadgen`), 8 minute measured windows after a 2 minute warm-up. Nothing in the product, `go.mod`/`go.sum` or the thresholds was changed.

## 1. Result in five lines

1. **The 3 missing cores were a measurement artefact, not a hidden consumer.** The earlier statement total was divided by 270 s, but the loadgen resets `pg_stat_statements` at the start of the measured window, so the counters covered about 88 s
   (claim calls 4 928 / 88 s = 56 per second, which is the loadgen's claim rate; at 270 s they would have been 18 per second). 516 s / 88 s = 5.9 core-equivalents of statement time against 5.1 cores of container CPU: the statements explain all of it (section 4.1).
2. **The database CPU is spent planning, not executing.** At 1000 hosts / 15 s (142 requests/s) the container uses 5.4 cores; 74 % of all statement time is *planning* (3.4 core-equivalents), 26 % execution (1.2). Background processes (autovacuum, checkpointer, bgwriter, walwriter, postmaster) use 0.00 cores each; WAL flush, fsync, connection churn and the statistics collector are not measurable factors (section 4.4).
3. **Cause: Webkit sets `plan_cache_mode=force_custom_plan` on every pooled connection** (`go/platform/db/db.go`, "G6", still on Webkit `origin/master`). Every statement of every pool, including the 12 plpgsql statements inside `core_api.machine_require`, is re-planned on every execution (`plans == calls` for every statement, in every run). The claim query alone costs 20-29 ms of planning per call (0.05 ms when a generic plan is reused).
4. **Measured fix (diagnostic override of the setting through the DSN, `&plan_cache_mode=auto`): 5.43 -> 2.73 cores (-50 %), CPU per request 37.7 -> 17.4 ms, claim p95 745 -> 46 ms (normal), 5xx 1 575 -> 467, at 9 % more throughput.** At 300 hosts / 10 s: 2.22 -> 0.87 cores (-61 %).
5. A Redis machine-auth cache would **not** help materially: the statements it could replace are 0.04 core-equivalents (about 2 % of the CPU) once planning is fixed; before that they are mostly planning too (section 7).

## 2. Method

| Piece | What |
|---|---|
| Stack | `scripts/load.sh run --hosts N --poll P --duration 8m --warmup 2m --drain 1m --replicas 2` with `WEBKIT_REF=76cd01513760eda734601e9965224473f2fd9528 WEBKIT_REPO_URL=/home/sysadmin/webkit CRONHUB_LOAD_DB_CPUS=12`, project prefix `cronhub-dbprof-`, private ports 39632/39643/39644/39625. The `--drain 1m` only shortens the final settle phase (C1 fails with "settled=false" in some runs; not relevant here). |
| Sampler | `results/2026-12-24-dbprof-tools/sampler.py`, started next to the harness. A sidecar container on the host network (so its `psql` is not in the database cgroup) every 5 s: `pg_stat_activity` (backend type, state, wait event, role/application counts); the database container's cgroup `cpu.stat` and, from the host `/proc`, the CPU ticks of every process in the cgroup split by role (client backend, autovacuum worker/launcher, checkpointer, bgwriter, walwriter, postmaster, other); every 15 s `pg_stat_database`, `pg_stat_wal` (`track_wal_io_timing=on`), `pg_stat_bgwriter`, `pg_stat_io`, `pg_stat_user_tables`, and the whole `pg_stat_statements` (with `track_planning=on`). Applied with `ALTER SYSTEM`: `track_planning`, `track_wal_io_timing`, `log_checkpoints`, `log_autovacuum_min_duration=0`. |
| Window | The `measure_from`/`measure_to` of the run's `summary.json`. Cumulative views: last snapshot minus first. `pg_stat_statements`: the loadgen resets it at `measure_from`, so the last snapshot inside the window *is* the window (the first version of my own analysis subtracted a pre-reset snapshot and halved the call counts, a different slip with a similar effect to the CH14 re-run's divisor; fixed). |
| Attribution of statement time | Only `toplevel` statements are summed (nested statements of `machine_require` are inside its execution time; summing both double counts). Planning of nested statements is added separately where stated. Statement time includes waiting (locks, WAL flush), so it is an upper bound of CPU. |
| Requests | Loadgen per-operation counts of the window (heartbeat, claim, start, check, result, renew; 2xx and 503). |
| Tools | `results/2026-12-24-dbprof-tools/`: `sampler.py`, `analyze.py` (per run `analysis.txt`), `groups.py` (per run `groups.md`), `summarize.py` (`runs-summary.md`), `run.sh`, `override-plan.yml`, probes (`claim.sql`, `probe.sql`, `plantest.sql`, `gotest/replay_main.go.txt`). Raw samples: `samples.jsonl.gz` in every run directory. |

Host: 16 cores shared with other agents. **CPU per request varies with host contention**: the first baseline (`base1000`) ran at host load 29 and the database got only 3.73 cores; the two repeats at load 10-11 gave 5.43 and 5.52 (1.6 % apart). The statement-time totals (4.63-4.67 core-equivalents) are the stable quantity; every run is listed in section 3 with its host load. Runs `synoff` and `genplan` ran at load 16.
Run directory note: `2026-12-24-dbprof-base1000c` is the repeat baseline; its `summary.json` still carries the label `nopgss1000` because I first meant to switch `pg_stat_statements` off with `ALTER SYSTEM`, which the container's `-c pg_stat_statements.track=all` command-line argument silently overrides; it is a plain baseline.

## 3. Runs

| Run | What | hosts / poll | req/s | DB cores | user / sys | host load1 | statement time, core-eq | planning share | WAL B/req | fsync/req | claim p95 normal / burst ms | 5xx |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| base1000 | baseline, contended host | 1000 / 15s | 142 | 3.73 | 3.19 / 0.54 | 29 | 4.18 | 76 % | 2211 | 2.80 | 1464 / 1118 | 4717 |
| **base1000b** | **baseline (reference)** | 1000 / 15s | 142 | **5.43** | 4.71 / 0.72 | 11 | 4.63 | 74 % | 2093 | 2.97 | 745 / 944 | 1575 |
| base1000c | baseline repeat | 1000 / 15s | 145 | 5.52 | 4.66 / 0.86 | 11 | 4.67 | 75 % | 2179 | 2.92 | 741 / 1059 | 3061 |
| synoff1000 | DIAGNOSTIC: `synchronous_commit=off` | 1000 / 15s | 146 | 4.97 | 4.29 / 0.69 | 16 | 4.64 | 76 % | 2192 | **0.04** | 673 / 1058 | 3329 |
| genplan1000 | `ALTER SYSTEM plan_cache_mode=force_generic_plan` (no effect, see 5.2) | 1000 / 15s | 143 | 4.90 | 4.19 / 0.71 | 16 | 4.55 | 74 % | 2169 | 2.88 | 901 / 1131 | 3573 |
| observeroff1000 | `pg_stat_statements.track=none`, `track_io_timing=off` (`ALTER DATABASE`) | 1000 / 15s | 148 | 5.53 | 4.78 / 0.74 | 10 | n/a | n/a | 2226 | 2.96 | 644 / 951 | 2700 |
| **autoplan1000** | **DIAGNOSTIC: `plan_cache_mode=auto` through the DSN** | 1000 / 15s | **155** | **2.73** | 2.09 / 0.64 | 6 | 1.66 | 21 % | 2199 | 3.02 | **46 / 591** | 467 |
| base300 | baseline | 300 / 10s | 50 | 2.22 | 1.91 / 0.32 | 7 | 1.83 | 79 % | 2028 | 3.06 | 86 / 104 | 0 |
| autoplan300 | `plan_cache_mode=auto` | 300 / 10s | 50 | **0.87** | 0.65 / 0.22 | 5 | 0.47 | 24 % | 2067 | 3.10 | 36 / 41 | 0 |

(`req/s` counts 2xx and 503 answers of the six machine operations in the window. Docker-stats CPU of the loadgen's R3 gate agrees with the cgroup figures: 565 % for base1000b, 289 % for autoplan1000.) The 5xx column is almost all `503 plugin_unavailable` (the plugin concurrency limit).

## 4. Where the CPU goes (reference baseline `base1000b`, 1000 hosts, poll 15 s)

### 4.1 Cores by category

Container CPU, cgroup: **5.43 cores** (user 4.71, system 0.72), no throttling. The repeat run: 5.52.

| Category | Cores | Evidence |
|---|---|---|
| Client backends | 5.33 | per-process ticks; 33 backends (21 core pool, 8 CronHub pool, 4 listeners), 25.7 idle, 4.5 active on average |
| Autovacuum workers and launcher | < 0.01 | ticks 0.00; the logs of all runs sum to 3 CPU-seconds for ~260 (auto)vacuum/analyze runs in 12 minutes (0.004 cores) |
| Checkpointer, background writer, walwriter | < 0.01 each | 2 timed checkpoints per window, 4-5 k buffers written over 270 s (`checkpoint_completion_target 0.9`), `buffers_backend_fsync 0`; walwriter 0.00 (0.02 with `synchronous_commit=off`) |
| Postmaster, other processes (healthcheck `pg_isready`, my sidecar) | ~0.00 | |
| Exited processes (connection churn) | 0.09 | 0.5 new sessions per second, 0.004 sessions per request (about 8 + 21 pooled connections live for minutes) |

So the missing time is not background work and not connection setup: it is *inside client backends*.

Inside the client backends (statement time from `pg_stat_statements`, toplevel, 471 s, includes waits; core-equivalents):

| | Core-eq | Share |
|---|---|---|
| Planning, all statements (toplevel 1 209 s + nested in `machine_require` 410 s) | **3.44** | **74 %** |
| Execution proper (2 184 - 1 619 s) | 1.20 | 26 % |
| Total statement time | 4.63 | 100 % |
| CPU outside statements (protocol, parse/bind, syscalls: system time is 0.72; commit processing) | 0.80 | (5.43 - 4.63) |

The planning figure is also what the experiment recovered: with planning removed (autoplan1000) the statement time fell by 3.0 core-equivalents and the container by 2.7 cores while execution time stayed at 1.2-1.3 core-equivalents.

### 4.2 Statement time by function (`groups.md` of each run; counters of the window)

| Group (reference run) | Calls | Planning s | Execution s | Core-eq | Share |
|---|---|---|---|---|---|
| **Claim query** (CronHub, 8-table join, `FOR UPDATE SKIP LOCKED`) | 28 264 | **780** (27.6 ms/call) | 96 | **1.86** | 40 % |
| `core_api.machine_require` (Webkit, plpgsql, ~12 nested statements, 2 calls per request) | 131 407 | 3 (+410 nested) | 600 | **1.28** | 28 % |
| Scope provider lookup (`groups_public UNION runners`, 2 per request) | 132 927 | 76 | 169 | 0.52 | 11 % |
| Machine credential lookup (host auth, 1 per request) | 67 339 | 130 | 14 | 0.31 | 7 % |
| Audit queue drain poll + chain append (core job) | 110 501 | 58 | 34 | 0.20 | 4 % |
| Scope permission check (`SubjectHasPermInScopes`, 1 per request) | 65 763 | 74 | 5 | 0.17 | 4 % |
| Ledger statements of start/result/renew/check | 52 886 | 37 | 13 | 0.10 | 2 % |
| Runner/binding `FOR UPDATE`, heartbeat updates | 153 261 | 32 | 12 | 0.09 | 2 % |
| Machine proof insert (Webkit, own connection and commit) | 131 408 | 8 | 17 | 0.05 | 1 % |
| Other, incident job, BEGIN/COMMIT | | | | 0.06 | 1 % |

A machine request is one HTTP request, one CronHub transaction and about 20 top-level plus 34 nested statements (2 verifications of the credential per request, see 6.3). 8.75 commits per request: 3.06 of them write WAL and flush (the two proof inserts on a separate connection and the transaction itself), the rest are read-only autocommits of the lookups.

### 4.3 After the planning fix (`autoplan1000`)

Statement time 1.66 core-equivalents, CPU 2.73 cores. `machine_require` is now the largest item (0.80 core-eq, 48 %), then the claim query (0.28, 4.4 ms execution per call: a generic plan, to be looked at), the scope provider lookup (0.27), audit queue (0.12). Planning left: 167 s, of which 137 s is one statement, the `SELECT coalesce((SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (...jsonb_array_elements_text...` that `machine_require` evaluates about 12 times per request (0.15 ms of planning per call, 919 k calls: an SQL function that is not plan-cached). The remaining CPU outside statements grew to 1.07 cores: with 55 round trips per request the protocol and executor start-up overhead is about 0.12 ms per statement.

### 4.4 Things that are not the cause (measured)

* **Commit and fsync.** 3.0 WAL flushes per request, 423 per second, 0.38 ms each (`wal_sync_time` 79.6 s over 209 k syncs); backends waiting in `WALSync`/`WALWrite`: 0.08-0.4 on average. `synchronous_commit=off` (DIAGNOSTIC ONLY, not a recommendation) removed 99 % of the flushes (3.06 -> 0.04 per request) and left statement time unchanged (4.64 vs 4.63 core-eq); the CPU of that run (4.97) is within the host-noise band (4.90-5.53 for the same work). The commit/WAL share of CPU is below the noise.
* **WAL volume.** 2.1 KB and 27 WAL records per request, 295 KB/s in total: trivial. 67 % of it is the machine authorization path (section 6.3).
* **Autovacuum/analyze, checkpoints, bgwriter.** See 4.1. Dead tuples are produced mainly in `core.machine_tx_proofs` (137 k inserts and 137 k deletes per window, 8 autovacuums, 11 k dead tuples at the end of the window, 210 live): harmless, because the table is tiny and vacuumed within a minute. An "autovacuum tuned" run would have no CPU to attribute and was not made.
* **Connection churn.** 33 backends, 0.5 sessions per second in total, no pool above 35 connections (R3-conns passes): not a factor. (Per-connection plan caches therefore do survive; they are not used because of the setting in 5.1.)
* **Observer cost.** `pg_stat_statements.track=none` + `track_io_timing=off` (observeroff1000): 5.53 cores for 148 requests/s, the same as the baselines (5.43-5.52 for 142-145): the instrumentation itself costs nothing measurable.
* **Planning of `pg_stat_statements` and the sidecar.** The sampler runs in its own cgroup; the `exited processes` line above (0.09) bounds anything else.

## 5. Why every statement is planned every time

### 5.1 Evidence

* In every run `plans == calls` for every statement: claim query 28 264 / 28 264 in the reference run; `machine_require` 131 407 / 131 407; nested statements the same. A statement served by a cached prepared plan would show a handful of plans.
* The application does use named prepared statements (`execute stmtcache_<hash>`; 244 distinct statement names for 31 542 executes in a 20 host run with `log_statement=all`; connections are long-lived), so pgx's statement cache is working.
* The reason is in `go/platform/db/db.go` of Webkit (`PoolConfig`, shared by the core pool and every plugin pool through `pluginiso.OpenPool`): the comment "Perf (G6) ... plan_cache_mode=force_custom_plan - list queries use catch-all filters ... which a cached generic plan cannot turn into index bounds" and `RuntimeParams["plan_cache_mode"] = "force_custom_plan"` unless the DSN sets it. It is a *client startup parameter*, so it is applied to **all** statements of the session, including statements inside plpgsql functions, and it outranks `postgresql.conf`/`ALTER SYSTEM`/`ALTER ROLE`.
* Same Postgres, same query, without that parameter (`claim-planning-probe.txt`, prepared statement on the populated schema): planning 34.9 ms on the first call, 20.2-21.4 ms on calls 2-6 (custom plans), **0.098 and 0.049 ms from call 7 on** (generic plan), execution 0.26-0.50 ms. `pgbench -M prepared` of the same claim query as the plugin role: 76 490 calls, 24 plans. With `join_collapse_limit=1` the custom plan costs 2.8 ms, so the planner's join-order search is what makes the claim query expensive to plan.
* A replay of the hot path with plain `pgxpool` (plugin login role, proof insert on a second connection, `SELECT core_api.machine_require($1)`, 300 iterations; `gotest/replay_main.go.txt`) shows 6 plans per 300 calls for every nested statement, except the `array_agg(e) FROM unnest(list)` expression (1 500 plans for 1 500 calls: planned per evaluation even with the default mode).

### 5.2 Experiments

* **`genplan1000`** (`ALTER SYSTEM SET plan_cache_mode=force_generic_plan` + reload): no change (statement time 4.55, claim 29 ms of planning per call, `plans == calls`): the pooled connections' startup parameter wins over the server setting. Not an error of the experiment's idea, only of its channel.
* **`autoplan1000` / `autoplan300`**: the same harness with a Compose override (`override-plan.yml`) that appends `&plan_cache_mode=auto` to `WEBKIT_DB_URL` of both replicas (the plugin DSNs are derived from that URL and keep the query). Results in section 3: statement time 4.63 -> 1.66, claim planning 27.6 ms -> 0.08 ms per call, DB CPU -50 % at 1000 hosts and -61 % at 300 hosts, claim and heartbeat p95 under 50 ms in the normal class (L1/L2 gates pass), D2 99.87 %, UI list endpoints unchanged (p95 18-24 ms) in this CronHub-only mix. **What this does not show**: whether Webkit's own list endpoints with catch-all filters regress without `force_custom_plan` (the reason for G6); this run exercises only CronHub's three list endpoints, 1-2 requests per second.

## 6. Writes per request type

All figures are counts of rows or statements per request from the window of `base1000b` (65 760 machine transactions in 471 s; loadgen 2xx answers: heartbeat 29 690, claim 28 791, check 3 878, start 2 073, result 2 112, renew 160).

### 6.1 Request types

| Request | Share | Writes in the request itself (beyond the common authorization path of 6.3) | Deferred (audit drain, core job) |
|---|---|---|---|
| heartbeat | 44.5 % | `UPDATE cronhub.runners SET last_seen_at` (1 row, HOT, 87 B WAL); two further `UPDATE runner_bindings ... IS DISTINCT FROM` that match 0 rows (cost: 2 statements, planning included) | none |
| claim, nothing to run | 39.9 % (92.5 % of claims) | none; one 8-table `SELECT ... FOR UPDATE SKIP LOCKED` that returns no row | none |
| claim, attempt granted | 3.3 % (2 171 per window) | `INSERT execution_events`, `UPDATE execution_attempts`, `INSERT online_claims`, queue row in `core.audit_plugin_pending` (`core_api.audit_append`), row locks on attempt, job, scope settings | per audit entry: `INSERT core.audit_events` (1 606 B WAL, 10 records) + `INSERT core.audit_pii` (300 B) + `DELETE` of the queue row |
| start | 3.1 % | `INSERT execution_events`, `UPDATE execution_attempts`, audit queue row | same |
| result | 3.2 % | `INSERT execution_events`, `UPDATE execution_attempts`, `INSERT attempt_results`, incident mirror (`incident_pair_state` update about 0.8 per result, `incident_events` insert/delete), audit queue row | same |
| renew | 0.2 % | `INSERT attempt_lease_renewals` (+ attempt row), no audit | none |
| check | 5.8 % | none | none |

Cross-check with the table deltas of the window: `execution_events` 6 413 inserts (= grants 2 171 + starts 2 073 + results 2 112 + ...), `execution_attempts` 2 200 inserts / 6 579 updates, `audit_plugin_pending` 6 392 inserts and 6 391 deletes, `audit_events` and `audit_pii` 6 605 each, `attempt_results` 2 133, `online_claims` 2 073, `runners` 30 639 updates (all HOT).

### 6.2 Tables, per window (495 s of table statistics) and per machine transaction (68 750 in that span)

| Table | Inserts | Updates | Deletes | per request |
|---|---|---|---|---|
| `core.machine_tx_proofs` | 137 508 | 0 | 137 547 | **4.0** (2.0 inserts + 2.0 deletes) |
| `cronhub.runners` | 0 | 30 639 | 0 | 0.45 |
| `core.audit_plugin_pending` | 6 392 | 0 | 6 391 | 0.09 + 0.09 |
| `cronhub.execution_attempts` | 2 200 | 6 579 | 0 | 0.03 + 0.10 |
| `core.audit_pii`, `core.audit_events_2026_12` | 6 605 each | 0 | 0 | 0.10 each |
| `cronhub.execution_events` | 6 413 | 0 | 0 | 0.09 |
| everything else | | | | < 0.04 each |

### 6.3 The common authorization path (every machine request, 67 % of all WAL)

Per request: **two** `machine_require` verifications (before the operation and again at the end of the transaction); each preceded by an `INSERT INTO core.machine_tx_proofs` on a *different* connection (the host's core pool, autocommit, own WAL flush) and containing a `DELETE` of that proof plus five `FOR SHARE` statements (plugin grant, credential, service account, owner user, role binding/permission), then one `FOR UPDATE` on `runner_bindings`. Per request that is 2 inserts, 2 deletes, 10 `FOR SHARE` lock statements (each locking one to a few rows and writing a WAL record per row), 18.6 WAL records and 1.41 KB of the 2.1 KB of WAL per request (proof insert 44.3 MB, `machine_require` 43.0 MB, binding lock 5.3 MB of 146 MB per window), and 3 of the 3.06 WAL flushes per request.
Before the transaction the host additionally runs the credential lookup, the permission check and two scope-provider lookups on other pooled connections (4 more statements, 0.99 core-equivalents together before the planning fix, 0.31 after).

Background write sources: the audit drain polls `core.audit_plugin_pending` 12.7 times per audit entry (79 751 polls in the window, about 170 per second, 0.20 core-eq before the planning fix, 0.12 after), incident job writes (0.01 core-eq), schedule cursors (872 updates).

## 7. Does a Redis machine-auth cache help?

No, not materially.

* What it could replace: the host's credential lookup (0.31 core-eq before, 0.03 after the planning fix) and the permission check (0.17 / 0.01): **0.48 core-eq (10 % of statement time) before, 0.04 (2 %) after**. Before the fix those statements are almost all planning, which the planning fix removes for free.
* The big auth cost is in the transaction: `machine_require` (1.28 core-eq before, 0.80 after, 48 % of the remaining statement time) is the authoritative re-verification with row locks and one-time proofs; a cache cannot replace it without weakening revocation semantics (a cached "valid" would have to be invalidated on revoke/disable/re-enroll before the next request, whereas the transaction currently makes revocation immediate through the shared row locks).
* The scope-provider lookup (`groups_public`, 0.52 / 0.27 core-eq) is the larger neighbour; an in-process TTL cache per scope in the plugin or host would capture it without a network hop. It is 16 % of the remaining statement time.
* Redis adds a network round trip per request and a new failure mode to every machine call; at about 20 ms of CPU per request saved at most 1-2 ms, it does not pay for itself.

## 8. Recommendations, ranked

Savings are for 1000 hosts at poll 15 s (reference 5.43 cores, 37.7 ms of database CPU per request) unless noted. "Measured" is an experiment of this report; "estimate" is derived from the statement shares and flagged.

| # | Owner | Change | Expected saving | Basis |
|---|---|---|---|---|
| 1 | **Webkit core** | Stop forcing `plan_cache_mode=force_custom_plan` for every pooled connection (`go/platform/db/db.go`, G6). Keep it where the catch-all list queries need it (`SET LOCAL plan_cache_mode = force_custom_plan` in those list helpers, or on the core pool only), and leave plugin pools on `auto`. Validate Webkit's own list endpoints (deep pages) first; this report did not test them. | **-2.7 cores (-50 %) at 1000 hosts; -1.35 cores (-61 %) at 300 hosts; claim p95 745 -> 46 ms; 5xx 1 575 -> 467** | measured (autoplan1000/300) |
| 2 | **CronHub plugin** (works without the Webkit change) | In `hostTx`, run `SET LOCAL plan_cache_mode = auto` as the first statement of every machine transaction (the setting is user-settable; the transaction owns it). It covers the claim query, the ledger statements and the plpgsql statements of `machine_require` that run in that transaction (79 % of the planning of the reference run: claim 780 s, nested 410 s, binding/ledger ~80 s of 1 619 s); the host's pre-transaction lookups stay custom-planned. | about **-2.1 cores (-39 %)**; claim query 27.6 -> ~0.1 ms of planning | **estimate** from the shares; not run (needs a product change) |
| 3 | **Webkit core** | Verify the machine credential **once** per transaction instead of twice. The credential rows are locked `FOR SHARE` by the first verification until commit, which already blocks a concurrent revoke; the second call re-checks expiry only. Owner to confirm that the second call is not needed for another reason. | after #1: machine_require 0.80 core-eq -> ~0.40, proof insert/delete and 25 MB of WAL per window halve: about **-0.4 cores (-15 % of 2.73)** | estimate (statement shares of autoplan1000) |
| 4 | **Webkit core** | Fold the proof insert into the caller's transaction (the proof is inserted on a second connection and committed separately so that `machine_require` sees it): one function `core_api.machine_verify(...)` that inserts, checks and deletes in one call. Removes 2 of 3 WAL flushes and 2 extra pool acquisitions per request. | CPU small (0.04 core-eq proof insert), **latency** -1 ms and WAL -34 %; fsync share is below the noise (section 4.4) | measured (`synoff`) for the fsync part |
| 5 | **Webkit core** | The SQL helper evaluated ~12 times per request inside `machine_require` (`SELECT coalesce((SELECT array_agg(e) FROM unnest(list) e WHERE EXISTS (...))`, `core.plugin_caller()` family) is planned on every evaluation even with `auto`. Make it plpgsql/`STABLE` with a cached plan or compute it once per call. | after #1: 137 s of planning of 167 s that remain: about **-0.29 core-eq (-10 % of 2.73)** | measured shares (autoplan1000) |
| 6 | **Webkit core** or plugin | Scope-provider lookup (`groups_public UNION runners`) runs twice per request: a per-process cache keyed by scope with a short TTL, or one lookup per request. | after #1: 0.27 core-eq -> ~0.1: about **-0.15 cores (-6 %)** | measured shares |
| 7 | **CronHub plugin** | Claim query: after #1/#2 it executes in 4.4 ms on a generic plan (96 s -> 130 s of execution). Check the generic plan (index on queued attempts per runner; the plan reads all attempts with `Seq Scan ... status in (queued, claimed)` at small sizes). 92.5 % of claims return no row: a cheap per-runner pre-check (or a longer poll interval when idle) removes most executions. | after #1: 0.28 core-eq; a pre-check could save about **-0.2 cores (-7 %)** | measured shares, estimate for the pre-check |
| 8 | **Webkit core** | Audit drain: 12.7 polls of `audit_plugin_pending` per audit entry (about 170 per second); drain on `NOTIFY` or with a back-off when empty. | after #1: 0.12 core-eq -> ~0.03: about **-0.09 cores (-3 %)**; before #1: 0.20 core-eq | measured |
| 9 | **CronHub plugin** | Heartbeat: skip the two `UPDATE ... IS DISTINCT FROM` statements (compare catalog and capabilities with the last stored copy in memory or in the `SELECT ... FOR UPDATE` that the transaction already runs). | after #1: ~0.03 core-eq (-1 %); before #1 0.09 | measured shares |
| - | either | Redis machine-auth cache | < 0.04 core-eq (2 %) | section 7 |
| - | either | `synchronous_commit=off`, autovacuum tuning, larger checkpoints | no measurable CPU effect; do not do these for CPU | section 4.4 |

Combined #1 + #3 + #5 + #6 + #7: about 2.7 + 0.4 + 0.3 + 0.15 + 0.2 = 3.7 of the 5.4 cores, leaving roughly 1.7 cores (about 170 %) for 1000 hosts at 15 s. The R3 gates (200 % at 1000 hosts, 60 % at 300 hosts) are still exceeded after #1 alone (289 % and 93 % by docker stats); with the further items the estimate is about 170 % and 55-60 %, i.e. 1000 hosts would pass and 300 hosts would be borderline.

## 9. Limits of this study

* One host shared with other agents; absolute CPU per request is within 2 % between the two quiet repeats, about 10 % lower in two runs at host load 16 and 30 % lower in the run at load 29. Use the ratios and the statement-time totals.
* `autoplan` changes the setting for all pools including Webkit's core pool; the plugin-only variant (#2) is an estimate.
* "Planning" is measured as time inside the planner hook; the planner is CPU-bound, so it is taken as CPU. The 0.8 core of backend CPU outside statements (1.07 after the fix) is inferred as the difference and attributed to protocol/executor overhead by its system-time share, not separately profiled (`perf` is not available to this user).
* The per-request write counts are statement counts and table deltas, not a per-request trace; request types were separated by the code path and cross-checked against the table deltas.
* Autovacuum was not tuned in a run because it has no CPU to attribute; `synchronous_commit=off` is a diagnostic result only.
* Not measured: the C1/C2/C3 correctness gates of the diagnostic runs beyond what `summary.md` states (`D5` fails in every 1000-host run because of the plugin concurrency limit, `503 plugin_unavailable`).

## 10. Reproduction

```sh
export PATH=/usr/local/go/bin:$PATH GOWORK=off
# per run (results/2026-12-24-dbprof-tools/run.sh; sampler + harness + results directory):
CRONHUB_LOAD_PROJECT=cronhub-dbprof CRONHUB_LOAD_DB_PORT=39632 CRONHUB_LOAD_PORT1=39643 CRONHUB_LOAD_PORT2=39644 CRONHUB_LOAD_MAILPIT_PORT=39625 \
DBPROF_DB_PORT=39632 CRONHUB_LOAD_DB_CPUS=12 WEBKIT_REF=76cd01513760eda734601e9965224473f2fd9528 WEBKIT_REPO_URL=/home/sysadmin/webkit \
  run.sh base1000b 1000 15s --set track_wal_io_timing=on                      # baseline
  run.sh synoff1000 1000 15s --set track_wal_io_timing=on --set synchronous_commit=off
  run.sh genplan1000 1000 15s --set track_wal_io_timing=on --set plan_cache_mode=force_generic_plan
  run.sh observeroff1000 1000 15s --dbset pg_stat_statements.track=none --dbset track_io_timing=off
  run.sh base300 300 10s ...
# autoplan: a copy of scripts/load.sh with one more "-f override-plan.yml" in compose_files (scripts/load.sh itself is unchanged)
python3 analyze.py <run dir>; python3 groups.py <run dir>; python3 summarize.py results
```
