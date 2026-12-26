# Claim statement cost and plan instability, 2026-12-29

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

Migrations `00032_attempt_runner.sql` (nullable `execution_attempts.runner_id`, catalog-only; open attempts backfilled) and
`00033_attempts_open_by_runner.sql` (`(runner_id, status) WHERE finished_at IS NULL`, CONCURRENTLY, own file). The ledger
insert sets `runner_id`. In `claimQuery`, `cand`, the `ua` list and the lease-count subquery start from
`(runner_id = $1 OR runner_id IS NULL) AND finished_at IS NULL`; the NULL half keeps attempts written by a replica still on
the previous build visible during a rolling upgrade (it is empty afterwards). Semantics, outer re-check and lock clauses are
unchanged. Cost is now the runner's own open attempts whatever the rest of the system holds, so the choice between generic and
custom no longer decides between a cheap and an expensive shape. Test: `TestClaimReadsOnlyTheRunnersOpenAttempts`
(`claim_plan_db_test.go`) checks `runner_id` is filled, the generic plan reads `attempts_open_by_runner` and not
`attempts_by_status`, and offers the right runner its attempt.

## Before / after (same data, same session, EXPLAIN ANALYZE, last of 6)

| open attempts (all runners) | before buffers / exec ms | after buffers / exec ms |
|---|---|---|
| 0 | 8 / 0.37-0.58 | 4 / 0.41-0.67 |
| 300 (one burst) | 1 791 / 4.3-4.4 | 51 / 0.83-1.56 |
| 1 500 | 6 461 / 15.3-15.5 | 144 / 1.20-1.67 |

Planning is unchanged by the fix (custom 10 ms, generic 0.07-0.15 ms): the fix removes the penalty of a bad choice, it does not
force the generic plan.

## Limits

* One container, one box shared with other work; absolute times are indicative, buffers are not.
* The flip and the history-driven baseline growth were not reproduced; the soak should be re-run (or `claim-drift` re-sampled) to
  see the three phases disappear. The lease count and `unf` still join `execution_targets` by primary key per open attempt.
* A migration step adds one nullable column and one partial index on the busiest table (no rewrite). Down drops both.
* Not done: pruning of the ledger, a deadline for Manual attempts, `plan_cache_mode` per statement.
* Table access for a runner with thousands of its own open attempts is still proportional to them.
