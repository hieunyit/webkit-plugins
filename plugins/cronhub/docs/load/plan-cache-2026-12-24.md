# CronHub plan cache: `plan_cache_mode=auto` in plugin transactions (2026-12-24)

Implements recommendations #2 and #8 of `db-profile-2026-12-24.md`. Webkit `76cd01513760eda734601e9965224473f2fd9528` (the `go.mod` pin), PostgreSQL 16, tree `origin/master` c15427e (before) against this change (after).

## 1. Change

* `backend/plancache.go`: `autoPlanTx` wraps a `module.TxRunner` so every transaction starts with `SET LOCAL plan_cache_mode = auto`. `hostTx` (machine and human request path, `txgate.go`) uses it, and `Plugin.Init` wraps `deps.Tx` once, so the dispatch and reconcile jobs, the incident passes, the read routes, the log download and the renewal sweep get it without touching those files. An already wrapped runner is not wrapped (or SET) twice.
* Why it works: Webkit sets `plan_cache_mode=force_custom_plan` as a startup parameter of every pooled connection (`platform/db`, G6), so statements were re-planned on every execution. `SET LOCAL` overrides the session value for the transaction only; it ends with COMMIT/ROLLBACK, so it never leaks into the pooled connection (tested) and Webkit's own queries keep their G6 behaviour.
* `core_api.machine_require` benefits: `Machines.RequireInTx` runs `SELECT core_api.machine_require($1)` on the plugin's own `pgx.Tx` (`core/auth/machine_tx.go`), the same session, so the plpgsql statement plans follow the transaction's setting. Not covered (outside the plugin transaction, still `force_custom_plan`): the scope provider lookups (`scope.go Get`, plugin pool autocommit), the machine credential lookup and the proof insert (host core pool). Together about 20 % of statement time in the profile; fixing them needs a Webkit change (transaction-aware scope provider, or no G6 on plugin pools).
* Heartbeat (#8): the three `UPDATE cronhub.runner_bindings ... IS DISTINCT FROM` statements (catalog, capabilities, profile) are one statement, `SET catalog, capabilities, profile WHERE runner_id AND (catalog IS DISTINCT FROM .. OR ..)`. Same result rows and same validation (all input is validated before the statement; a refused heartbeat writes nothing); two statements fewer per heartbeat.

## 2. Guard compatibility

`SET LOCAL plan_cache_mode` is allowed: `plan_cache_mode` is an ordinary user-settable GUC (PGC_USERSET), no superuser needed. The plugin SQL rules (`docs/guides/plugin-security-rules.md`, `tools/webkit-plugin/lib/check.mjs` SQL_RULES) refuse SET/RESET ROLE, SESSION AUTHORIZATION, RESET ALL, `search_path`, `set_config()`, `standard_conforming_strings`/`backslash_quote`, dynamic SQL; none matches. The runtime role/pool guards clamp statement, lock and idle-in-transaction timeouts only. The test suite runs the statement through the same transaction path on a pool created with the Webkit startup parameter.

## 3. Micro benchmark (planning count and time)

Throwaway PostgreSQL 16 (`pg_stat_statements.track=all`, `track_planning=on`), pool with the startup parameter `plan_cache_mode=force_custom_plan` (as Webkit), 500 heartbeat + 500 claim requests (nothing to run) through the real machine handler, `pg_stat_statements` reset after a 20-request warm-up. Three runs each.

| | statements | plans | planning time | execution time | plans / request | planning ms / request |
|---|---|---|---|---|---|---|
| before | 6 000 | 4 000 | 2 753 - 4 443 ms | 145 - 174 ms | 4.0 | 2.75 - 4.44 |
| after | 6 000 | **0** | **0 ms** | 160 - 184 ms | **0.0** | **0** |

(In this test the host call is a mock, so `machine_require` is not in the numbers; the claim query and the heartbeat statements are. Planning was 95-96 % of statement time before.)

## 4. Load, 300 hosts

`scripts/load.sh run --hosts 300 --poll 10s --duration 5m --warmup 1m --drain 1m --replicas 2`, `CRONHUB_LOAD_DB_CPUS=12`, project prefix `cronhub-plancache-`, 2 Webkit replicas, same machine, back to back (host shared with other agents, so single-run figures carry noise). Raw: `results/2026-12-24-plancache-before/`, `results/2026-12-24-plancache-after/`.

| | before | after |
|---|---|---|
| DB container CPU, cgroup `cpu.stat` sampled every 5 s over the measured window | 1.65 cores | 1.02 cores (-38 %) |
| DB container CPU, mean of `docker stats` in `resources.csv` over the same window (60 samples) | **1.76 cores** | **1.08 cores** (-39 %) |
| DB CPU, harness R3-cpu mean / p95 / max | 176 % / 322 % / 569 % | 108 % / 198 % / 220 % |
| claim p95 normal / burst (ms) | 74 / 155 | 51 / 63 |
| claim worst, normal class (ms) | 321 | 131 |
| heartbeat p95 normal / burst (ms) | 65 / 141 | 51 / 68 |
| 5xx / timeouts / 429 | 0 / 0 / 0 | 0 / 0 / 0 |
| D2 claimed inside the minute | 100 % | 100 % |

The reduction is smaller than the profile's diagnostic (-61 % at 300 hosts, all pools in `auto`) because the lookups outside the plugin transaction keep `force_custom_plan` (section 1).

Gates that fail in both runs, unchanged by this change: C1 (`drained=false`, caused by the shortened `--drain 1m`, as in the profile), D1 (burst queue drain p95 42 s before, 45 s after; not analysed here, the claim latency itself is far below it in both runs) and R3-cpu (mean over 60 % in both; reported for comparison).

The micro benchmark script is `results/2026-12-24-plancache-before/zz_bench_test.go.txt` (a temporary `_test.go` in package `backend`, run on the before and after trees).

## 5. Tests

`backend/plancache_test.go`: `SHOW plan_cache_mode` inside `hostTx` is `auto` on a pool whose default is `force_custom_plan`; the same for the Init-wrapped runner; the pool setting is unchanged afterwards, also after a rollback; a machine request succeeds on such a pool; heartbeat semantics (first write, identical heartbeat does not rewrite the row (xmin), each column changes alone, empty capabilities/catalog clear, missing profile clears it, refused heartbeats write nothing).
