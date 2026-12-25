#!/usr/bin/env bash
# LAB ONLY: catalog_exec=launcher functional + Q11 latency lab (docs/lab/catalog-launcher-lab-2026-12-25.md).
#   lab/catalog/run.sh [--proofs "SETUP PARITY ADV LAT"] [--keep] [distro ...]
# One distro at a time. Builds the product webkit-runner twice (this checkout, and the pre-#47 launcher at
# $LAB_OLD_COMMIT, default 96a6df1, in a throwaway git worktree), makes a throwaway CA and client certificate, builds
# cronhub-p1lab-<distro> images from lab/images/Dockerfile, runs a container of the same name per distro with
# lab/r3r4's fake center, stores docs/lab/results/catalog-launcher-2026-12-25/<distro>/ and removes the container.
# Only containers and images named cronhub-p1lab-* are created or removed. Env: LAB_WORK (build dir), LAB_SKIP_GOBUILD.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); LAB=$(cd "$HERE/.." && pwd); PLUGIN=$(cd "$LAB/.." && pwd)
RESULTS=$PLUGIN/docs/lab/results/catalog-launcher-2026-12-25
WORK=${LAB_WORK:-$(mktemp -d)}; OLD=${LAB_OLD_COMMIT:-96a6df1}
PROOFS=""; KEEP=0
while [ $# -gt 0 ]; do case $1 in --proofs) PROOFS=$2; shift 2;; --keep) KEEP=1; shift;; *) break;; esac; done
DISTROS=("$@"); [ ${#DISTROS[@]} -gt 0 ] || DISTROS=(ubuntu:20.04 ubuntu:22.04 ubuntu:24.04 debian:11 debian:12 rockylinux:8 rockylinux:9)

mkdir -p "$WORK/bin" "$WORK/certs"
if [ -z "${LAB_SKIP_GOBUILD:-}" ]; then
  export CGO_ENABLED=0 GOWORK=off
  (cd "$PLUGIN" && go build -trimpath -o "$WORK/bin/webkit-runner" ./cmd/webkit-runner)
  cp "$PLUGIN/cmd/webkit-runner/webkit-runner.service" "$WORK/bin/"
  git -C "$PLUGIN" worktree add --detach "$WORK/old" "$OLD" >/dev/null
  (cd "$WORK/old/plugins/cronhub" && go build -trimpath -o "$WORK/bin/webkit-runner-old" ./cmd/webkit-runner)
  git -C "$PLUGIN" worktree remove --force "$WORK/old"
fi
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
  safe=${d//[:\/]/-}; name=cronhub-p1lab-$safe; odir=$RESULTS/$safe
  [ ! -d "$odir" ] || docker run --rm -v "$odir:/d" "golang:1.26" sh -c 'rm -rf /d/* /d/.[!.]*' >/dev/null
  mkdir -p "$odir"
  docker build -q --build-arg BASE="$d" -t "$name" -f "$LAB/images/Dockerfile" "$LAB/images" >/dev/null
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker run -d --name "$name" "${FLAGS[@]}" -v "$WORK/bin:/opt/lab-bin:ro" -v "$WORK/certs:/opt/lab-certs:ro" \
    -v "$LAB/r3r4:/opt/lab-r3r4:ro" -v "$HERE:/opt/lab-catalog:ro" -v "$odir:/results" "$name" >/dev/null
  for i in $(seq 1 60); do s=$(docker exec "$name" systemctl is-system-running 2>/dev/null || true); case $s in running|degraded) break;; esac; sleep 1; done
  echo "##### $d: systemd $s after ${i}s"
  # shellcheck disable=SC2086
  docker exec "$name" bash /opt/lab-catalog/proofs.sh /results $PROOFS > "$odir/proofs.log" 2>&1 || true
  grep -E '^\[(PASS|FAIL)\]' "$odir/proofs.log" | cut -c1-260 || true
  docker exec "$name" journalctl --no-pager -o short-precise > "$odir/journal.txt" 2>&1 || true
  docker exec "$name" chown -R "$(id -u):$(id -g)" /results 2>/dev/null || true
  [ "$KEEP" = 1 ] || docker rm -f "$name" >/dev/null
done
