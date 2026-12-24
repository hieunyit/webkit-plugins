# LAB (cronhub-dbus, review of cd9d737): P05R, P15, P16 and P17, sourced by proofs.sh.
pl() { grep "R1PROBE $1 $2:" "$PJ" | tail -1 | sed "s/^R1PROBE $1 $2: //"; }
waitline() { local i=0; while ! { journal_of lab-r1-probe.service; journal_of lab-r1-old.service; } | grep -q "R1PROBE $1 $2: $NONCE" && [ $i -lt 300 ]; do sleep 0.2; i=$((i+1)); done; }
p05r() {
  local ok=PASS ev="" rb k v t
  PJ="$OUT/p05r-probe.txt"
  systemctl show webkit-runner.service -p InaccessiblePaths -p TemporaryFileSystem -p BindReadOnlyPaths -p SystemCallFilter > "$OUT/p05r-unit-show.txt" 2>&1
  ev="unit: $(grep -c . $OUT/p05r-unit-show.txt) props shown;"
  restart_runner; sleep 2
  cp $RUN/busprobe.json "$OUT/p05r-busprobe-runner.json"
  rb=$(routes $RUN/busprobe.json); echo "$rb" | grep -q 'ALLOWED' && ok=FAIL
  ev="$ev runner-sim routes: $rb;"
  journal_of webkit-runner.service | grep -q 'sweep ok' || ok=FAIL
  job p05r-acct labacct 'echo flow-acct uid=$(id -u)' '{"kill_after_ms":20000}'
  job p05r-root root 'echo flow-root uid=$(id -u)' '{"kill_after_ms":20000}'
  res p05r-acct 30; res p05r-root 30
  jres p05r-acct 'd["output"]' | grep -q "flow-acct uid=$LABUID" || ok=FAIL
  jres p05r-root 'd["output"]' | grep -q "flow-root uid=0" || ok=FAIL
  ev="$ev launcher flow: [$(jres p05r-acct 'd["output"]'|tr -d '\n')] [$(jres p05r-root 'd["output"]'|tr -d '\n')];"
  # targets for /proc/<pid>/root
  cp /opt/lab-units/lab-*.service /etc/systemd/system/; systemctl daemon-reload
  systemctl start lab-emptycap-root.service lab-emptycap-nodump.service; systemctl start cronhub-task-launcher.service; sleep 1.5
  systemctl show -p MainPID --value lab-emptycap-root.service > $C/emptycap.pid
  systemctl show -p MainPID --value lab-emptycap-nodump.service > $C/nodump.pid
  systemctl show -p MainPID --value cronhub-task-launcher.service > $C/launcher.pid
  mkdir -p /run/systemd/resolve; cp /etc/resolv.conf /run/systemd/resolve/stub-resolv.conf
  NONCE=$(newuuid); echo "$NONCE" > $C/nonce; rm -f $C/go-*; chmod 0644 $C/*
  systemctl start lab-r1-probe.service lab-r1-old.service
  waitline new p1-done; waitline old p1-done
  # race: targets that stay dumpable for 6 s after exec, probed inside that window
  systemctl start lab-race-subset.service lab-race-extra.service; sleep 0.5
  systemctl show -p MainPID --value lab-race-subset.service > $C/race-subset.pid
  systemctl show -p MainPID --value lab-race-extra.service > $C/race-extra.pid; chmod 0644 $C/*.pid
  touch $C/go-race; waitline new race-window-done; waitline old race-window-done
  sleep 7; touch $C/go-race2; waitline new race-after-done; waitline old race-after-done
  systemctl daemon-reexec; sleep 3; touch $C/go-reexec; waitline new p2-done; waitline old p2-done
  systemctl restart dbus.service; sleep 3; touch $C/go-dbus; waitline new p3-done; waitline old p3-done
  sleep 1
  { journal_of lab-r1-probe.service; journal_of lab-r1-old.service; journalctl -o cat --no-pager -t r1probe; } > "$PJ" 2>&1
  # product unit: every endpoint closed in every phase
  for k in "p1 bus" "p1 private" "p1 systemd-run" "p2-after-daemon-reexec bus" "p2-after-daemon-reexec private" "p2-after-daemon-reexec systemd-run" "p3-after-dbus-restart bus" "p3-after-dbus-restart private" "p3-after-dbus-restart systemd-run"; do
    v=$(pl new "$k"); { [ -z "$v" ] || echo "$v" | grep -qE 'ALLOWED|rc=0'; } && { ok=FAIL; ev="$ev NEW $k OPEN: $v;"; }
  done
  ev="$ev new p2 systemd-run=[$(pl new 'p2-after-daemon-reexec systemd-run' | head -c 80)] p3 bus=[$(pl new 'p3-after-dbus-restart bus' | head -c 80)];"
  ev="$ev CONTROL old unit: p1 private=[$(pl old 'p1 private'|head -c 60)] after daemon-reexec private=[$(pl old 'p2-after-daemon-reexec private'|head -c 60)] systemd-run=[$(pl old 'p2-after-daemon-reexec systemd-run'|head -c 80)];"
  grep -q "^R1-SYSLOG-new-$NONCE" "$PJ" && grep -q "^R1-SDCAT-new-$NONCE" "$PJ" && grep -q "R1-STDOUT-new-$NONCE" "$PJ" || { ok=FAIL; ev="$ev journal LOST;"; }
  ev="$ev journal: stdout, logger, systemd-cat ok;"
  for k in getent-passwd getent-hosts-localhost getent-hosts-dns; do pl new $k | grep -q 'rc=0' || { ok=FAIL; ev="$ev $k FAILED;"; }; done
  pl new resolve-stub | grep -qi nameserver || { ok=FAIL; ev="$ev resolve bind FAILED;"; }
  for k in getent-passwd getent-hosts-dns resolve-stub nsswitch-hosts run-systemd-system is-system-running ls-run-systemd seccomp-self caps; do ev="$ev $k=[$(pl new $k | head -c 160)];"; done
  pl new seccomp-self | grep -q 'ptrace=EPERM process_vm_readv=EPERM process_vm_writev=EPERM pidfd_getfd=EPERM' || ok=FAIL
  ev="$ev control old seccomp-self=[$(pl old seccomp-self)];"
  pl new via-launcher | grep -q ALLOWED && ok=FAIL
  pl new via-nodump | grep -q ALLOWED && ok=FAIL
  for k in via-launcher via-nodump via-emptycap via-pid1; do ev="$ev $k=[$(pl new $k | head -c 140)];"; done
  pl new 'race-window extra' | grep -q ALLOWED && ok=FAIL
  for t in subset extra; do ev="$ev race-window $t=[$(pl new "race-window $t" | head -c 120)] race-after $t=[$(pl new "race-after $t" | head -c 90)];"; done
  ev="$ev other sockets: [$(pl new other-run-sockets | head -c 300)]; old: [$(pl old other-run-sockets | head -c 300)]"
  systemctl stop lab-r1-probe.service lab-r1-old.service lab-emptycap-root.service lab-emptycap-nodump.service lab-race-subset.service lab-race-extra.service 2>/dev/null
  rec P05R "$ok" "$ev"
}

# P17: the real webkit-runner binary in the product unit passes the bus check (and stops later at the missing
# credential); with the bus lines removed it refuses to run with status 6.
p17() {
  local ok=PASS a b
  systemctl stop webkit-runner.service
  install -d -m 0755 /usr/local/libexec/cronhub; install -m 0755 /opt/lab-units/report-v1 /usr/local/libexec/cronhub/report-v1
  install -m 0644 /opt/lab-units/real.json $C/real.json
  cp /opt/lab-units/lab-real-runner*.service /etc/systemd/system/; systemctl daemon-reload
  systemctl start lab-real-runner.service; sleep 3
  a="$(systemctl show lab-real-runner.service -p Result -p ExecMainStatus | tr '\n' ' ') log: $(journal_of lab-real-runner.service | grep -vE '^(Started|Starting|Stopped)|Main process|Failed with' | tail -2 | tr '\n' '|')"
  echo "$a" | grep -q 'ExecMainStatus=6' && ok=FAIL; echo "$a" | grep -qi 'credential\|enroll' || ok=FAIL
  systemctl start lab-real-runner-open.service; sleep 3
  b="$(systemctl show lab-real-runner-open.service -p Result -p ExecMainStatus | tr '\n' ' ') log: $(journal_of lab-real-runner-open.service | grep -vE '^(Started|Starting|Stopped)|Main process|Failed with' | tail -2 | tr '\n' '|')"
  echo "$b" | grep -q 'ExecMainStatus=6' || ok=FAIL
  rec P17 "$ok" "real binary, product unit (seccomp filter + bus hidden): $a; real binary with the bus lines removed: $b"
  systemctl start webkit-runner.service
}

# P15: a host without /run/dbus (fail closed). Destructive, run last.
p15() {
  local ok=PASS st
  systemctl stop webkit-runner.service dbus.service dbus.socket dbus-broker.service 2>/dev/null
  rm -rf /run/dbus
  systemctl start webkit-runner.service 2>/dev/null; sleep 2
  st=$(systemctl show webkit-runner.service -p ActiveState -p Result -p ExecMainStatus | tr '\n' ' ')
  echo "$st" | grep -q 'ActiveState=active' && ok=FAIL
  rec P15 "$ok" "runner unit with /run/dbus missing: $st; journal: $(journal_of webkit-runner.service | grep -iE 'namespace|226' | tail -2 | tr '\n' '|')"
}

# P18: the README dry-run command works on this systemd and shows what a bus-using task sees.
p18() {
  local ok=PASS a b
  install -d -m 0755 /usr/local/libexec/cronhub; install -m 0755 /opt/lab-units/report-v1 /usr/local/libexec/cronhub/report-v1
  set -- -p InaccessiblePaths=/run/dbus -p TemporaryFileSystem=/run/systemd:ro -p BindReadOnlyPaths=/run/systemd/journal \
    -p 'SystemCallFilter=~ptrace process_vm_readv process_vm_writev pidfd_getfd' -p SystemCallErrorNumber=EPERM -p User=labuser
  a=$(timeout 60 systemd-run --wait --pipe "$@" /usr/local/libexec/cronhub/report-v1 2>&1; echo "rc=$?")
  echo "$a" | grep -q 'rc=0' || ok=FAIL
  b=$(timeout 60 systemd-run --wait --pipe "$@" /bin/sh -c 'systemctl is-active dbus.service; echo "systemctl rc=$?"; python3 -I /opt/lab-proofs/selfptrace.py' 2>&1; echo "rc=$?")
  echo "$b" | grep -qi 'Failed to connect to bus\|not been booted' || ok=FAIL
  rec P18 "$ok" "README dry run, report-v1: [$(echo "$a" | tr '\n' ' ' | head -c 200)]; bus-using task: [$(echo "$b" | tr '\n' ' ' | head -c 300)]"
}
