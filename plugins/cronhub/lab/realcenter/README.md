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
export DEB_P2=<package of the Phase 2 tree dabe590> DEB_CUR=<package of the tree under test>    # .deb, or .rpm for Rocky
lab/vm/vm.sh up ubuntu2204
lab/realcenter/run.sh vm ubuntu2204 <results dir>          # steps: p2 up runs cancel renew longrun leaseloss undo
lab/realcenter/backend.sh down
```

`run.sh container <name> <results dir>` does the same in a systemd container started with `--network host`; `leaseloss` needs a VM, because
it cuts the guest's own network (a container with `--network host` would cut the lab host's). Start with a fresh guest: `p2` expects a machine without a runner.

- `cancel` measures from the operator's request until the task process is gone and until the center shows `cancelled`.
- `renew` moves the expiry of the credential on both sides, so that the real renewal runs at once instead of after 13 hours.
- `leaseloss` drops the traffic to the center and waits for the attempt to become `unknown` (more than 2 minutes). It is destructive, so it
  refuses to run unless the guest is a real virtual machine: `run.sh` needs `vm` as the kind, and `guest.sh` (`net`, `require-vm`) needs
  `systemd-detect-virt --vm` to report a VM and `--container` to report none. `guard-test.sh` tests that guard and cuts no network.

Two limits of the operator session: it expires after about an hour, and the server limits re-authentication. If `op` answers 401, run
`backend.sh up` again: it starts from an empty database, so the guests must be fresh too. A job that could not be started is reported as `not-started`.

Runners are registered the way master does it (no service account: `POST /cronhub/runners` takes `{env, name, reason}`). The backend enforces the
runner protocol floor, so a Phase 2 package that predates it is refused with `runner_protocol_too_old`: step `p2` needs a Phase 2 package
that meets the floor. The results in `docs/lab/phase3-real-backend-2026-12-28.md` were taken before the floor and before core-managed
registration, with the older operator; they were not repeated.
