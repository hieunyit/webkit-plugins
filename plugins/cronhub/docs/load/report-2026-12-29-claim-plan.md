# Claim statement cost and plan instability, 2026-12-29

Note (2026-12-28): historical report. The `runner_id IS NULL` branch and the backfill described below were dropped; migration 00037 makes `execution_attempts.runner_id` NOT NULL.

Follow-up of the 14 h soak (`report-2026-12-28-soak.md` 3.3 and 4.1, `results/2026-12-28-soak/claim-drift.md`). Reproduced on a
throwaway `postgres:16` (same major as the soak and CI; container `cronhub-claimflip-pg`, 2 CPUs), plugin migrations applied
by the repo's test helper (`testdb.Reset`), ledger seeded to the soak's final sizes (26 000 executions, 90 714 targets and
attempts, 300 runners, 34 jobs, one 300-attempt burst). pgx default `cache_statement` plus `SET LOCAL plan_cache_mode = auto`
(`plancache.go`), as in the plugin pool.

## Cause

1. **The cost follows the open work of all runners, not the runner's.** `cand` found the runner's queued/claimed attempts
   through `attempts_by_status (status, target_id)`: every queued or claimed attempt of every runner was read and its target
   probed by primary key to test `runner_id`. Cost is about 4 buffers per open attempt of the whole system, per call. The
   statement does 64 calls/s, so a burst (300 queued) or any stock of attempts that are never claimed (dropped hosts: a Manual
   attempt has no deadline) turns every poll into a scan of that stock. Measured at soak size, runner with at most one open
   attempt: 0 open attempts 8 buffers, 300 open 1 791 buffers (4.3 ms), 1 500 open 6 461 buffers (15 ms). This matches the soak's
   100 blocks per call (idle-ish) against 400-690 (hours with a stock of open attempts) and the 0.2 vs 1.2-2.6 ms execution.
2. **Planning 4-11 ms per call is the planner running on every call, i.e. the generic plan not adopted.** In `auto` mode a
   prepared statement is planned per call for five calls and then a generic plan replaces the custom ones only if its estimated cost
   is not above the average custom cost plus a per-relation planning charge. Here both plans are the same shape and their costs differ by
   about 1.5 % (624.6 custom, 633.8 generic at 22 k attempts), so the choice sits on a knife edge that statistics
   (autoanalyze samples a different share of `queued`, `ANALYZE` after a burst puts `queued` into the MCV list at 1.3-1.4 %) can
   push either way. Measured one custom plan: 9-13 ms planning in this container (soak: 4-11 ms); a reused generic plan 0.06-0.15 ms.
   The hypothesis of the soak report is therefore plausible and consistent, but the flip itself did not occur in my runs (below).
3. **Baseline growth**: the other access path the planner has for `cand` is the runner's target history
   (`targets_by_runner`, then one attempt probe per historic target), which grows with the never-pruned ledger (about 300
   targets per runner after 14 h, 100 blocks per call matches). I saw the planner choose the status path in every scenario, so
   this part is inferred from the soak numbers and the available index, not reproduced.

Not reproduced: a spontaneous generic/custom flip. A 25 minute simulation (300 runners polling once a second through the real
`claimQuery` with pgx, 8 connections, bursts, steady and fan-out runs, claim to running to finished with real updates,
autovacuum and autoanalyze on, ledger 94 k to 105 k attempts) stayed on the generic plan except for a few re-plans after each
autoanalyze (plans per call 0.001-0.002); idle windows cost 10-30 buffers and 0.08-0.12 ms, windows holding a burst 300-380
buffers and 1.1-2.0 ms. So the open-work effect is reproduced, the three multi-hour flips are not.

## Fix

Migrations `00032_attempt_runner.sql` (nullable `execution_attempts.runner_id`, catalog-only; open attempts backfilled),
`00033_attempt_runner_backfill.sql` (no transaction: 16 UUID-range `UPDATE`s give every remaining row its `runner_id`; as one statement 91 014 rows took
5.3 s here and rewrite the whole table once, so the table and its indexes grow until vacuum: no HOT updates; 200 000 rows measured at 8.6 s, 119 MB WAL, table 24 to 48 MB), `00034_attempts_open_by_runner.sql`
(`(runner_id, status) WHERE finished_at IS NULL`, CONCURRENTLY). The backfill must precede the statistics the planner reads:
with the finished history left NULL (`null_frac` about 0.996) the estimate for `runner_id IS NULL` is "almost every row" and
the plan goes back to history-sized shapes (measured below). The ledger insert and the load generator's incident seed set
`runner_id`.

`claimQuery` reads a `mine` CTE once: the runner's open attempts (`runner_id = $1 AND finished_at IS NULL`, `UNION ALL` the
`runner_id IS NULL` branch for rows written by a replica on the previous build). The candidate list, the unfinished list and the
lease count read `mine`; every target-runner check (`t.runner_id = $1`, `ot.runner_id = $1`), the outer re-check and the lock
clauses are unchanged, so a NULL row of runner A is offered to A only (test). Statement semantics are unchanged; the candidate
list no longer reads `attempts_by_status` and no CTE walks the runner's target history once the backfill has run.

After the last replica is upgraded the 00033 `UPDATE` should be run once more (old replicas may leave open rows with NULL), and
a later release should drop the NULL branch and set the column NOT NULL (README upgrade notes). Until then the NULL branch's
estimate depends on how many open NULL rows exist; with none it is one row.

## Before / after

Same seeded database (26 000 executions, 90 714 attempts and targets, 300 runners, 34 jobs; runner with at most about one
open attempt per scenario row, five for the 1 500 row), `EXPLAIN (ANALYZE, BUFFERS)`, last of six executions in one session,
`old` = origin/master statement, `v1` = the first version of this change (`OR runner_id IS NULL`, previous commit), `new` =
this commit. Buffers are the Limit node's shared hits. Custom plans pay 9-13 ms of planning each call; generic plans 0.05-0.17 ms
(planning does not depend on the statement version).

(a) History NULL, as after 00032 only (open rows backfilled):

| open attempts, all runners | old | v1 | new |
|---|---|---|---|
| 0 | 7 buf, 0.31-0.44 ms | 3 buf, 0.30-0.38 ms | 6 buf, 0.37-0.76 ms |
| 300 | 1 446 buf, 3.9-4.2 ms | 250 buf, 1.3-1.8 ms | 240 buf, 1.1-2.1 ms |
| 1 500 | 6 358 buf, 7.6-14.3 ms | 376 buf, 2.8-3.4 ms | 304 buf, 1.5-1.9 ms |

The plan under (a) is only partly good: the NULL branch is estimated at about 315 rows, so it reads the finished_at-only index
and `unf` hash-joins the runner's target history (about 200 of the 240 buffers). That is why 00033 is part of the fix.

(b) After 00033 (history backfilled, `VACUUM ANALYZE`):

| open attempts, all runners | old | v1 | new |
|---|---|---|---|
| 0 | 17 buf, 0.37-0.45 ms | 6 buf, 0.33-0.56 ms | 4 buf, 0.44-0.72 ms |
| 300 | 2 162 buf, 3.4-7.4 ms | 80 buf, 0.9-1.5 ms | 43 buf, 0.88-1.0 ms |
| 1 500 | 7 831 buf, 14.9-15.0 ms | 145 buf, 0.7-1.3 ms | 127 buf, 0.85-1.85 ms |

Generic and custom plans have the same shape (and buffers) in every row. The old statement scales with the open attempts of
every runner; the new one with the runner's own open attempts (the 127 buffers at "1 500" are about six open attempts of the
runner, not the whole system) and no longer with the ledger age.

## Tests

`TestClaimPlanStartsAtTheRunnersOpenAttempts` (`claim_plan_db_test.go`): 60 runners, 3 jobs, 8 000 executions of finished
history, ledger-written open attempts, `VACUUM ANALYZE`, no `enable_seqscan` setting; it prepares the statement, plans
`EXPLAIN EXECUTE` under `force_generic_plan` and asserts on the plan nodes under `CTE mine` (index scan on
`attempts_open_by_runner` with `runner_id = $1`), `CTE cand` (starts at `mine`, no `attempts_by_status`) and, after the 00033
statement (read from the migration file), `CTE unf` (no `targets_by_runner`). It runs in the history-NULL state and after the
backfill. `TestClaimNullRunnerAttemptIsOfferedOnlyToItsRunner`: an open attempt with NULL `runner_id` is offered to its runner
and never to another. Checked: the plan test FAILS against origin/master's `claimQuery` (swapped in locally; four assertion
failures at the history-NULL and after-00033 steps) and passes with this commit; the NULL-half test also passes on the old
statement (it guards the new branch, not the old behaviour).

## Limits

* One container, one shared host; absolute times indicative, buffers solid.
* The three spontaneous flips and the history-driven baseline growth were not reproduced (a 25 min, 300-runner simulation
  through the real statement stayed on the generic plan and showed only burst spikes). That planning of 4-11 ms per call is a
  non-adopted generic plan is consistent with the soak numbers but not observed as a flip. The fix removes the cost penalty of the
  choice (all plans now start at the runner's open attempts); a soak re-run is needed to confirm.
* Timings in (a) and (b) use a runner with 0-6 open attempts; a runner holding thousands of its own is still proportional to them.
* The cost of 00033 on a large ledger (every row rewritten) was measured only at 91 k rows; vacuum after it is the DBA's call.
* Not done: pruning, a deadline for Manual attempts, per-statement `plan_cache_mode`; mixed-fleet rolling upgrade not run
  (the NULL branch is covered by a unit test only); Down migrations not exercised beyond the guard's syntax checks.
