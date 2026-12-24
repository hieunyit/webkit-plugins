# LAB (scratch, cronhub-dbus): P05R and P14, sourced by proofs.sh.
p05r() {
  local ok=PASS ev="" rb nonce j pid
  systemctl show webkit-runner.service -p InaccessiblePaths > "$OUT/p05r-unit-show.txt" 2>&1
  grep -q /run/dbus "$OUT/p05r-unit-show.txt" && grep -q /run/systemd/private "$OUT/p05r-unit-show.txt" || ok=FAIL
  ev="shipped unit: $(tr '\n' ' ' < $OUT/p05r-unit-show.txt); no drop-in: $(ls /etc/systemd/system/webkit-runner.service.d 2>/dev/null | tr '\n' ' ');"
  restart_runner; sleep 2
  cp $RUN/busprobe.json "$OUT/p05r-busprobe-runner.json"
  rb=$(routes $RUN/busprobe.json)
  echo "$rb" | grep -q 'ALLOWED' && ok=FAIL
  ev="$ev runner (real unit) routes: $rb;"
  journal_of webkit-runner.service | grep -q 'sweep ok' || ok=FAIL
  ev="$ev runner stdout reaches the journal: $(journal_of webkit-runner.service | grep -c 'sweep ok') 'sweep ok' lines;"
  job p05r-acct labacct 'echo flow-acct uid=$(id -u)' '{"kill_after_ms":20000}'
  res p05r-acct 30; jres p05r-acct 'd["output"]' | grep -q "flow-acct uid=$LABUID" || ok=FAIL
  job p05r-root root 'echo flow-root uid=$(id -u)' '{"kill_after_ms":20000}'
  res p05r-root 30; jres p05r-root 'd["output"]' | grep -q "flow-root uid=0" || ok=FAIL
  ev="$ev launcher flow: [$(jres p05r-acct 'd["output"]'|tr -d '\n')] [$(jres p05r-root 'd["output"]'|tr -d '\n')];"
  # probe unit with the same sandbox
  cp /opt/lab-units/lab-r1-probe.service /opt/lab-units/lab-emptycap-root.service /etc/systemd/system/; systemctl daemon-reload
  systemctl start lab-emptycap-root.service; sleep 1
  systemctl show -p MainPID --value lab-emptycap-root.service > $C/emptycap.pid
  cp /opt/lab-units/lab-emptycap-nodump.service /etc/systemd/system/; systemctl daemon-reload
  systemctl start lab-emptycap-nodump.service; sleep 1
  systemctl show -p MainPID --value lab-emptycap-nodump.service > $C/nodump.pid
  mkdir -p /etc/systemd/system/cronhub-task-launcher.service.d
  printf '[Service]\nCapabilityBoundingSet=\n' > /etc/systemd/system/cronhub-task-launcher.service.d/lab-nocaps.conf
  systemctl daemon-reload; systemctl restart cronhub-task-launcher.socket; systemctl start cronhub-task-launcher.service; sleep 1
  systemctl show -p MainPID --value cronhub-task-launcher.service > $C/launcher.pid; chmod 0644 $C/*.pid
  nonce=$(newuuid); echo "$nonce" > $C/nonce; chmod 0644 $C/nonce $C/emptycap.pid
  systemctl start lab-r1-probe.service; sleep 2
  journal_of lab-r1-probe.service > "$OUT/p05r-r1probe.txt"
  journalctl -o cat --no-pager -t r1probe >> "$OUT/p05r-r1probe.txt" 2>&1
  j="$OUT/p05r-r1probe.txt"
  grep -q "R1PROBE done: $nonce" $j || ok=FAIL
  grep -q "^R1-SYSLOG-$nonce" $j && ev="$ev logger(/dev/log)->journal ok;" || { grep -q 'logger: not-installed' $j && ev="$ev logger not installed;" || { ok=FAIL; ev="$ev logger LOST;"; }; }
  grep -q "^R1-SDCAT-$nonce" $j && ev="$ev systemd-cat->journal ok;" || { ok=FAIL; ev="$ev systemd-cat LOST;"; }
  grep -E 'R1PROBE (bus-default|bus-all|via-pid1-root-bus|systemctl-start-root):' $j | grep -q ALLOWED && ok=FAIL
  grep 'R1PROBE systemctl-start-root:' $j | grep -q 'rc=0' && ok=FAIL
  for k in bus-default bus-all systemctl-root systemctl-start-root catalog-uid-systemctl getent-passwd getent-hosts via-pid1-root-bus via-emptycap-root-bus via-emptycap-root-private other-run-sockets; do
    ev="$ev $k => $(grep "R1PROBE $k:" $j | sed "s/^R1PROBE $k: //" | head -c 220);"
  done
  systemctl stop lab-emptycap-root.service lab-emptycap-nodump.service
  rm -f /etc/systemd/system/cronhub-task-launcher.service.d/lab-nocaps.conf; systemctl daemon-reload; systemctl restart cronhub-task-launcher.socket
  grep 'R1PROBE via-nodump-root-bus:' $j | grep -q ALLOWED && ok=FAIL
  for k in via-nodump-root-bus launcher-nocap-pid via-launcher-nocap-root-bus; do ev="$ev $k => $(grep "R1PROBE $k:" $j | sed "s/^R1PROBE $k: //" | head -c 160);"; done
  grep -q "R1PROBE done2: $nonce" $j || ok=FAIL
  rec P05R "$ok" "$ev"
}

# P14: the launcher with an empty capability set still starts root and account units.
p14() {
  local ok=PASS ev=""
  mkdir -p /etc/systemd/system/cronhub-task-launcher.service.d
  printf '[Service]\nCapabilityBoundingSet=\n' > /etc/systemd/system/cronhub-task-launcher.service.d/lab-nocaps.conf
  systemctl daemon-reload; systemctl stop cronhub-task-launcher.service; sleep 0.5
  job p14-acct labacct 'echo nocap-acct uid=$(id -u)' '{"kill_after_ms":20000}'
  job p14-root root 'echo nocap-root uid=$(id -u)' '{"kill_after_ms":20000}'
  res p14-acct 30; res p14-root 30
  jres p14-acct 'd["output"]' | grep -q "uid=$LABUID" || ok=FAIL
  jres p14-root 'd["output"]' | grep -q "uid=0" || ok=FAIL
  ev="launcher CapBnd=$(grep CapBnd /proc/$(systemctl show -p MainPID --value cronhub-task-launcher.service)/status 2>&1 | tr '\t' ' '); acct: [$(jres p14-acct 'd["output"]'|tr -d '\n')] root: [$(jres p14-root 'd["output"]'|tr -d '\n')];"
  job p14-stop labacct 'echo s; sleep 100' '{"kill_after_ms":2000,"deadline_seconds":60}'
  res p14-stop 30; ev="$ev kill: $(jres p14-stop 'd["final_status"]' 2>&1);"
  rm -f /etc/systemd/system/cronhub-task-launcher.service.d/lab-nocaps.conf; systemctl daemon-reload; systemctl restart cronhub-task-launcher.socket
  rec P14 "$ok" "$ev"
}

# P15: a host without /run/dbus (fail closed: the unit does not start). Destructive, run last.
p15() {
  local ok=PASS st
  systemctl stop webkit-runner.service dbus.service dbus.socket dbus-broker.service 2>/dev/null
  rm -rf /run/dbus
  systemctl start webkit-runner.service 2>/dev/null; sleep 2
  st=$(systemctl show webkit-runner.service -p ActiveState -p Result -p ExecMainStatus | tr '\n' ' ')
  echo "$st" | grep -q 'ActiveState=active' && ok=FAIL
  rec P15 "$ok" "runner unit with /run/dbus missing: $st; journal: $(journal_of webkit-runner.service | grep -iE 'namespace|226|inaccessible' | tail -2 | tr '\n' '|')"
}
