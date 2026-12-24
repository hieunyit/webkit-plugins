#!/usr/bin/env bash
# LAB runner for the CronHub launcher design (docs/architecture/managed-scripts.md section 4.4).
#
#   lab/run.sh [--profile minimal|privileged] [--proofs "P02 P03"] [--keep] [distro ...]
#
# distro: ubuntu:20.04 ubuntu:22.04 ubuntu:24.04 debian:11 debian:12 rockylinux:8 rockylinux:9 (default: all)
# Builds the Go prototype in a golang container, builds one systemd image per distro, runs every container as
# cronhub-lab-<distro>, runs in-container/proofs.sh, writes docs/lab/results/<distro>[-<cgroup>]/, removes the container.
# Only containers/images named cronhub-lab-* are ever created or removed.
set -euo pipefail
LAB=$(cd "$(dirname "$0")" && pwd)
RESULTS=$(cd "$LAB/../docs" && pwd)/lab/results
PROFILE=minimal; CGMODE=v2; PROOFS=""; KEEP=0
while [ $# -gt 0 ]; do case $1 in
  --profile) PROFILE=$2; shift 2;;
  --proofs) PROOFS=$2; shift 2;;
  --keep) KEEP=1; shift;;
  *) break;;
esac; done
DISTROS=("$@"); [ ${#DISTROS[@]} -gt 0 ] || DISTROS=(ubuntu:20.04 ubuntu:22.04 ubuntu:24.04 debian:11 debian:12 rockylinux:8 rockylinux:9)

# 1. prototype binary (static, built in a container; the host needs no Go toolchain)
[ -n "${LAB_SKIP_GOBUILD:-}" ] || docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -e GOCACHE=/tmp/gocache -e CGO_ENABLED=0 -e GOFLAGS=-mod=mod \
  -v "$LAB:/lab" -w /lab/launcher-proto golang:1.26 sh -c 'go vet ./... && go build -trimpath -o /lab/out/launcher-proto .'

# 2. docker run flags. "minimal" is the documented non-privileged profile; "privileged" is the fallback.
#    systemd as PID 1 needs: a private cgroup namespace with a writable cgroup2 mount (writable-cgroups), CAP_SYS_ADMIN
#    (mount namespaces for ProtectSystem= etc.), no seccomp/AppArmor filter (the unit sandboxing installs its own
#    seccomp filters and uses mount/unshare), and tmpfs on /run, /run/lock and /tmp.
COMMON=(--cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp)
case $PROFILE in
  minimal)    FLAGS=("${COMMON[@]}" --cap-add SYS_ADMIN --security-opt seccomp=unconfined --security-opt apparmor=unconfined --security-opt writable-cgroups=true);;
  privileged) FLAGS=("${COMMON[@]}" --privileged);;
  *) echo "bad profile" >&2; exit 2;;
esac
MOUNTS=(-v "$LAB/out:/opt/lab:ro" -v "$LAB/in-container:/opt/lab-proofs:ro" -v "$LAB/units:/opt/lab-units:ro")

for d in "${DISTROS[@]}"; do
  safe=${d//[:\/]/-}; name=cronhub-lab-$safe; tag=$safe; [ "$CGMODE" = v2 ] || tag=$safe-$CGMODE
  odir="$RESULTS/$tag"; mkdir -p "$odir"; [ -n "$PROOFS" ] || rm -f "$odir/proofs.jsonl"; rm -f "$odir/DONE"
  echo "##### $d ($PROFILE, cgroup=$CGMODE)"
  "$LAB/images/build.sh" "$d"
  docker rm -f "$name" >/dev/null 2>&1 || true
  ENVF=(); RUNFLAGS=("${FLAGS[@]}")
  docker run -d --name "$name" "${RUNFLAGS[@]}" "${MOUNTS[@]}" -v "$odir:/results" "${ENVF[@]}" "cronhub-lab-$safe" >/dev/null
  for i in $(seq 1 60); do
    s=$(docker exec "$name" systemctl is-system-running 2>/dev/null || true)
    case $s in running|degraded) break;; esac; sleep 1
  done
  echo "systemd: $s after ${i}s"
  docker exec "$name" systemctl list-units --failed --no-legend > "$odir/boot-failed-units.txt" 2>&1 || true
  # shellcheck disable=SC2086
  docker exec "$name" bash /opt/lab-proofs/proofs.sh /results $PROOFS 2>&1 | tee "$odir/proofs.log" | grep -E '^(\[|===)' || true
  docker exec "$name" journalctl --no-pager -o short-precise > "$odir/journal.txt" 2>&1 || true
  chmod -R a+rX "$odir" 2>/dev/null || true
  [ "$KEEP" = 1 ] || docker rm -f "$name" >/dev/null
done
