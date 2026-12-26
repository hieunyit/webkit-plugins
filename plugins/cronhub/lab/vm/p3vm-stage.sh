#!/usr/bin/env bash
# LAB ONLY (Phase 3 VM lab): copy the artefacts a guest needs and make the throwaway CA/certs (as lab/vm/run.sh).
#   VM_WORK=<scratch> lab/vm/p3vm-stage.sh <vm> <deb|rpm>
# Expects in $VM_WORK: bin/{v0,p2,cur}/webkit-runner (+ .service, packaging/), pkg/out/*.deb|*.rpm, rpm-deps/ (rpm only).
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); LAB=$(cd "$HERE/.." && pwd)
: "${VM_WORK:?}"; name=$1; kind=$2; V=$HERE/vm.sh; c=$VM_WORK/certs; mkdir -p "$c"
if [ ! -s "$c/client.pem" ]; then
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3 -subj /CN=lab-ca -keyout "$c/ca.key" -out "$c/ca.pem" 2>/dev/null
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj /CN=127.0.0.1 -keyout "$c/server.key" -out "$c/server.csr" 2>/dev/null
  printf 'subjectAltName=IP:127.0.0.1\nextendedKeyUsage=serverAuth\n' > "$c/server.ext"
  openssl x509 -req -in "$c/server.csr" -CA "$c/ca.pem" -CAkey "$c/ca.key" -CAcreateserial -days 3 -extfile "$c/server.ext" -out "$c/server.pem" 2>/dev/null
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj /CN=11111111-1111-4111-8111-111111111111 -keyout "$c/client.key" -out "$c/client.csr" 2>/dev/null
  printf 'extendedKeyUsage=clientAuth\n' > "$c/client.ext"
  openssl x509 -req -in "$c/client.csr" -CA "$c/ca.pem" -CAkey "$c/ca.key" -CAcreateserial -days 3 -extfile "$c/client.ext" -out "$c/client.pem" 2>/dev/null
  chmod a+r "$c"/*
fi
$V ssh "$name" 'sudo rm -rf /opt/p3vm; sudo mkdir -p /opt/p3vm; sudo chown lab /opt/p3vm'
$V scp "$name" "$VM_WORK/bin" "$c" "$LAB/r3r4" "$LAB/phase3" "$LAB/units" "$HERE/p3vm-proofs.sh" /opt/p3vm/
mkdir -p "$VM_WORK/pkg/send"; rm -f "$VM_WORK/pkg/send"/*; cp "$VM_WORK/pkg/out"/*."$kind" "$VM_WORK/pkg/send/"
$V scp "$name" "$VM_WORK/pkg/send" /opt/p3vm/pkg
[ "$kind" != rpm ] || [ ! -d "$VM_WORK/rpm-deps" ] || $V scp "$name" "$VM_WORK/rpm-deps" /opt/p3vm/rpm-deps
