#!/usr/bin/env bash
# Test of the VM guard of guest.sh (`require-vm`, the same function that guards `net`). Harmless: it never cuts a network.
# It puts a stub of systemd-detect-virt first in PATH and checks that only "a VM and no container" passes.
set -uo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; fail=0
stub() { # vm-output container-output
  cat > "$T/systemd-detect-virt" <<S
#!/bin/sh
case "\$1" in --vm) echo "$1"; [ "$1" != none ];; --container) echo "$2"; [ "$2" != none ];; "") [ "$1" != none ] || [ "$2" != none ];; *) exit 1;; esac
S
  chmod +x "$T/systemd-detect-virt"
}
check() { # name want vm container
  stub "$3" "$4"; PATH="$T:$PATH" bash "$HERE/guest.sh" require-vm >/dev/null 2>&1; local rc=$?
  if [ "$rc" = "$2" ]; then echo "ok   $1"; else echo "FAIL $1: rc=$rc, want $2"; fail=1; fi
}
check "VM, no container: allowed" 0 kvm none
check "bare metal: refused" 2 none none
check "container on bare metal: refused" 2 none docker
check "container inside a VM: refused" 2 kvm lxc
exit $fail
