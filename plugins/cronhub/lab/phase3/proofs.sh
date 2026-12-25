#!/usr/bin/env bash
# LAB ONLY, runs INSIDE a systemd container: the Phase 3 proofs of lab/phase3/body.sh.
#   proofs.sh /results [BASE-P1 BASE-P2 F3-FIX F4-FIX L255-FIX SOCK-FIX STATE-FIX F3 F4 L255 SOCK STATE-REFUSE MIG ROLLBACK UPGRADE]
set -uo pipefail
RES=$1; shift; ONLY="$*"; BIN=/opt/lab-bin; P3=/opt/lab-p3; P3U=/opt/lab-p3-units
mkdir -p "$RES"; : > "$RES/proofs.jsonl"
want() { [ -z "$ONLY" ] || [[ " $ONLY " == *" $1 "* ]]; }
record() { # id exit-status evidence
  python3 - "$1" "$2" "$3" >> "$RES/proofs.jsonl" <<'PY'
import json, sys
print(json.dumps({"proof": sys.argv[1], "pass": sys.argv[2] == "0", "evidence": sys.argv[3]}))
PY
  if [ "$2" = 0 ]; then echo "[PASS] $1: $3"; else echo "[FAIL] $1: $3"; fi
}
install -m 0755 -o root -g root "$BIN/webkit-runner" /usr/local/bin/webkit-runner
install -d -m 0755 /etc/webkit-runner
{
  echo "systemd: $(systemctl --version | head -1)"; echo "kernel: $(uname -r)"; echo "cgroup: $(stat -fc %T /sys/fs/cgroup)"
  grep -h PRETTY_NAME /etc/os-release; /usr/local/bin/webkit-runner 2>&1 | head -1
  echo "feature setup --runner-user: $(webkit-runner setup --help 2>&1 | grep -c runner-user) help lines; migrate-state: $(webkit-runner migrate-state --help 2>&1 | grep -c -- --to-user) help lines"
} > "$RES/env.txt"
# shellcheck source=body.sh
. "$P3/body.sh"
echo "=== done"
