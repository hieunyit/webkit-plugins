# Hourly incident reconciliation at 500 k attempts (2026-12-24)

`incidentRebuildSQL` (`backend/incidents.go`) took 2.25 s with a sequential scan of `execution_attempts` at 1000 runners
([report-2026-12-24-rerun2.md](report-2026-12-24-rerun2.md), I3). This records what was changed and measured. Semantics are unchanged:
`TestIncident*` (equivalence, drift repair, reconciliation) pass against PostgreSQL 16.

## What the plan showed

Throwaway PostgreSQL 16 (`shared_buffers=1GB`, `work_mem=8MB`, as `docker-compose.load.yml`), 503 800 attempts over 24 h, 108 998 (job, runner)
pairs, 9 022 failure events, the state tables populated by a first reconciliation; the statement run with `$1 = now() - 25 h` (the state
horizon). Host load average 8-20 (shared machine), so the absolute times are inflated against the 2.25 s of the load lab; the ratio is what
carries.

1. **The range predicate cannot prune here.** `finished_at > $1` already matches 458 649 of the 503 800 rows (91 %), because the seeded data is
   exactly one day old and the horizon is 25 h. The planner is right to scan the table. Where the window is selective it does use
   `attempts_recent_finish` (same statement shape, window of 2 h: `Bitmap Index Scan on attempts_recent_finish`, 0.28 s). A production table
   that keeps more than a day of history therefore gets the range scan without any change; no migration is needed.
2. **The time was not in the scan** (130 ms) but in the writes of rows that do not change:
   - `INSERT INTO incident_pair_state ... ON CONFLICT DO NOTHING` for all 108 998 pairs, every one of which conflicts: about 60 microseconds a row,
     6-7 s of a 9-10 s statement (versus 0.1 s with a `NOT EXISTS` in front).
   - `INSERT INTO incident_events ... ON CONFLICT DO UPDATE ... WHERE` for the 9 022 events, all identical: the same pattern.

## Change

The two inserts skip, before inserting, the rows the snapshot already holds unchanged (`NOT EXISTS` on the pair, `NOT EXISTS` of an identical
event row). `ON CONFLICT` stays for the rows that race with the result path, so the concurrency behaviour is stricter (a row that changed meanwhile is still upserted by ON CONFLICT). The counts the statement returns are
unchanged (rows that conflicted without change never produced a count).

## Numbers (`EXPLAIN (ANALYZE, BUFFERS)`, same data, five runs each, milliseconds)

| | runs | median | buffers (shared hit) |
|---|---|---|---|
| before | 9 084, 9 691, 10 390, 10 370, 10 773, 11 242, 12 404, 12 873 | about 10 400 | 516 847 |
| after | 3 165, 3 364, 3 502, 3 588, 4 001, 4 155, 4 295, 4 497, 4 526, 4 564 | about 4 000 | 36 816 |

2.6x faster at the same load and 14x fewer buffer hits. **The target of under 1 s is not reached on this host**: what remains is the aggregation of
the 458 k successes joined to 504 k targets (about 1 s unloaded, hash join with disk batches at `work_mem=8MB`) plus the `pc` snapshot joins of
`pr_fix` and `pr_gone` (about 0.5 s each). Going lower needs `job_id`/`runner_id` on `execution_attempts` or an incrementally maintained
per-pair success, which is a schema change and is not proposed here. On the load lab (2.25 s before, quiet host) the same ratio predicts about 0.9 s; that is to be
confirmed by `scripts/load.sh incidents`, not claimed.
