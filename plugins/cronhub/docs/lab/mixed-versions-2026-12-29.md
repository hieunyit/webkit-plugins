# CronHub mixed versions, runner against the real backend (container lab)

> **Historical (2026-12-28):** mixed-version compatibility was removed (#104–#108; there are no older deployments). This report and its evidence are kept as the record of what the compatibility code did; it does not describe current behaviour.

Run on 2026-12-27; the file is dated 2026-12-29 as requested.

Closes row 6 ("Mixed versions, runner vs the real backend") of `phase3-vm-lab-2026-12-28.md`, which was NOT-RUN because the VM lab used the
stand-in center `lab/r3r4/fakecenter.py`. Here the center is the real plugin on a real Webkit host. No product code, `go.mod`, `go.sum` or
migration was changed. One finding (O2, cancel latency) is described in "Findings"; it was found here and fixed afterwards in PR #91 (not re-run).

## What was run

| Role | Tree | Notes |
|---|---|---|
| current backend and runner | `3bf995e` (origin/master, plugin.yaml 0.6.0), migrations 00001-00035 | image built the way `scripts/load.sh` does (`git archive`, Webkit core staged at the go.mod pin `cab60665d1f3`, `webkit-plugin sync`) |
| previous backend and runner "p2" | `dabe590` (Phase 2 release tree, plugin.yaml 0.6.0), migrations 00001-00030 | compiled and ran **unmodified** against the same Webkit core `cab60665d1f3`, so both replicas share one core schema and one audit MAC key and only the plugin differs (the rollback drill of `scripts/load.sh` makes the same choice) |
| older runner "v0" | `336b506` (before the Phase 2 mechanism) | runner only, against the current backend (extra) |

Backend: one PostgreSQL 16 and one Redis, two Webkit replicas on the same database (direct TLS 1.3 and a throwaway machine CA), compose project
`cronhub-mixed-s1`, random host ports bound to `127.0.0.1` (checked with `docker port`), `--cpus` 1 per replica and 1.5 for PostgreSQL (4.0 with Redis and
Mailpit), builds and driver under `nice -n 10`, `GOMAXPROCS=2`. Runners: `webkit-runner` of each tree, `CGO_ENABLED=0 -trimpath`, one `debian:12` container
each (`--init`, `--cpus 0.3`, `cap-drop ALL` plus SETUID SETGID KILL, `no-new-privileges`), foreground `webkit-runner run`, root-owned binary, CA and catalog
executable as the README requires, `catalog_exec: in_process` (a container has no launcher), `poll_seconds: 1`. One approved catalog entry, `mix.task`
(`/usr/local/libexec/cronhub/mixtask`, uid 65534): on every real start it appends a line to `/tmp/mix-exec.log` (an independent count of executions) and then
either prints and exits or, when a flag file exists, sleeps 900 s (the hang task for cancel and lease loss). Operator side: `harness/mixlab-*.go.txt`, a small
driver over the Webkit API (session code copied from `cmd/cronhub-loadgen/admin.go`, **no retries**, so a 5xx would show; every request is in
`operator-requests.log`). Jobs are in mode `manual`, approved and published by a second human.

Timeline (one stack, one database, one story, like a real rolling upgrade):

1. P1: only the previous (p2) replica, schema 00030. Enroll a p2 runner `p2a` and a current runner `cura`.
2. P2: migrate to 00035 with the current image **while the p2 replica keeps serving** (schema first).
3. P3: start the current replica next to the p2 one, both on the migrated database. Runners move between replicas by editing `server` in
   `runner.json` and restarting (what a load balancer does); jobs are triggered through one replica and claimed through the other.
4. P4: stop the p2 replica; only the current replica serves; every runner (p2, v0, current) is on it.

## Result table

`PASS` = the stated criterion held in the named evidence file (directory `results/mixed-versions/`). `NOT-RUN` = not attempted, with the reason. There is no FAIL.

| # | Scenario | Result | Evidence |
|---|---|---|---|
| A1 | p2 runner enrolls against the current backend (both replicas up, and again with only the current one) | **PASS** | `p3-enroll-new.txt` (`p2b`), `p4-final.txt` (`p2c`): enrollment, heartbeat accepted, catalog stored, capabilities `slots/1, long_run/1, cancel_signal/1` |
| A2 | v0 runner (336b506) enrolls against the current backend | **PASS** | `p3-enroll-new.txt` (`v0b`): capabilities `slots/1, long_run/1` |
| A3 | p2 and v0 runner: claim, start, check, result against the current backend | **PASS** | `p3-interleave.txt` (6 runs each, all `succeeded`), `p4-final.txt` (`jfin`, 12 of 12 succeeded) |
| A4 | p2 and v0 runner: credential renewal against the current backend | **PASS** | `p4-final.txt`: `p2b` generation 5 to 9, `v0b` 7 to 10, expiry back to +24 h on both sides, runs succeed afterwards. The mixed dimension is runner version against core. The renewal was forced at runner start (see "What is not covered": the credential's real expiry was not touched, only moved by the lab); the route is Webkit core, identical on both backends. Generation numbers jump because they come from one shared core sequence (every enrollment and renewal of every runner draws from it). |
| A5 | p2 and v0 runner: operator cancel against the current backend | **PASS** | `p4-final.txt` (`jcf`: six runners of three versions, all `cancelled`, task process gone in every container) |
| B1 | current runner enrolls against the previous (p2) backend, schema 00030 | **PASS** | `heartbeat-profiles.txt`, `runner-logs-filtered.txt` (`cura`): the heartbeat steps down to protocol level 2 (O1), enrollment and runs work |
| B2 | current runner: claim, start, check, result against the p2 backend (lease renewal that succeeds was not run, see "What is not covered") | **PASS** | `p1-cancel.txt`, `p2-schema-first.txt` (`cura` succeeds on p2 at schema 00030 and at 00035) |
| B3 | current runner: credential renewal against the p2 backend | **PASS** | `p1-renewal.txt` (`cura` generation 2 to 4, `p2a` 1 to 3, runs succeed afterwards). The renewal was forced at runner start (see "What is not covered": the credential's real expiry was not touched, only moved by the lab); the route is Webkit core, identical on both backends. Generation numbers jump because they come from one shared core sequence (every enrollment and renewal of every runner draws from it). |
| B4 | current runner: operator cancel against the p2 backend | **PASS** | `p1-cancel.txt` (both versions `cancelled`, 0 task processes after) |
| B5 | lease loss (runner cut from the network for the lease) on the p2 backend | **PASS** | `p1-leaseloss.txt`: runner kills the task locally (0 task processes while cut), server ends `unknown` 138 s after the cut, the late `unknown` report is stored (1 result row), operator reconcile ends `failed` |
| C1 | Schema first: 00032-00035 applied while the p2 replica serves; it and both runner versions keep working | **PASS** | `p2-schema-first.txt`: max migration 30 to 35 in 3 s on an 8-attempt ledger, 0 invalid indexes, `attempts_open_by_runner` present, the p2 replica creates and finishes attempts afterwards |
| C2 | Attempt created by the p2 replica has `runner_id NULL` | **PASS** | `p2-schema-first.txt`, `p3-null-claim.txt`: the two queued attempts read `NULL` (runners stopped) |
| C3 | A NULL attempt is claimed, started and finished correctly by runners through the current replica (the `runner_id IS NULL` branch of `claimQuery`) | **PASS** | `p3-null-claim.txt`: p2 and current runner both take it; the `start 200` and `result 204` log lines of those attempt ids are on the **current** replica and none on the p2 one; attempts end `succeeded` with 1 result and 3 events |
| C4 | The NULL branch does not hand an attempt to another runner | **PASS** | `p3-interleave.txt`, `final-integrity.txt`: 30 attempts of `jall` over five runners (15 NULL, 15 set), each runner started exactly its own six; per runner, attempts that reached a start in the database equal the task starts counted in its container |
| C5 | Attempt created by the current replica (`runner_id` set) claimed by runners through the p2 replica | **PASS** | `p3-set-claim-by-old.txt`: `start 200`, `result 204` on the p2 replica only, `succeeded` |
| C6 | Interleaved fleet: two runners on the p2 replica, three on the current one, operator runs alternating between the replicas | **PASS** | `p3-interleave.txt`: 30 of 30 `succeeded`, none skipped, duplicated or missing |
| C7 | Cancel across replicas (created on p2, runners on current, cancel on current) | **PASS** | `p3-cancel-lease.txt` (P3-3): `cancelled`, task gone, 1 result row, 4 events |
| C8 | Lease loss across replicas (created on p2 with NULL `runner_id`, runners on current) | **PASS** | `p3-cancel-lease.txt` (P3-4): `unknown` 107 s after the cut, task killed locally, reconcile through the p2 replica ends `failed`; the runner's late result then gets 409 (O3), correct because the operator had already decided |
| C9 | No lost and no duplicate executions, whole run | **PASS** | `final-integrity.txt`: 18 executions, 66 attempts, no attempt with `attempt_no > 1`, 0 attempts with more than one result row, 0 duplicate event versions, 0 open attempts, 0 targets without an attempt; per runner, database starts equal container starts (cura 18, p2a 18, curb 9, p2b 9, v0b 9, p2c 3) |
| C10 | Audit | **PASS** | `final-integrity.txt`: `cronhub.run` 18 = executions; `machine_claim` 66 = `machine_start` 66 = attempts; `machine_result` 64 = attempts with a result (the two reconciled attempts of `jl2` have none, their late result was refused); `cancel` 10 = cancelled attempts; `reconcile` 4; `auth.machine_issued` 10 = 6 enrollments + 4 renewals; 0 quarantine or `capability_violation` rows |
| C11 | No 5xx | **PASS** | `http-statuses.txt`: 0 responses with status 5xx on either replica over the whole run; the operator driver log (`operator-requests.log`, decoded: 144 x 200, 16 x 201, 0 non-2xx) has none either. The 4xx on the replicas are O1 to O3 plus 2 x 400 from the harness's own read probe (`GET /cronhub/runs?limit=200`, a parameter the API does not support, `final-reads.txt`) |
| C12 | The NULL history after the run | recorded | 23 of 66 attempts still have `runner_id NULL` (all created by the p2 replica after 00032); 00033 was not rerun, as agreed. The read routes (`runs`, `executions/{id}`, `overview`, `dashboard`, `runners`, `incidents`) answer 200 on the current replica (`final-reads.txt` for `overview`, `dashboard`, `runners` and `incidents`; for `runs` and `executions/{id}` the only evidence is the count of 200 responses in `http-statuses.txt:48,52`, because the harness's probe of `runs` with `limit` was refused 400); the three `cronhub.*` core jobs stay `succeeded` on both builds (same job names in both trees, no frozen schedule row) |
| D1 | Managed script: create, run, catalog digest and root through the task launcher | **NOT-RUN** | needs the systemd task launcher; the container runners advertise no `managed_script/1` and no launcher (`heartbeat-profiles.txt`, 0 bindings with `managed_script/1`). Not simulated |
| D2 | Account/root script runs, `webkit-runner setup`, the runner-user flip | **NOT-RUN** | systemd and root on a host needed (the VM lab covers the runner/launcher pair) |
| D3 | Catalog task, in-process model | **PASS** | every run above is a catalog task in the runner's own process tree (`catalog model: in_process`) |
| D4 | Replica kill or restart while an attempt runs; three replicas | **NOT-RUN** | not attempted; the question asked was two versions on one database |
| D5 | v0 runner against the p2 backend | **NOT-RUN** | not attempted (`p2a` is the p2/p2 control and passes everything above) |

## Findings

One finding (O2, since fixed); the other observations are by design or already documented:

- **O1 (expected 4xx).** A current runner talking to the p2 replica gets 422 on a heartbeat field the p2 server does not know and steps down one protocol level
  (`heartbeat protocol level is now 2`); it re-probes later. Against p2 `cura` was stored with `slots, long_run, cancel_signal, catalog_root` (seen during the run, not kept); against the current replica it carries
  `catalog_digest/1, root_withheld/1` in addition (`heartbeat-profiles.txt`). Every re-route to a p2 replica costs a few 422s (6 on the p2 replica in the whole run). This is the step-down in
  `api_linux.go`; here it is shown against the real p2 server, with no lost heartbeat and no stuck runner.
- **O2 (FIXED in PR #91; not re-run with the fixed binary).** Operator cancel takes about 37 to 38 s of wall clock from the operator action until the task is stopped (runner-log times 06:56:11 to 06:56:48, 07:04:58 to 07:05:36, 07:09:44 to 07:10:22), for the p2 runner and the current runner alike, on every backend combination
  tried. (The "after 25s/30s" in the evidence files is the number of one-second loop iterations of `waitfinal`/`waitstatus`, not seconds, and is shorter than the real time.) Both runners stop through `stopping the task ... lease lost: renewal refused as lease_lost`
  (`runner-logs-filtered.txt`), that is through the lease-renewal refusal, not through a `check` answering `canceled`. The runner README (`cmd/webkit-runner/README.md`, cancellation check every 2 s for runs shorter than 10 minutes, and "Lease renewal") and
  `docs/architecture/managed-scripts.md` describe a check that stops the run; only the v0 runner (336b506) shows no `lease_lost` line, so it seems to stop through the check. The batched check route may not deliver `canceled` promptly to the newer runners. Not diagnosed here (no code was read beyond the logs).
  Cause and fix: the runner decoded each batched check item strictly and its `attemptCheck` lacked `cancel_requested`, which the server sends to a runner that advertises `cancel_signal/1`, so every batched check answer was refused as an unreadable body and silently ignored, and only the lease renewal ended a cancelled run; fixed in PR #91. The lab was not re-run with the fixed binary, so the 37 to 38 s figure above has not been re-measured.
- **O3.** After an operator reconcile of an `unknown` attempt the runner's late result is refused with 409 and dropped (`server permanently rejected the result ... dropping it (audit copy kept in rejected/)`), as documented.
  The 409 `renew` lines in `http-statuses.txt` are the cancel path (O2).
- **O4.** Lab artefacts, not product: `HTTPS request failed` lines in the runner logs come from `docker network disconnect` during the lease-loss cuts; `waitfinal` printed `NOT SETTLED` in the first lease-loss
  run (P1) because `unknown` is not final until reconciled (later runs wait for `unknown`); P3-4 reconciled before the runner's late report arrived, so that attempt has 0 result rows while P1's has 1.

## What is not covered

- Container runners only: no systemd, no launcher, no runner-user flip, no unit resource limits (the VM lab covers those). Managed scripts are NOT-RUN here.
- One run per scenario, one database. The p2 build ran on the **same** Webkit core as the current one (`cab60665d1f3`); its own pin (`c20e9696dc9c`) was not used, since two cores on one database is a different experiment.
- Credential renewal was made due by moving `core.machine_credentials.expires_at` and the runner's `expires_at` to now+9 h (inside the server's 12 h window) instead of waiting 13 h; the certificates were real and were reissued by the real server.
- The 00033 backfill was not rerun (only the remaining NULL count is recorded). The ledger was tiny (66 attempts), so migration timing says nothing about volume; see `docs/load`.
- A replica kill under load, three replicas and a runner restart while an attempt runs against mixed replicas were not run.
- Lease renewal that **succeeds** (`.../attempts/{id}/renew` 200) was run in no combination: every attempt ended in under 120 s except the cancel and lease-loss runs, whose renewals were refused (409) or failed in the cut. The "lease renewal" lines in the runner logs are those.
- A runner that already holds a NULL-`runner_id` attempt of its own (running or `unknown`) and then claims another one through the current replica: the slot count, the unknown-block and `max_parallel` via the `runner_id IS NULL` branch (`backend/control_machine.go`, claim statement) were not exercised; the jobs here had one open attempt per runner at a time.
- A runner that claims through one replica and moves to the other in between, including the replay of a NULL attempt that is already `claimed`.
- A rerun of the 00033 backfill after the last p2 replica, and migration while attempts were running (none were open at migrate time).

## Reproduce

`results/mixed-versions/harness/`: `compose.yml` (two plugin builds on one database; images `cronhub-mixed-img:cur` and `:p2`, built from `git archive` of each tree staged with
`scripts/lib/stage-webkit.sh` at `cab60665d1f3`), `certs.sh`, `rn.sh` (runner containers), `mixtask`, `lib.sh`, the three `bg-*.sh` step scripts, and `mixlab-main.go.txt` / `mixlab-admin.go.txt`
(rename to `.go`, build as one `package main`). The scripts use the scratch layout of the run (`$S`). The steps P1, P2, P3-1, P3-2 and P3-5 (enrollments, schema-first migrate, the two claim directions, the fresh enrollments) were typed as shell commands in the session and have no script here; they are described in the evidence headers, built from `rn.sh`, `lib.sh` and `mixlab`. Evidence files are filtered: no tokens, certificates, state files or local paths; ports appear as `<port-*>`.
