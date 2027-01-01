#!/usr/bin/env bash
# Test of the staged-guest guard of guest.sh. It never mutates anything: systemd-detect-virt, iptables, nft, ip, systemctl and useradd are
# stubs first in PATH, and LAB_ROOT / LAB_SYSROOT point into a temp dir. Every "refused" case also checks that no mutating stub ran.
set -uo pipefail
if [ "$(id -u)" = 0 ]; then echo "guard-test.sh: run it as a normal user, not as root" >&2; exit 2; fi
HERE=$(cd "$(dirname "$0")" && pwd); T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; fail=0
mkdir -p "$T/bin" "$T/root" "$T/sys/run/systemd"
for c in iptables nft ip systemctl useradd mount; do printf '#!/bin/sh\necho "%s $*" >> "%s/mutated"\n' "$c" "$T" > "$T/bin/$c"; chmod +x "$T/bin/$c"; done
virt() { # vm-output container-output
  cat > "$T/bin/systemd-detect-virt" <<S
#!/bin/sh
case "\$1" in --vm) echo "$1"; [ "$1" != none ];; --container) echo "$2"; [ "$2" != none ];; "") [ "$1" != none ] || [ "$2" != none ];; *) exit 1;; esac
S
  chmod +x "$T/bin/systemd-detect-virt"
}
setup() { # staged(yes|no) installed-as(lab-guest.sh|other)
  rm -f "$T/root/lab-guest.staged" "$T/mutated"; rm -rf "$T/sys/run/systemd/container.lab" "$T/sys/.dockerenv.lab"
  cp "$HERE/guest.sh" "$T/root/$2"; [ "$1" = yes ] && : > "$T/root/lab-guest.staged"; return 0
}
run() { PATH="$T/bin:$PATH" LAB_ROOT="$T/root" LAB_SYSROOT="$T/sys" bash "$T/root/${INSTALLED:-lab-guest.sh}" "$@" >/dev/null 2>&1; }
check() { # name want-rc
  local rc=$?
  if [ "$rc" = "$2" ] && { [ "$2" = 0 ] || [ ! -e "$T/mutated" ]; }; then echo "ok   $1"; else echo "FAIL $1: rc=$rc (want $2), mutating stubs: $(cat "$T/mutated" 2>/dev/null | tr '\n' ';')"; fail=1; fi
}
# the lab host is itself a VMware VM: without the marker nothing may run
virt vmware none; setup no lab-guest.sh
run require-vm; check "vmware host, no marker: require-vm refused" 2
run net off 9; check "vmware host, no marker: net refused, no iptables/nft/ip" 2
run prep https://x r s j </dev/null; check "vmware host, no marker: prep refused" 2
run install /x.deb; check "vmware host, no marker: install refused" 2
run hide-container; check "vmware host, no marker: hide-container refused" 2
run expire; check "vmware host, no marker: expire refused" 2
run phase2; check "vmware host, no marker: phase2 refused" 2
setup yes lab-guest.sh
run net off 9; check "vmware host even with the marker: net refused (virt is not qemu)" 2
virt qemu docker; run net off 9; check "container: net refused" 2
virt qemu none; touch "$T/sys/run/systemd/container.lab"; run net off 9; check "hide-container leftover: net refused" 2
rm -f "$T/sys/run/systemd/container.lab"; touch "$T/sys/.dockerenv.lab"; run net off 9; check "docker leftover: net refused" 2
setup yes other.sh; INSTALLED=other.sh run require-vm; check "staged qemu guest, script not at the installed path: refused" 2
setup yes lab-guest.sh; virt qemu none
run require-vm; check "staged qemu guest: allowed" 0
run state; check "read-only command without guard reaches its body (state)" 0
setup no lab-guest.sh; run now; check "read-only command needs no marker (now)" 0
# a container guest that run.sh staged may run the other commands (hide-container leftovers do not matter there), but never net
setup yes lab-guest.sh; virt none docker; touch "$T/sys/.dockerenv.lab"
run check-staged; check "staged container guest: other commands allowed" 0
run net off 9; check "staged container guest: net refused" 2
exit $fail
