# Claim query planning cost, 2026-12-24

> **Historical (2026-12-28):** the claim's `long_run/1` = 3600 rule described here was removed (#108; the server no longer gates on `long_run/1`); this report is kept as the measurement record.

Follow-up of CH14 rerun finding "next bottleneck 1": the runner claim statement (`claimAttempt`, `backend/control_machine.go`)
cost 28.2 ms of planning per call at 1000 hosts (4 928 calls, 47 % of all planning time in `report-2026-12-23-rerun.md`).

## Root cause

* The statement joined nine relations in one search (attempts, targets, executions, revisions, jobs, bindings, scope settings,
  online claims, plus the busy-check subquery over attempts and targets). Executions, targets and attempts carry five to six
  indexes each, so every call paid for the join-order search and for the path set of each relation.
* Nothing helped by caching: the plugin pool uses the host default `db.query_exec_mode = cache_statement` (Webkit
  `platform/config/keys.go`, passed to every isolated plugin pool by `pluginiso`), so pgx prepares the statement once per
  connection. PostgreSQL still re-plans it with the bound runner id for the first five executions and keeps a custom plan
  whenever the generic plan is not cheaper. For the old shape the generic plan is not cheaper (it cannot use the runner id
  to start from the runner's targets), so it never switched: `pgbench -M prepared` and `-M extended` were identical (1.6 s,
  5.0 vs 5.1 tps, 8 clients).
* The old shape was also fragile at execution: on the seed below the planner started from all jobs and revisions and probed
  100 000 executions (about 400 ms, 400 k buffers per call) instead of starting from the runner.

## Change

One statement, split by a materialized candidate list (`WITH cand AS MATERIALIZED`): `cand` is the keyed part (the runner's
targets joined to their `queued`/`claimed` attempts and to the execution), the outer query reaches revision, job, binding,
scope settings, online claim and the attempt itself by primary key. Semantics are unchanged: same predicates, same
`ORDER BY e.created_at,a.id LIMIT 1 FOR UPDATE OF a,j SKIP LOCKED FOR SHARE OF s SKIP LOCKED`, same busy check, long_run/1 =
3600 rule, cap rule, Local exclusion, generation test. The outer query repeats the status/lease/schedule predicate on
purpose: `cand` is read from the statement snapshot, and when FOR UPDATE finds the row changed by a transaction that
committed after that snapshot, PostgreSQL re-evaluates the outer plan with the locked tables at their latest version and the
other tables as already read. Without the repeat the stale candidate passes and the runner is offered (or replayed) an
attempt that is no longer queued or claimed for it. `clock_timestamp()` is evaluated in `cand` and again in the outer query;
the outer one is never earlier, so it is the stricter. No migration (the existing `targets_by_runner` and `execution_attempts_target_id_attempt_no_key` indexes serve the
keyed part), so ADR section 12 numbering is unchanged (B3 keeps 00022-00023).

## Measurement

Throwaway `postgres:16`, one scope, 1000 runners with bindings, 1000 pinned jobs, 100 000 executions/targets/attempts
(333 queued, 20 running, 99 000 online claims), `ANALYZE`d. Runners 3, 33, 99, 600. EXPLAIN (ANALYZE, BUFFERS, SUMMARY)
repeated 15 times in one session (warm catalog caches), median of the last 10; the load-test figure of 28 ms was measured
under CPU saturation, so compare ratios.

| | planning | execution | buffers hit |
|---|---|---|---|
| before | 12.0-14.7 ms | 290-450 ms | about 404 k |
| after | 3.7-5.7 ms (one noisy run 7.8-9.3) | 1.8-3.5 ms | a few hundred |

pgbench, 8 clients, 15 s, random runner with a queued attempt (the old plan's 1.5 s per call is the seed's bad join order, not
the load test's 6.4 ms execution, so read the prepared/extended ratio, not the absolute tps):

| statement | `-M prepared` | `-M extended` |
|---|---|---|
| before | 5.0 / 5.2 tps, 1.6 s | 4.9 / 5.1 tps, 1.6 s |
| after | 650 / 839 tps, 9.5-12 ms | 173-191 tps, 42 ms |

After the change the generic plan is adopted (prepared is about 4x extended), which is what the plugin pool does, so
planning drops out of the per-call cost on a warm connection; before, it could not.

Not measured: a 1000-host load run (`scripts/load.sh`); the expected effect there is the removal of about 28 ms of planning per
claim call plus the execution risk above. Re-run `pg_stat_statements` with `track_planning` to confirm.

## Tests

`backend/claim_race_db_test.go`: an uncommitted claim makes a second transaction of the same runner skip the row, and after the
commit only a replay is offered; eight parallel transactions for one attempt make exactly one claim, none fails, one
`online_claims` row. `TestClaimRechecksAttemptAfterSnapshot` is the deterministic test of the repeat: a test-only variant of
`claimQuery` pauses transaction B inside `cand` (after its snapshot) on an advisory lock the test holds, A's claim commits, the
lock is released, and B must be offered nothing. It fails on a mutant without the outer status/lease test (B is re-offered
the attempt); the test waits for B to queue on the lock by reading `pg_locks`, no sleep. The existing claim, lease, long-run and local tests pass unchanged.

## After R1 (merged, PR #13)

R1 added two predicates to the same statement; both now sit in the outer query of the split statement, next to the busy check
(neither needs `cand`): `AND (a.status<>'claimed' OR a.id::text<>ALL($7::text[]))` (held attempts) and the slot-count busy
check `(SELECT count(*) ... other.id<>a.id AND orev.mode<>'local')<$8::int` (Local attempts hold no slot). `runnerSlots` and
`heldAttemptIDs` are unchanged and run before the statement. `claimQuery` stays a package variable so the snapshot test can add
its hook to `cand`.

Re-measured on the same seed with R1's conditions (EXPLAIN ANALYZE, warm, median of 10, a busier machine than the first
measurement, so absolute planning figures are higher):

| | planning | execution |
|---|---|---|
| R1 monolithic statement | 11.0-13.7 ms | 265-370 ms |
| R1 conditions in the split statement | 5.7-7.3 ms | 2.6-3.4 ms |

The planning gain is about 2x on this run (3-4x on the quiet first run); the execution gain is the larger effect on this seed.
The snapshot test and its mutant (outer status/lease test removed: B is re-offered the attempt) were re-run after the merge.

## After B3 (overlap policy for Central and Manual)

B3 adds to the claim, the scheduler and the reconcile pass a read of the *other* unfinished attempts of the same (job, runner):
none unknown (or with an expired lease), and fewer than `max_parallel` ahead. That is the one place where a per-row
subquery can walk history, so it was measured at a realistic retention before merging.

**Seed** (throwaway PostgreSQL 16, `ANALYZE`d, EXPLAIN (ANALYZE, BUFFERS), warm): 300 000 historical targets (one succeeded
attempt each) and 1 500 unfinished (`queued`, spread over the newest executions of every job and runner), in two shapes:
A = 20 jobs x 10 runners (1 500 past targets per pair, 150 queued attempts for the measured runner), B = 3 jobs x 3 runners
(33 400 past targets per pair, 500 queued for the measured runner). This is far worse than production: a runner normally has
a handful of queued attempts.

**First form (rejected).** The predicate as a correlated subquery per candidate, through `targets_by_job_runner`:

| | A | B |
|---|---|---|
| claim | 875 ms, 328 000 buffers | 331 ms |
| dispatch / Manual, one 10-target execution | 62 ms, 21 000 buffers | 102 ms (3 targets), 15 400 buffers |

The plan bitmap-scanned every past target of the pair (1 500 / 33 400 rows) once per candidate or per target. That cost grows
with retention, which is the opposite of what the indexes are for.

**Final form.** The counts are read from the unfinished attempts only, once per statement:

- claim: two materialized CTEs next to `cand`: `ua` (the unfinished attempts, `attempts_unfinished_by_target`) and `unf`
  (`ua` joined to targets by primary key, filtered to the runner, plus the execution's `created_at`). The predicates in the
  outer query read `unf`. A materialized CTE is only evaluated when first read, so a claim with no queued candidate does not
  run it.
- dispatch and Manual: `overlapWith`, the same idea for the execution's job (`unf` = unfinished attempts of that job), read
  by a lateral aggregate per target.

| | A | B |
|---|---|---|
| claim (150 / 500 queued candidates) | 65 ms, 14 000 buffers | 88 ms, 20 000 buffers |
| dispatch / Manual overlap query | 9 ms, 2 400 buffers | 93 ms (cold) / 6 600 buffers |
| reconcile pass (1 500 queued) | 153 ms | 228 ms |
| reconcile without the new unknown-predecessor term | 112 ms | 203 ms |

Cost now follows the in-flight work (1 500 primary-key lookups), not the history of the pair. The claim figure includes
evaluating the predicate for up to 500 candidates; the plan reads `unf` once (`CTE Scan on unf`). The reconcile pass is
dominated by the existing join of 1 500 unfinished attempts to their targets (a sequential scan of the targets in this seed);
the new term adds about 40 ms at 1 500 queued attempts, evaluated only for queued attempts of non-Local revisions. Absolute
times are from a busy shared machine and vary by +-30 % between runs; the buffer counts are stable.

The index `execution_targets (job_id, runner_id)` that the ADR first planned was not chosen by any of the final plans (the
first, rejected form was the only user), so it was dropped from 00023 before release; 00023 builds only
`attempts_unfinished_by_target`.

**Per-poll cost.** A runner with a `queue` attempt waiting behind a running predecessor evaluates the claim predicate on every
poll, so it reads `ua`, all unfinished attempts globally (including Local siblings' reports that are still unfinished): about
1 500 index entries and primary-key lookups, a few ms per poll at this seed. A runner with nothing queued pays nothing.
Not measured here: a full `scripts/load.sh` run.

## After B6 (managed scripts at run time)

B6 replaces the catalog predicate and the settings join of the outer query with the shared fragments `taskOfferedSQL`
(a `CASE` on `r.task_kind`: the catalog `@>` test as before, or `managed_script/1`, the root opt-in and a `NOT EXISTS` on
`script_version_revocations` by primary key) and `settingsMatchSQL` (the policy pair always, the catalog pair only for
catalog revisions), and selects `r.task_kind`. `cand` is unchanged. Same seed shape (1000 runners, 1000 jobs, 100 000
executions, 333 queued), EXPLAIN ANALYZE warm, median of 10 after 5 warm-up runs, old and new interleaved twice per runner
on a busy machine (another agent's tests were running):

| runner | before B6 planning / execution | B6 planning / execution |
|---|---|---|
| 3 | 6.6, 4.3 / 2.9, 1.9 ms | 3.8, 7.1 / 1.7, 3.1 ms |
| 33 | 4.8, 5.9 / 2.1, 2.4 ms | 6.0, 8.3 / 2.6, 2.9 ms |
| 99 | 6.8, 6.2 / 2.9, 2.9 ms | 6.9, 6.6 / 3.0, 2.8 ms |
| 600 | 8.8, 9.1 / 3.9, 4.1 ms | 6.7, 7.1 / 3.1, 3.0 ms |

Measured on the B6 branch before the merge with B3 (the B3 overlap terms sit beside these fragments in the outer query). The difference is inside the run-to-run noise; the plan keeps starting from the runner's candidates (no regression to the
monolithic shape). Not measured under the 1000-host load profile.
