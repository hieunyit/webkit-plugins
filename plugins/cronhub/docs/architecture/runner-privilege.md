# ADR: Runner privilege — no setuid capabilities in the network-facing runner

**Status:** Accepted 2026-12-24 (Q1–Q12 owner-approved; Q5 changed by the owner to the memory policy of §2.1; OQ1–OQ3 and
the system-container exemption owner-approved 2026-12-25, §4). Phase 1 and Phase 2 are implemented (the Phase 2 default flip
is wired in `postinst`, pending release, §3.4). **Phase 3 (Option B) is implemented as sub-PRs 3A to 3D and unreleased:** 3A to
3C are merged or mergeable as inert code, and 3D (the `postinst` step and the `in_process` refusal) merges without the
release gate OQ2 (gate dropped by the owner on 2026-12-25; no release until the owner cuts one), §3.5 · **Base:** CronHub `origin/master` `04407b1` · **Extends or
supersedes:** [managed-scripts.md](managed-scripts.md) §4.4 ("Catalog non-root tasks keep today's `exec` inside the
unit"), D9 and D10 (launcher installed only on opt-in), T10, T18, T21, T22, T25 and T26; the runner README sections "Build and
configure" and "Slots and pools" · **Scope:** design and documentation only. No code, unit or OpenAPI change lands with
this ADR. File references are `cmd/webkit-runner/…` relative to `plugins/cronhub/`, at `04407b1`.

## 1. Context and threat

### 1.1 What runs with which privilege today

| Process | Unit | uid | Capabilities | Network | What it does |
|---|---|---|---|---|---|
| `webkit-runner run` | `webkit-runner.service` | 0 (`webkit-runner.service:9-10`) | bounding set `CAP_SETUID CAP_SETGID CAP_KILL` (`:19`), `NoNewPrivileges=yes` | mTLS to the center, long-lived | Claims, heartbeats, renewals, Local scheduler; **forks and executes non-root catalog tasks itself** |
| `webkit-runner launcher` | `cronhub-task-launcher.service` | 0 | `CAP_WAKE_ALARM` only, `PrivateNetwork=yes` | none | Starts, stops, lists `cronhub-task-<uuid>` transient units; installed only on opt-in (`setup_linux.go:30`) |
| `webkit-runner task-exec` | `cronhub-task-<uuid>.service` | 0, then the account | non-root units: `CAP_SETUID CAP_SETGID CAP_WAKE_ALARM` (`launcher_linux.go:471`); root units: full | none | Drops to the uid/gid of its `ExecStart=` arguments (`taskexec_linux.go:206-220`) and runs the script or root catalog entry |

Non-root catalog tasks are the only work the runner still executes in its own process tree:

- Central: `runAssignment` routes a catalog entry to the launcher only when `rootCatalog(t)` (`worker_linux.go:373-380`);
  every other catalog entry falls through to `r.runTask` (`worker_linux.go:483-489`).
- Local: the same split in `startLocked` (`local_linux.go:554-565`).
- `r.runTask` is `runAsTaskUser` (`main_linux.go:160`, `runner_linux.go:477-479`), which calls `execute` with
  `SysProcAttr.Credential{Uid, Gid}` (`process_linux.go:45`). Go's fork child calls `setgroups`, `setgid` and `setuid`
  before `execve`. This drop is why the runner holds `CAP_SETUID` and `CAP_SETGID`. `CAP_KILL` lets it SIGKILL the
  task's process group, which runs under another uid (`process_linux.go:69`).
- Catalog tasks share the runner's cgroup, its `MemoryMax=256M`/`TasksMax=64` (`webkit-runner.service:53-55`) or the
  drop-in `packaging/catalog-concurrency.conf`. The runner refuses parallel or long catalog configurations without the
  drop-in (`limits_linux.go:21-37`, `main_linux.go:133`). It is a child subreaper for their orphans
  (`reap_linux.go:26-32`, `main_linux.go:144`).
- The container image (`Dockerfile`) runs the same in-process path without systemd, with the README asking for the
  same three capabilities (`README.md:185-188`). It has no launcher (D9).

### 1.2 The finding

The runner's bus hiding (`webkit-runner.service:39-44`, self-check in `busguard_linux.go`, T18) rests on one
assumption: the runner can open no path that leads to `/run/dbus` or `/run/systemd/private` in another mount namespace.
The R4 layers protect the launcher and the helper by making their capability sets never a subset of the runner's
(managed-scripts.md §4.4, "Not readable by the runner").

The internal review found that this assumption fails for an attacker who holds the runner process, because of
`CAP_SETUID`/`CAP_SETGID`:

- Opening `/proc/<pid>/root` (and `/proc/<pid>/cwd`, `/proc/<pid>/fd/*`) is checked with the ptrace access rule in
  "fs credentials" mode. The kernel compares the caller's **fsuid/fsgid** with the target's uids and gids, requires a
  dumpable target, and requires the target's permitted capabilities to be a subset of the caller's **effective** set
  (in fs-credentials mode the caller's effective set is used).
- With `CAP_SETUID` the runner can give itself the fsuid of any user: `setfsuid`, or `setresuid` with saved uid 0 kept,
  or a forked child that calls `setuid(U)`. An ordinary user's process, such as a login shell, a user service or a
  cron job, is dumpable and has an empty permitted set, so it passes all three conditions. Its mount namespace is the
  host's, where `/run/dbus/system_bus_socket` and `/run/systemd/private` exist.
- The runner then opens the bus socket through that path and connects while its **euid** is 0. `SO_PEERCRED`
  reports uid 0, and systemd authorises unit management by uid 0 (lab P05). The fsuid may stay `U` during the
  `connect` (the bus socket is 0666; the peer credential is the euid). Alternatively a child that has fully dropped to `U` opens the directory and passes the descriptor to the
  euid 0 parent over a socket.
- The same path defeats `ProtectSystem=strict` and `ProtectHome=yes`. Those are mounts of the runner's own namespace;
  `/proc/<pid>/root` of a host process shows the host's writable file system. With the matching fsuid the runner
  reads and writes that user's files. To write root-owned files it first opens a directory descriptor below
  `/proc/<pid>/root` while its fsuid is `U` (the ptrace check runs when that link is followed), then moves the fsuid
  back to 0 and works relative to the held descriptor. Root-owned files with the owner write bit (for example
  `/etc/passwd`, mode 0644) are then writable, because owner access needs no capability.

**What the attacker gains today:** the attacker is whoever controls the runner process. That is remote code
execution in the runner (a parser bug in the HTTPS client or JSON handling, a malicious or compromised center or TLS
terminator able to exploit one), or a local foothold already inside the runner unit. They gain **full root on the
host on every machine where at least one ordinary user process is running**, catalog-only machines included, which
D9 and T25 treat as the case the hiding protects. This is a stronger route than T25(a): T25(a) needs a misconfigured
root service; this needs only a logged-in user or any non-root service.

### 1.3 Why the interim PR is not the fix

The interim PR (another branch) adds the bus hiding to non-root task units and filters `setfsuid`/`setfsgid` in the
runner unit. That closes the task-unit targets and the one-syscall variant. It leaves:

- **fork and pass the descriptor.** The runner must keep `setuid`, `setgid` and `setgroups` allowed, because the
  catalog drop (`process_linux.go:45`) uses exactly those calls in the fork child. A child that drops to `U`, opens
  `/proc/<victim>/root` and sends the descriptor back over `SCM_RIGHTS` needs nothing else. A seccomp filter cannot
  inspect paths.
- **Ordinary users' processes** in the host namespace. CronHub does not control them, and they cannot be given
  `CAP_WAKE_ALARM` or made non-dumpable.

The definitive property is: **no long-lived, network-facing process is uid 0 and holds `CAP_SETUID`/`CAP_SETGID` at
the same time.** The only reason the runner holds them is the in-process catalog drop, so the drop has to move out of
the runner.

## 2. Options

Every option except C has the same first step: **all catalog execution moves to the launcher**, as
`cronhub-task-<uuid>` transient units, exactly as root catalog entries already run (`scriptrun_linux.go:85-90`). §2.1
describes that common step; §2.2 to §2.4 compare what each option adds on top.

### 2.1 Common step: catalog tasks through the launcher

**Launcher request.** `launcher/1` `start` takes `kind: "catalog"` only with `account: "root"` in practice, because
the launcher resolves `account` against `execution.accounts` (`launcher_linux.go:421-427`) and catalog entries carry
numeric `uid`/`gid` (`config_linux.go:138-139`), not an account name. The step adds:

- **`launcher/2`**: `start` with `kind: "catalog"` carries `task: {task_id, task_version, policy_id, policy_version}`
  instead of `account`. The launcher finds the entry in its own reading of `runner.json` and takes `uid`, `gid` and
  `root` from it. An entry that is absent is `unknown_task`. A uid 0 entry gets the existing root checks (`deny-root`,
  `allow_root`, `job_ids`). The launcher accepts `v: 1` and `v: 2` for at least one release (managed-scripts.md §4.4,
  "Version and upgrade").
- **`job_id` only where it is used.** Today `start` requires a valid `job_id` for every kind (`launcher_linux.go:269`),
  and the runner refuses any managed plan without one (`scriptrun_linux.go:64-68`). The center sends `job_id` only to
  `managed_script/1` or `task_launcher/1` runners and only from migration 00026 on
  (`backend/control_machine.go:613-621`). A non-root catalog entry has no use for it, so it becomes optional there.
  This keeps catalog tasks working against a server older than R3.
- **Catalog units are pinned by the launcher, not the runner.** Today the helper runs whatever `path`, `args` and `dir`
  the runner sends (`taskexec_linux.go:37-44`, `59-80`; no `trustedExecutable` check). For `kind: "catalog"` the
  launcher adds `--task-id`, `--task-version`, `--policy-id` and `--policy-version` to the helper's `ExecStart=`
  (separate arguments, each from the validated key, like the attempt UUID). The helper, still uid 0 before its drop, re-reads `runner.json`, checks
  `trustedExecutable` itself, and uses the entry's executable, arguments and working directory. The runner's request
  then contributes only the output pipe and the environment, which is fixed for catalog (`scriptrun_linux.go:88`). A
  compromised runner can then run a catalog entry only as that entry's uid, not an arbitrary binary (§5, T21).

**Unit profile.** Non-root catalog units use the existing non-root profile (`launcher_linux.go:468-494`), including
`CAP_WAKE_ALARM`, the ptrace-class filter and, after the interim PR, the bus hiding. Two inputs are missing for
catalog entries:

- **Writable paths.** Today a catalog task writes where an operator added `ReadWritePaths=` to the runner unit
  (`README.md:63-66`). That override does not reach a task unit. Each catalog entry needs an optional
  `read_write_paths`, validated like an account's (`execconfig_linux.go:220-247`). The upgrade (§3.3) must detect
  `ReadWritePaths=` in `webkit-runner.service.d/` overrides and refuse to switch until they are moved.
- **Memory (owner decision 2026-12-24, Q5).** Today a task unit gets `execution.limits.non_root` (default 1 GiB) or
  `root` (default 4 GiB) (`execconfig_linux.go:24-27`, `108-120`), and on cgroup v2 `MemorySwapMax=0`
  (`launcher_linux.go:502-504`). The owner rejected that default, because database dumps, `gpg` and heavy-I/O jobs
  would be OOM-killed. The new policy applies to managed scripts and catalog tasks, root and non-root:
  - The default `MemoryMax=` is **80 % of the host's RAM**, computed by the launcher at each start from `MemTotal`.
    The admin can set a fixed value in `runner.json` (`execution.limits`), which then becomes the machine cap.
  - **Swap is allowed by default**: `MemorySwapMax=0` is no longer set.
  - A new per-job **`memory_max`** field in the revision, approved like any other field, may lower the limit for that
    job. It must not exceed the machine cap. **Implemented (0.6.x, migration 00029, managed-scripts.md §4.8):** the
    launcher enforces `min(memory_max, machine cap)`; the center validates only the absolute bounds (64 MiB to 1 TiB),
    because current servers refuse a new heartbeat profile member (§2.5), and the field is sent only to runners that
    advertise the capability `memory_max/1`. Script revisions only until catalog tasks run through the launcher.

  `TasksMax=` keeps the `execution.limits` defaults. **This policy is delivered by a separate PR, not by this ADR's
  phases (script and root part merged; the catalog part follows Phase 2).** Catalog tasks today share the runner's cgroup: 256 MiB in total, or 2 GiB in total with
  `catalog-concurrency.conf`, so one heavy task on a drop-in machine can use up to about 2 GiB, more than the old 1 GiB
  per-unit default. Phase 2 therefore does not ship before that PR is merged. The machine cap has to reach the center
  as a capability or a server-first profile member (see §2.5: current servers refuse new profile members). On cgroup
  v1/hybrid hosts the limit is `MemoryLimit=` and swap is not limited anyway, so "swap allowed" changes behaviour only
  on cgroup v2.

**Opt-in gates that must change.** Today everything managed is gated on `execution.optedIn()` (managed scripts or
`allow_root`, `execconfig_linux.go:83-84`):

- `prepareManaged` refuses every plan when `r.managed == nil || !e.optedIn()` (`scriptrun_linux.go:47-51`), and
  `r.managed` is created only on opted-in machines (`main_linux.go:165-176`). Both gates become "opted in **or**
  catalog runs through the launcher".
- The launcher resolves `account` only against `execution.accounts` and refuses anything else for a non-root start
  (`launcher_linux.go:421-427`, `unknown_account`). Catalog entries are not accounts, so a catalog-only machine is
  refused today. `launcher/2` (above) replaces the account lookup with the catalog lookup for `kind: "catalog"`, and the
  launcher must not require `managed_scripts` or `allow_root` for a non-root catalog start.
- `advertisement()` returns before any launcher capability for a machine that has not opted in
  (`scriptrun_linux.go:232-234`), so a catalog-only machine never sends `task_launcher/1` or `profile.launcher` today.
  It must append `task_launcher/1` when the launcher works and the new `catalog_launcher/1` whenever the catalog model is `launcher` (§2.5), **without** adding profile
  members: the opt-in profile fields stay limited to opted-in machines (below and §2.5).

**Runner side.** `rootCatalog(t)` becomes "every catalog entry" on a machine where the launcher path is selected.
`catalogUsable` then requires the launcher for every entry (`scriptrun_linux.go:266-272`). `catalogKeys`
(`runner_linux.go:406-418`) therefore stops advertising the catalog while the launcher is unavailable, and the
server stops offering it, because `taskOfferedSQL` matches the advertised catalog. Claiming and running need no server
change; reporting the model and the outage does (§2.5). The exec socket and the managed-execution handle are created on every machine, not only on opt-in
(`main_linux.go:165-176`). `webkit-runner setup` installs the launcher whenever catalog entries exist
(`setup_linux.go:30`). `postinst` does not run `setup` today, so the upgrade order matters (§3.3).

**Configuration compatibility.** `runner.json` is decoded with `DisallowUnknownFields` (`config_linux.go:255-258`) by
the runner and, per request, by the launcher. Any new member (`execution.catalog_exec`, per-entry `read_write_paths`)
makes an older runner **and** an older launcher refuse the whole file. Every rollback (§3.1) therefore reverts
`runner.json` first.

**Observation import.** The observation-import collector ([observation-import.md](observation-import.md)) reads other
users' crontabs. Under A it lacks `CAP_DAC_OVERRIDE`, and under B the runner is not root, so the collector cannot live
in the runner process; it needs its own unit or the launcher model.

**Effects of the common step:**

| Concern | Today (in-runner) | Through the launcher |
|---|---|---|
| Machines without the launcher | Catalog runs | **No catalog** unless the in-process path is kept for them (owner question Q2). Every systemd ≥ 239 host can run the launcher (§4.4 host table, VM lab). |
| `task_launcher/1` | Advertised when the launcher works (`scriptrun_linux.go:252-254`), opt-in machines only | Advertised by every systemd runner, so every claim from an R3+ server carries `job_id` and `scheduled_for`. The runner already decodes them. See §2.5 for an advisory `catalog_launcher/1`. |
| Non-systemd path | `Dockerfile`: in-process, three capabilities | Unchanged unless Q2 removes it. It is the only remaining user of `execute()`. In a container the runner shares a PID namespace only with the container, and the host's bus is not mounted (`README.md:128-129`), so the finding does not reach the host. |
| Local mode offline | In-process, no dependency | Needs the launcher, which is local (unix socket, `PrivateNetwork=yes`). Offline is unaffected. **Launcher down now stops Local catalog ticks** (`policy_denied`, `launcher_unavailable`), where today it stops only scripts and root. |
| Output capture | Head only: `execute` never sets `headTail` (`process_linux.go:48-51`). managed-scripts.md §4.6 says catalog tasks get head and tail; that is true only for root catalog entries today. | Head and tail for runs above 3 600 s (`managed_linux.go:464`), the same limit and redaction. Output now ends when the helper's copy closes, bounded by `outputGrace` (`managed_linux.go:503-508`). |
| Kill | SIGKILL to the group by the runner (`process_linux.go:69`); escaped descendants stay in the runner cgroup until it stops; subreaper reaps them | Kill message on the exec socket; launcher `stop` after 10 s (`managed_linux.go:489-502`); `RuntimeMaxSec` as the third layer; `KillMode=control-group` ends escaped descendants when the unit ends. The subreaper is no longer needed under systemd. |
| Timeouts | Runner timer only (`worker_linux.go:454`) | Same runner timer, plus `RuntimeMaxSec = deadline + 60 s` if the runner dies |
| Start failure | `failed` when `orphans.start` fails | `failed` after the 30 s helper wait on systemd 239 (`managed_linux.go:438-446`), or `policy_denied`/`launcher_unavailable` if the launcher cannot be reached |
| cgroup accounting | Shared with the runner; the drop-in sizes the sum | One unit per run with its own `MemoryMax`/`TasksMax`; the runner's own cgroup can return to the shipped 256M/64. `catalog-concurrency.conf` and `checkUnitLimits` are retired. |
| OOM | One OOM kill stops the runner and every run unless `OOMPolicy=continue` (≥ 243) is installed; on 239 no remedy (`README.md:270-281`) | Confined to the task unit, whose limit is the job's `memory_max` or the machine cap (80 % of RAM by default, swap allowed; Q5); `OOMPolicy=continue` on ≥ 243 so the helper reports, `Result=oom-kill` → `failed` (`managed_linux.go:381-389`); the runner never stops for a task's OOM |
| busguard self-check | Covers runner and catalog tasks (shared namespace) | Covers the runner only. Catalog tasks get the bus hiding from their own unit (interim PR). Today's README promise holds: catalog tasks cannot use `systemctl`. |
| Environment, cwd | `PATH`, `LANG`, `WorkingDir`, shared `PrivateTmp` | Same values; `PrivateTmp` per run, so files left in `/tmp` between runs are no longer shared |
| Performance | fork+exec | One `StartTransientUnit` plus job wait, helper connect, `StopUnit`/`ResetFailedUnit` per run, 4 to 6 launcher round trips. **Not measured.** The only datum is the bus client's first-call wait (worst 116 ms in 200 calls, r3r4 lab). Expect well under a second per start; §6 measures p50/p95. The launcher serves 128 requests at once (`launcher_linux.go:42`). Each run adds unit start and stop lines to the journal. |

### 2.2 Option A: runner keeps uid 0, holds no capabilities

`webkit-runner.service` gets `CapabilityBoundingSet=` (empty; in Phase 2 through the drop-in of §3.1) stays root (it sets no `User=`; managed-scripts.md 4.4 "systemd 255"), keeps the bus hiding, the ptrace-class
filter and the self-check. The in-process catalog path is removed or disabled on systemd hosts.

- **Closes the finding.** Without `CAP_SETUID`/`CAP_SETGID` the runner's fsuid is 0 for good. `/proc/<pid>/root` of a
  non-root process fails the uid comparison. A non-root helper (`SETUID SETGID WAKE_ALARM`) and the launcher
  (`WAKE_ALARM`) are not subsets of the empty set. Root task units have full sets. The fork-and-pass path has nothing
  to drop to.
- **What remains**, because the runner is still uid 0:
  - T25(a): a dumpable root process with an **empty** permitted set that sees the bus is still readable. The
    subset-of-empty case is narrower than today's subset of three capabilities.
  - T25(b): the journal's `RelinquishVar` and resolved's `Monitor` accept uid 0.
  - T25(c): root-owned sockets such as `/run/docker.sock` (root:docker 0660) accept the owner, which is a path to root
    on catalog-only machines.
  - Owner access to root-owned files in the runner's own view, without capabilities. `ProtectSystem=strict` makes
    them read-only but not hidden, so a compromised runner reads `/etc/ssh/ssh_host_*_key` (0600 root) and on
    Debian-family hosts `/etc/shadow` (0640 root:shadow). On RHEL `/etc/shadow` is 0000 and needs
    `CAP_DAC_OVERRIDE`, which the runner would not have.
  - Signals to every uid 0 process (same uid; `CAP_KILL` not needed): denial of service against the launcher, sshd
    and other root daemons, and `kill(-1, …)` against all of them at once. That includes **PID 1**. systemd acts on
    the signals it handles: `SIGRTMIN+1`/`+2` isolate rescue or emergency, and `SIGRTMIN+4`/`+5` power off or reboot.
    All of this is possible today; it needs no capability. A does not remove it, and B does.
- **Peer authentication is unchanged.** The runner is still uid 0 in `/system.slice/webkit-runner.service`
  (`launcher_linux.go:211`, `peer_linux.go:105`). T26 is unchanged.
- **Kill switches** keep their root-owned files in `/etc/webkit-runner` (`killswitch_linux.go:20-21`). The runner
  cannot remove them (read-only `/etc`), and with the finding closed it has no other view in which it could.
- **Credentials and state:** no change. The state directory stays root 0700 (`trustedDirectories` at
  `state_linux.go:49`, mode check at `:53`), and the
  credential file stays private and root-owned (`config_linux.go:285`, `api_linux.go:676-686`).
- **Upgrade and rollback:** the common step plus the capability drop-in, in the order of §3.3. Rollback follows §3.3:
  revert `runner.json`, remove the drop-in, then reinstall. No file changes ownership.
- **Code checks that change:** `requireNoNewPrivileges` stays. A start-time check refuses the in-process catalog path
  when `CAP_SETUID` is absent, so an override that re-adds the path without the capability fails loudly. The subreaper
  and `checkUnitLimits` go.
- **Effort:** the common step about 12 to 15 engineer-days (`launcher/2`, helper pinning, `job_id` relaxation, opt-in
  gates, advertisement, per-entry `read_write_paths`, setup and `postinst` ordering, override detection, tests); A
  itself about 2 days of code and 2 to 3 days of container lab.

### 2.3 Option B: runner as a dedicated non-root user

`webkit-runner.service` gets `User=webkit-runner`, `Group=webkit-runner` (a system user, `useradd --system --no-create-home --shell /usr/sbin/nologin`; there is
no deb or rpm today, so `packaging/postinst` creates it idempotently and the README gives the same command for manual
installs; whether its uid must be the same on every host is Q12), `CapabilityBoundingSet=` (empty). The launcher is the
only root CronHub service that is always present. Root work happens only in task units. `User=webkit-runner` with an empty bounding set is not affected by the systemd 255 `CAP_SETUID` drop (the runner holds no capability). `TestShippedUnitsSetNoUserOrGroup` then allows `User=webkit-runner`/`Group=webkit-runner` on the runner unit only and keeps refusing them on the launcher.

- **Closes the finding and most of T25.** A non-root runner fails the uid comparison against every root process and
  every other user's process. It cannot take another fsuid. systemd refuses it unit management even if it reached the
  bus (lab P05: uid 1000 DENIED), so the bus hiding becomes defence in depth instead of the only control. The journal
  and resolver uid 0 methods (T25b) refuse it. Root-owned sockets (T25c) refuse it unless the user is put in their
  group (the README must say never to add `webkit-runner` to `docker`, `libvirt`, `lxd` or `adm`). Abstract unix
  sockets have no file permissions; whether they refuse the non-root runner depends on each daemon's own peer check,
  so they are only as closed as that check. It cannot read
  `ssh_host_*_key` or `/etc/shadow`, cannot signal root processes, and cannot write root-owned files.
- **Credentials and state ownership.** Several checks assume root ownership and must change. The rule is **"owned by
  the configured runner user"** (resolved from `/etc/passwd` by name), never "owned by the process euid": `enroll`
  and `drain`, and `postinst`'s drain probe, run as root and must accept the same state directory.
  - `openStateStore` calls `trustedDirectories(dir)` on the state directory itself (`state_linux.go:49`), which requires
    root ownership up to `/`, then checks mode 0700 (`:53`). It becomes: parents root-owned and not group- or
    world-writable, the directory owned by the runner user with mode 0700.
  - `readTrustedFile` requires `Uid == 0` (`config_linux.go:285`) **and** calls `trustedDirectories` on the file's
    directory (`config_linux.go:288`). For files in the state directory (credentials, cache, attempts, Local state)
    both become "runner user" for the file and the state directory, "root" above it. `runner.json` stays root-owned,
    mode 0640 root:webkit-runner or 0644. It holds no secret: the credential is in the state directory.
  - `drain` calls `trustedDirectories(cfg.StateDir)` (`main_linux.go:90`) and would refuse a runner-owned directory,
    which breaks the `postinst` drain probe (`packaging/postinst:26`). It takes the same rule.
  - `main_linux.go:79-81` refuses every subcommand unless euid 0. `run` must accept the runner user. `enroll`,
    `drain` and `setup` remain operator commands run as root; `enroll` and the migration write files and then
    `chown` them to the runner user.
- **Prerequisites the runner user needs.**
  - Search permission on the directories of every catalog executable: `catalogKeys` runs `trustedExecutable`
    (`runner_linux.go:413`), and an unreadable path drops the entry from the advertisement.
  - Read access to `ca_file` (`api_linux.go:283`).
  - Read access to `runner.json`, and search permission on `/etc/webkit-runner`.
- **The runner identity is reserved.** Config validation (`execconfig_linux.go:220-247`, `config_linux.go:230-249`)
  and the launcher refuse any account or catalog entry whose uid or gid is the runner user's. Such a task would own the
  state directory (the mTLS key, attempts, cache) and could connect to the launcher socket as the runner.
  `RestrictSUIDSGID=yes` on the runner unit is load-bearing: it stops a compromised runner from leaving a
  setuid/setgid `webkit-runner` file for another local user to execute. It arrived in systemd 242, but RHEL 8's 239
  may carry a backport, so whether it is honoured there is a **VM lab check**. Where it is not, the protection is
  that the runner can write nowhere but its 0700 state directory and its 2750 runtime directory, which other users
  cannot traverse; `/dev/shm` is mounted `nosuid`, so a file left there does not help.
  - The reserved-identity check resolves `webkit-runner` through `/etc/passwd`. When the user does not exist (the
    container build, or before Phase 3), the check is skipped.
  - The mTLS private key (`credentials.json`, `KeyPEM`, written by `enroll_linux.go:91`) and every later renewal are
    written by the runner, owned by `webkit-runner`, mode 0600. The key is not newly exposed: today a compromised
    runner reads it as root; under B it reads it as its owner.
  - The script cache (T5) becomes `webkit-runner`-owned 0600. Other non-root users still cannot write it, and it is
    re-hashed and sealed before every run.
- **Kill switches.** `/etc/webkit-runner/deny-*` stay root-owned. The runner needs search permission on
  `/etc/webkit-runner` (0755, or 0750 root:webkit-runner). `switchOn` treats `EACCES` as on
  (`launcher_linux.go:377-380`), so a wrong mode fails closed: it blocks root and scripts, it never unblocks them.
  The runner can no longer delete a switch in any view.
- **Exec socket.** `RuntimeDirectory=webkit-runner` becomes owned by `webkit-runner`. A non-root task unit's helper
  connects as uid 0 **without** `CAP_DAC_OVERRIDE` (its bounding set is `SETUID SETGID WAKE_ALARM`), so a 0600 socket
  owned by `webkit-runner` refuses it. Three choices:
  - (i) add `CAP_DAC_OVERRIDE` to the non-root task-unit bounding set. The helper's `setuid` to a non-zero uid clears
    it before the task's `execve` (no `SECBIT_KEEP_CAPS`, `NoNewPrivileges=yes`).
  - (ii) directory 0711 and socket 0666, with the peer check (uid 0 and the exact task-unit cgroup,
    `managed_linux.go:105-130`) as the only gate. Any local user can then make the runner log refusals.
  - (iii) a **setgid directory**: `/run/webkit-runner` created by `tmpfiles.d` as `d /run/webkit-runner 2750
    webkit-runner root -`, with `ReadWritePaths=/run/webkit-runner` in place of `RuntimeDirectory=`. The runner owns
    the directory and its socket, which inherits group root; the runner sets the socket to 0660. The helper connects
    through its gid 0. Other users cannot traverse the directory. Members of group root and full-capability root are
    still refused by the peer check.

  **Chosen: (iii).** Task units gain no capability, so the "never a subset" reasoning of managed-scripts.md §4.4 is
  untouched, and nothing beyond ordinary DAC is involved. It needs code and unit changes:
  - `execServer.listen` refuses any group or other bit on the directory (`managed_linux.go:76-77`) and forces the
    socket to 0600 (`:86`). Under B it must require exactly mode 02750 with group root on the directory, and set the
    socket to 0660.
  - `ReadWritePaths=` fails the unit with `226/NAMESPACE` when the path is missing. It is written
    `ReadWritePaths=-/run/webkit-runner`, and `postinst` runs `systemd-tmpfiles --create` before the first start.
    With the `-` prefix a missing directory only makes `listen` fail, and the runner reports it.
  - A unit test for the new mode check. A lab check on systemd 239, with SELinux enforcing, of tmpfiles ordering at
    boot and against the socket units.
- **Launcher socket and peer authentication.**
  - `cronhub-task-launcher.socket` becomes `SocketMode=0660`, `SocketGroup=webkit-runner` (today 0600 root,
    `packaging/cronhub-task-launcher.socket:8-10`).
  - `identifyPeer` hard-codes uid 0 (`peer_linux.go:105`). It takes the expected uid as a parameter: uid 0 for the exec
    socket (the helper, before its drop) and the runner user's uid for the launcher.
  - The launcher resolves `webkit-runner` from `/etc/passwd` at start (system user; Go's pure `os/user` reads only
    that file). A missing user means "launcher unavailable".
  - During the migration window the launcher accepts **either** uid 0 **or** the runner uid, always in exactly
    `/system.slice/webkit-runner.service`. Once catalog tasks are out of that cgroup, only the runner lives there. The
    window is releases **N+2 and N+3**; **from N+4** the launcher accepts the runner uid only. Two releases, because:
    - `postinst` restarts the launcher **before** the old root runner has drained (§3.3), so the new launcher must
      serve that draining uid 0 runner's `stop`, `status` and `list`;
    - a machine that upgrades from N+1 straight to N+3 drains an N+1 root runner against an N+3 launcher.
    
    A rollback reinstalls the old launcher as well, so the window is not needed for rollback. An upgrade from N+1 or
    earlier straight to N+4 or later is not supported: it must pass through N+2 or N+3.
  - `SO_PEERCRED` and `SO_PEERPIDFD` work for a non-root peer. The pidfd path is unchanged. The non-root runner can
    read `/proc/<helper>/cgroup` (mode 0444) **unless** `/proc` is mounted with `hidepid=1/2/invisible`. On such hosts
    it cannot authenticate helpers. The fix is the procfs `gid=` exemption or `ProcSubset=`/`ProtectProc=` review.
    A mountinfo without `gid=` is not "no group exempt": the kernel's default `pid_gid` is group 0 (`show_options`
    prints `gid=` only when it is not 0), so group 0 is exempt (the launcher, root with the runner group, is not hidden
    from).
    That default is the host's group 0, so the check assumes it only when `/proc/self/gid_map` is the identity map
    (`0 0 4294967295`). In a user namespace (unprivileged LXC/LXD maps its group 0 to e.g. 100000) or with an unreadable
    map, plain `hidepid` counts as hiding from the launcher: a running launcher fails closed, a stopped one is probed.
    This must be detected at start and reported. `setup --runner-user` check (g) also measures it in the units' own
    namespaces: the runner from `/proc/<MainPID>/mountinfo` or a `systemd-run` probe; a running launcher from its
    `/proc/<MainPID>/mountinfo` plus its unit's `PrivatePIDs=` (fail closed when the settings cannot be read); a stopped
    (socket-activated) launcher passes on the host view when the host's `/proc` hides nothing and the unit sets no
    `ProtectProc=`, `ProcSubset=` or `PrivatePIDs=`, else by a probe as root with its sandbox properties, capability
    bounding set and the runner group (fail closed, also on an unreadable or empty `CapabilityBoundingSet=`). After the
    flip restarts the runner it measures the new process and fails the flip when `/proc` is hidden (not with
    `--no-restart`, and not when the runner was not active before the flip). `PrivatePIDs=yes` (systemd 257+) on either unit fails the check:
    the unit would see none of the other's processes.
  - **T26 (double read, kernels before 6.5).** On the launcher socket the residual becomes "a `webkit-runner` process
    inside the runner's cgroup at both reads", and that is only the runner. A reused PID owned by root reports uid 0
    and is refused once the migration window closes. For the launcher socket T26 is therefore **effectively
    closed**. The exec-socket side is unchanged.
- **busguard.** The self-check stays as it is: status 7 at start, 6 later. Hiding stays, so the check still passes.
  With B the bus is refused by uid anyway. Relaxing the check is a later, separate decision.
- **Upgrade and migration of an existing install** (drained, §3.3):
  1. `postinst` creates the user (idempotent).
  2. The default state directory needs no command. `StateDirectory=webkit-runner` makes systemd change the ownership
     of `/var/lib/webkit-runner` recursively to `User=` on every start, in both directions: to `webkit-runner` under
     the new unit, back to root under an old one. `webkit-runner migrate-state --to-user|--to-root` exists only for a
     non-default `state_dir` (`config_linux.go:180-182`), which systemd does not touch. It must:
     - refuse unless the runner unit is inactive, the state lock is free and no process of the runner uid is left;
     - change ownership with `lchown` and `O_NOFOLLOW` walks;
     - refuse any file type other than regular files and directories, and any regular file with more than one link
       (`st_nlink > 1`).
  3. Install the new unit and start. A runner that finds a state directory not owned by the runner user refuses with
     the command to run.
- **Rollback.** An older runner refuses a state directory that is not root-owned (`state_linux.go:49`). Rollback is:
  drain, revert `runner.json` (§2.1), install the old package and unit (systemd changes the default state directory back
  to root at start; `migrate-state --to-root` for any other), restart the launcher. The recursive change on systemd
  239 must be proven in the VM lab, in both directions.
- **Effort:** the common step and A, plus about 8 to 12 engineer-days: ownership checks, reserved identity, migration
  and rollback command, socket modes, peer parameter, enrollment, README. A VM lab of migration and rollback on
  Rocky 8 (v1, SELinux enforcing) and Ubuntu 20.04 comes on top.

### 2.4 Option C: status quo plus mitigations

Keep the in-process drop and its capabilities, add the interim PR, and add further filters, for example: a seccomp
filter that allows `setuid` only to the configured catalog uids (the unit file is static, so the filter would have to be
generated per machine, and it would still allow the fork-and-pass path towards every process of those uids);
`ProtectProc=` (systemd ≥ 247, absent on RHEL 8 and Ubuntu 20.04, and its visibility check is the same ptrace rule
that the fsuid change satisfies); `PrivatePIDs=` (systemd ≥ 257, not on any supported host); an LSM policy (not portable
across AppArmor, SELinux and none).

**Insufficient.** Every mitigation filters a symptom of one property: a uid 0 process that can become any user.
The fork-and-pass path needs only the calls the catalog drop itself needs, and the targets (ordinary users' processes)
are outside CronHub's control. C also keeps the shared-cgroup OOM and limit problems of §2.1. It is acceptable only as
the state between the interim PR and Phase 2 below.

### 2.5 Capability negotiation and mixed versions

> **Superseded 2026-12-28 (no older deployments; compatibility removed in #104–#108):** the runner no longer steps down. It always sends one full heartbeat, and a server that refuses it is an error that is logged and retried, so the `protoRootCatalog` / `protoCatalogDigest` levels, the `unknown_field` repeats and the re-probe below are history. Skew that still happens in normal upgrades (a launcher process not restarted after a runner upgrade, a runner upgraded behind its server, replicas of two builds during a rolling deploy) is unchanged. The text below is kept as written.

- **Claiming and running need no server change.** The catalog is offered by the advertised keys, and the runner
  withholds them while the launcher is unavailable. `job_id` becomes optional for non-root catalog, so pre-R3 servers
  keep working. The heartbeat stays within 16 capabilities (`backend/control_machine.go:305-311`; at most 12 with
  `memory_max/1`, `catalog_root/1`, `catalog_digest/1` and `local_run_as/1`).
- **The model travels as a capability name, never as a profile member.** The server decodes the profile strictly
  (`backend/control_machine.go:71-83`, `runnerProfile`). A new member such as `catalog_exec` would make current and
  older servers refuse the heartbeat, and the runner would step down to a heartbeat without capabilities
  (`api_linux.go:224-247`). `profile.launcher` and the other opt-in members are refused by servers before B6
  (`api_linux.go:254-255`), so catalog-only machines keep sending none of them. Capability names that match the
  pattern are stored by every server that accepts capabilities (`control_machine.go:308-311`). The runner therefore
  sends (runner part as implemented in Phase 1 sub-PR 1, §3.4):
  - `catalog_launcher/1` whenever the catalog model is `launcher` (§3.1), **whether or not the launcher is up**: it
    states the model, not the health;
  - `task_launcher/1` whenever the launcher is reachable, opted in or not (§2.1). **Runner-part requirement:** in the
    launcher model the launcher counts as reachable only after the startup sweep **and** a `launcher/2` reply; a
    launcher that answers `unsupported_version` to `launcher/2` (an old process, see below) counts as unavailable, so
    the runner drops `task_launcher/1` and withholds its catalog keys. On an in-process machine that opted in to
    scripts or root, `task_launcher/1` keeps its earlier meaning (the launcher answers `list`), so root catalog claims
    keep their `job_id`. An in-process machine that did not opt in has no launcher client and sends neither.

  Reading the pair: both = launcher model, healthy; `catalog_launcher/1` alone = launcher model, launcher down;
  `task_launcher/1` alone = in-process catalog with a working launcher; neither = an older runner, a container, or
  in-process with no launcher.
- **A backend change is needed** (Q6, Q10), with no migration. **Server part implemented (Phase 1).** The incident
  `runner_launcher_unavailable` covers catalog targets by a stateless rule: the binding is enabled, its stored
  capabilities contain `catalog_launcher/1` and **not** `task_launcher/1`, and it is a target of the active revision of a
  non-archived catalog job. It is the same incident and subject key as the script rule (one per runner). The earlier
  clause "or that is a target of a catalog revision without it" was **intentionally dropped**: `in_process` is the Phase 1
  default, so a missing `catalog_launcher/1` is not an outage. The capability is stored like any other and offers
  nothing; it is already in `capabilities` of the runner list and detail (OpenAPI `Runner.capabilities`). The UI badge
  for the model is follow-up work with the runner part of Phase 1. Older servers store the name and ignore it.
- **Root catalog entries (T13, managed-scripts.md §4.3).** The center learns which catalog entries run as root without
  a profile member either: each `tasks[]` item may carry `root: true`, with the capability `catalog_root/1`. The task
  items are decoded strictly too, so this needs its own heartbeat level above the full one (`protoRootCatalog`): an
  older server refuses the mark with 422 `unknown_field`, and the runner repeats the full level, with the profile,
  without the marks and without `catalog_root/1`. A heartbeat without root entries is accepted by every server that
  takes capabilities. The mark is advisory: the runner holds `runner.json`.
- **Executable digest and Local `run_as` (T13 follow-ups, managed-scripts.md §4.3).** Each `tasks[]` item may carry
  `sha256` with the capability `catalog_digest/1`, at one more heartbeat level above the root one
  (`protoCatalogDigest`): an older server answers 422 `unknown_field`, and the runner repeats one level down, with the
  root marks and `catalog_root/1` and without the digests, then probes the top level again like the others. The Local
  report of a started catalog tick may carry `run_as` (`root` or `catalog`), announced by the capability
  `local_run_as/1` (sent with `local_schedule/1`; no heartbeat level, an older server stores the name and ignores it);
  a server that predates the field refuses it with 422 `unknown_field` and the runner drops it for good. The server
  reads each only from a runner that advertises the capability.
- **Runner and launcher of different versions.** The package upgrade replaces one binary, but a launcher process
  started earlier keeps its old code; `setup` restarts it only when its unit text changed (`setup_linux.go:74-80`). A
  new runner sends `launcher/2` and the old process answers `unsupported_version`, which means "launcher unavailable"
  and, with the common step, **no catalog**. That holds for the runner's probe (`features`, no new member). A
  `launcher/2` **start** carries the `task` member, which an old launcher's exact-member check refuses first: it answers
  `malformed` (in `v: 1`), the run is reported `failed`, and the runner marks the launcher unavailable at once and rechecks it. This needs
  the launcher to be replaced by an older binary after a successful probe (§3.4). `postinst` must therefore `try-restart cronhub-task-launcher.service`
  (safe: running task units do not depend on it, managed-scripts.md §4.4). There is no deb or rpm: this line goes into
  `packaging/postinst`, and the README's manual steps say the same (Q9). The new launcher accepts `v: 1` from a runner
  still draining.
- **Mixed fleet.** Machines on the old runner keep in-process catalog and the three capabilities until upgraded.
  Nothing in the center depends on which model a runner uses, beyond the advisory capability.

### 2.6 Comparison

| | A: uid 0, no caps | B: non-root user | C: status quo + filters |
|---|---|---|---|
| Closes the finding (fsuid, fork-and-pass, users' processes) | Yes | Yes | No |
| T25(a) empty-set root services | Narrowed, open | Closed | Open |
| T25(b) journal/resolver uid 0 methods | Open | Closed | Open |
| T25(c) root-owned sockets (Docker, libvirt, …) | Open | Closed (unless group) | Open |
| Reads root-owned secrets (host keys) | Yes | No | Yes |
| Signals root processes and PID 1 (rescue, reboot, power off) | Yes | No | Yes |
| Bus control | Hiding only | uid refusal + hiding | Hiding only |
| State and credential migration | None | chown + rollback command | None |
| Peer check changes | None | Expected uid parameter, socket group, `hidepid` | None |
| Container image | Keeps in-process (Q2) | Keeps in-process (Q2) | Same |
| Effort (code + lab, excl. reviews) | ~16–20 days incl. common step | A + ~8–12 days + VM lab | Interim PR only |

## 3. Recommendation and rollout

**Recommendation: B as the end state, delivered through A.** A is the common step plus a capability drop-in, installed in a checked order (§3.3). It
closes the reported finding on every systemd host and needs no state migration, so it can ship first and be rolled back
by reinstalling. B then removes uid 0 from the network-facing process altogether. That is the only option that also
closes T25(b) and (c) and stops a compromised runner from reading host secrets. B's extra cost is mostly migration and
lab work, not design risk. If B slips, A is an acceptable resting point (Q7).

### 3.1 Phases

**How the runner picks the model.** At start the runner resolves the model in this order:

- `execution.catalog_exec` in `runner.json`, if set;
- otherwise `launcher` when the process does **not** hold `CAP_SETUID`;
- otherwise `in_process`.

The default therefore flips with the unit's capability set, not with a new `runner.json` member, so the Phase 2 flip and
its rollback touch only a unit drop-in.

The runner also checks two inconsistent states at start:

- `in_process` without `CAP_SETUID` refuses to start, with its own exit status listed in `RestartPreventExitStatus=`;
- `launcher` while the launcher does not answer withholds the catalog, as in "Launcher unavailable".

| Phase | Release | Change | Default | Rollback |
|---|---|---|---|---|
| 0 | now | Interim PR (bus hiding in non-root task units, `setfsuid`/`setfsgid` filter) | on | package |
| 1 | N | Common step (§2.1): `launcher/2`, helper pinning, optional `job_id`, opt-in gates and advertisement, per-entry `read_write_paths`, `catalog_launcher/1`, backend incident and fleet view (Q10; **server part done**, no migration; the runner part and the UI badge are still open). `setup` installs the launcher whenever catalog entries exist; `postinst` runs `setup` and restarts the launcher (Q9). `execution.catalog_exec: "launcher"` is the opt-in for pilot machines. | `in_process` | **revert `runner.json` first** (remove `catalog_exec` and per-entry `read_write_paths`: an older runner and launcher refuse unknown members, `config_linux.go:255-258`), then the package |
| 2 | N+1 | **A.** `webkit-runner setup --catalog-launcher` flips the machine in a fixed order (§3.3). The last step installs the drop-in `10-catalog-launcher.conf` with an empty `CapabilityBoundingSet=` (an empty assignment resets the list). The runner then resolves `launcher`. A machine whose checks fail keeps the three capabilities and `in_process`, and setup says why. `catalog-concurrency.conf` is no longer needed with `launcher`. | `launcher` where the checks passed (go/no-go gate: Q11) | remove the drop-in, `daemon-reload`, restart after a drain; revert `runner.json` if Phase 1 members were added |
| 3 | N+2 | **B.** Base unit `User=webkit-runner`, `CapabilityBoundingSet=` empty, setgid runtime directory, launcher socket group, peer uid parameter, reserved identity. `in_process` refused under systemd. In-process code stays only for the container image (Q2). | non-root | revert `runner.json`, old package and unit (systemd changes the default state directory back to root at start; `migrate-state --to-root` for any other), restart the launcher |

Deprecating in-runner catalog execution:

- `execute`, `runAsTaskUser`, the subreaper and `checkUnitLimits` stay compiled for the container build only.
- Under systemd, from Phase 3 the runner refuses `in_process` at start. The test is whether its own cgroup is
  `/system.slice/webkit-runner.service`; the presence of `/run/systemd/system` cannot be used, because the unit hides
  it.
- The fleet view lists machines still on `in_process`: runners with catalog entries that do not advertise
  `catalog_launcher/1` (§2.5; the badge is follow-up work). It does not use a profile member.

### 3.2 Hosts

| Host | systemd | Phase 2 (A) | Phase 3 (B) |
|---|---|---|---|
| Ubuntu 20.04 | 245 | Yes; hybrid cgroup limits via `MemoryLimit=` (VM proven for scripts) | Yes; VM proof of migration needed |
| Ubuntu 22.04 / 24.04 | 249 / 255 | Yes | Yes |
| Debian 11 / 12 | 247 / 252 | Yes (11 best effort) | Yes |
| RHEL/Rocky/Alma 8 | 239 | Yes; `Type=simple`, no `OOMPolicy` (a catalog OOM reports `failed` from the helper as on 239 today for scripts) | Yes; VM proof with SELinux enforcing needed (non-root runner, launcher socket group, helper connect through the setgid runtime directory, recursive `StateDirectory=` ownership change both ways, whether `RestrictSUIDSGID=` is honoured (§2.3)) |
| RHEL/Rocky/Alma 9 | 252 | Yes | Yes; SELinux VM check |
| Container image | none | in-process kept (Q2) | in-process kept (Q2) |

### 3.3 Upgrade order and who enforces it

There is no deb or rpm. The shipped pieces are `packaging/postinst` (run by whatever installs the binary) and the
README's manual steps. `postinst` today only reloads systemd, probes for a drain and restarts the runner
(`packaging/postinst:21-54`). It never runs `setup`, and only `setup` installs the launcher (`setup_linux.go:30`).
A default flip without the steps below would leave catalog-only machines with no catalog.

**Phase 1 and every later release.** `postinst`, in this order:

1. creates the `webkit-runner` user (from Phase 3; idempotent);
2. runs `webkit-runner setup`, which installs the launcher whenever catalog entries exist;
3. runs `systemctl try-restart cronhub-task-launcher.service` (no drain needed, managed-scripts.md §4.4);
4. runs the existing drain probe and restart.

Q9 decides whether `postinst` or an operator does steps 2 and 3. The README lists the same steps for manual installs.

**Phase 2 flip** (`webkit-runner setup --catalog-launcher`, run by `postinst` under Q9, or by an operator). Each step
must succeed before the next:

1. The launcher units equal this release's, the socket is enabled and active, and a running launcher process runs the installed binary (read-only unit checks: the launcher serves only the runner's cgroup, so setup cannot ask it; `launcher/2` support is confirmed only by the runner's `task_launcher/1` advertisement).
2. No `ReadWritePaths=` remains in the runner's effective unit (`systemctl show -p ReadWritePaths --value webkit-runner.service`;
   any value is an override, since the shipped unit sets none; this covers drop-ins, the main unit file and `ReadWriteDirectories=`). If some remain, setup prints the paths to move into the catalog entries'
   `read_write_paths` and stops. The machine stays on `in_process` with its capabilities.
3. Every catalog entry validates under the task-unit rules: no working directory or writable path under `/tmp`,
   `/var/tmp` or a home directory (`execconfig_linux.go:236-245`).
4. Setup installs `10-catalog-launcher.conf` and reloads systemd. The new capability set takes effect at the next
   runner start, which `postinst` performs after a drain.

(Implemented, §3.4: the checks also refuse a `runner.json` that pins `catalog_exec: "in_process"`; after the reload
setup confirms that the effective `CapabilityBoundingSet=` lost `CAP_SETUID` and otherwise takes its drop-in back. Run by
an operator, setup then restarts the runner through `postinst`'s drain probe; `--no-restart` leaves the restart to
`postinst`.)

In `postinst` the flip runs **after** the launcher restart (step 3 above) and **before** the drain probe and restart
(step 4), so the runner restarted by step 4 comes up with the new capability set.

Enforcement is split three ways:

- `setup` owns the order.
- `postinst` never flips by itself when a step fails.
- The runner's start-time check (§3.1) makes an inconsistent state visible: it refuses to start, or withholds the
  catalog with `launcher_unavailable`. It never runs a catalog task in a way that cannot work.

**Phase 3.** The user is created by `postinst`. For the default state directory, the unit's `StateDirectory=` changes
the ownership. For a non-default `state_dir`, `migrate-state --to-user` runs after the drain and before the start.

**Rollback** (every phase):

1. drain;
2. **revert `runner.json`** to members the older release knows;
3. remove `10-catalog-launcher.conf` (Phase 2: `webkit-runner setup --catalog-launcher --undo --no-restart`) or
   reinstall the older unit (Phase 3);
4. install the older binary;
5. restart the launcher, then the runner.

### 3.4 Phase 1 implementation status

Phase 1 is split into about five sub-PRs. Each lands behind the opt-in `execution.catalog_exec: "launcher"`; the default
stays `in_process` until Phase 2.

**Sub-PR 1 (done): `launcher/2`, helper pinning, the opt-in.**

- `launcher/2` (`launcher_linux.go`). `start` with `kind: "catalog"` carries `task: {task_id, task_version, policy_id,
  policy_version}` and no `account`; executable, arguments, environment, uid, gid, directory and writable paths are not
  members (an unknown member is `malformed`, as before). `job_id` is optional and, when present, a UUID. The nested
  object is checked for exact member names like the top level. `v: 1` is unchanged (a `task` member in it is
  `malformed`); any other `v` is `unsupported_version`. A reply carries `v: 2` when it answers a decoded `v: 2`
  request, `v: 1` otherwise. The other operations (`stop`, `kill`, `status`, `list`, `features`) take either version.
- The launcher looks the key up in its own `runner.json` (`unknown_task` when absent) and takes uid, gid, root flag,
  `read_write_paths` and limits from the entry. uid 0: `deny-root`, `allow_root`, a `job_id` that `allow_root.job_ids`
  allows, and the root working-directory check. Any other uid: the reserved runner identity, the groups (`checkGroups`),
  the working directory (not under `/tmp`, `/var/tmp` or a home), and the writable paths where they resolve; neither
  `managed_scripts` nor `allow_root` is required, and `deny-scripts` does not apply. With `catalog_exec: "launcher"`
  in its `runner.json` the launcher refuses `launcher/1` catalog starts (`config_refused`, T21). The executable must pass
  `trustedExecutable`. `deadline_seconds` is at most `max(timeout_seconds, 60)` of the entry. Unit properties are those of a script of the same kind: `MemoryMax=` from the Q5 policy (80 % of
  RAM, or the fixed `execution.limits` cap; no per-job value for catalog), no `MemorySwapMax=`, `TasksMax=`, the
  non-root profile with bus hiding, `ReadWritePaths=` exactly the entry's `read_write_paths` (left out when empty).
- **Reserved identity (B, §2.3), early.** Where a `webkit-runner` user or group exists in `/etc/passwd` or
  `/etc/group`, its uid, its primary gid and the group's gid are refused for every account and non-root catalog entry,
  by the runner's host checks at start and by the launcher at every start. Without the user the check is a no-op.
- **Helper pinning** (`taskexec_linux.go`). The launcher adds `--config <path> --task-id … --task-version …
  --policy-id … --policy-version …` to `ExecStart=`. The helper, still uid 0 and non-dumpable, reads `runner.json`,
  finds the entry, requires its uid and gid to be the helper's own arguments, checks `trustedExecutable`, and refuses
  an exec request whose path, arguments, directory or environment differ from the entry and the fixed catalog
  environment (`PATH`, `LANG`): a compromised runner cannot add `LD_PRELOAD` or swap the program. Only then does it
  drop (same order, same post-status wait as before).
- **Runner.** `execution.catalog_exec` (`in_process` default, or `launcher`) selects the model at start; the
  `CAP_SETUID` rule of §3.1 is a TODO for Phase 2. In the launcher model the exec socket and the launcher client exist
  without the script opt-in; every catalog entry, Central and Local, goes through `prepareManaged` and `runUnit` with
  the key (`launcher/2`); output capture, kill, timeout and `RuntimeMaxSec=` are the script path's; the in-process
  executor is replaced by a refusal; `checkUnitLimits` is skipped. (The `CAP_SETUID` rule of §3.1 followed with the
  Phase 2 mechanism, below.) The launcher counts as available only after the
  sweep **and** a `launcher/2` `features` reply; an `unsupported_version` answer (an old launcher process) or a start
  refused with it makes it unavailable at once and withholds the catalog keys. `job_id` is optional for non-root
  catalog. `webkit-runner setup` installs the launcher when `catalog_exec` is `launcher`. Advertisement as in §2.5.
- **Configuration.** Per-entry `read_write_paths` (non-root entries only, at most 16, validated like an account's).
  Both new members make an older runner and launcher refuse the file: rollback reverts `runner.json` first (README).

**Sub-PR 2 (done): packaging and setup.**

- `setup` installs the launcher whenever the configuration has catalog entries, or managed scripts, root or
  `catalog_exec: "launcher"` are set; idempotent (`setup_linux.go`).
- `packaging/postinst` runs, in the order of §3.3: `setup`, `try-restart` of the launcher, the drain probe and runner
  restart. When `setup` fails the binary is already replaced, so nothing is restarted and the script exits 1: a running
  runner and launcher keep their old binaries and configuration, a stopped runner stays stopped, and the message names
  both ways out (fix `runner.json`, or roll back). Re-running the script finishes the open steps. A missing
  `runner.json` (first install) skips `setup` with a note. Tested with stubbed `systemctl` and `webkit-runner`
  (`postinst_linux_test.go`).
- `ReadWritePaths=` overrides fail closed: `setup` reads the effective `systemctl show -p ReadWritePaths --value
  webkit-runner.service` (any value is an override; drop-ins are read only to name the files) and warns when one exists and
  the machine has catalog entries or `catalog_exec: "launcher"`. A `BindPaths=` value is warned about too (task units do
  not inherit it). `setup` also reloads systemd when `NeedDaemonReload` is `yes` (`setup_check_linux.go`).
- `setup --catalog-launcher --check` (read-only; the flip itself followed in Phase 2, below) prints a pass or fail line for
  each of: the launcher units match this release, the socket is enabled and active and a running launcher process runs the installed binary (no launcher request: it refuses peers outside the runner's cgroup); no `ReadWritePaths=`
  override remains (a failure to read the drop-ins is a failure); every catalog entry passes the host checks of the
  launcher model (`checkHost` with `catalog_exec` forced to `launcher`). All checks run; the exit status is non-zero
  when any fails.

**Phase 2 mechanism (done; the default flip is pending Q11).** Built and tested, but nothing runs it by itself:

- **Model selection at start** (`catalogmodel_linux.go`): `execution.catalog_exec` if set; otherwise `launcher` when
  the process lacks `CAP_SETUID` (`CapEff` of `/proc/self/status`); otherwise `in_process`. The resolved model is
  written into the runner's in-memory configuration, so the launcher client, `launcher/2`, the unit-limit check, the host
  checks and the advertisement follow it; `runner.json` is not changed. `in_process` without `CAP_SETUID` refuses to
  start with exit status 8, listed in `RestartPreventExitStatus=3 7 8` (a restart gets the same capability set). A probe
  that cannot read the capabilities fails the start with status 1 (restarted), never guesses.
- **systemd 255 state** (owner decision 2026-12-25, M1): the bounding set (`CapBnd`) holds `CAP_SETUID` but the
  effective set does not, and the drop-in is absent: systemd 255 starts a unit with `User=` (even `root`),
  `NoNewPrivileges=` and a seccomp filter that way. `in_process` cannot work there, and Q11 passed on all seven
  distros, so the runner still selects `launcher`, but logs a warning at every start naming the cause and the fix
  (remove `User=`/`Group=` from the unit). The exit-8 message names the same cause instead of `--undo`, and plain
  `setup` warns about `User=` (PR #55's `warnRunnerUser`) and fails when `in_process` is pinned with it. PR #55
  removed `User=`/`Group=` from the shipped units.
- **`webkit-runner setup --catalog-launcher`** (`setup_flip_linux.go`): runs the `--check` checks (now also: `runner.json`
  must not pin `catalog_exec: "in_process"`); on any FAIL writes nothing and exits non-zero. On PASS installs
  `webkit-runner.service.d/10-catalog-launcher.conf` (`CapabilityBoundingSet=` and `AmbientCapabilities=` empty),
  `daemon-reload`, confirms the effective `CapabilityBoundingSet=` no longer holds `CAP_SETUID` (else removes its
  drop-in, reloads and fails; a value that names no capability counts as holding it), then restarts only through
  `postinst`'s rule (and afterwards reads the new main process's `CapEff`, warning when it does not match): `drain --wait --timeout 0` and
  `systemctl try-restart` when nothing is in flight; otherwise exit 4 with the drop-in kept
  and the drain commands printed. A stopped runner is not started; `--no-restart` stops after the check of the
  effective set. Idempotent: no rewrite of an identical drop-in, a reload only on change or `NeedDaemonReload`, no
  restart of a runner whose running process already lacks `CAP_SETUID`.
- **`--undo`** removes the drop-in, reloads and restarts through the same probe; it runs no check. It warns when the
  effective set still lacks `CAP_SETUID` (another drop-in) or `runner.json` sets `catalog_exec: "launcher"`.
- Plain `setup` fails when the drop-in is installed and `runner.json` pins `in_process`, so `postinst` never restarts a
  runner into the exit-8 refusal.
- **Default flip (done 2026-12-25; pending release).** `postinst` runs `setup --catalog-launcher --no-restart` after
  `setup` and the launcher try-restart and before its drain probe, so the single runner restart of the drain step applies
  the drop-in (order: daemon-reload, setup, launcher try-restart, flip, drain probe, runner restart; a failed `setup`
  still exits 1 and restarts nothing). A failed check never fails the package: the script prints the reason and leaves
  the host on `in_process`. It skips the flip, with the reason on stderr, when: there is no `runner.json` yet;
  `runner.json` pins `catalog_exec: "in_process"` (the operator opt-out); the script runs in a container (`systemd-detect-virt
  --container` or `/.dockerenv`; the image keeps `in_process`, Q2); `/etc/os-release` `ID:VERSION_ID` is not one of
  `ubuntu:20.04`, `22.04`, `24.04`, `debian:11`, `12`, `rocky:8`, `9` (Rocky point releases such as `8.10` count), the seven
  distros on which Q11 passed in `docs/lab/catalog-launcher-lab-2026-12-25.md` (p95 added latency 0.35 to 0.60 s, 0 failed
  starts in 200); or `systemctl --version` reports systemd below 239 (the oldest in that list is Rocky 8). The Q11 lab ran in containers only (cgroup v2, no SELinux); Rocky 8 and 9 rely on the 2026-12-24 VM lab for the helper path, and SELinux and cgroup v1 are not covered by the catalog-launcher lab. Any other
  distribution needs its own Q11 run before it is added to the list in `packaging/postinst`. The flip is idempotent
  (`setup` rewrites nothing identical). **The Phase 3 clock starts at the Phase 2 release; Phase 3 follows at least 30
  days later (Q4).**
- **T21 on a machine switched by the drop-in alone (done).** Such a runner resolves `launcher` without
  `catalog_exec` in `runner.json`. The launcher now refuses a `launcher/1` `kind: "catalog"` start (`config_refused`)
  on any signal of the launcher model: `catalog_exec: "launcher"` (as before); the drop-in `10-catalog-launcher.conf`
  exists, or its presence cannot be checked; or the requesting runner process lacks `CAP_SETUID` in `CapEff` of
  `/proc/<pid>/status`, or that cannot be read. The PID is the one the peer check authenticated, read in the same window
  as its cgroup: under `SO_PEERPIDFD` while the pidfd pins it; without it (T26) the cgroup recheck after the request
  refuses a PID that left the runner's cgroup, and a false "holds `CAP_SETUID`" would need the PID to be reused twice
  within one request (no process inside the switched unit can hold the capability). The drop-in signal does not depend
  on PIDs at all. `launcher/2` and script starts are unaffected.
- Lab, before the default flip: the drop-in on every distro of §3.2 (systemd 239 to 255: an empty
  `CapabilityBoundingSet=` and what `systemctl show` prints for it), a runner start without capabilities under the
  shipped sandbox, and the Q11 gate.

**Still in process, or not yet done (sub-PRs 3 to 5):**

- Every machine without `catalog_exec: "launcher"` keeps the in-process drop and `CAP_SETUID CAP_SETGID CAP_KILL`; the
  finding of §1.2 stays open there. `execute`, `runAsTaskUser`, the subreaper, `checkUnitLimits` and
  `catalog-concurrency.conf` remain in use on those machines.
- On in-process machines a root catalog entry still starts through `launcher/1` `kind: "catalog"`, where the runner
  names the executable (T21 unchanged there). On a machine whose `runner.json` has `catalog_exec: "launcher"` the
  launcher refuses every `launcher/1` `kind: "catalog"` start with `config_refused` (T21 closed there; the runner never
  sends one in that model). An in-process runner still draining when the operator switches `catalog_exec` on gets its
  `launcher/1` root catalog starts refused until it restarts; the switch needs a restart anyway.
- Model resolution from `CAP_SETUID` and the start-time refusal of `in_process` without it (§3.1): **done** (Phase 2
  mechanism, above).
- `setup --catalog-launcher` itself (the flip) and `--undo`: **done** (Phase 2 mechanism, above); not run by `postinst`
  and not the default until Q11 passes per distro.
- Per-job `memory_max` for catalog revisions (the launcher refuses it for catalog, the backend for catalog revisions).
- Heartbeat compatibility tests against R1, B6 and current server stand-ins for a catalog-only launcher runner (§6).
- Backend: the `runner_launcher_unavailable` rule for catalog targets is merged (#43, §2.5); the UI badge for the model
  is follow-up work.
- Lab: catalog parity through the launcher (exit, signal, timeout, cancel, lease loss, OOM, escaped descendants, output
  byte-for-byte), the Q11 latency gate, cgroup v1/hybrid and SELinux.
- A `launcher/2` start is bounded by the entry: `deadline_seconds` at most `max(timeout_seconds, 60)`, the run limit
  the runner computes, not the machine cap.
- Mid-run launcher downgrade: an older launcher answers a `launcher/2` start `malformed` (its exact-member check
  refuses `task` before it looks at `v`), not `unsupported_version`. The run is then reported `failed`; the runner
  marks the launcher unavailable at once and rechecks it, and that `launcher/2` `features` request the old launcher
  answers `unsupported_version`. It needs a launcher replaced by an older binary after a successful probe.
- `runner.json` can change between the launcher's read and the helper's re-read. The file is root-owned, so the change
  is the operator's, not an attacker's. The helper re-checks the entry's uid, gid and executable (`trustedExecutable`),
  not the directory, group and writable-path checks the launcher made.
- On every runner start in the launcher model the catalog is withheld until the first `launcher/2` probe succeeds, so
  the center may show `runner_launcher_unavailable` briefly after each restart.
- The helper's read of `runner.json` inside a real non-root task unit (`ProtectSystem=strict`, no
  `CAP_DAC_OVERRIDE`) is a lab item that must pass before Phase 2.
- Catalog entries whose working directory or executable is under `/home` cannot run in a unit (`ProtectHome=yes`); the
  runner disables such a non-root entry in the launcher model (`config_refused`), it does not migrate it.

### 3.5 Phase 3 implementation status

Phase 3 (Option B, §2.3) lands as sub-PRs 3A to 3D. Each stays inert until the release step: no shipped unit sets
`User=`, and no host has the `webkit-runner` user before `postinst` creates it.

- **3A (state ownership, non-root `run`, root re-exec): done.** `runneruser_linux.go`.
  - The identity is resolved by name from `/etc/passwd` (`lookupRunnerIdentity`), never from the euid. No entry means
    "not ok", and every check then reduces to Phase 1/2 (a test pins this). Two entries are refused.
  - `stateOwner` fixes who must own the state directory: the runner uid for a caller that is the runner user; root for
    root `run` (a runner-owned directory is refused with the `migrate-state` hint, which 3C provides); for root `enroll`
    and `drain`, the owner of the directory if it is 0 or the runner uid, otherwise a refusal.
  - `trustedStateDir`: every ancestor root-owned and not group- or world-writable, the leaf an `Lstat`-checked
    directory (no symlink) owned by the owner with mode exactly 0700. `readTrustedFileOwned` takes the owner and the
    directory rule; `readTrustedFile` stays the root-only wrapper, so `runner.json`, the CA file and the token file are
    never accepted from the runner user, and the kill switches are untouched.
  - At start the runner user first walks the top level of the state directory and its known subdirectories (`attempts`,
    `rejected`, `scripts`, `local`, `local/rejected`) and refuses any entry it does not own, naming the file, before it
    creates or locks anything. This catches a root-created `runner.lock` or `credentials.json` that systemd's
    all-or-nothing recursive `StateDirectory=` chown would never fix.
  - The euid gate of `runCLI` is now `checkCaller`: root runs everything; the runner user runs `run`, and `enroll` and
    `drain` only as the re-exec'd child (hidden `--as-owner`, refused for root). Any other uid gets the old message. A
    non-root `run` refuses `in_process` (exit status 8) and names "non-root runner".
  - Root `enroll` and `drain` on a runner-owned directory re-exec themselves (`execAsStateOwner`) as the runner uid and
    gid with `Groups: []uint32{}`, a scrubbed environment and working directory `/`, so no root process writes below a
    directory the runner owns. The enrollment token travels on standard input (`--token -`), never in argv. The parent
    trusts only the exit status (4 and 5 keep their meaning for the `postinst` drain probe) and the text printed. The
    parent checks the ancestors with `trustedParents` first. The child has no controlling terminal (`Setsid`), its
    standard output and error are pipes the parent copies from with control characters removed (so a compromised runner
    cannot drive root's terminal with escape sequences or `TIOCSTI`), every inherited descriptor from 3 up is marked
    close-on-exec first, and cancelling the parent sends the child SIGTERM. The flag `--as-owner` is taken out of the
    arguments before parsing, so `-h` does not list it.
  - The drain probe of the `setup` flips (`restartRunnerForCapabilities`) on a runner-owned state directory runs as the
    runner user too (`ownerDrainProbe`): root never runs `runDrain`, whose `ReadFile`/`ReadDir`/`Stat` follow symlinks
    and open FIFOs, in process on such a directory.
  - `setup`'s state-directory check accepts a root-owned or a runner-owned directory (`stateDirOKForSetup`).
  - Not in 3A: the exec-socket and launcher peer changes (3B), `setup --runner-user`, `migrate-state` and rollback (3C),
    the `postinst` step and the shipped drop-in (3D).
- **3B (sockets, peer uid, `hidepid`, reserved group).** Everything on the IPC boundary of a non-root runner. The exec
  socket lives in a setgid `/run/webkit-runner` (mode exactly 2750, owned by the runner, group root; shipped as
  `packaging/webkit-runner.tmpfiles`, installed only by 3C); the socket is 0660 and takes group root from the directory.
  The rule applies only when the runner's euid is not 0, so a root runner keeps `RuntimeDirectory=` and 0700/0600. The
  peer check takes a `peerPolicy` (a function evaluated per connection): the exec socket accepts uid 0 only; the launcher
  accepts uid 0 and the runner user's uid, read from `/etc/passwd` on every connection (a deleted user is refused at once;
  a recreated one is accepted under its new uid only). Only the uid of `SO_PEERCRED` counts, never the gid. The exact
  cgroup match, the pinned-PID read and the `CAP_SETUID` read (T21) are unchanged, and the Phase 3 drop-in
  `20-runner-user.conf` is a second "launcher model" signal that refuses a `launcher/1` catalog start. Task units gain no
  capability. A launcher socket unit variant (`SocketGroup=webkit-runner`, `SocketMode=0660`, otherwise identical,
  `packaging/cronhub-task-launcher-runner-group.socket`, `launcherSocketTextRunnerGroup`) is shipped and not installed by
  plain `setup`. On `/proc` mounted with `hidepid=1|2|invisible|noaccess|ptraceable` and no `gid=` option naming one of
  the runner's groups (plain `hidepid` exempts only group 0, the kernel's default, which the runner is not in), a non-root runner cannot read its helpers' PIDs: it logs the fix, withholds the catalog and
  scripts (`managed.unavailable`, reason `proc_hidepid`, so the center shows `runner_launcher_unavailable`) and keeps
  running. A task account (or catalog entry) that is a supplementary member of the group `webkit-runner`, by the member
  list or through another passwd entry of its uid, is refused like the reserved uid and gid. On a host without the user
  nothing changes. Not done here: writing the socket variant, the tmpfiles file and the drop-in (3C), the user (3D).
  Group membership is matched by gid (any `/etc/group` line with the runner's gid or primary gid), not by name. Carry-forwards:
  - 3C: the drop-in must reset `RuntimeDirectory=` and must not set `ProtectProc=` on the runner (it would hide the helpers
    the same way `hidepid` does); the flip must check that the tmpfiles file is installed and `/run/webkit-runner` exists
    with mode 2750 before it restarts the runner.
  - Lab: a successful non-root `listen()` in the real setgid directory is not covered by unit tests (it needs root to make
    the directory) and is a lab item.
  - 3D operator notes: membership that comes from NSS (sssd, LDAP) rather than `/etc/group` and `/etc/passwd` is not seen by
    the reserved-group check; document it.
- **3C (operator mechanism: `setup --runner-user`, `migrate-state`, interlocks): done.** `setup_runneruser_linux.go`,
  `migratestate_linux.go`. Nothing runs it before 3D.
  - `setup --runner-user [--check|--undo] [--no-restart]` mirrors the Phase 2 switch: every check runs first and nothing is
    written when one fails; then the tmpfiles file (`systemd-tmpfiles --create`, and `/run/webkit-runner` must be 2750,
    owned by the runner, group root), the launcher socket variant (restart of the socket), the drop-in `20-runner-user.conf`
    (`User=`, `Group=`, empty `CapabilityBoundingSet=`/`AmbientCapabilities=`, a reset `RuntimeDirectory=`,
    `ReadWritePaths=-/run/webkit-runner`; no `ProtectProc=`), `daemon-reload`, a check of the effective unit (a wrong value
    removes the drop-in again), and a restart only through the drain probe (exit 4/5), after which the new main process
    must show the runner's uid and an empty `CapEff`. A failed step takes back everything this run wrote (drop-in, socket variant with a socket restart, tmpfiles file, and the owner and mode that tmpfiles gave `/run/webkit-runner`). The new process must also have no supplementary group (`Groups:`; the effective `SupplementaryGroups=` is empty too), and a flip whose restarted runner is not the runner uid with an empty `CapEff` exits non-zero. Plain `setup` keeps the runner-group socket while `20-runner-user.conf` exists, and the Phase 2 launcher check accepts it. The checks: the user
    exists (never created here), is not uid 0, has its own group and no privileged group; the Phase 2 drop-in is installed
    and in effect; the launcher units match; `runner.json` does not pin `in_process`; no `ReadWritePaths=` override
    other than the exact value of the Phase 3 drop-in; no catalog entry or account on the reserved identity; the state
    directory is the runner's with no foreign file, by a descriptor walk that opens nothing the runner planted (the default
    directory may still be root's while the effective `StateDirectory=` is `webkit-runner`: systemd hands it over at the next
    start; any other needs `migrate-state --to-user` first); `/proc` is not hidden from the runner **as its unit sees it**
    (F3 of the Phase 3 VM lab: `ProtectKernelTunables=` and `ProtectControlGroups=` give the unit a procfs of its own without
    the host's `hidepid=` on systemd 247+ with kernel 5.8+, while on a kernel older than 5.8 it sees the host's mount): the
    mount table of the running runner's main process (`/proc/<MainPID>/mountinfo`, once it runs its binary, evaluated with
    the runner's own group, never with the groups of the Phase 2 root process); a not-hidden reading decides alone only when
    the host's `/proc` (PID 1's mount table) has no `hidepid` and the unit sets no `ProtectProc=`/`ProcSubset=`, else
    (and when the runner is not running and the host has `hidepid`) a `systemd-run` probe as the runner user with the unit's
    current effective
    `ProtectKernelTunables=`, `ProtectControlGroups=`, `ProtectProc=`, `ProcSubset=` and `MountAPIVFS=` that must read
    `/proc/1/status` and `/proc/1/cgroup` (`<unit binary> probe-proc`; a failed probe fails the check) must pass too; the
    running launcher's mount table with root and the runner group (its groups after the switch); without systemd, the host's
    mount table as before. The start-time check of the runner (`hidepid_linux.go`) stays the gate; and a probe **re-exec'd as
    the runner user** (`probe-read`, hidden `--as-owner`, no supplementary group) reads `runner.json`, the CA file and passes
    `trustedExecutable` for every catalog entry.
  - `--undo` drains, stops the runner, runs `migrate-state --to-root`, removes the drop-in and the tmpfiles file, writes the
    0600 socket text back and starts the runner as root. A failed migration leaves the drop-in in place and the runner
    stopped, so the command can be repeated. (The plan left the tmpfiles file and the socket variant in place; the owner's
    scope for 3C removes them, which is what a downgrade to a release that rewrites the socket needs anyway.)
    `setup --catalog-launcher --undo` is refused while `20-runner-user.conf` exists.
  - The Phase 2 setup check's `ReadWritePaths=` rule exempts exactly `-/run/webkit-runner` when the only drop-in that
    mentions the setting is `20-runner-user.conf`; the same value from another file, a prefix, or anything more is still
    an override. `warnRunnerUser` is silent for `User=webkit-runner` with an empty effective bounding set.
  - `migrate-state --to-user|--to-root [--config PATH]` (root): refuses while the runner unit is active, `runner.lock` is
    held (the lock is then kept for the whole run) or any process has the runner uid (real, effective, saved or fs id; with no runner user, the uid of the directory owner). The top directory must be 0700 and owned by root or the runner. It opens the state directory without
    following a link and walks down with `openat(O_PATH|O_NOFOLLOW)` and then `O_NOFOLLOW` on each entry, changing owner
    and mode on the descriptor (`fchown`, `fchmod`). It refuses symlinks, FIFOs, sockets, devices, a regular file with
    `st_nlink > 1`, a setuid or setgid file (the plan cleared the setuid bit; a state directory holds none), and an entry
    on another filesystem. A first pass only checks, so a refusal changes nothing. Directories get 0700 and files 0600; it
    prints every change and is idempotent. The default directory is accepted (OQ3).
    Follow-up (security review): a group- or other-writable entry and a POSIX ACL (`system.posix_acl_access`,
    `system.posix_acl_default`) are no longer refused. A refusal forced the operator to run `chmod -R go-w` or
    `setfacl -bR` as root over a tree the runner owns, tools that are less careful about links than this one. The check
    pass records them; pass 2, which runs under the held `runner.lock` with no live owner-uid process and fixes each
    directory before listing it, clears them on the open descriptor (`fchmod`; `removexattr` on `/proc/self/fd/N`) and
    prints `repaired PATH: ...` for each. The state-directory check of `setup --runner-user` (`checkTreeOwnedBy`) runs
    while the runner may run, so it keeps refusing such entries and names the fix: stop the runner, run
    `migrate-state --to-user`.
  - Lab: `lab/phase3` gates by what the binary offers, so with 3C the product proofs (`F3`, `F4`, `L255`, `SOCK`, `MIG`,
    `STATE-REFUSE`, `ROLLBACK`, `UPGRADE`) stop skipping and become runnable.
- **3D (release wiring): built; merges without the OQ2 gate.** The owner dropped the gate on 2026-12-25: 3D merges once the
  independent review and the Phase 3 VM lab are green, with no 30-day wait after the Phase 2 release. Nothing in it is inert
  after the merge, so the merge is still not a release: no tag until the owner says so. Checklist: `docs/release/phase3-notes.md`.
  - `packaging/postinst` step 2c, after the Phase 2 flip and before the single drain probe and restart: when the Phase 2
    drop-in is installed, and the shared `flip_gate` passes (runner.json exists and does not pin `in_process`, not a
    container, a distribution of the lab list, systemd 239 or later), it creates the group and user `webkit-runner`
    idempotently (`useradd`/`groupadd`, else `adduser`/`addgroup`; system uid, `--no-create-home`, home `/nonexistent`,
    shell `nologin`, no other group) and runs `webkit-runner setup --runner-user --no-restart`. A skip, a failed
    creation or a failed flip prints why and never fails the install; the host stays on Phase 2 (setup takes back what it
    wrote, and the user is harmless). The user is not created on a host that fails a gate.
  - The runner refuses `in_process` when it has catalog entries, is not in a container and its own cgroup is the unit's (the
    last path component is `webkit-runner.service`, so a custom `Slice=` counts; on cgroup v1 the `name=systemd` line is read;
    exit status 8, in `RestartPreventExitStatus=`). The container exemption is decided (§4) and has **one signal**: plain
    `setup`, which runs as root outside the sandbox, records the verdict (`/run/systemd/container`, `/.dockerenv`, or
    `container=` in PID 1's environment) in `/etc/webkit-runner/container` (root-owned, 0644; the container type on the first line and the content of `/etc/machine-id` on the second, so the runner ignores a marker that came along in a cloned image) and
    removes the file on a host that is not a container; setup fails if it cannot write it for a container. The runner reads the file
    with the trusted-file rules (root-owned regular file, not writable by others, root-owned directories), so a non-root runner
    cannot forge it, plus `/.dockerenv` for the image. The live signals cannot be used inside the unit (`/run/systemd` is hidden,
    `/proc/1/environ` needs ptrace access, and system containers have no `/.dockerenv`). A missing or untrusted marker means
    "not a container" (fail closed). Setup's own gate uses the same verdict it has just recorded. **The marker is refreshed at every
    runner start:** plain `setup` installs the drop-in `webkit-runner.service.d/05-record-container.conf` with
    `ExecStartPre=-+/usr/local/bin/webkit-runner setup --record-container`. The `+` runs it as root outside the sandbox, so a
    cloned, re-templated or machine-id-regenerated container has a current marker before the runner reads it; the `-` means a
    failing refresh never blocks the start (the marker is then stale or missing and the fail-closed rules apply). The hidden
    `--record-container` only computes the verdict and syncs the marker: it calls no `systemctl`, loads no `runner.json`,
    is idempotent and quiet when the marker is current, and exits non-zero (ignored by the `-`) when it cannot write it. The drop-in
    sets no `ReadWritePaths=`, user or capability, so the Phase 2 and Phase 3 checks and the launcher signals ignore it. The
    machine-id binding is kept as defence in depth: it covers the one case the refresh cannot, a clone whose refresh failed. The switch is a build-time setting (`refuseInProcessUnderSystemd`, true in this
    release), not a check of the Phase 3 drop-in: a drop-in check would leave exactly the hosts that did not flip (pinned
    `in_process`, an unlisted distribution) on the model Phase 3 removes. The container image keeps `in_process`: its cgroup
    is not the unit's. Plain `setup` fails early (nothing written) for a machine that would end in the refusal (a pin, or
    no pin while the unit still holds `CAP_SETUID`; a failing `systemctl show` counts as "holds"), so `postinst` stops before it
    restarts anything and the old runner keeps running. That failing `setup` is the expected straggler outcome.
    `setup --catalog-launcher --undo` is refused for such a machine unless `--no-restart` is given (the downgrade path) or
    `runner.json` pins `"launcher"`, because its restart would run into the refusal.
  - The fleet-view straggler query (formerly the OQ2 gate) uses the same population: runners **with catalog entries** that do not advertise `catalog_launcher/1`,
    excluding containers.
  - `setup --runner-user` adopts an existing `webkit-runner` account only if it is a plain locked system account (nologin or
    false shell, shadow password `!`/`*`, uid below `UID_MIN`, home `/nonexistent` or none, a group without listed members and
    not the primary group of another account); otherwise the check fails and `postinst` leaves the host on Phase 2.
  - `postinst` runs the Phase 3 step only in a run of its own: a host whose Phase 2 drop-in this run has just installed
    gets Phase 3 at the next upgrade (Q4: one phase per release). Known minor case: if a first run flipped Phase 2 and then
    failed later (so `dpkg --configure -a` re-runs the script), the re-run finds the drop-in already there and does Phase 3 in
    the same upgrade. That is accepted: both flips are checked and reversible.
  - **Q4 exception, the fresh host (owner decision, 2026-12-28).** A host on which the one-line installer is the first install
    goes straight to Phase 3 in the run that installs the package (`runner-oneline-install.md` 6.1). The installer writes the
    marker `/etc/webkit-runner/fresh-install` (root, 0644, the contents of `/etc/machine-id`); `postinst` step 2c reads it
    with `trusted_file` and lifts only the one-phase-per-release rule, and only when the host really is fresh: the marker is
    a regular file owned by root that nobody else can write (no link), its id is this machine's id, the state directory holds no
    `credentials.json` and no `attempts/` (also in the `state_dir` that `runner.json` names), and the unit is neither enabled nor
    running. Any other case prints "the fresh-host marker ... is ignored: <reason>" and the host takes one phase per release. Every
    run deletes the marker. Every other gate still applies (no `runner.json`, `in_process` pin, a container, an unlisted
    distribution, systemd below 239, `runner-user.disabled`, a failed check). The unit is not running on a fresh host, so
    `postinst` makes no restart and `verify_runner_process` has no process to check; it says so. The first start (after
    enrollment) is already a Phase 3 start, and the process check after it (uid on all four ids, `CapEff` 0, no supplementary
    group) is done by `install.sh`. A failed run consumes the marker too, so a later `dpkg --configure -a` takes one phase per
    release; finish the flip by hand with `webkit-runner setup --catalog-launcher --config /etc/webkit-runner/runner.json` (only if
    the Phase 2 drop-in is missing), then `webkit-runner setup --runner-user --config /etc/webkit-runner/runner.json`. The marker
    check catches a marker that ends up on a host with another machine id; it cannot tell a clone of the same image, which is why
    the credential, `attempts/` and unit checks exist. A masked unit counts as not fresh.

## 4. Owner decisions

All twelve were **approved by the owner on 2026-12-24 with the recommended defaults below, except Q5**, which the owner changed (see its row).

| # | Question | Recommended default |
|---|---|---|
| Q1 | Is the task launcher **required on every systemd machine that runs catalog tasks**? This changes D9/D10, under which the launcher is installed only on opt-in. Consequence: a launcher outage stops catalog work too, not only scripts and root. | **Yes** (approved). The launcher is socket-activated and has no network. Its outage is visible: `task_launcher/1` is withdrawn while `catalog_launcher/1` stays, and the incident is extended by Q6. |
| Q2 | Hosts that cannot run the launcher (the container image, systemd < 239): keep the in-process catalog path there, or drop catalog support? | **Keep it for the container image only** (approved), selected explicitly and refused under systemd from Phase 3. Document that the container must not mount the host's `/run`, `/proc` or PID namespace. Unsupported for systemd < 239 (already outside the host table). |
| Q3 | Is a **dedicated system user** `webkit-runner` acceptable on every machine (created by `postinst` or the README step, never added to other groups)? | **Yes** (approved), fixed name, no login shell, no home. Whether the uid is fixed is Q12. |
| Q4 | **Migration window**: how long `in_process` and the legacy capability drop-in survive. | (Approved.) Phase 1 → 2 → 3 one release each (the 30-day wait between Phase 2 and Phase 3 was dropped with OQ2; the one-release separation stays, enforced in `postinst`; **exception: a fresh host from the one-line installer goes straight to Phase 3**, see §3.5). The fleet view (§3.1) shows who is still on `in_process`; it is no longer a release condition. Phase 3 is released when the owner says so. |
| Q5 | Catalog tasks' writable paths and limits move from runner-unit overrides to `runner.json` (per-entry `read_write_paths`). What memory limit applies? | **Changed by the owner (2026-12-24).** Writable paths as proposed. The 1 GiB, no-swap default is rejected. For scripts and catalog, root and non-root: default `MemoryMax=` is 80 % of host RAM (computed at run time; an admin may set a fixed cap in `runner.json`), swap allowed, and a per-job `memory_max` in the revision, approved like other fields and capped by the machine. Delivered by a separate PR; Phase 2 waits for it (§2.1). |
| Q6 | Add the capability `catalog_launcher/1` and extend `runner_launcher_unavailable` to catalog targets (backend change, no migration)? | **Yes** (approved), in Phase 1. |
| Q7 | If Phase 3 (B) slips, is Phase 2 (A) an acceptable long-term state? | **Yes, temporarily** (approved). PID 1 signals, T25(b)(c) and host-secret reads stay documented residuals until B. |
| Q8 | Catalog tasks keep **no bus access** in their task units (parity with today's README promise), even though a non-root uid cannot manage units? | **Yes** (approved): keep the interim PR's hiding. |
| Q9 | Who installs and restarts the launcher on upgrade, and who runs the Phase 2 flip: `packaging/postinst` automatically, or an operator step from the README? | **Approved:** `postinst` runs `setup` and the launcher restart on every upgrade. It also runs `setup --catalog-launcher` in Phase 2, which stops without flipping when a check fails (§3.3). The README documents the same steps for manual installs. |
| Q10 | Accept the backend change (§2.5): the extended incident and the fleet/runner view from `catalog_launcher/1`, with no migration and no profile member? Runners send the capability regardless; older servers store it and ignore it. | **Approved:** yes, shipped with Phase 1, server first as usual. |
| Q11 | What p95 catalog start-latency budget is the go/no-go gate for Phase 2? Measured claim-to-exec, through the launcher against in-process, per distro (§6). | **Approved:** **p95 added latency ≤ 1 s on every supported distro, with 0 failed starts in 200.** Phase 2 does not ship on a distro that misses it. |
| Q12 | Must the `webkit-runner` uid be the same on every host (a reserved number), or is any system uid fine? | **Approved: any system uid.** Nothing crosses hosts: the launcher resolves the name locally, and file ownership is per host. Fix a number only if images or backups are copied between hosts. |

**Phase 3 decisions (owner, 2026-12-25):**

- **OQ1: delivery as a drop-in.** Phase 3 ships as the setup-installed `webkit-runner.service.d/20-runner-user.conf`, not as a
  change of the base unit. `User=` moves into the base unit in a later release.
- **OQ2: release gate.** Phase 3 is released when the fleet view shows no `in_process` runner, at least 30 days after the
  Phase 2 release, and the Phase 3 lab is green. A fallback date applies only if one machine blocks for more than 2 weeks.
  Enforced in 3D (`postinst`), not by `setup --runner-user`. **Superseded (owner, later on 2026-12-25): the gate is dropped.**
  3D and the Phase 3 lab merge once the independent review and the VM lab are green; there is no 30-day wait and no fleet-view
  condition. Phase 3 still comes only on the upgrade after Phase 2 (Q4), and nothing is released until the owner says so.
- **Containers and the `in_process` refusal (owner, 2026-12-25).** Hosts where `systemd-detect-virt --container` reports a
  container, system containers (LXC, LXD, Proxmox, nspawn) as well as the container image, stay `in_process`. They are exempt
  from the runtime refusal and from the early failure of `setup`, and are **not counted** as stragglers in the fleet view. The refusal
  and the straggler count both concern only runners with catalog entries (a runner without entries never runs a catalog task).
- **OQ3: `migrate-state` on the default directory.** Allowed, as a repair tool, with the same refusals (the unit inactive).

## 5. Effect on the threat rows of managed-scripts.md §10

| Row | Today | After A (Phase 2) | After B (Phase 3) |
|---|---|---|---|
| **New: setuid-capable uid 0 runner** (§1.2) | Open: root on any host with a user process | **Closed** | **Closed** |
| **T18** runner manages units itself | Control is reachability only, and the finding bypasses it. Signals to PID 1 (`SIGRTMIN+1/+2/+4/+5`: rescue, emergency, power off, reboot) need no bus. | Reachability only, with the bypass closed. Residuals are T25(a)–(c) and the PID 1 signals (same uid, no capability needed). | **Closed by authorisation**: systemd refuses the non-root uid. Hiding and self-check remain as defence in depth. |
| **T21** confused deputy through the launcher | Runner chooses the executable of a root catalog unit (helper does not pin it); root within the opt-in | Catalog units **pinned** by the launcher and the helper (§2.1): a compromised runner runs only configured entries, as their configured uid. It still decides *when*, bypassing the center's schedule and approval. Scripts and root within the opt-in unchanged (T10). | Same as A. The runner is non-root, so the launcher is its **only** path to another identity. |
| **T11** resource exhaustion by long or parallel runs | Catalog tasks share the runner's cgroup (drop-in 2G/512 needed); one OOM can stop the runner | Every run in its own unit. Default `MemoryMax=` is 80 % of host RAM with swap allowed, or the admin's fixed cap, or the job's `memory_max` (implemented, managed-scripts.md §4.8; Q5). One job cannot OOM the runner. Several concurrent jobs can together still exceed RAM: each is capped at 80 %, not their sum, so `max_tasks` and the per-job limit remain the controls. | Same as A |
| **T22** request injection into unit properties | Request fields: UUID, account name, integer, op | `launcher/2` adds the four catalog key fields. They are validated names, looked up in the launcher's own `runner.json`, and passed as separate `ExecStart=` arguments of the helper, never as properties or free text. The helper looks the entry up again. | Same as A |
| **T25** reach around the hiding | (a) subset of 3 caps, (b), (c) open | (a) narrowed to empty-set root services; (b), (c) open; host secret reads possible | (a), (b) closed; (c) closed unless the user is added to a socket's group; abstract unix sockets depend on each daemon's own peer check; no host secret reads |
| **T26** PID reuse below Linux 6.5 | Open; residual a uid 0 process in the expected cgroup | Unchanged | Launcher side **effectively closed**: the only process with the runner uid in the runner cgroup is the runner, and a reused root PID reports uid 0 (refused after the migration window). Exec side unchanged: open below 6.5, closed by `SO_PEERPIDFD`. |
| **T10** runner process compromise | Root-equivalent on every host | Root-equivalent where (b)/(c) or empty-set root services exist. Otherwise: host secret reads, and denial of service against root daemons and PID 1 (rescue, power off, reboot; present today) | Bounded by the opt-in: catalog entries at will; root and scripts only where `allow_root`/`managed_scripts` are set (T21). |

**A root pre-start step inside the runner unit (3D).** The drop-in `05-record-container.conf` adds `ExecStartPre=-+` to
`webkit-runner.service`, so a root process, outside the sandbox and with full privilege, now runs before every runner start.
It is not a new attack surface for the runner, and the unit-management rows above are unchanged, because its only inputs are
root-controlled: the drop-in itself (`/etc/systemd/system`, root-owned), `/etc` and `/run/systemd/container` (root-owned), PID 1's
environment, the systemd environment of the unit, and the root-owned `/usr/local/bin/webkit-runner`. It reads no file the runner
user can write and takes no argument from `runner.json`, the state directory or the runner's own output; it writes only
`/etc/webkit-runner/container`, with a fixed name, atomically, 0644. A compromised runner can neither change the drop-in nor
the binary (both would need root), and a failing step never blocks the start (`-`). The runner treats the file it produces as
untrusted unless root-owned, not group- or world-writable and bound to the machine's `/etc/machine-id`.

**Residuals after B:** a launcher compromise is still root (T20). A compromised runner can still run any configured
catalog entry, and any root or script work within the machine's opt-in, outside the center's schedule. T26 is open
below Linux 6.5 on the exec socket only. On RHEL 8 (systemd 239) `RestrictSUIDSGID=` may be unavailable (VM lab check, §2.3). A runner credential theft (mTLS key) impersonates the runner to the center, as today. Hosts with
`hidepid` need an exemption for the runner to authenticate helpers.

## 6. Testing plan

**Unit tests (CI):**

- `launcher/2`:
  - `kind: catalog` resolves uid/gid from the entry;
  - an unknown task is refused;
  - a uid 0 entry applies `deny-root`/`allow_root`/`job_ids`;
  - `job_id` is optional for non-root catalog and required for root;
  - `v: 1` and `v: 2` are both accepted;
  - exact members.
- Helper pinning: the runner's `path`/`args`/`dir` are ignored for catalog, and an entry whose executable fails
  `trustedExecutable` is refused.
- Runner routing:
  - no catalog entry reaches `execute` in the `launcher` model;
  - the catalog keys are withheld while the launcher is unavailable, and a Local catalog tick is then
    `policy_denied`/`launcher_unavailable`;
  - a catalog-only machine (not opted in) creates the exec server, passes `prepareManaged`, and advertises
    `task_launcher/1` (launcher reachable) and `catalog_launcher/1` (model `launcher`) with **no** profile member beyond `slots` and `max_run_seconds`;
  - model resolution from `catalog_exec` and `CAP_SETUID`, and the start-time refusal of `in_process` without the
    capability.
- Heartbeat compatibility: against stand-ins for an R1, a B6 and a current server, the catalog-only heartbeat is
  accepted without stepping down.
- Configuration: a `runner.json` with the new members is refused by the previous release's decoder. This is the
  rollback rule, and the test pins it.
- Head and tail capture for catalog runs above 3 600 s.
- Unit-file tests: empty `CapabilityBoundingSet=` (A); `User=webkit-runner`, socket `0660`/`SocketGroup=` (B); the
  legacy drop-in is the only place the three capabilities appear.
- B:
  - `identifyPeer` with an expected uid;
  - `openStateStore`, `readTrustedFile` and `drain` accept files owned by the configured runner user, whether the
    caller is root (`enroll`, `drain`) or the runner user;
  - accounts and catalog entries with the runner uid or gid are refused, by config validation and by the launcher;
  - `migrate-state` both ways: refusal while the unit is active or a runner-uid process exists, symlinks and other
    special files refused, `lchown` only;
  - start-time refusals (root-owned state under the user, `in_process` under systemd in Phase 3, `hidepid`
    detection).
- Setup: the launcher is installed when catalog entries exist; `--catalog-launcher` stops at the first failed step
  (launcher not answering, a `ReadWritePaths=` override, an entry invalid for task units) and installs the drop-in only
  after all of them pass.

**Container lab** (`lab/r3r4` harness, seven distros):

- **F1 reproduce the finding** on the current unit:
  - `setfsuid` + `/proc/<user process>/root/run/dbus/system_bus_socket` → `StartTransientUnit` ALLOWED;
  - fork-and-pass-fd variant;
  - write through `/proc/<pid>/root` to a user-owned file and to a root-owned 0644 file.
- **F2** the same probes from the Phase 2 unit: denied. **F3** from the Phase 3 unit: denied, plus
  `/run/docker.sock` (where present), `io.systemd.journal.RelinquishVar` and reading `/etc/ssh/ssh_host_ed25519_key`
  all denied.
- **F4** signals to PID 1 from the runner unit, using a harmless handled signal or a throwaway container:
  `kill(1, SIGRTMIN+1)` is accepted from the current and the Phase 2 unit, and refused (`EPERM`) from the Phase 3
  unit. Never use the reboot or power-off signals on a shared host.
- Catalog parity through the launcher:
  - exit, signal, timeout, cancel, lease loss and OOM;
  - output capture byte-for-byte against the in-process path for runs under the limit;
  - escaped `setsid` descendants killed at the unit's end.
- R12 and R13 (bus and race probes) repeated with the capless and the non-root runner.
- Launcher restart during a catalog run; old launcher process with a new runner (`unsupported_version` → unavailable;
  `postinst` restart recovers).
- Latency: 200 catalog starts per distro, p50/p95 of claim-to-exec and of exec-end-to-report, against the in-process
  baseline. The Q11 budget decides Phase 2 per distro.
- Phase 3 exec socket: the helper of a non-root unit connects through the setgid `/run/webkit-runner` (2750, group
  root, socket 0660); a non-root local user cannot traverse it.

**VM lab** (Rocky 8 pure v1 with SELinux enforcing, Ubuntu 20.04 hybrid):

- Phase 2 and Phase 3 upgrades on an enrolled runner with attempts in flight (drain), credential renewal after the
  migration, and rollback with `runner.json` reverted first.
- Whether RHEL 8's systemd 239 honours `RestrictSUIDSGID=` (backport) in the runner unit.
- The setgid `/run/webkit-runner` from tmpfiles at boot, before the socket units and the runner.
- `StateDirectory=` recursive ownership change on **systemd 239** in both directions: to `webkit-runner` under the
  Phase 3 unit and back to root under the old unit. `migrate-state` for a non-default `state_dir`.
- V6 PID reuse repeated with the non-root runner as the launcher's peer.
- SELinux denials for the helper's connect through the setgid runtime directory and the runner's connect through the
  launcher socket group.
- `hidepid=2` host behaviour.
- `MemoryLimit=` enforcement for catalog units on v1/hybrid.

**Load:** a CH14-style run with catalog-only jobs at the pilot's highest Central and Local rates, measuring launcher
concurrency and journal volume.

## 7. Effort summary

| Work | Estimate |
|---|---|
| Phase 1, common step (launcher/2, pinning, opt-in gates, advertisement, setup and `postinst` order, tests) | 12–15 engineer-days |
| Backend: incident extension and fleet view from `catalog_launcher/1` (Q10) — **server part done**, no migration | 1–2 days |
| Phase 2, A (drop-in, model resolution, start checks, README) + container lab F1/F2/F4 and parity | 4–5 days |
| Phase 3, B (ownership rule, reserved identity, migration/rollback, sockets, peer, enroll, README) | 8–12 days |
| VM lab (Phases 2 and 3, two guests, TCG is slow; includes the systemd 239 ownership checks) | 5–7 days |
| Independent security review of each phase | about 2 days per phase |
| **Total** | **about 30–38 engineer-days** |

These are estimates from the size of the R3/R4 changes that touched the same files, not measurements.
