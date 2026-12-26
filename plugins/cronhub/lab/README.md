# CronHub launcher lab (LAB ONLY)

Container lab for the launcher design D10 in `docs/architecture/managed-scripts.md` section 4.4 (managed scripts R3/R4).
Nothing here is product code: `launcher-proto/` is a throwaway prototype with its own `go.mod` (the plugin `go.mod`
is untouched), and no package imports it. Results and conclusions are in `docs/lab/launcher-lab-2026-12-24.md`.

## Layout

| Path | Purpose |
|---|---|
| `run.sh` | Builds the prototype (golang container), builds one systemd image per distro, runs the proofs, stores results in `docs/lab/results/<distro>/`, removes the container. |
| `images/Dockerfile`, `images/build.sh` | One parametrised image (`--build-arg BASE=...`): systemd as PID 1, dbus, python3, a `labuser` account. Image names `cronhub-lab-<distro>`. |
| `units/` | `webkit-runner.service` (the R1 unit, `ExecStart` swapped for the simulation, plus the `RuntimeDirectory` R3 adds), `cronhub-task-launcher.{socket,service}` with the section 4.4 hardening, two "other root service" units, `runner.json`. |
| `launcher-proto/` | Go prototype: `launcher` (peer check, `launcher/1`, D-Bus transient units), `task-exec` (memfd + pipe over SCM_RIGHTS, uid drop, kill message, EOF kill), `runner-sim` (startup sweep, exec socket, job runner), probes. |
| `in-container/proofs.sh` | The proofs (`E0`, `P01` .. `P13`, `P05B`). Emits `proofs.jsonl`. |

## Running

```
lab/run.sh                                  # all seven distros, profile "minimal", cgroup v2
lab/run.sh ubuntu:22.04 rockylinux:8        # some distros
lab/run.sh --proofs "P05 P09" debian:12     # some proofs
lab/run.sh --profile privileged ubuntu:24.04
LAB_SKIP_GOBUILD=1 lab/run.sh ...           # skip the Go build (parallel invocations)
```

Needs only Docker. Every container, image and result path is prefixed `cronhub-lab-` / `docs/lab/results/`; `run.sh`
removes its container at the end (images are kept; `docker rmi $(docker images -q 'cronhub-lab-*')` removes them).

### Container flags (tested, Docker 29, host kernel 6.8, cgroup v2 host)

```
docker run -d --name cronhub-lab-<distro> \
  --cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  --cap-add SYS_ADMIN --security-opt seccomp=unconfined --security-opt apparmor=unconfined \
  --security-opt writable-cgroups=true \
  -v lab/out:/opt/lab:ro -v lab/in-container:/opt/lab-proofs:ro -v lab/units:/opt/lab-units:ro \
  cronhub-lab-<distro>            # CMD /sbin/init (systemd)
```

`--privileged` with the same `--cgroupns=private` and tmpfs flags also works (`--profile privileged`).
Bind-mounting the host `/sys/fs/cgroup` is NOT used: it defeats the cgroup namespace and exposes the host hierarchy.

## Catalog through the launcher (`catalog/`)

`catalog/run.sh` runs the product `webkit-runner` with `execution.catalog_exec` set to `in_process` and `launcher` in the same container: parity, the L8 helper read, advertisement, the pre-#47 launcher, bus hiding and the Q11 latency gate (`docs/lab/catalog-launcher-lab-2026-12-25.md`). It reuses the fake center of `r3r4/`. Containers and images are `cronhub-p1lab-*`.

## Phase 3 harness (`phase3/`)

`phase3/run.sh` runs the Phase 3 proofs (runner as the non-root `webkit-runner`): baseline probes from the current and the Phase 2 unit, fixture runs of the Phase 3 unit, and the product proofs F3/F4/L255/SOCK/STATE-REFUSE/MIG/ROLLBACK/UPGRADE plus the postinst proofs POSTINST/Q4 (and their `-W` variants) against the real binary and `cmd/webkit-runner/packaging/postinst`. It builds a throwaway CA and runs the stand-in center of `r3r4/` in each container, so ROLLBACK and UPGRADE need no VM. A binary without `setup --runner-user` / `migrate-state` makes the product proofs print `SKIP`. Containers and images are `cronhub-p3lab-*`, results in `docs/lab/results/phase3/`. Fixtures: `units/webkit-runner.service.d/`, `units/cronhub-task-launcher.socket.d/`, `units/tmpfiles.d/`. Plan, matrix and baseline: `docs/lab/phase3-lab-plan.md`.
