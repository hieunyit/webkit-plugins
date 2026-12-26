# CronHub CH14 E1: `limits.db_pool: 8` at 1 000 hosts (2026-12-25/27)

Webkit pin `cab60665d1f3c365026df46d9708bd38b2e1e0de` (unchanged). Plugin commit `575e564` adds `limits.db_pool: 8` to `plugin.yaml` on top of the pin PR #73 branch and the loadgen fix `69ba18f` (runners return to their home replica after a chaos restart). Thresholds unchanged ([thresholds.md](thresholds.md)); 300-host runs use the 100-host gates. The results are in `results/2026-12-27-e1-*` (the runs happened on 2026-12-25 from 18:32 to 20:41 local time +07, 11:32 to 13:41 UTC; the date in the names is the planned date).

## 1. Verdict

1. **E1 removes D5 and D6 at 1 000 hosts.** Two E1 runs: **D5 0 and D6 0 in both** (UI failures 0), against **528 5xx and 3 UI failures in the pool-4 baseline of the same harness and loadgen** (`base1000`) and 588 / 2 653 in rerun5 (that loadgen did not return runners home after a restart, so its D5 was overstated). No concurrency rejection at all inside the measured window of either E1 run; the baseline had 1 532 in the window (cap 64 per replica reached in each 5-minute burst, in-flight peak 107-127 across the two replicas).
2. **E2 was not needed and was not applied** (the rule: only when D5 or D6 still fail). `limits.concurrency` stays at the tier default 64.
3. **One caveat: the first synchronized tick of a cold stack still reached the cap with pool 8.** In `run1000a` the first 5-minute tick fell in the warm-up (11:35 UTC, two minutes after the bootstrap): 5 164 503 `concurrency` rejections in that minute, in-flight 64 per replica, plugin pool 14 of 16 acquired. It is outside the measured window, so D5 does not count it, and the 58 fast-host `missed` attempts that make **D2 99.03 % (FAIL) in run1000a** are consistent with that tick (there is no per-attempt split of the misses by minute, so the attribution is not proven). The three bursts inside the window of the same run (11:40, 11:45, 11:50) peaked at 20, 12 and 22 in-flight per `poolstat-allminutes.txt` (at most 22) with no rejection. `run1000b` had no warm-up tick (its first tick came 43 s after the bootstrap) and D2 is 100 %. The cause of the cold tick (runners in phase after the bootstrap, cold plan and connection state) is not established; it matters for a cold start of the whole fleet after an outage. E2 (`limits.concurrency` 96-128) would be the lever; it is an owner decision, not applied.
4. **R3 at 1 000 hosts is unchanged** (189 % and 200 % against the 200 % limit; baseline 197 %, rerun5 200 % / 203 %), as expected: the pool size changes queueing, not cost per request (6.0-6.5 ms, 2.2 commits per request, 9.2 statements per request in all of them). `run1000b` is 200 % by rounding and counts as a failure of the gate, as in rerun5.
5. **Latency in the burst class falls sharply** (machine p95/p99 in the burst: baseline 46 / 315 ms, E1 27 / 57 and 22 / 41 ms; rerun5 151 / 337 ms). Normal class is unchanged (18 / 25 ms).
6. **300 hosts: no regression in correctness or latency** (run300: 42 pass / 1 fail / 3 n.m., D2 100 %, D5/D6 0; only R3 fails). R3 at 300 hosts is 88 % with pool 8 against 83 % with pool 4 in the same chain (limit 60 %; rerun5 55-78 %, same gate failing, spread of 20+ points between runs). 9.2 against 8.9 ms per request is inside the run-to-run spread; no conclusion about a pool-8 cost is drawn from n = 1 each.
7. **Admin re-approval is required** (section 4).

## 2. Runs

Identity: 16 vCPU / 31 GB host, replicas 3 CPU / 2 GB, PostgreSQL 16 12 CPUs / 6 GB, `max_connections` 200, project `cronhub-e1-<label>`, ports random and verified with `docker port` (`ports-verified.txt`), harness = rerun5 `run.sh` (copy in `results/2026-12-27-e1-tools/`, only paths and project name changed) with the core.jobs dump. Quiet-host gate before every run: load1 below 3 for 15 checks of 20 s, no qemu, no `cronhub-vm-*`, no foreign stack (waited 300-1 460 s). `webkit_plugin_db_pool_max{plugin="cronhub"}` is 8 on both replicas in the E1 runs and 4 in the baseline: the manifest value is the effective one without a core change.

```
JOBDUMP=1 run.sh run1000a|run1000b run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"   # E1
JOBDUMP=1 run.sh run300 run --hosts 300 --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"            # E1
chain-base.sh: the same tree with the db_pool line removed (restored from git afterwards): base1000, base300                              # baseline, pool 4
```

| Run | Pool | Pass / fail / n.m. | Failed gates | host load1 mean |
|---|---|---|---|---|
| run1000a | 8 | 44 / 1 / 1 | D2 99.03 % (consistent with the warm-up tick, point 3 of the verdict) | 11.4 |
| run1000b | 8 | 44 / 1 / 1 | R3 200 % (limit 200 %) | 9.5 |
| base1000 | 4 | 43 / 2 / 1 | D5 528, D6 3 UI | 5.9 |
| run300 | 8 | 42 / 1 / 3 | R3 88 % (limit 60 %) | 3.0 |
| base300 | 4 | 42 / 1 / 3 | R3 83 % (limit 60 %) | 2.5 |

The E1 1 000-host runs had a busier host than the baseline (other agents building and testing at the same time, load1 mean 9.5-11.4 against 5.9; rerun5 6.3). The DB cgroup cores are 1.78 and 1.91 against 1.90 for the baseline, so R3 was not visibly inflated by it, but the comparison is not at equal host load.

## 3. Numbers

Latency is the n-weighted mean of the per-op p95/p99 of the machine operations (claim, heartbeat, start, renew, check, result), an approximation (per-op values in `summary.md`). D1 is the last claim of a synchronized tick, fast hosts (limit 60 s at 1 000 hosts, 30 s at 300). Pool columns are from the 5 s scrape of both replicas: in-flight and acquired are sums over the two replicas (pool 8: 16 connections, pool 4: 8; concurrency cap 64 each = 128), waits are `webkit_db_pool_wait_count_total` / wait seconds over the measured window.

| | rerun5 run1000 (pool 4, old loadgen) | **base1000** (pool 4) | **run1000a** (pool 8) | **run1000b** (pool 8) | base300 (4) | run300 (8) |
|---|---|---|---|---|---|---|
| D5 (5xx, normal+burst) | 588 | **528** | **0** | **0** | 0 | 0 |
| D6 (401/403, UI failures) | 0 / 3 | 0 / 3 | **0 / 0** | **0 / 0** | 0 / 0 | 0 / 0 |
| D2 (fast hosts in their minute) | 100.00 % | 100.00 % (6 052) | **99.03 %** (5 941 of 5 999) | **100.00 %** (5 987) | 100.00 % | 100.00 % |
| D1 p50 / p95 / max (s) | n/a / 33.1 / n/a | 20.0 / 26.3 / 28.5 | 19.9 / 59.6 / 59.6 (incl. warm-up tick) | 18.6 / 22.1 / 23.1 | 14.8 / 19.6 / 20.6 | 16.7 / 20.7 / 21.3 |
| R3 docker mean / DB cores | 200 % / 1.91 | 197 % / 1.90 | 189 % / 1.78 | 200 % / 1.91 | 83 % / 0.79 | 88 % / 0.81 |
| requests per s, DB ms per request | 293, 6.5 | 294, 6.5 | 295, 6.0 | 295, 6.5 | 88, 8.9 | 89, 9.2 |
| machine p95 / p99 normal (ms) | 21 / 35 | 18 / 26 | 18 / 25 | 18 / 25 | 14 / 19 | 15 / 21 |
| machine p95 / p99 burst (ms) | 151 / 337 | 46 / 315 | 27 / 57 | 22 / 41 | 35 / 81 | 28 / 42 |
| machine p95 / p99 recovery (ms) | 130 / 307 | 74 / 306 | 20 / 31 | 23 / 42 | 17 / 26 | 17 / 27 |
| concurrency rejections in the window | 3 098 | 1 532 | **0** | **0** | 0 | 0 |
| peak in-flight (both replicas) | 122 | 127 | 22 | 20 | 8 | 6 |
| plugin pool: max acquired / size (both replicas) | 7 / 8 | 7 / 8 | **14 / 16** | **15 / 16** | 4 / 8 | 6 / 16 |
| pool waits in the window (count, seconds) | 504, 1.65 | 167, 0.82 | 68, 0.60 | 62, 0.36 | 39, 0.25 | 9, 0.31 |
| pool waits in the burst minutes (count) | n/a | 0-29 per burst | 40 / 1 / 12 | 17 / 0 / 0 | n/a | n/a |
| PostgreSQL connections, max of 200 | 33 (runbook 2.4, db-profile) | 36 | 43 | 43 | 35 | 42 |
| audit_plugin_pending max (backpressure at 200) | 6 | 6 | 12 | 14 | n/a | 2 |

Reading:
- With pool 4 the gate has 3 slots per replica. In every burst minute the in-flight count went to the cap (107-127 of 128) while only 6-7 of 8 connections were in use and the pool recorded almost no waits: the requests waited **in front of the gate**, not in the pool, and the Webkit cap turned that queue into 503s. With pool 8 (7 slots) the same bursts peaked at 20-22 in-flight, with 14-15 of 16 connections busy and 0-40 pool waits per burst totalling under 0.15 s.
- Connections: +7 PostgreSQL backends at 1 000 hosts (36 against 43 of 200), 22 % of `max_connections`, far below the 80 % gate. The plugin takes 16 of them at full use.
- The cost per request does not move, so E1 does not buy R3 headroom; it buys burst latency and removes the 503s.
- The baseline shows the same pattern the rerun5 report described, now with the loadgen fix: D5 528 (about 500 per burst, 3 bursts in the measured window) rather than 588 / 2 653, so the fix mattered for run1000x (2 653) and little for run1000 (588 against 528).

## 4. Approval, operator steps (checked against Webkit `cab6066`, read-only)

- `limits` is part of `PluginManifest.ApprovalHash` (`go/module/plugin.go`: `approvalDoc.Limits PluginLimits`), the same hash as the capabilities, and the stored `approved_capabilities_hash` is compared with it (`go/internal/plugins/caps.go`). So **adding `limits.db_pool: 8` changes the hash: after the deploy CronHub is `pending_approval` and a super admin must re-approve it in Admin > Plugins** (or the deploy snapshot must carry the new hash). The same happened with `job_workers: 3`.
- While it is pending the plugin is gated and serves nothing (the runner API and jobs are refused). The core default limits (`ApplyApproval`: pool 4, concurrency 64) matter only for a pod that starts while the plugin is pending and is approved later without a restart. Rolling back needs another approval.
- **Approval does not resize a running pool.** `ApplyApproval` is the only recompute of `p.Limits` and runs only at startup (`go/webkit/plugins.go` lines 125 and 271, after `Refresh` / `Prepare`); the pool is built once in `initPlugin` from `p.Limits.DBPool` (line 310) and CronHub's gate sizes itself from the live pool `MaxConns` (`backend/txgate.go`). So after an upgrade lands `pending_approval`, approving in Admin > Plugins leaves running pods at pool 4 and 3 gate slots (and Admin shows `db_pool` 4) until they are restarted. **After the approval, roll the Webkit replicas one at a time, then check `webkit_plugin_db_pool_max{plugin="cronhub"}` = 8 on every replica.** The lab did not exercise this path: its pods started with pool 8 at startup.
- Exception, the deploy's approval snapshot: with `approval_mode: git` (the default of an isolated plugin) the build embeds the committed `plugins.capabilities.json` (`webkit-plugin sync`). `Prepare` (`go/internal/plugins/plugins.go` `reconcile`, `approval.go` `GitApproved` / `gitApprove`) approves the plugin in the database when the snapshot entry hashes equal to the compiled manifest, and runs before `ApplyApproval` (`go/webkit/plugins.go:271`) and before `initPlugin`. Pods then start with pool 8 and need no restart. The pilot does not use this path (runbook G4).
- The effective pool is `min(limits.db_pool, plugins.max_db_pool)`; the Webkit default ceiling is 8 (`go/platform/config/keys.go`), so E1 needs no core change. An operator who lowered `plugins.max_db_pool` below 8 gets the lower value (check the metric `webkit_plugin_db_pool_max{plugin="cronhub"}`).
- With `plugins.provisioning: external` the generated role script (`server migrate --plugin-sql`, `go/internal/platform/pluginiso/external.go`) sets the plugin role's `CONNECTION LIMIT` to pool x `plugins.max_pods` + 2, which is 82 for pool 8 and the default 10 pods (42 for pool 4). **Order matters:** at migrate time `pluginDBPool` (`go/webkit/plugin_iso.go`) uses the manifest value 8 whatever the approval state, and `verifyExternal` (`pluginiso/provision.go`, `external.go`) fails `server migrate` with `CONNECTION LIMIT 42, want at least 82` while the role is still at 42. So: `server migrate --plugin-sql` (regenerate the script), the DBA runs the script, `server migrate`, deploy, approve, rolling restart of the replicas. `webkit_plugin_db_pool_max` and `webkit_db_pool_*{plugin="cronhub"}` show the real size and the waits.
- README and pilot runbook (2.2, 2.4, P4) carry these steps. **E4:** the pilot sets Webkit `plugins.breaker.cooldown: 1m` (env `WEBKIT_PLUGINS_BREAKER_COOLDOWN=1m`); defaults at cab6066 `keys.go:181-187`: threshold 20, window 1m, cooldown 5m doubling to `max_cooldown` 1h, `reset_after` 30m, `max_recoveries` 5, `auto_recover` true. It is runbook checklist item P12 and a README operator note; not measured here (no host stall occurred in these runs, see below).

- The budget grows by 4 connections per Webkit pod (4 to 8; 8 for CronHub per pod). `serve` refuses to start when the planned budget (`go/webkit/budget.go` `Check`: `db.expected_replicas` x per-pod connections + `db.reserved_conns` against `max_connections` or the app role limit) exceeds 100 %; the startup log line `db connection budget` shows the plan.

## 5. Not covered, open

- E4 was documented, not exercised: none of the five runs had a host stall or a breaker trip (no `circuit breaker` line, `server-logsummary.txt`).
- The cold-start tick (verdict 3): one occurrence in five runs, in the one run whose first tick fell two minutes after the bootstrap; the baseline's first tick fell at the bootstrap and had 331 rejections. A repeat with the first tick placed two minutes after the bootstrap, with and without E2, would settle whether `limits.concurrency` 96-128 is worth its approval. Not run.
- R3 at 300 hosts (83-88 %) is far above the 60 % gate in both pools; the gate was already failing in rerun5 (55-78 %).
- Not measured: R2 growth, rollback drill, 30-minute windows, poll 2 s, HA kill (the HA runs of rerun5 are unaffected by the pool size and were not repeated).
- `compose.log` (150 MB per run, written when a gate fails) and the raw server logs were not kept; `server-logs.log.gz` has the filtered lines and `server-logsummary.txt` the per-message counts, as in rerun5. `samples.jsonl.gz` is the 5 s DB sampler.

## 6. Files

`results/2026-12-27-e1-{run1000a,run1000b,run300,base1000,base300}/`: `summary.md|json`, `command.txt`, `host-before.txt`, `hostload.log`, `load.log`, `resources.csv`, `analysis.txt`, `groups.md`, `plugin-metrics.jsonl` (plugin series incl. `webkit_plugin_db_pool_*` and `webkit_db_pool_*{plugin="cronhub"}`), `poolstat.txt` (measured window) and `poolstat-allminutes.txt` (per minute with rejections, waits or 12+ connections), `audit-pending.csv`, `server-logs.log.gz`, `server-logsummary.txt`, `ports-verified.txt`, `samples.jsonl.gz`, `settings.txt`, `gucs-applied.txt`, `core-jobs.csv`, `job-schedules.csv`, `replica-startedat.log`, `exec-lag-by-minute.csv`. The `plugin_sha` of `summary.json` carries `+dirty` because the results were written into the plugin tree while the runs were going on. `results/2026-12-27-e1-tools/`: `run.sh`, `chain.sh`, `chain-base.sh`, `poolstat.py` (the analysis scripts of `2026-12-26-rerun5-tools` were used unchanged). No secrets (throwaway harness credentials, as before).
