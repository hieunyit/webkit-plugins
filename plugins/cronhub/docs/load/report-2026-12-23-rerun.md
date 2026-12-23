# CronHub CH14 re-run against Webkit 76cd015 (2026-12-23)

Compares against [report-2026-12-23.md](report-2026-12-23.md) (Webkit 725e3a8). Thresholds: [thresholds.md](thresholds.md), approved
2026-12-23, **not changed**. Webkit PR hieunyit/webkit#128 fixed F3 (machine-auth planning cost) and F5 (scheduler unknown rows). This
build does **not** have F7 (incremental incident pass: I3 still uses the full pass, so the CH12 incident bench was not re-run) or F4
(breaker auto-recover). No code, `go.mod` or `go.sum` was changed for this re-run.

## 1. Identity

| Item | Value |
|---|---|
| Plugin | CronHub 0.5.0, branch `docs/cronhub-ch14-rerun` on `chore/cronhub-pin-webkit-76cd015`, plugin commit a46e6ad (the summaries record `a46e6adae1ca`; the rollback old-build image is plugin 0.4.0 built on the same Webkit ref) |
| Webkit ref | 76cd01513760eda734601e9965224473f2fd9528 (the `go.mod` pin, PR #128), built from source from the local clone: `WEBKIT_REF=<full sha> WEBKIT_REPO_URL=/home/sysadmin/webkit` (the short ref was not tried; the clone already had the commit after `git fetch origin`) |
| Loadgen | `cmd/cronhub-loadgen` ch14-1, unchanged. Harness, compose files and profiles unchanged from 2026-12-23 |
| Lab | same 16 vCPU / 31 GB host, Docker Compose project prefix `cronhub-ch14r-`, replicas 3 CPU / 2 GB, PostgreSQL 12 CPU / 6 GB unless stated |

Common prefix of every command: `export PATH=/usr/local/go/bin:$PATH GOWORK=off WEBKIT_REF=76cd01513760eda734601e9965224473f2fd9528 WEBKIT_REPO_URL=/home/sysadmin/webkit CRONHUB_LOAD_PROJECT=cronhub-ch14r`

```
CRONHUB_LOAD_DB_CPUS=12 scripts/load.sh run --hosts 100  --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit" --label rerun-run100    # first, contended host
CRONHUB_LOAD_DB_CPUS=12 scripts/load.sh run --hosts 100  --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit" --label rerun-run100b   # repeat on a quiet host
CRONHUB_LOAD_DB_CPUS=5  scripts/load.sh run --hosts 100  --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit" --label rerun-run100-db5
CRONHUB_LOAD_DB_CPUS=12 scripts/load.sh run --hosts 300  --poll 10s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit" --label rerun-run300
CRONHUB_LOAD_DB_CPUS=12 scripts/load.sh run --hosts 1000 --poll 15s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit" --label rerun-run1000
CRONHUB_LOAD_DB_CPUS=12 scripts/load.sh ha --label rerun-ha
scripts/load.sh rollback --label rerun-rollback                                                      # with the runbook schedule cleanup step
CRONHUB_LOAD_ROLLBACK_SCHEDULE_CLEANUP=0 scripts/load.sh rollback --label rerun-rollback-without-schedule-cleanup   # F5 check
CRONHUB_LOAD_DB_CPUS=12 scripts/load.sh run --hosts 1000 --poll 15s --duration 8m --warmup 2m --label rerun-plan   # evidence run, see 5
```

The 100-host runs use 15 minutes, not the 30 of thresholds.md, as in `run100-final` of the previous report. Not run: 1000 hosts at poll 5 s (the
poll 15 s target does not hold, see 3), the CH12 incident bench (F7 not in this build, the result would repeat I3 FAIL), the 30-minute 100-host run.

## 2. Host contention (honest record)

The lab host is shared with other agents' Postgres, e2e, `go test` and TypeScript builds. 1-, 5- and 15-minute load averages and the container list at the start of each
run are in `results/2026-12-23-rerun-hostload/` (`chain.log`, `load-<run>.log`, one sample per 30 s; the load includes the load generator itself).

* `rerun-run100` ran while other stacks were building and testing (15 min load average 41 at its end). Its DB CPU (90 %) is **lower** than
  the quiet repeat (124 %), so docker-stats CPU on that host is not comparable between runs to better than about +/-40 %; treat it as a contended sample.
* A first `run300` start was aborted by me at its start (an e2e stack was running); its partial output was deleted. Afterwards every run waited for no
  `*e2e*` container and a 1-minute load below 9 (later below 12, three consecutive checks 20 s apart) before starting.
* `rerun-run300` ran at load 15-25, `rerun-run1000` at 10-16 (most of that is our own 1000-host generator), `rerun-run100b`, `-db5`, `rerun-ha`
  and both rollbacks on a quiet host (load 1-5 at start). The 1000-host numbers are therefore valid as a lab capacity measure, not a clean-room one.
* Orchestration waits (polling `docker ps` and load) are not test retries; no run was repeated to improve a number. `run100b` was added because `run100`
  was contended; both are reported.

## 3. Before -> after, per threshold (2026-12-23 old = Webkit 725e3a8, 12 CPU database unless noted)

Correctness C1-C6 and H1-H5: PASS in every re-run (C1 attempts == targets, 0 non-final; 0 duplicates; 0 double owners; 0 wrong targets accepted; 0 absent ticks;
dropped attempts end `unknown` in 150-167 s). The one exception is 1000 hosts, see the table.

| Threshold | 100 hosts old | 100 new (`run100b`, quiet) | 300 old | 300 new | 1000 old (poll 15 s) | 1000 new (poll 15 s) |
|---|---|---|---|---|---|---|
| C1-C6 | PASS (C6 4 of 4) | PASS | PASS | PASS | C1, C6 FAIL (breaker) | **PASS all six** (6801 attempts == 6801 targets, 37 dropped all `unknown`) |
| L1 claim p95 normal / burst / recovery (limit 250 / 1000 / 2000 ms) | 220 / 216 / 237 PASS | **75 / 69 / 81 PASS** | 322 FAIL / 796 / 472 | **139 / 216 / 137 PASS** | 1992 / 1340 / 2204 FAIL | 892 FAIL / 1006 FAIL / 1103 PASS |
| L2 heartbeat p95 normal | 206 | **39** | 285 FAIL | **91 PASS** | FAIL | 856 FAIL |
| L3 start/renew/check p95 normal / burst | 189 / 234 | **59 / 61** | 372 FAIL / 1264 FAIL | **148 / 220 PASS** | FAIL | 964 FAIL / 1029 FAIL |
| L4 result p95 normal | 193 | **60** | 351 FAIL / burst 1239 FAIL | **143 PASS** / burst 250 | FAIL | 939 FAIL |
| L max normal (< 8 s) | 518 ms | 131 ms | 553 ms | 378 ms | 6649 ms | 1268 ms PASS |
| UI p95 (U1-U3) | <= 26 ms | <= 21 ms | <= 40 ms | PASS | <= 71 ms | <= 31 ms PASS (55 UI requests failed with 503, see D6) |
| D1 queue drain (30 s / 60 s) | FAIL 30.1 s | **PASS 28.5 s** | FAIL 57.5 s | FAIL 47.3 s (limit read as 30 s as before) | 59.8 s (not meaningful) | PASS 60.0 s (p50 56.9 s) |
| D2 claimed in own minute >= 99.5 % | 100 % | 100 % | PASS | 100 % | FAIL 79.9 % | **FAIL 94.4 %** |
| D3 unknown within lease + 90 s | 150 s | 150 s | 150 s | 150 s | 150-174 s | 150-167 s |
| D4 client timeouts | 0 | 0 | 0 | 0 | FAIL 80 (0.16 %) | **PASS 0 of 76 461** |
| D5 5xx / 429 | 0 / 0 | 0 / 0 | 0 / 0 | 0 / 0 | FAIL 7011 | **FAIL 2202** (503 `plugin_unavailable` only, 0 HTTP 500, 0 x 429) |
| D6 401/403, UI failures | PASS | PASS | PASS | PASS | FAIL 15 291 x 401, 840 UI | 401/403 **0** (was 15 291); FAIL 55 UI (503) |
| D7 rejections explained | PASS | PASS | PASS | PASS | FAIL (77 x 403) | **PASS** (only 409 `invalid_state_transition` x114, the designed late result after `unknown`) |
| R1 Webkit CPU mean | 17 % | 15 % | 22 % | 26 % | 15 % | 50-52 % (limit 150 %) PASS |
| R2 RSS (reported) | 75 MiB | 74 MiB | 72 MiB | 78 MiB | 78 MiB | 76-82 MiB PASS (<= 1 GiB) |
| **R3 PostgreSQL CPU mean** | **362 % FAIL** (limit 60 %) | **124 % FAIL** (`run100`, contended: 90 %) | **475 % FAIL** | **192 % FAIL** (limit read as 60 %) | **504 % FAIL** (limit 200 %) | **448 % FAIL** (evidence run 510 %) |
| R3 connections | 35 of 200 | 34 | 35 | 32 | 35 | 34 of 200 PASS |
| R4 panic / deadlock / lock timeout | PASS | PASS | PASS | PASS | PASS | PASS |
| R5 slowest statement mean <= 50 ms | 8.3 ms | 4.0 ms | 8.5 ms | 4.6 ms | 8.1 ms | 9.2 ms PASS |
| Breaker | - | - | - | - | **tripped, plugin off 15 m** | **not tripped, 0 HTTP 500** |

100 hosts on a 5 CPU database (`rerun-run100-db5`): all latency PASS (claim p95 85 / 80 / 91 ms, old `run100`: 489 FAIL / 869 / 1175), **D1 PASS 25.5 s**
(old FAIL 41.6 s), R3 129 % FAIL (old 391 %); 42 passed, 1 failed.
100 hosts, 12 CPU contended (`rerun-run100`): all latency PASS (claim 140 / 150 / 156 ms), D1 FAIL 39.2 s (tick to execution created p95 14.5 s while the host was busy), R3 90 % FAIL.

**Verdict per scale.** 100 hosts: everything passes except R3 (DB CPU 124-129 % against the 60 % gate), on 12 and on 5 CPUs. 300 hosts at poll 10 s: all latency,
correctness, D2-D7 pass; D1 (47 s) and R3 (192 %) fail. **1000 hosts at poll 15 s: now sustained** (no breaker trip, 0 HTTP 500, all correctness gates pass, 0 timeouts), but
**not within the latency (p95 about 0.9-1.0 s against 250/300 ms), D2, D5 and R3 gates.** Because the target does not hold at poll 15 s, **poll 5 s was not attempted**.

## 4. HA (`rerun-ha`, 100 hosts, `docker kill` of each replica) and rollback

* HA: H1 C1-C6 PASS (400 == 400, 0 duplicates, 0 absent ticks), H2 PASS (`webkit2` killed 18:07:00: survivor 12.8 -> 25.8 req/s x2.01; `webkit` killed 18:11:00: 0 -> 25.9 req/s), H3 0 duplicate
  (job, minute), H4 0 renewal 4xx, H5 by C1. Latency in the recovery class: claim p95 90 ms (limit 2000). D1 30.8 s (limit 30 s) FAIL by 0.8 s (the old 100-host runs failed D1 by 0.1 s and 11 s). R3 129 % FAIL (old 374 %). 32 passed, 2 failed (D1, R3), 10 not measured (normal-class rows: the whole window is the recovery class).
* Rollback, with the runbook schedule cleanup (`rerun-rollback`): B1-B3 PASS, ledger and audit lost nothing, one scheduler owner, claim p95 89 ms; D6 prints FAIL for the 61 operator
  overview requests that get 404 on the old build, as before (explained, not a defect). DB CPU 37 % at 20 hosts (old 86 %).
* **F5 check (`rerun-rollback-without-schedule-cleanup`): F5 is gone.** The old build is started with the `cronhub.incidents` row still in `core.job_schedules`
  (it does not register that job). Snapshots: at the swap back `dispatch` next_run 18:40, `archive_reconcile` 18:40; at the end of the run `dispatch` last_run 18:43:02 and `archive_reconcile` 18:40:02, i.e. the platform
  cron kept advancing after the swap (executions 16 -> 21, attempts 38 -> 44, all final, 0 duplicates, 0 absent minutes). The unknown row was **not deleted** (still present, `last_run_at` 18:39:03,
  frozen, ignored) and did not block the other schedules. In the old report the same drill without the cleanup left all 15 schedules frozen. The runbook step "delete the rows of jobs the older build does not
  register" is no longer needed on this Webkit build for correctness (keep it as hygiene only if the owner wants the stale row gone; the new build reuses the row).

## 5. Where the database time went (F3 attribution) and what is left

Evidence run `rerun-plan` (1000 hosts, poll 15 s, 8 min, same config as `run1000`; `pg_stat_statements.track_planning` switched on 1 minute into the window and the counters reset;
sample 270 s; `results/2026-12-23-rerun-plan/planning-stats.txt`). That run is an evidence run only (its summary has the same shape as `run1000`: claim p95 919 ms normal, D5 2671, R3 510 %).

| Statement | Old report (725e3a8) | Now (76cd015, 1000 hosts) |
|---|---|---|
| `core_api.machine_require($1)` | planning **132 ms mean** (the credential lookup; 7-table join not cached) | planning **0.02 ms mean**, execution 4.5 ms mean, 24 290 calls, 110 s execution total |
| credential lookup (`FROM core.machine_credentials c WHERE c.token_hash=$1`) | planning ~132 ms | planning **1.9 ms**, exec 0.2 ms |
| scope lookup (`groups_public UNION cronhub.runners`) | exec 4.1 ms (F2 made it keyed) | planning 0.56 ms, exec 1.3 ms |
| **claim query** (`SELECT e.id,t.id,a.id,r.id,... FROM cronhub.execution_attempts`, CronHub) | planning 40 ms (noted) | **planning 28.2 ms mean x 4 928 calls = 138.8 s, execution 6.4 ms**; the single biggest consumer: 47 % of all planning time and 46 % of all statement time |
| all statements together over the 270 s sample | not separable | planning 293.5 s + execution 222.3 s = 516 s of backend time = 1.9 cores averaged, with the container at 5.1 cores |

Findings:

* **F3 is fixed in the host.** Planning of the machine-authorization path went from about 130 ms to 0.02-2 ms. Database CPU per fleet fell: 100 hosts 362 % -> 124 % (-66 %),
  300 hosts 475 % -> 192 % (-60 %, and at poll 10 s), 1000 hosts 504 % -> 448 %. The 1000-host figure improved least for two reasons: the old 1000 run served almost nothing for 15 minutes (the breaker
  had disabled the plugin), so 504 % was not a loaded number; the new run actually serves 76 k normal+burst requests and 6 589 claims. Per request the cost fell by roughly 3x or more.
* R3 still fails everywhere: 124-129 % at 100 hosts against 60 %, 192 % at 300 hosts, 448 % at 1000 hosts against 200 %. Extrapolating from 100 -> 300 -> 1000 hosts at poll 5/10/15 s, the
  gate would need about a further 2x reduction. The remaining database work is **not** mostly query execution: 516 s of statement time explain 1.9 of the 5.1 cores, so about 3 cores are outside
  `pg_stat_statements` (WAL and commit work of the `machine_tx_proofs` insert and audit append per request, per-request transaction setup, autovacuum). Not further attributed in this run.
* **Next bottleneck 1 (CronHub, not Webkit): the claim query's planning, 28 ms per call.** The old report said "the plugin's own claim query also costs 40 ms of planning". Reusing a generic plan (prepared statement, or restructuring the 6-join statement)
  is the next small CronHub-side change; it alone is 139 s of a 516 s sample.
* **Next bottleneck 2: the plugin concurrency limit.** At 1000 hosts there are about 200 requests/s against 64 plugin requests in flight (p95 about 0.9 s): by Little's law the limit is reached,
  and the surplus is answered `503 plugin_unavailable` (2 202 in normal+burst, all 503, 0 x 500, no breaker trip). Inferred, not separately instrumented. The previous report's F1 gate (3 of 4 pool connections for runner transactions per replica)
  also queues requests; its share was not separated. The F4 trigger (61 HTTP 500) did not occur this time: the 503 is now classified `unavailable` and did not trip the breaker, and no breaker event was observed, but F4 itself (no auto-recover) is unchanged in this build and was not re-tested.
* **F7 stays open** (I3 full pass at 24 h volume). Not re-run.
* D1 at 300 hosts (47 s) and at 100 on a loaded host: tick -> execution created p95 5-14 s (core job queue) plus a claim rate of one attempt per poll per host; a host with a burst, a fan-out and a steady job due in one minute needs several polls. Not a defect, a harness/protocol property (F8).

## 6. Attribution summary

| Change | Cause |
|---|---|
| DB CPU -60 to -66 % at 100 and 300 hosts, latency p95 -60 to -70 % at 100 hosts on 12 CPUs, 5 CPU database now passes all latency gates | #128 machine-auth planning fix (F3); confirmed by planning time 132 ms -> 0.02-2 ms |
| 1000 hosts no longer takes the plugin down; D4, D7, 401/403 now clean, C1-C6 pass | F4's trigger removed in practice (no HTTP 500, no breaker trip); plus F3. F4 policy itself unchanged |
| Rollback without cleanup keeps platform cron running | #128 scheduler unknown-row fix (F5) |
| Remaining 1000-host failures (latency 0.9-1.0 s, D2 94 %, D5 503s, R3 448 %) | DB CPU and plugin concurrency saturation, CronHub claim planning 28 ms per call, per-request write work; F1 gate share not measured |
| Not changed | F7 (incidents I3), F4 auto-recover, scope-lookup second connection (core `ScopeProvider`) |

## 7. Files

`results/2026-12-23-rerun-<run>/summary.md|json`, `resources.csv` (compose logs are gitignored), `results/2026-12-23-rerun-plan/planning-stats.txt`,
`results/2026-12-23-rerun-rollback*/snapshots/`, `results/2026-12-23-rerun-hostload/` (load samples and the run chain log). Runs without a quiet host are marked in section 2.
