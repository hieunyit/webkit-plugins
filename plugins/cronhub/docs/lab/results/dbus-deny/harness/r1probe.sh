# LAB: runs as ExecStart of lab-r1-probe.service, i.e. inside the product webkit-runner.service sandbox (root,
# CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_KILL, InaccessiblePaths=/run/dbus /run/systemd/private).
# Every result is one "R1PROBE <key>: <value>" line on stdout (the journal is the only writable sink).
LP=/opt/lab/launcher-proto
N=$(cat /etc/lab-cfg/nonce 2>/dev/null)
o() { echo "R1PROBE $1: $(echo "$2" | tr '\n' ' ' | head -c 300)"; }
o caps "$(grep -E '^Cap(Eff|Bnd)' /proc/self/status | tr '\t' ' ')"
o stdout-marker "R1-STDOUT-$N"
command -v logger >/dev/null && { logger -t r1probe "R1-SYSLOG-$N" && o logger rc=0 || o logger rc=$?; } || o logger not-installed
command -v systemd-cat >/dev/null && { echo "R1-SDCAT-$N" | systemd-cat -t r1probe && o systemd-cat rc=0 || o systemd-cat rc=$?; }
o ls-run-dbus "$(ls -la /run/dbus 2>&1)"
o ls-private "$(ls -la /run/systemd/private 2>&1)"
o bus-default "$($LP bus-probe 2>&1)"
o bus-all "$($LP bus-probe all 2>&1)"
o systemctl-root "$(timeout 10 systemctl is-system-running 2>&1; echo rc=$?)"
o systemctl-start-root "$(timeout 10 systemctl start lab-fullcap-root.service 2>&1; echo rc=$?)"
o catalog-uid-systemctl "$(timeout 10 setpriv --reuid 65534 --regid 65534 --clear-groups systemctl is-active dbus.service 2>&1; echo rc=$?)"
o getent-passwd "$(getent passwd root; echo rc=$?)"
o getent-hosts "$(getent hosts localhost; echo rc=$?)"
P=$(cat /etc/lab-cfg/emptycap.pid 2>/dev/null)
o emptycap-pid "$P caps=$(grep CapBnd /proc/$P/status 2>&1)"
o via-emptycap-root-bus "$($LP bus-probe path /proc/$P/root/run/dbus/system_bus_socket 2>&1)"
o via-emptycap-root-private "$($LP bus-probe path /proc/$P/root/run/systemd/private nohello 2>&1)"
o via-pid1-root-bus "$($LP bus-probe path /proc/1/root/run/dbus/system_bus_socket 2>&1)"
o other-run-sockets "$(find /run -maxdepth 3 -type s 2>/dev/null | sort | tr '\n' ' ')"
o done "$N"
Q=$(cat /etc/lab-cfg/nodump.pid 2>/dev/null)
o nodump-pid "$Q $(grep CapBnd /proc/$Q/status 2>&1)"
o via-nodump-root-bus "$($LP bus-probe path /proc/$Q/root/run/dbus/system_bus_socket 2>&1)"
L=$(cat /etc/lab-cfg/launcher.pid 2>/dev/null)
o launcher-nocap-pid "$L $(grep CapBnd /proc/$L/status 2>&1)"
o via-launcher-nocap-root-bus "$($LP bus-probe path /proc/$L/root/run/dbus/system_bus_socket 2>&1)"
o done2 "$N"
