# Audit hash chain at 300 hosts (2026-12-28)

Does turning on Webkit's audit hash chain (`audit.tamper_evidence: hash_chain`) slow CronHub down at the pilot size? With the chain on, every audit
event is hashed under the row lock of `core.audit_chain_head`, one after the other across both replicas. A CronHub request does not wait for that lock:
`core_api.audit_append` puts the event in `core.audit_plugin_pending` inside the request's transaction, and Webkit moves it to the chain afterwards. So
the questions are whether that queue keeps up, and whether the extra work shows in the database or in the latencies.

Results: `results/2026-12-28-hash-chain-{none-1,hash-chain-1,hash-chain-2,none-2}/`. Thresholds unchanged ([thresholds.md](thresholds.md)); no gate
exists for the chain itself.

## 1. Verdict

**No measurable cost at 300 hosts.** The two runs with the chain on do not differ from the two runs without it by more than the runs of one mode differ
from each other.

- Every gate that was measured passed in all four runs: 42 with the chain off, 43 with it on (the chain adds one check), 0 failed, 8 not measured.
- With the chain on, all 6 870 and 6 966 events were hashed, with 0 broken links, 0 left in the queue and 0 quarantined.
- The queue kept up: never more than 2 events in it during the window, the oldest 6 ms old.
- Database CPU was 20 to 21 % on average with the chain and 19 to 20 % without. Claim p95 was 5 to 7 ms in every run.
- Taking the head lock took 0.04 to 0.05 ms on average and 6 ms at worst.

At this load the chain can be turned on for the pilot without changing its sizing. Section 4 lists what was not tested.

## 2. What was run

```
CRONHUB_LOAD_TAMPER_EVIDENCE=<none|hash_chain> CRONHUB_LOAD_DB_CPUS=4 CRONHUB_LOAD_WEBKIT_CPUS=2 \
  scripts/load.sh run --hosts 300 --poll 5s --duration 10m --warmup 3m
```

Four runs, each on a new database, in the order `none`, `hash_chain`, `hash_chain`, `none`, so that a drift of the machine does not fall on one mode.
Webkit v1.0.0, plugin 0361639, 2 replicas, `postgres:16`, the usual mix of 34 jobs. No replica restart: the script's default restart falls after the
window and is skipped.

The machine is small: 4 cores and 15 GB for the database, both replicas and the load generator (limits: 4 CPU for the database, 2 per
replica). Compare the four runs with each other, not with the earlier reports, which used 16 cores.

## 3. Results

Measured window of 10 minutes per run. Latencies are p50 / p95 / p99 / max in ms, seen by the client.

| | none 1 | hash_chain 1 | hash_chain 2 | none 2 |
|---|---|---|---|---|
| Window (UTC) | 02:46 to 02:56 | 03:02 to 03:12 | 03:17 to 03:27 | 03:33 to 03:43 |
| Checks passed / failed / not measured | 42 / 0 / 8 | 43 / 0 / 8 | 43 / 0 / 8 | 42 / 0 / 8 |
| claim, normal | 4 / 5 / 7 / 25 | 4 / 6 / 7 / 38 | 4 / 5 / 7 / 27 | 4 / 6 / 8 / 37 |
| claim, burst | 4 / 6 / 8 / 38 | 4 / 7 / 10 / 29 | 4 / 6 / 8 / 28 | 4 / 7 / 10 / 38 |
| start, normal | 6 / 8 / 9 / 14 | 5 / 8 / 10 / 10 | 5 / 8 / 11 / 17 | 5 / 8 / 11 / 22 |
| start, burst | 5 / 9 / 15 / 24 | 7 / 12 / 19 / 36 | 6 / 10 / 14 / 22 | 6 / 12 / 17 / 31 |
| result, normal | 7 / 10 / 14 / 21 | 7 / 10 / 12 / 14 | 6 / 10 / 13 / 19 | 6 / 11 / 14 / 16 |
| result, burst | 6 / 9 / 13 / 18 | 8 / 14 / 21 / 31 | 6 / 10 / 14 / 22 | 7 / 12 / 18 / 21 |
| heartbeat, normal | 4 / 5 / 6 / 12 | 4 / 5 / 6 / 24 | 3 / 5 / 6 / 26 | 4 / 5 / 7 / 32 |
| heartbeat, burst | 3 / 5 / 6 / 40 | 4 / 6 / 8 / 25 | 4 / 5 / 6 / 14 | 4 / 5 / 7 / 30 |
| Database CPU % (mean / p95 / max) | 19 / 31 / 73 | 21 / 32 / 99 | 20 / 39 / 85 | 20 / 34 / 83 |
| Replica 1 CPU % | 9 / 12 / 27 | 9 / 12 / 33 | 9 / 14 / 25 | 9 / 13 / 28 |
| Replica 2 CPU % | 9 / 15 / 20 | 9 / 15 / 27 | 9 / 14 / 25 | 9 / 14 / 31 |
| `audit_append` (mean ms / max ms / calls) | 0.60 / 4 / 3093 | 0.69 / 6 / 3094 | 0.63 / 4 / 3096 | 0.68 / 5 / 3094 |
| Insert of the event, chain off | 0.12 / 1 / 3094 | - | - | 0.14 / 3 / 3095 |
| Insert of its personal data, chain off | 0.19 / 1 / 3094 | - | - | 0.22 / 2 / 3095 |
| `LockChainHead` | - | 0.05 / 4 / 2901 | 0.04 / 6 / 2958 | - |
| `AppendChainedEvent` (event, personal data and head) | - | 0.34 / 5 / 3095 | 0.31 / 4 / 3097 | - |
| Queue (max events / oldest ms) | 1 / 4 | 2 / 6 | 2 / 6 | 2 / 5 |
| WAL written, MiB | 29.1 | 29.8 | 30.0 | 29.2 |
| Slowest burst drained in (D1, limit 30 s) | 14.0 s | 16.5 s | 15.4 s | 14.7 s |
| Claimed inside the minute (D2) | 100.00 % (1311 of 1311) | 100.00 % (1311 of 1311) | 100.00 % (1337 of 1337) | 100.00 % (1366 of 1366) |
| 5xx, transport failures, 429 | 0 | 0 | 0 | 0 |

`audit_append` runs inside CronHub's requests and only fills the queue. The other statements are Webkit's work after it: one statement writes the event,
its personal data and the new head with the chain on, two write the event and its personal data with it off.

Outside the window, the once-a-second sampler caught three moments with backends waiting for the head row, all in the first two seconds of a minute:
4 waiters for up to 8 ms in the first run with the chain on, 1 waiter for 0.5 ms and 1 for 4 ms in the second. The queue held 2 or 3 events then.

## 4. What this does not show

- **No ceiling.** The mix writes about 5 audit events per second. The rate at which the chain becomes the bottleneck was not looked for.
- **300 hosts only.** 1 000 hosts were not run with the chain on; this machine is too small for that.
- **Ten minutes.** Nothing here covers the growth of the audit tables over days, or a replica restart with the chain on.
- **Links, not keys.** Check A1 proves that every event has a hash and points at the hash before it. It does not recompute the HMAC. That is the job of
  Webkit's `audit-verify` command, which is not in v1.0.0 and was not run against these databases.
- **Most lock waits are missed.** They last milliseconds and are sampled once a second. The maximum of `LockChainHead` in the table is the better figure
  for the worst wait inside the window.
