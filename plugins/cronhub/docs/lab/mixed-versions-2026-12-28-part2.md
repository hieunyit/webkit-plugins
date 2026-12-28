# CronHub mixed versions, part 2: NULL `runner_id` attempts, mid-run replica switch, backfill and migration under load (container lab)

> **Historical (2026-12-28):** mixed-version compatibility was removed (#104–#108; there are no older deployments). This report and its evidence are kept as the record of what the compatibility code did; it does not describe current behaviour.

Run on 2026-12-28. Part 1 is `mixed-versions-2026-12-29.md` (evidence in `results/mixed-versions/`); this file covers the items it listed under "What is not covered"
that concern the claim fix (#85: `execution_attempts.runner_id`, migrations 00032-00034, the `mine` CTE and its `runner_id IS NULL` branch in `claimQuery`),
plus the re-run of O2 (cancel latency) now that #91 is merged. No product code, `go.mod`, `go.sum` or migration was changed. No product bug was found.
Evidence directory: `results/mixed-versions-part2/` (every claim below names its file). A bounded wait (limit stated in the file) is used only to observe a state;
nothing is retried to force a pass.

## What was run

| Role | Tree | Notes |
|---|---|---|
| current backend and runner | `c113c52` (origin/master, plugin.yaml 0.6.0), migrations 00001-00036 | image from `git archive` of the tree staged with `scripts/lib/stage-webkit.sh`, `webkit-plugin sync`, the Webkit Dockerfile |
| previous backend and runner "p2" | `dabe590` (Phase 2 release tree), migrations 00001-00030 | compiled and ran **unmodified** |
| Webkit core, both images | `v1.0.0` = `487f7e9cd171` | the pin in the go.mod of `c113c52`. The task text and part 1 name `cab6066`; master has moved on (88 commits, four new core migrations `202612291400`-`202612291500`), and `c113c52` requires `v1.0.0`. Both replicas share this one core, so only the plugin differs, as in part 1. The p2 tree compiled and ran against it. Source: `git fetch` from the local Webkit repository (read only). |

`results/mixed-versions-part2/versions.txt` has image ids, runner hashes and the port handling. One stack, one database (`webkit_test`, own compose project
`cronhub-mix2`, own network, DB and both replicas on random free `127.0.0.1` ports checked with `docker port`), PostgreSQL 16 `--cpus 1` with
`log_lock_waits=on`, `deadlock_timeout=100ms`, `log_min_duration_statement=500`; replicas `--cpus 1`; runners (debian:12, `--cpus 0.3`, cap-drop ALL plus SETUID SETGID KILL,
foreground, `catalog_exec: in_process`), builds under `nice`, `GOMAXPROCS=2`.

Differences from part 1:

- **A TCP forwarder ("LB")** in front of the replicas (`harness/lb.go.txt`). Runners connect to `https://webkit:8080` (a name in the certificate) and never change their
  configuration; the lab moves the forwarder's target between the p2 replica and the current replica, and the forwarder closes every open connection at that moment
  (a pool moved at once, not drained). Runners redial without a restart (their startup line appears only at setup, `s3-midrun-switch.txt`). Part 1 switched replicas
  by editing `runner.json` and restarting the runner, which restarts the task.
- **The lab task** (`harness/mixtask`) waits while a flag file exists (at most 220 s) and then ends normally, so a held attempt can be released, and several lease renewals
  (every ~40 s) happen while it runs. Part 1 never saw a renewal answered 200.
- **A seeded ledger**: 200 000 finished attempts (with their executions and targets, 2 days old) inserted at schema 00030, so the 00033 backfill and the index builds have
  real volume (`attempts` table 55 MB). History rows have no events or results; real rows are wider.
- Three runners: `p2a` (p2 build), `cura` (current, 1 slot), `curb` (current, 2 slots, used for the queue tests). Policy `queue` (one pending attempt per machine) is used where a
  successor must wait behind a running attempt.

Timeline (one stack, one story):

1. S1: only the p2 replica, schema 00030, 200 002 attempts, two attempts running (one per runner build); migrate to 00036 with the current image while they run.
2. S2, S3, S4: p2 replica and current replica both up on 00036; the LB moves the runners between them.
3. S5: backfill (the 16 statements of `00033_attempt_runner_backfill.sql`, goose directives removed, psql autocommit) with attempts in flight, then with the p2 replica stopped.
4. S6: O2; S7: the p2 replica started fresh on a database at 00036.

## Result table

`PASS` = the stated criterion held in the named evidence file (in `results/mixed-versions-part2/`). `NOT COVERED` = not exercised, reason in "What is not covered".
There is no FAIL. "Runs" below means: attempt ended with the expected status, exactly one result row, per runner the attempts that reached a start in the database equal the task
starts counted inside its container (`final-integrity.txt`: p2a 12 and cura 12 after subtracting the 100 000 seeded rows each, curb 11; no `attempt_no > 1`, no duplicate result or event
rows, 0 open attempts, 0 targets without attempt).

| # | Scenario | Result | Evidence |
|---|---|---|---|
| M1 | Migrate 00030 to 00036 while two attempts run (p2 runner and current runner, both claimed and started through the p2 replica at 00030) on a 200 002-row ledger | **PASS** | `s1-migrate-live.txt`, `s1-probe.txt`: 28.3 s wall clock for the `migrate` container (includes 00033 over 200 000 rows, 166 MB WAL); max cronhub migration 36, 0 invalid indexes, `attempts_open_by_runner` present; during the window the p2 replica answered every cronhub request 2xx (24 batched checks, slowest 243 ms; 2 lease renewals `200`, slowest 120 ms; 4 heartbeats), operator probe 66 calls, none non-200, max 101 ms; PostgreSQL log: 0 "still waiting for", 0 deadlocks; both attempts had `runner_id` set by 00032 (open rows) and finished `succeeded` through the p2 replica (renew 200 x2, result 204). The lock sampler of this run is void (SQL error, said in the file); the lock evidence is the log, the request table and the probe |
| M2 | 00036 (`scope_settings.self_approval`, new in this tree) against the p2 plugin: the p2 replica that was running during the migration keeps creating attempts, and a p2 replica started fresh on a database at 00036 serves | **PASS** | `s2-null-held-switch.txt`, `s5-backfill-live.txt` (attempts created by the p2 replica after 00036, all end `succeeded`); `s7-p2-restart-at-36.txt`: fresh p2 container on 00036, healthy, the only WARN lines are 4 heartbeat 422 from the current runners (O1), 3 attempts `succeeded` through it, 0 5xx |
| A1 | A runner holds its own **NULL-`runner_id`** attempt (created by the p2 replica after 00036, claimed and started through it) while all traffic moves to the current replica: renew, check, result | **PASS** | `s2-null-held-switch.txt`: 3 NULL attempts (p2 runner, two current runners) `running`; LB to the current replica; `start 200` on the p2 replica, then `renew 200` (about 40 s later) and `result 204` on the current replica only; 56 batched checks on the current replica, all 200, max 66 ms; all `succeeded`, 1 result, 3 events; the rows still read NULL afterwards (the current replica does not fill the column on update, only the backfill does) |
| A2 | No double execution and no stuck attempt in A1 | **PASS** | `s2-null-held-switch.txt` (task starts p2a/cura/curb 2/2/0, then 3/3/1 with the first attempts running, 4/4/2 after the second run), `final-integrity.txt` |
| A3 | The NULL branch of `unf`: a queued successor of the same job (created by the current replica) is not handed out while the runner holds the NULL predecessor, although the runner has a free slot (`curb`, 2 slots) | **PASS** | `s2-null-held-switch.txt`: successor `queued` until release, 44 claim polls of `curb` on the current replica all 204 in the observation window (the other two runners have no free slot, so they do not ask), no task start for it; after release it is claimed once and ends `succeeded` (`start 200`, `result 204` on the current replica) |
| A4 | A NULL attempt becomes `unknown` (runner cut for the lease): the server sees it as unknown, its queued successor is never started (`missed`, as documented), operator reconcile of the NULL attempt through the current replica works | **PASS** | `s4-null-unknown-block.txt`: `unknown` 93 s after the cut, task killed in the cut runner, successor `missed`, `reconcile 200` through the current replica ends `failed`, curb task starts unchanged (5); the late result is refused 409 (O3 of part 1). Does not isolate the claim statement's own unknown test (see A6) |
| A5 | Slot count of the claim statement over the NULL branch (`mine other`, `< $8`) | **NOT COVERED** | not with this lab's runners: a runner asks for a claim only while it has a free slot of its own, so the statement's count is not the deciding factor (a lost claim answer could still reach it, B3) (`s2-null-held-switch.txt`, footer) |
| A6 | Claim statement's unknown test (`unf.status='unknown'`) over the NULL branch | **NOT COVERED** | the queued successor was already `missed` when the predecessor turned `unknown`, and the cut runner sent nothing for about 80 s after the reconnect (`s4-null-unknown-block.txt`, footer) |
| B1 | Mid-run replica switch, attempt started on the **p2 replica**, continued on the current one and back: `start` on old, `renew` on new, `renew` on old, `result` on new; one NULL attempt (curb, created by p2), two with `runner_id` set (p2a, cura, created by the current replica) | **PASS** | `s3-midrun-switch.txt` round 1: per-attempt timeline of both replicas, all `succeeded`, 1 result, 3 events, task starts +1 each |
| B2 | Same the other way: `start` on the **current replica**, then `renew` on new, old, new, `result` on old (three runners, all with `runner_id` set) | **PASS** | `s3-midrun-switch.txt` round 2 (timeline; its "TIMEOUT" line is a harness slip explained in the footer), all `succeeded`, 1 result, task starts +1 each |
| B3 | Replay of a NULL attempt that is already `claimed` (claim answer lost, the retry lands on the other replica) | **NOT COVERED** | claim and start follow each other within one runner loop pass; a fault injection that drops only the claim answer was not built |
| C1 | Re-run of the 00033 statements is idempotent: second run touches 0 rows | **PASS** | `s5-backfill-live.txt`: S5-0 (every row NULL, quiet DB: 200 024 rows, 10.4 s, 106 MB WAL, slowest statement 0.84 s), S5a second run 0 rows, S5b second run 0 rows (1.4 s), S5c 0 rows |
| C2 | Re-run with attempts in flight, as the follow-up release would see it (p2 replica still up, 3 open NULL attempts held by the runners) | **PASS** | `s5-backfill-live.txt` S5a: first run updated exactly 3 rows (slowest statement 18 ms); the attempt `version` is unchanged (3,3,3); the same attempts renew `200` afterwards and finish `succeeded`, 1 result each (renew, check and result do not read `execution_attempts.runner_id`, they use the target's runner; only the claim statement does, so this row shows the rewrite harms nothing, not that a branch was taken) |
| C3 | Worst case on a live DB: every row of the 200 030-row ledger NULL again plus 3 open NULL attempts, backfill while renew, check, claim and the operator API are in use | **PASS** | `s5-backfill-live.txt` S5b, `s5-locks.txt`, `s5-probe.txt`: 17.5 s wall clock for the 16 statements (slowest 1.42 s), 140 MB WAL; in the window on the current replica 3 renewals 200 (max 67 ms), 23 checks 200 (max 70 ms), 19 claims 204 (max 71 ms), 3 heartbeats; 77 lock samples (02:55:38.401 to 02:56:07.887, mean gap about 0.39 s, longest 0.654 s), none with a waiting session or an ungranted lock; probe 53 calls, none non-200, max 110 ms; PostgreSQL log 0 "still waiting for" (threshold 100 ms), 0 deadlocks; the 3 attempts finish `succeeded` |
| C4 | After the last p2 replica is stopped: the backfill finds nothing, and the precondition of the follow-up release (no NULL left) holds | **PASS** | `s5-backfill-live.txt` S5c: 0 NULL of 200 030, 0 rows updated; `ALTER ... SET NOT NULL` dry run inside a rolled-back transaction took 87 ms and the column stays nullable afterwards (this is **not** the release's own migration, which does not exist in the tree) |
| D1 | O2 re-run: operator cancel with the batched check (#91) | **PASS** | `s6-o2-cancel.txt`: current runners: task process gone 1.85 s (`cura`) and 2.52 s (`curb`) after the first cancel request was sent (the three cancel calls took 0.17 s together), attempts `cancelled`, 1 result row; no `stopping the task ... lease lost` line in either runner log and no renewal 409 in the server timeline of their attempts (`runner-logs-filtered.txt`). The server's batched check answers carry no attempt id in the path, so that the stop came from a check is shown by absence of the lease path and the 2 s timing, not by a logged `canceled` answer |
| D2 | O2 control: p2 runner (before the fix) against the current backend | **PASS** (control, as expected) | `s6-o2-cancel.txt`: 32.0 s, ends through `renew 409`, then `check 200`, then `result 204`, with the `lease lost` stop line. Part 1's 37-38 s was this same path; the fix is in the runner, so a mixed fleet with old runners keeps the lease-bound latency |
| E1 | No 5xx on either replica over the whole run | **PASS** | `http-statuses.txt`: 0 and 0; the non-2xx lines are 10 x heartbeat 422 on the p2 replica (O1), 1 x 422 invitation-acceptances (setup typo, empty invite), 1 x result 409 and 1 x renew 409 on the current replica (S4, S6); operator driver: 141 x 200, 10 x 201, 2 x connection refused (the failed first call of S7, see its footer) |
| E2 | Audit and integrity over the whole run | **PASS** | `final-integrity.txt`: `machine_claim` 35 = `machine_start` 35 = lab attempts started (31 `succeeded`, 3 `cancelled`, 1 `failed` by reconcile; 1 more attempt is `missed` and never started); `machine_result` 34 (the reconciled attempt has none); `cancel` 3, `reconcile` 1; 0 `audit_plugin_quarantine` rows; 0 invalid indexes; 0 open attempts |

## Findings

No product defect. Observations:

- **F1 (by design, worth knowing).** A NULL attempt stays NULL while the current replica renews, checks and finishes it; only the backfill (or 00032, for rows open at migrate time) sets the column.
  The follow-up release must therefore run the backfill after the **last** p2 replica has stopped, as the migration text says (S5a/S5c show the 3 rows picked up and the empty
  re-run).
- **F2 (cost, measured on this box).** Rewriting every row of a 200 000-row ledger takes 10.4 s and 106 MB of WAL on a quiet 1-CPU database, 17.5 s and 140 MB while the stack is in
  use; each of the 16 statements stays under 1.5 s (1.9 s inside the live migration of S1, from the PostgreSQL log, which was not kept), and no request, probe or lock sample showed a stall. The migration under live attempts took 28 s end to end including 00034 and 00035
  (concurrent index builds) on the same ledger. These are lab numbers at one volume on one CPU, not a sizing statement (`docs/load` has the sized runs).
- **F3 (O2 closed for current runners).** With #91 a cancel stops a current runner's task in about one check interval (2 s) instead of the 37-38 s of part 1; the p2 runner
  still takes the lease path (about 32 s here, phase dependent). A fleet that still contains older runners keeps that latency for them.
- **F4 (old replica claim cost).** While the ledger was being seeded at schema 00030 (200 000 rows, no `runner_id`), the p2 replica's claim statement (`WITH cand`) took 0.50 to 0.61 s three times
  (`s1-migrate-live.txt`, footer). The current claim (`WITH mine`) did not cross the 500 ms log threshold in the S1 and S5 windows, S5 with every row NULL (`s1-migrate-live.txt` footer,
  `s5-backfill-live.txt` slow-statement list); for the rest of the run that rests on the PostgreSQL log, not kept. The three slow claims are contention with the 4-6 s seeding INSERTs
  on a 1-CPU database. Over the whole run the p2 replica answered about 1,114 claims (`http-statuses.txt`: 1101 `claim 204` and 13 `claim 200`); the only `WITH cand` statements over
  500 ms were those three (PostgreSQL log, not kept). The lab did not isolate it further.
- **F5 (O1 again).** Current runners talking to the p2 replica take a few 422 on the heartbeat and step down to protocol level 2 (`runner-logs-filtered.txt`: level 2, then 0 after the move to
  the current replica, then 2 again after S7). No lost heartbeat, no stuck runner.
- Lab slips, all disclosed in the evidence footers and none changing a verdict: the S1 lock sampler was void (fixed for S5); a first S5 attempt was aborted because its row-count parsing
  was broken (its jobs `je` and `jf` are in `final-integrity.txt`, the repeated run is `je2`, `jf2`); S3 round 2 printed a spurious TIMEOUT (log mark taken too late); the first invocation of S7
  read the port variables while the container was stopped; S4's closing sentence in the script expected 2 starts, 5 (unchanged) is the right count.

## What is not covered

- Managed scripts, root, the task launcher, systemd and the runner-user flip (as in part 1; container runners only).
- A5, A6, B3 above: the claim statement's slot count and its unknown test over the NULL branch, and the replay of a `claimed` NULL attempt. A probe that sends claims with a runner's own client certificate (or a fault-injecting proxy that drops only the claim answer) would cover them.
- The follow-up release itself (drop of the NULL branch, `SET NOT NULL`, re-run of 00033 as a migration): it is not in the tree. C4 is a dry run of the DDL only.
- Replica kill under load, three replicas, a runner restart in the middle of an attempt against mixed replicas, graceful drain at the LB (the lab forwarder closes connections at once).
- One run per scenario, one database, one CPU for PostgreSQL; ledger of 200 000 simple rows (no events or results in the history, one attempt per target); the 100 ms lock-wait threshold and a sampler gap of up to 0.65 s (mean 0.39 s) bound what a short lock could have gone unseen.
- Both replicas on core `v1.0.0`; the p2 tree's own core pin (`c20e9696dc9c`) and part 1's `cab60665d1f3` were not used. Credential renewal, v0 runner and the runner of other trees were not repeated (part 1 covers them).
- The O2 stop reason is inferred (no `lease lost` line, 2 s timing); one sample per runner build.

## Reproduce

`results/mixed-versions-part2/harness/` (copy it to `$S/h`; `$S` is the scratch directory with `bin/` for the runner binaries, the forwarder and the `mixlab` driver, `certs/`, `evidence/`):
`compose.yml` (two plugin builds on one database, images `cronhub-mix2-img:cur` and `:p2`), `certs.sh`, `rn.sh` (runner containers), `mixtask`, `lb.go.txt` (forwarder, rename to `.go`, `CGO_ENABLED=0 go build`),
`mixlab-main.go.txt` (part 1's driver with one addition: `MIX_POLICY` sets `concurrency_policy`; `mixlab-admin.go.txt` is unchanged and lives in part 1's harness), `env.sh`, `lib.sh`, `sampler.sh`, `probe.sh`, `reqs.py`, `timeline.py`, and
`s1.sh` to `s7.sh`, `final.sh`. Setup (stack up, schema 00030 with the p2 image, admins, catalog entry, LB, runner enrolment, the seeding of 200 000 attempts) was typed as commands and has no script;
it is described above and the seeding is one `INSERT ... SELECT` over `generate_series` per 20 000 rows. `s5.sh` needs `MIG` set to the plugin's `backend/migrations` directory. Evidence files are
filtered: no tokens, certificates, state files or local paths; ports appear as `<port-*>`.
