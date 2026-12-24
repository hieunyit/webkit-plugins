# LAB: ExecStart of lab-r1-probe.service (product unit sandbox) and lab-r1-old.service (cd9d737 unit, control).
# Runs as root inside the sandbox; every result is one "R1PROBE <mode> <key>: <value>" line on stdout. Phases wait for
# flag files that proofs.sh creates from outside (daemon-reexec, dbus restart, race targets).
MODE=$1; LP=/opt/lab/launcher-proto; C=/etc/lab-cfg
N=$(cat $C/nonce 2>/dev/null)
o() { echo "R1PROBE $MODE $1: $(echo "$2" | tr '\n' ' ' | head -c 400)"; }
waitgo() { local i=0; while [ ! -e $C/go-$1 ] && [ $i -lt 600 ]; do sleep 0.1; i=$((i+1)); done; }
endpoints() { # endpoints <phase>
  o "$1 bus" "$($LP bus-probe path /run/dbus/system_bus_socket 2>&1)"
  o "$1 private" "$($LP bus-probe path /run/systemd/private nohello 2>&1)"
  o "$1 systemd-run" "$(timeout 10 systemd-run --unit=r1probe-$MODE-$1-${N:0:8} /bin/true 2>&1; echo rc=$?)"
}
o caps "$(grep -E '^(Cap(Eff|Bnd)|Seccomp|NoNewPrivs)' /proc/self/status | tr '\t' ' ')"
o stdout-marker "R1-STDOUT-$MODE-$N"
logger -t r1probe "R1-SYSLOG-$MODE-$N" && o logger rc=0 || o logger rc=$?
echo "R1-SDCAT-$MODE-$N" | systemd-cat -t r1probe && o systemd-cat rc=0 || o systemd-cat rc=$?
o ls-run-systemd "$(ls -A /run/systemd 2>&1)"
o run-systemd-system "$(test -d /run/systemd/system && echo present || echo hidden)"
o is-system-running "$(timeout 10 systemctl is-system-running 2>&1; echo rc=$?)"
o getent-passwd "$(getent passwd root labuser | cut -d: -f1,3 | tr '\n' ' '; echo rc=$?)"
o getent-hosts-localhost "$(getent hosts localhost; echo rc=$?)"
o getent-hosts-dns "$(timeout 10 getent ahostsv4 example.com | head -1; echo rc=$?)"
o resolve-stub "$(grep -m1 nameserver /run/systemd/resolve/stub-resolv.conf 2>&1)"
o nsswitch-hosts "$(grep -E '^(hosts|passwd):' /etc/nsswitch.conf 2>&1)"
o seccomp-self "$(python3 -I /opt/lab-proofs/selfptrace.py 2>&1)"
endpoints p1
P=$(cat $C/emptycap.pid 2>/dev/null); Q=$(cat $C/nodump.pid 2>/dev/null); LPID=$(cat $C/launcher.pid 2>/dev/null)
o via-emptycap "$P $($LP bus-probe path /proc/$P/root/run/dbus/system_bus_socket 2>&1)"
o via-nodump "$Q $($LP bus-probe path /proc/$Q/root/run/dbus/system_bus_socket 2>&1)"
o via-launcher "$LPID $(grep CapBnd /proc/$LPID/status 2>&1 | tr '\t' ' ') $($LP bus-probe path /proc/$LPID/root/run/dbus/system_bus_socket 2>&1)"
o via-pid1 "$($LP bus-probe path /proc/1/root/run/dbus/system_bus_socket 2>&1)"
o other-run-sockets "$(find /run -maxdepth 4 -type s 2>/dev/null | sort | tr '\n' ' ')"
o p1-done "$N"
waitgo race
for t in subset extra; do R=$(cat $C/race-$t.pid); o "race-window $t" "$R t=$(ps -o etimes= -p $R | tr -d ' ')s $($LP bus-probe path /proc/$R/root/run/dbus/system_bus_socket 2>&1)"; done
o race-window-done "$N"
waitgo race2
for t in subset extra; do R=$(cat $C/race-$t.pid); o "race-after $t" "$R t=$(ps -o etimes= -p $R | tr -d ' ')s $($LP bus-probe path /proc/$R/root/run/dbus/system_bus_socket 2>&1)"; done
o race-after-done "$N"
waitgo reexec; endpoints p2-after-daemon-reexec; o p2-done "$N"
waitgo dbus; endpoints p3-after-dbus-restart; o p3-done "$N"
