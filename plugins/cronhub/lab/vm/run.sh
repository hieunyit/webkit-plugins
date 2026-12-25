#!/usr/bin/env bash
# LAB ONLY: run the R3/R4 proofs plus the VM-only proofs in an already booted VM (vm.sh up <name>).
#   VM_WORK=<scratch> lab/vm/run.sh <rocky8|ubuntu2004> [proof ids...]
# Builds webkit-runner and a test binary from this worktree, makes throwaway certificates (as lab/r3r4/run.sh),
# provisions the guest, runs proofs and stores docs/lab/results/vm/<name>/.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); LAB=$(cd "$HERE/.." && pwd); PLUGIN=$(cd "$LAB/.." && pwd)
: "${VM_WORK:?}"; name=$1; shift; PROOFS="$*"
RES=$PLUGIN/docs/lab/results/vm/${VM_RESULT_NAME:-$name}; mkdir -p "$RES"
W=$VM_WORK/${VM_STAGE:-stage}; mkdir -p "$W/bin" "$W/certs"
GO=${GO:-$(command -v go || echo /usr/local/go/bin/go)}
if [ ! -s "$W/bin/webkit-runner" ]; then
  (cd "$PLUGIN" && GOWORK=off CGO_ENABLED=0 "$GO" build -trimpath -o "$W/bin/webkit-runner" ./cmd/webkit-runner \
    && GOWORK=off CGO_ENABLED=0 "$GO" test -c -o "$W/bin/webkit-runner.test" ./cmd/webkit-runner)
  cp "$PLUGIN/cmd/webkit-runner/webkit-runner.service" "$W/bin/"
fi
if [ ! -s "$W/certs/client.pem" ]; then
  c=$W/certs
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj /CN=lab-ca -keyout "$c/ca.key" -out "$c/ca.pem" 2>/dev/null
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj /CN=127.0.0.1 -keyout "$c/server.key" -out "$c/server.csr" 2>/dev/null
  printf 'subjectAltName=IP:127.0.0.1\nextendedKeyUsage=serverAuth\n' > "$c/server.ext"
  openssl x509 -req -in "$c/server.csr" -CA "$c/ca.pem" -CAkey "$c/ca.key" -CAcreateserial -days 2 -extfile "$c/server.ext" -out "$c/server.pem" 2>/dev/null
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj /CN=11111111-1111-4111-8111-111111111111 -keyout "$c/client.key" -out "$c/client.csr" 2>/dev/null
  printf 'extendedKeyUsage=clientAuth\n' > "$c/client.ext"
  openssl x509 -req -in "$c/client.csr" -CA "$c/ca.pem" -CAkey "$c/ca.key" -CAcreateserial -days 2 -extfile "$c/client.ext" -out "$c/client.pem" 2>/dev/null
  chmod a+r "$c"/*
fi
V="$HERE/vm.sh"
# a failed run leaves the VM container up: stop it with `vm.sh down <name>` (or set VM_DOWN_ON_EXIT=1 to do it here)
trap '[ -z "${VM_DOWN_ON_EXIT:-}" ] || "$V" down "$name"' EXIT
$V ssh "$name" 'rm -rf /tmp/stage && mkdir /tmp/stage'
$V scp "$name" "$W/bin" "$W/certs" "$LAB/r3r4" "$HERE" "$LAB/phase3" "$LAB/units" /tmp/stage/
[ ! -d "$W/bin-old" ] || $V scp "$name" "$W/bin-old" /tmp/stage/   # optional: launcher of an older commit (M5)
$V ssh "$name" 'sudo bash -s' <<'GUEST'
set -eu
rm -rf /opt/lab-bin-old /opt/lab-bin /opt/lab-certs /opt/lab-r3r4 /opt/lab-vm /opt/lab-p3 /opt/lab-p3-units
mv /tmp/stage/bin /opt/lab-bin; mv /tmp/stage/certs /opt/lab-certs; mv /tmp/stage/r3r4 /opt/lab-r3r4; mv /tmp/stage/vm /opt/lab-vm; mv /tmp/stage/phase3 /opt/lab-p3; mv /tmp/stage/units /opt/lab-p3-units
[ ! -d /tmp/stage/bin-old ] || mv /tmp/stage/bin-old /opt/lab-bin-old
command -v python3 >/dev/null || dnf -y install python3 || true
command -v pgrep >/dev/null || dnf -y install procps-ng
[ -n "${LAB_NO_STRACE:-}" ] || command -v strace >/dev/null || dnf -y install strace || apt-get install -y strace || true
id labuser >/dev/null 2>&1 || useradd -m -s /bin/sh labuser
mkdir -p /etc/webkit-runner /srv/lab-work /opt/lab; chmod 0777 /srv/lab-work
mkdir -p /results; chmod 0777 /results
GUEST
t0=$(date +%s)
# shellcheck disable=SC2086
$V ssh "$name" "sudo bash /opt/lab-vm/run-proofs.sh /results $PROOFS" > "$RES/proofs.log" 2>&1 || true
echo "proofs took $(( $(date +%s) - t0 ))s" | tee -a "$RES/proofs.log"
grep -E '^\[(PASS|FAIL)\]' "$RES/proofs.log" | cut -c1-240 || true
$V ssh "$name" 'sudo journalctl --no-pager -o short-precise' > "$RES/journal.txt" 2>&1 || true
$V ssh "$name" 'sudo tar -C /results -cf - .' | tar -C "$RES" -xf - 2>/dev/null || true
$V ssh "$name" 'sudo bash -c "(getenforce; sestatus; ausearch -m avc,user_avc,selinux_err -ts boot; semodule -l | head -3) 2>&1"' > "$RES/selinux.txt" 2>&1 || true
