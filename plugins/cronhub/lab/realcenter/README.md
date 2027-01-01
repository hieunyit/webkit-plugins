# CronHub lab with the real backend

LAB ONLY. Runs a packaged runner (Phase 2, then the upgrade to Phase 3) in a booted guest against Webkit with the real CronHub plugin,
PostgreSQL and Redis. Report: `docs/lab/phase3-real-backend-2026-12-28.md`.

| File | What it does |
|---|---|
| `backend.sh up`, `backend.sh down` | Builds and starts the server as a host process, with PostgreSQL, Redis and Mailpit in containers. The certificate covers `localhost`, `127.0.0.1` and `10.0.2.2` (the host as seen from a QEMU guest) |
| `main.go`, `admin.go` | The operator: signs in with MFA and creates runners, tokens, catalog entries, scripts and jobs, starts and cancels runs through the public API |
| `run.sh` | Drives one guest through the steps and writes `proofs.jsonl` |
| `guest.sh` | The part that runs as root inside the guest |

Host prerequisites: those of [`../vm/README.md`](../vm/README.md) for a VM, plus the variables listed at the top of `backend.sh`. Paths are
relative to `plugins/cronhub/`.

```
export BE_WORK=<scratch dir> VM_WORK=<scratch dir>
lab/realcenter/backend.sh up
export DEB_P2=<package of the Phase 2 tree 09d3764> DEB_CUR=<package of the tree under test>    # .deb, or .rpm for Rocky
lab/vm/vm.sh up ubuntu2204
lab/realcenter/run.sh vm ubuntu2204 <results dir>          # steps: p2 up runs cancel renew longrun leaseloss undo
lab/realcenter/backend.sh down
```

`run.sh container <name> <results dir>` does the same in a systemd container started with `--network host`; `leaseloss` needs a VM, because
it cuts the guest's own network (a container with `--network host` would cut the lab host's). Start with a fresh guest: `p2` expects a machine without a runner.

- `fresh` (a guest of its own, instead of `p2` and `up`) installs the package with the fresh-host marker of the one-line installer and enrolls
  afterwards: the first start is already Phase 3.
- `cancel` measures from the operator's request until the task process is gone and until the center shows `cancelled`.
- `renew` moves the expiry of the credential on both sides, so that the real renewal runs at once instead of after 13 hours.
- `leaseloss` drops the traffic to the center and waits for the attempt to become `unknown` (more than 2 minutes). It is destructive, so it
  is guarded twice. `run.sh` refuses unless the kind is `vm`. In the guest, `guest.sh` refuses every command that changes the machine (all but
  `state`, `procs`, `watch-gone`, `now`, `avc`, `journal`) unless it runs as `/opt/lab-guest.sh` (where `run.sh` installs it) and the marker
  `/opt/lab-guest.staged` exists, which only `run.sh` creates when it stages a guest (like `/opt/p3vm` for `lab/vm/p3vm-proofs.sh`): the lab
  host may itself be a VM, so "is a VM" is not enough. `net` also needs `systemd-detect-virt --vm` to say `qemu` (the guests of `vm.sh`), no
  container, and no `hide-container` leftovers. `guard-test.sh` tests this with stubs for `systemd-detect-virt`, `iptables`, `nft` and `ip`, in a
  temp dir; it changes nothing. Run it as a normal user: it refuses to run as root. Never run `guest.sh` by hand on the lab host.

Two limits of the operator session: it expires after about an hour, and the server limits re-authentication. If `op` answers 401, run
`backend.sh up` again: it starts from an empty database, so the guests must be fresh too. A job that could not be started is reported as `not-started`.

Runners are registered the way master does it (no service account: `POST /cronhub/runners` takes `{env, name, reason}`). The backend enforces the
runner protocol floor, so a Phase 2 package that predates it is refused with `runner_protocol_too_old`: step `p2` needs a Phase 2 package
that meets the floor. Tree `09d3764` does. The results of
2026-12-28 were taken before the floor, with the older operator; `docs/lab/phase3-rerun-2027-01-01.md` repeats them on master.
