#!/usr/bin/env bash
# LAB ONLY: R3/R4 proofs with the REAL webkit-runner binary (docs/lab/r3r4-lab-2026-12-24.md).
#   lab/r3r4/run.sh [--proofs "R03 R04"] [--keep] [distro ...]
# Builds cmd/webkit-runner (host Go, or golang:1.26 when absent), makes a throwaway CA, server and runner client
# certificates, builds cronhub-lab-r3r4-<distro> images from lab/images/Dockerfile, runs one container per distro
# (cronhub-lab-r3r4-<distro>), runs proofs.sh, stores docs/lab/results/r3r4/<distro>/ and removes the container.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); LAB=$(cd "$HERE/.." && pwd); PLUGIN=$(cd "$LAB/.." && pwd)
RESULTS=$PLUGIN/docs/lab/results/r3r4
WORK=${LAB_WORK:-$(mktemp -d)}
PROOFS=""; KEEP=0
while [ $# -gt 0 ]; do case $1 in --proofs) PROOFS=$2; shift 2;; --keep) KEEP=1; shift;; *) break;; esac; done
DISTROS=("$@"); [ ${#DISTROS[@]} -gt 0 ] || DISTROS=(ubuntu:20.04 ubuntu:22.04 ubuntu:24.04 debian:11 debian:12 rockylinux:8 rockylinux:9)

mkdir -p "$WORK/bin" "$WORK/certs"
if [ -z "${LAB_SKIP_GOBUILD:-}" ]; then
  if command -v go >/dev/null; then (cd "$PLUGIN" && CGO_ENABLED=0 go build -trimpath -o "$WORK/bin/webkit-runner" ./cmd/webkit-runner)
  else docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -e GOCACHE=/tmp/gocache -e CGO_ENABLED=0 -v "$PLUGIN/cmd/webkit-runner:/src" -v "$WORK/bin:/out" \
         -w /src golang:1.26 sh -c 'GO111MODULE=off go build -trimpath -o /out/webkit-runner .'; fi
fi
cp "$PLUGIN/cmd/webkit-runner/webkit-runner.service" "$WORK/bin/"
if [ ! -s "$WORK/certs/client.pem" ]; then
  c=$WORK/certs
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj /CN=lab-ca -keyout "$c/ca.key" -out "$c/ca.pem" 2>/dev/null
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj /CN=127.0.0.1 -keyout "$c/server.key" -out "$c/server.csr" 2>/dev/null
  printf 'subjectAltName=IP:127.0.0.1\nextendedKeyUsage=serverAuth\n' > "$c/server.ext"
  openssl x509 -req -in "$c/server.csr" -CA "$c/ca.pem" -CAkey "$c/ca.key" -CAcreateserial -days 2 -extfile "$c/server.ext" -out "$c/server.pem" 2>/dev/null
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj /CN=11111111-1111-4111-8111-111111111111 -keyout "$c/client.key" -out "$c/client.csr" 2>/dev/null
  printf 'extendedKeyUsage=clientAuth\n' > "$c/client.ext"
  openssl x509 -req -in "$c/client.csr" -CA "$c/ca.pem" -CAkey "$c/ca.key" -CAcreateserial -days 2 -extfile "$c/client.ext" -out "$c/client.pem" 2>/dev/null
  chmod a+r "$c"/*
fi

FLAGS=(--cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp --cap-add SYS_ADMIN --cap-add WAKE_ALARM
       --security-opt seccomp=unconfined --security-opt apparmor=unconfined --security-opt writable-cgroups=true)
for d in "${DISTROS[@]}"; do
  safe=${d//[:\/]/-}; name=cronhub-lab-r3r4-$safe; odir=$RESULTS/$safe
  # earlier results are root-owned (written in the container): remove them through a container too
  [ ! -d "$odir" ] || docker run --rm -v "$odir:/d" "golang:1.26" sh -c 'rm -rf /d/* /d/.[!.]*' >/dev/null
  mkdir -p "$odir"
  docker build -q --build-arg BASE="$d" -t "$name" -f "$LAB/images/Dockerfile" "$LAB/images" >/dev/null
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker run -d --name "$name" "${FLAGS[@]}" -v "$WORK/bin:/opt/lab-bin:ro" -v "$WORK/certs:/opt/lab-certs:ro" -v "$HERE:/opt/lab-r3r4:ro" \
    -v "$odir:/results" "$name" >/dev/null
  for i in $(seq 1 60); do s=$(docker exec "$name" systemctl is-system-running 2>/dev/null || true); case $s in running|degraded) break;; esac; sleep 1; done
  echo "##### $d: systemd $s after ${i}s"
  # shellcheck disable=SC2086
  docker exec "$name" bash /opt/lab-r3r4/proofs.sh /results $PROOFS > "$odir/proofs.log" 2>&1 || true
  grep -E '^\[(PASS|FAIL)\]' "$odir/proofs.log" | cut -c1-220 || true
  docker exec "$name" journalctl --no-pager -o short-precise > "$odir/journal.txt" 2>&1 || true
  docker exec "$name" chmod -R a+rwX /results 2>/dev/null || true
  [ "$KEEP" = 1 ] || docker rm -f "$name" >/dev/null
done
