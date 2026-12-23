# Claim query planning cost, 2026-12-24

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

## Rebase note for R1 (feat/cronhub-scripts-r1, 36d5363)

R1 changes two predicates of the same statement: `AND (a.status<>'claimed' OR a.id::text<>ALL($7::text[]))` (held attempts) and the busy
check `(SELECT count(*) FROM ... other.id<>a.id)<$8::int` instead of `NOT EXISTS`. Both belong in the outer query of the
split statement, next to the busy check (neither needs `cand`); `runnerSlots` and `heldAttemptIDs` stay as they are. Measured with
both conditions in place on the same seed: planning 3.0-5.1 ms, execution 1.6-1.9 ms, so the gain holds.
