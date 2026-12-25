# CronHub D2 re-check after the Webkit pin bump to c20e969 (2026-12-25)

Short re-check of the pilot blocker **D2** (in-minute claim >= 99.5 %) and of late job starts, after bumping the Webkit pin from 3433d0d to
c20e969 (Webkit PR #178: a worker that gets a job's Redis stream entry waits for a briefly locked row instead of skipping it, and an unclaimable entry is
released for re-publish after 1 s instead of after the redispatch window). Baseline: [report-2026-12-25-rerun4.md](report-2026-12-25-rerun4.md), section 7.
Thresholds unchanged ([thresholds.md](thresholds.md)); 300-host runs use the 100-host gates. No product code changed; the tree is master 96a6df1 plus the pin bump commit.
Results: `results/2026-12-25-recheck-c20e969-{run300,run100,ha300}/`, tools (copied from rerun4, wait-for-quiet-host removed, `jobs_lag.py` extended to `cronhub.archive_reconcile` and a > 2 s count): `results/2026-12-25-recheck-c20e969-tools/`.
`compose.log` (replica logs) of each run was not kept. Runs happened 2026-12-25 07:41 - 08:38 local (+07).

## 1. Verdict

**D2 is back at 99 % or better at the pilot profile: 300 hosts 100.00 % (rerun4: 52.25 %), 100 hosts 100.00 % (100 %).** In the two core.jobs dumps (300 and 100 hosts, 35 minutes)
**no `cronhub.dispatch`, `cronhub.incidents` or `cronhub.archive_reconcile` job started more than 0.1 s after it was created: 0 late starts of 35 + 35 + 8 runs** (rerun4: `cronhub.incidents` 7 of 21 and 3 of 17 started 60-120 s late; dispatch 0-2 of 17-21, up to 181 s).
Jobs are created at the minute + 0.25-0.29 s and started 0.011-0.03 s later (p95), as designed. This confirms that the one-tick-late start of section 7 of the rerun4 report is gone with PR #178.

**HA 300 (replica kill) fails D2 at 98.05 % (1 411 of 1 439), but not through a late start.** Every job was created and started on time (0 of 37 late). Mechanism (verified from `core-jobs.csv` and the chaos log):
- Attempt 1 of the 01:27 `cronhub.dispatch` (started 01:27:00.263) ran on `webkit2`, which the chaos plan killed at 01:27:00-01:27:01.
- The 01:28 dispatch on `webkit` (1.17 s, against the usual ~0.6 s) caught up and recorded as `missed` every 01:27 tick that the killed attempt had not committed (`control_scheduler.go` marks ticks before the current minute as missed). That is the 34 `missed` attempts.
- Attempt 2 at 01:32:20 came from Webkit's fixed 5-minute job lease (`LeaseDuration: 5 * time.Minute`, `jobs.go:1171` at c20e969, reclaimed every 15 s); it probably found nothing left to do.
- The loss is bounded to one minute per collision: C1-C6 pass, 0 absent ticks, 0 duplicates, and dispatch is normal from the next minute.

This is a different mechanism from the rerun4 blocker (a late start); it is a core lease-reclaim window, not a CronHub or PR #178 effect. The kill-at-the-tick-second chaos plan makes the collision likely when the host is slow (dispatch run time p50 0.61 s here, 0.28 s in rerun4). Not repeated.
Proposed HA criterion (for the owner): per replica kill, at most one minute of central ticks lost, all recorded as `missed`, no silent loss, no duplicates, and normal dispatch from the next minute. HA 300 meets it; against the existing D2 gate (99.5 %) it is a FAIL.

Retries: run300 (00:53) and run100 (01:10) each had one `cronhub.dispatch` on attempt 2 after a ~2 s retry backoff; it landed inside the minute, so D2 was unaffected. The same happened in rerun4. The cause is unknown (`compose.log` was not kept). **Follow-up.**

## 2. D2 and late starts, before (rerun4, Webkit 3433d0d) and after (Webkit c20e969)

| Run | D2 before | D2 after | `cronhub.dispatch` started > 2 s late, before | after | `cronhub.incidents` > 2 s late, before | after | `cronhub.archive_reconcile` > 2 s late, before | after |
|---|---|---|---|---|---|---|---|---|
| 300 hosts / 5 s (pilot profile) | 52.25 % (no dump, tick-to-created p95 62 s) | **100.00 %** (1 091 of 1 091) | not measured | **0 of 16** | not measured | **0 of 16** | not measured | **0 of 4** |
| 100 hosts / 5 s | 100 % | **100.00 %** (516 of 516) | 0 of 21 | **0 of 19** | 7 of 21 (60 s x 6, 120 s x 1) | **0 of 19** | 0 of 4 | **0 of 4** |
| HA 300 / 5 s (kill and start) | 96.04 % | **98.05 %** FAIL (1 411 of 1 439; one dispatch run killed with its replica, see section 1) | 1 of 17 (60 s) | **0 of 17** started late (one run lost to the kill, 320 s, attempt 2) | 3 of 17 | **0 of 17** | 2 late (60.5 s) | **0 of 3** |

Late-start values (`created -> started`) after the bump: dispatch p95 0.023-0.028 s, incidents p95 0.022-0.056 s (max 0.1 s), archive_reconcile p95 0.017-0.032 s. Minute to created 0.25-0.30 s in every run.
Late-start counts come from `core-jobs.csv` of each run (`jobs_lag.md` in each result directory); reproduce with `python3 -I results/2026-12-25-recheck-c20e969-tools/jobs_lag.py <dir>`.

## 3. Gate table

| Gate | 300 / 5 s (100-host gates) | 100 / 5 s | HA 300 / 5 s |
|---|---|---|---|
| C1-C6 | PASS | PASS | PASS (0 absent ticks) |
| L1-L4 normal / burst / recovery | PASS (claim p95 23 / 35 / 25 ms; start/renew/check 50 / 85 / 236 ms; result 59 / 84 / 197 ms) | PASS | burst PASS, recovery PASS; **normal NOT MEASURED** (no normal-class samples, the kills fall in the windows) |
| UI U1-U3 | PASS (<= 25 ms p95) | PASS | PASS |
| D1 drain p95 (30 s) | PASS 18.7 s (rerun4 18.6 s) | PASS 19.7 s (19.9 s) | PASS 20.1 s (21.5 s) |
| **D2** >= 99.5 % | **PASS 100.00 %** (52.25 %) | **PASS 100.00 %** | **FAIL 98.05 %** (96.04 %) |
| D3, D4 | PASS, PASS | PASS | PASS |
| D5 5xx + transport (0), D6 401/403 + UI failures (0) | PASS 0, PASS 0 | PASS | PASS 0, PASS 0 |
| D7 | PASS | PASS | PASS |
| R1 Webkit CPU | PASS (mean 32 % and 27 %) | PASS | PASS |
| R2 RSS | PASS <= 66 MiB; growth NOT MEASURED | n.m. | n.m. |
| **R3** DB CPU mean (60 %) | **FAIL 70 %** (rerun4 73 %, quieter host): fails consistently, not only host noise; the owner has accepted 73-79 % for the pilot with monitoring | PASS 32 % (39 %) | **FAIL 72 %** (79 %); same, accepted for the pilot with monitoring |
| R3 connections, R4, R5 | PASS (<= 36 of 200; no panic/deadlock; slowest mean 1.8 ms) | PASS | PASS |
| H2-H4 | - | - | PASS (survivor x2.07 on the first kill, 0 -> 81.3 req/s on the second; single owner; 0 renewal 4xx) |
| Totals | 42 passed / 1 failed / 3 not measured | 43 / 0 / 3 | 32 / 2 / 10 |

## 4. Host conditions (caveat)

The host was busy during all three runs: the QEMU VM lab (`cronhub-vm-rocky8`, a qemu process the whole time) and other agents' builds and test containers. The rerun4 driver waits for load1 < 3 and no qemu; this re-check did **not** wait, as instructed.
`hostload.log` / `host-before.txt` of each run; `results/2026-12-25-recheck-c20e969-tools/` (`hoststat.py`).

| Run | load1 / idle before | load1 mean / max during | idle CPU mean / min during | qemu |
|---|---|---|---|---|
| run300 | 9.08 / 73 % | 15.2 / 33.0 | 47 % / 1 % | yes |
| run100 | 8.17 / 72 % | 14.4 / 42.6 | 53 % / 3 % | yes |
| ha300 | 9.34 / 58 % | 8.4 / 19.9 | 58 % / 3 % | yes |

Rerun4 had load1 means of 3.0-5.5 at 100-300 hosts and no qemu. Load1 is above 4 in every run here, so the latency gates are marked noisy and R3 numbers are less precise (R3 at 300 hosts failed at 73 % in rerun4 on a quiet host, so its failure is not host noise): the DB container competes with 16+ other runnable processes (R3 70 % and 72 % at 300 hosts, 32 % at 100 hosts).
The latency gates passed regardless (p95 <= 236 ms in every class), so the noise did not hide a failure there. D2 and late starts are timing-based inside the stack (jobs created and started at fixed offsets from the minute), and were still on time with load1 up to 42, which makes the on-time result stronger, not weaker; only the HA run's lost dispatch (section 1) is a host-timing coincidence.
The comparison with rerun4's R3 (73 % / 39 % / 79 %) is not like for like for the same reason.

## 5. What is not covered

- 1000 hosts (R3, D5, D6 at that size) were not run; the rerun4 verdicts for 1000 hosts stand except for the D2 mechanism above.
- HA 300 was run once; the lost dispatch run is one event, so the 98.05 % is not a rate. A repeat on a quiet host, or a kill plan offset from the minute boundary, would tell whether it recurs.
- The job worker cap is 3 in master (`limits.job_workers 3`, PR #42); rerun4 ran with 2. **This confounds attributing the D2 recovery solely to Webkit PR #178**: a higher worker cap alone removes the cap-skip path of rerun4 section 7. The two were not separated (no run of c20e969 with `job_workers` 2, no run of 3433d0d with 3).
- Per-attempt `missed` attribution to minutes was not recomputed from the ledger; the link between the 34 `missed` attempts and the 01:27 dispatch run is by timing and counts, not by a ledger query.
