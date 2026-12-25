#!/usr/bin/env bash
# LAB ONLY: Phase 3 container lab (docs/lab/phase3-lab-plan.md).
#   lab/phase3/run.sh [--proofs "BASE-P1 F3-FIX"] [--keep] [--bin DIR] [distro ...]
# Builds cmd/webkit-runner of this worktree (host Go, or golang:1.26), or uses --bin DIR (webkit-runner, webkit-runner.service),
# builds one systemd image per distro from lab/images/Dockerfile, runs one container per distro and stores
# docs/lab/results/phase3/<distro>/. Containers and images are named cronhub-p3lab-*; the container is removed at the end.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); LAB=$(cd "$HERE/.." && pwd); PLUGIN=$(cd "$LAB/.." && pwd)
RESULTS=$PLUGIN/docs/lab/results/phase3
WORK=${LAB_WORK:-$(mktemp -d)}; PROOFS=""; KEEP=0; BINDIR=""
while [ $# -gt 0 ]; do case $1 in --proofs) PROOFS=$2; shift 2;; --keep) KEEP=1; shift;; --bin) BINDIR=$2; shift 2;; *) break;; esac; done
DISTROS=("$@"); [ ${#DISTROS[@]} -gt 0 ] || DISTROS=(ubuntu:20.04 ubuntu:22.04 ubuntu:24.04 debian:11 debian:12 rockylinux:8 rockylinux:9)
if [ -n "$BINDIR" ]; then WORK=$BINDIR
else
  mkdir -p "$WORK/bin"; WORK=$WORK/bin
  if command -v go >/dev/null; then (cd "$PLUGIN" && CGO_ENABLED=0 go build -trimpath -o "$WORK/webkit-runner" ./cmd/webkit-runner)
  else docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -e GOCACHE=/tmp/gocache -e CGO_ENABLED=0 -v "$PLUGIN:/src" -v "$WORK:/out" -w /src golang:1.26 \
         go build -trimpath -o /out/webkit-runner ./cmd/webkit-runner; fi
  cp "$PLUGIN/cmd/webkit-runner/webkit-runner.service" "$WORK/"
fi
FLAGS=(--cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp --cap-add SYS_ADMIN --cap-add WAKE_ALARM
       --security-opt seccomp=unconfined --security-opt apparmor=unconfined --security-opt writable-cgroups=true)
for d in "${DISTROS[@]}"; do
  safe=${d//[:\/]/-}; img=cronhub-p3lab-img-$safe; name=cronhub-p3lab-$safe; odir=$RESULTS/$safe
  [ ! -d "$odir" ] || docker run --rm -v "$odir:/d" golang:1.26 sh -c 'rm -rf /d/* /d/.[!.]*' >/dev/null   # earlier results are root-owned
  mkdir -p "$odir"
  docker image inspect "$img" >/dev/null 2>&1 || docker build -q --build-arg BASE="$d" -t "$img" -f "$LAB/images/Dockerfile" "$LAB/images" >/dev/null
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker run -d --name "$name" "${FLAGS[@]}" -v "$WORK:/opt/lab-bin:ro" -v "$HERE:/opt/lab-p3:ro" -v "$LAB/units:/opt/lab-p3-units:ro" -v "$odir:/results" "$img" >/dev/null
  for i in $(seq 1 60); do s=$(docker exec "$name" systemctl is-system-running 2>/dev/null || true); case $s in running|degraded) break;; esac; sleep 1; done
  echo "##### $d: systemd $s after ${i}s"
  # shellcheck disable=SC2086
  docker exec "$name" bash /opt/lab-p3/proofs.sh /results $PROOFS > "$odir/proofs.log" 2>&1 || true
  grep -E '^\[(PASS|FAIL|SKIP)\]' "$odir/proofs.log" | cut -c1-200 || true
  docker exec "$name" chmod -R a+rwX /results 2>/dev/null || true
  [ "$KEEP" = 1 ] || docker rm -f "$name" >/dev/null
done
