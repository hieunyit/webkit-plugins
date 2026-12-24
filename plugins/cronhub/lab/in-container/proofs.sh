#!/usr/bin/env bash
# LAB: runs inside the container (systemd PID 1). Usage: proofs.sh <outdir> [only-proof-ids...]
# Writes <outdir>/proofs.jsonl (one JSON object per proof) and raw artifacts next to it.
set -u
OUT=${1:?outdir}; shift || true
ONLY=" $* "
mkdir -p "$OUT"
LP=/opt/lab/launcher-proto
H="python3 -I /opt/lab-proofs/h.py"
RUN=/var/lib/webkit-runner
J=$RUN/jobs; R=$RUN/results
UNITS=/opt/lab-units
C=/etc/lab-cfg
rec() { $H rec "$OUT/proofs.jsonl" "$1" "$2" "$3"; echo "[$1] $2 :: $3" | head -c 700; echo; }
want() { [ "$ONLY" = "  " ] || [[ "$ONLY" == *" $1 "* ]]; }
get() { $H get "$@"; }
LABUID=$(id -u labuser)

wait_file() { local f=$1 t=${2:-30} i=0; while [ ! -e "$f" ] && [ $i -lt $((t*5)) ]; do sleep 0.2; i=$((i+1)); done; [ -e "$f" ]; }
job() { # job <name> <account> <script> [overrides-json]   (mkjob also removes the previous result)
  printf '%s' "$3" > "$OUT/job-$1.sh"; $H mkjob "$J" "$1" "$2" "$OUT/job-$1.sh" ${4:+"$4"}; }
res() { wait_file "$R/$1.json" "${2:-40}" && cp "$R/$1.json" "$OUT/result-$1.json"; }
jres() { get "$R/$1.json" "$2"; }
newuuid() { python3 -I -c 'import uuid;print(uuid.uuid4())'; }
task_units() { systemctl list-units --all --no-legend 'cronhub-task-*' | grep -oE 'cronhub-task-[0-9a-f]{8}-[0-9a-f-]+\.service' | sort -u; }
launcher_args() { # launcher_args "<flags>"  (drop-in over the unit's ExecStart)
  mkdir -p /etc/systemd/system/cronhub-task-launcher.service.d
  printf '[Service]\nExecStart=\nExecStart=%s launcher %s\n' "$LP" "$1" > /etc/systemd/system/cronhub-task-launcher.service.d/lab.conf
  systemctl daemon-reload; systemctl restart cronhub-task-launcher.service; sleep 1; }
restart_runner() { rm -f /var/lib/webkit-runner/state.json; systemctl restart webkit-runner.service; wait_file $RUN/state.json 20; sleep 0.5; }
cleanup_units() { task_units | xargs -r systemctl kill -s KILL 2>/dev/null; sleep 0.5; }
journal_of() { journalctl -u "$1" -o cat --no-pager 2>/dev/null; }

# ---------------------------------------------------------------- setup
setup() {
  cp $UNITS/*.service $UNITS/*.socket /etc/systemd/system/
  mkdir -p /etc/webkit-runner $C; chmod 0755 /etc/webkit-runner $C
  cp $UNITS/runner.json /etc/webkit-runner/runner.json; chmod 0644 /etc/webkit-runner/runner.json
  systemctl daemon-reload
  systemctl enable --now cronhub-task-launcher.socket >/dev/null 2>&1
  systemctl start webkit-runner.service
  wait_file $RUN/state.json 30
  sleep 1
}

# ---------------------------------------------------------------- E0
e0() {
  {
    echo "== os-release"; . /etc/os-release; echo "$PRETTY_NAME"
    echo "== systemctl --version"; systemctl --version | head -2
    echo "== uname -r"; uname -r
    echo "== stat /sys/fs/cgroup"; stat -fc '%T' /sys/fs/cgroup
    echo "== mounts (cgroup)"; grep -E ' cgroup2? ' /proc/self/mountinfo | awk '{print $5, $(NF-2), $NF}'
    echo "== /proc/1/cgroup"; cat /proc/1/cgroup
    echo "== /proc/self/cgroup (via systemd-run)"; systemd-run --pipe --wait --collect -q cat /proc/self/cgroup
    echo "== root cgroup controllers / subtree_control"; cat /sys/fs/cgroup/cgroup.controllers 2>&1; cat /sys/fs/cgroup/cgroup.subtree_control 2>&1
    echo "== dbus implementation"; systemctl cat dbus.service 2>/dev/null | grep -E '^ExecStart'; readlink -f /etc/systemd/system/dbus.service; ls /usr/bin/dbus-broker* 2>/dev/null
    echo "== polkit present?"; (command -v pkaction || echo "no polkit")
    echo "== launcher-proto env"; $LP env
    echo "== effective caps of container PID 1"; grep ^Cap /proc/1/status
    echo "== seccomp/NoNewPrivs of PID 1"; grep -E '^(Seccomp|NoNewPrivs)' /proc/1/status
  } > "$OUT/env.txt" 2>&1
  local ver cg pidfd
  ver=$(systemctl --version | head -1); cg=$(stat -fc '%T' /sys/fs/cgroup); pidfd=$($LP env)
  rec E0 INFO "$ver; /sys/fs/cgroup fs=$cg; $pidfd; kernel=$(uname -r); PID1 cgroup=$(head -1 /proc/1/cgroup)"
}

# ---------------------------------------------------------------- P01 transient properties accepted by the manager
p01() {
  $LP props-probe > "$OUT/props-probe.json" 2> "$OUT/props-probe.err"
  local s; s=$(python3 -I - "$OUT/props-probe.json" <<'PY'
import json,sys
try: d=json.load(open(sys.argv[1]))
except Exception as e: print("ERROR",e); sys.exit()
opt=("OOMPolicy",)
bad=[(p["property"]+"="+p["value"], p.get("error") or p.get("job")) for p in d["properties"] if not p["accepted"] and p["property"] not in opt]
optbad=[(p["property"]+"="+p["value"], (p.get("error") or p.get("job"))[:80]) for p in d["properties"] if not p["accepted"] and p["property"] in opt]
bad+=[(c["name"], c.get("error") or c.get("job")) for c in d["combined"] if not c["accepted"]]
n=len(d["properties"])
print(("PASS" if not bad else "FAIL"), "systemd=%s; %d properties tried individually + 2 combined sets; rejected: %s; optional (OOMPolicy, recommendation only) rejected: %s"%(d["systemd_version"], n, bad or "none", optbad or "none"))
PY
)
  rec P01 "${s%% *}" "${s#* }"
}

# ---------------------------------------------------------------- P02 start via the real hardened launcher (socket-activated)
p02() {
  job p02-root root 'echo "uid=$(id -u) gid=$(id -g) cg=$(tail -1 /proc/self/cgroup)"; echo "caps=$(grep CapEff /proc/self/status)"; exit 7' '{"deadline_seconds":60,"kill_after_ms":20000}'
  job p02-acct labacct 'echo "uid=$(id -u) gid=$(id -g) groups=$(id -G)"; echo "rw-ok=$(touch /srv/lab-work/x 2>&1 && echo yes)"; echo "etc=$(touch /etc/lab-x 2>&1)"; echo "nnp=$(grep NoNewPrivs /proc/self/status)"; echo "caps=$(grep CapBnd /proc/self/status)"' '{"deadline_seconds":60,"kill_after_ms":20000}'
  res p02-root; res p02-acct
  local ok=PASS ev=""
  [ "$(jres p02-root 'd["final_status"]["exit_code"]')" = 7 ] || ok=FAIL
  jres p02-root 'd["output"]' | grep -q 'uid=0 ' || ok=FAIL
  local u; u=$(jres p02-acct 'd["output"]')
  echo "$u" | grep -q "uid=$LABUID gid=" || ok=FAIL
  echo "$u" | grep -q 'rw-ok=yes' || ok=FAIL
  echo "$u" | grep -qi 'read-only' || ok=FAIL
  ev="root: exit=$(jres p02-root 'd["final_status"]["exit_code"]') out=[$(jres p02-root 'd["output"]'|tr '\n' ' ')] acct: [$(echo "$u" | tr '\n' ' ')]"
  journal_of cronhub-task-launcher.service > "$OUT/launcher-journal-p02.txt"
  grep -q 'op=start' "$OUT/launcher-journal-p02.txt" || { ok=FAIL; ev="$ev; NO launcher journal lines"; }
  rec P02 "$ok" "$ev"
}

# ---------------------------------------------------------------- P03 list/status/kill/stop (ops from a stand-in "runner" unit)
start_l2() { # start_l2 <name> <runner-cgroup-unit> [launcher flags]
  local n=$1 cgu=$2; shift 2
  systemctl stop "$n.service" 2>/dev/null; systemctl reset-failed "$n.service" 2>/dev/null; rm -f "/run/${n:?}.sock"
  systemd-run --unit="$n" --collect -q $LP launcher --sock /run/$n.sock --sock-mode 0666 --runner-cgroup "/system.slice/$cgu.service" --config $C/runner.json --deny-dir $C "$@"
  wait_file /run/$n.sock 10
}
cl() { # cl <sock> <unit-name-for-cgroup> <raw> [client flags]  -> runs the client as root inside <unit>.service
  local sock=$1 u=$2 raw=$3; shift 3
  systemd-run --unit="$u" --collect --pipe --wait -q $LP client --sock "$sock" --raw "$raw" "$@" 2>&1
}
first_id() { python3 -I -c 'import json,sys;u=json.loads(sys.stdin.read())["units"];print(u[0][len("cronhub-task-"):-len(".service")] if u else "")'; }
p03() {
  cp /etc/webkit-runner/runner.json $C/runner.json
  start_l2 lab-l2 lab-op
  job p03-long labacct 'echo started; sleep 300' '{"deadline_seconds":300,"no_kill":true}'
  sleep 3
  local units id st1 st3 kl sp lst2 id2 t0 t1
  units=$(cl /run/lab-l2.sock lab-op '{"v":1,"op":"list"}')
  id=$(echo "$units" | first_id)
  st1=$(cl /run/lab-l2.sock lab-op "{\"v\":1,\"op\":\"status\",\"attempt_id\":\"$id\"}")
  kl=$(cl /run/lab-l2.sock lab-op "{\"v\":1,\"op\":\"kill\",\"attempt_id\":\"$id\"}")
  res p03-long 20
  sleep 1
  st3=$(cl /run/lab-l2.sock lab-op "{\"v\":1,\"op\":\"status\",\"attempt_id\":\"$id\"}")
  job p03-long2 labacct 'echo started; sleep 300' '{"deadline_seconds":300,"no_kill":true}'
  sleep 3
  id2=$(cl /run/lab-l2.sock lab-op '{"v":1,"op":"list"}' | first_id)
  t0=$(date +%s.%N)
  sp=$(cl /run/lab-l2.sock lab-op "{\"v\":1,\"op\":\"stop\",\"attempt_id\":\"$id2\"}")
  t1=$(date +%s.%N)
  res p03-long2 20
  lst2=$(cl /run/lab-l2.sock lab-op '{"v":1,"op":"list"}')
  echo "list=$units | status(running)=$st1 | kill=$kl | status(after kill)=$st3 | stop=$sp ($(python3 -I -c "print(round($t1-$t0,2))")s) | list after=$lst2" > "$OUT/p03.txt"
  local ok=PASS
  echo "$st1" | grep -q '"active":"active"' || ok=FAIL
  jres p03-long 'd["outcome"]' | grep -q unknown || ok=FAIL   # KillUnit SIGKILLs the helper too: no final status, the attempt is "unknown" (ADR step 7)
  echo "$sp" | grep -q '"ok":true' || ok=FAIL
  echo "$lst2" | grep -q 'cronhub-task' && ok=FAIL
  rec P03 "$ok" "$(head -c 1400 $OUT/p03.txt); after launcher kill the runner sees: final_status=$(jres p03-long 'd["final_status"]') outcome=$(jres p03-long 'd["outcome"]') (the helper is SIGKILLed with the unit); stop result: status=$(jres p03-long2 'd["final_status"]') outcome=$(jres p03-long2 'd["outcome"]')"
  systemctl stop lab-l2.service 2>/dev/null
}

# ---------------------------------------------------------------- P04 peer check matrix
p04() {
  cp /etc/webkit-runner/runner.json $C/runner.json
  local ok=PASS ev="" mode flag a b c j x
  for mode in pidfd nopidfd; do
    flag=""; [ $mode = nopidfd ] && flag="--no-pidfd"
    start_l2 lab-l2 lab-peer $flag
    a=$(cl /run/lab-l2.sock lab-peer '{"v":1,"op":"list"}')
    b=$(cl /run/lab-l2.sock lab-other '{"v":1,"op":"list"}')
    echo "$a" | grep -q '"ok":true' || ok=FAIL
    echo "$b" | grep -q 'peer_refused' || ok=FAIL
    ev="$ev [$mode] root-in-right-cgroup=$(echo $a|head -c70) | root-in-other-unit=$(echo $b|head -c60);"
    journal_of lab-l2.service > "$OUT/p04-l2-journal-$mode.txt"
    grep -q "via_pidfd=$([ $mode = pidfd ] && echo true || echo false)" "$OUT/p04-l2-journal-$mode.txt" || { ok=FAIL; ev="$ev (accepted peer did not use the expected path $mode)"; }
    start_l2 lab-l3 lab-peer-nr $flag
    c=$(systemd-run --unit=lab-peer-nr --collect --pipe --wait -q -p User=labuser $LP client --sock /run/lab-l3.sock --raw '{"v":1,"op":"list"}' 2>&1)
    echo "$c" | grep -q 'peer_refused' || ok=FAIL
    ev="$ev non-root(uid $LABUID)-in-matching-cgroup=$(echo $c|head -c60);"
    journal_of lab-l3.service | grep REFUSED | tail -1 >> "$OUT/p04-l3-refusals.txt"
    start_l2 lab-l4 lab-peer --lab-delay 2s $flag
    cl /run/lab-l4.sock lab-peer '{"v":1,"op":"list"}' --exit-early >/dev/null
    sleep 3.5
    j=$(journal_of lab-l4.service)
    echo "$j" | grep -q 'REFUSED peer' || ok=FAIL
    echo "$j" > "$OUT/p04-l4-journal-$mode.txt"
    ev="$ev peer-exits-before-check: [$(echo "$j" | grep REFUSED | tail -1 | head -c 150)];"
    systemctl stop lab-l2 lab-l3 lab-l4 2>/dev/null
  done
  x=$(systemd-run --unit=lab-foreign --collect --pipe --wait -q $LP exec-connect 2>&1)
  sleep 0.5
  journal_of webkit-runner.service | grep 'exec-sock REFUSED' | tail -1 > "$OUT/p04-exec-sock-refused.txt"
  [ -s "$OUT/p04-exec-sock-refused.txt" ] || ok=FAIL
  ev="$ev exec-socket, foreign root process: client='$x' runner log='$(head -c 180 $OUT/p04-exec-sock-refused.txt)';"
  ev="$ev NOT reproduced: PID reuse (cannot be forced deterministically)."
  rec P04 "$ok" "$ev"
}

# ---------------------------------------------------------------- P05 AccessDenied (runner and other root services) + mitigation
routes() { python3 -I -c 'import json,sys;d=json.load(open(sys.argv[1]));print("; ".join("%s=%s"%(k,v[:70]) for k,v in d["routes"].items()))' "$1"; }
p05() {
  local ok=PASS ev="" rb h f n
  rb=$(get $RUN/busprobe.json 'd["result"]')
  echo "$rb" | grep -qiE 'denied|access' || ok=FAIL
  ev="R1 runner unit as shipped (launcher installed): system-bus => $rb; all routes: $(routes $RUN/busprobe.json);"
  cp $RUN/busprobe.json "$OUT/p05-busprobe-r1-unit.json"
  systemctl start lab-hardened-root.service 2>/dev/null; sleep 1
  h=$(journal_of lab-hardened-root.service | grep -E 'ALLOWED|DENIED' | tail -1)
  echo "$h" | grep -qiE 'DENIED' || ok=FAIL
  ev="$ev other root service without CAP_SYS_ADMIN (CapabilityBoundingSet=CAP_NET_BIND_SERVICE CAP_CHOWN): $h;"
  systemctl start lab-fullcap-root.service 2>/dev/null; sleep 1
  f=$(journal_of lab-fullcap-root.service | grep -E 'ALLOWED|DENIED' | tail -1)
  ev="$ev ordinary root service with default caps: $f;"
  n=$(runuser -u labuser -- $LP bus-probe 2>&1)
  ev="$ev unprivileged user: $n;"
  # does the capability matter at all? uid 1000 holding CAP_SYS_ADMIN, and root without it
  n=$(setpriv --reuid 1000 --regid 1000 --clear-groups --inh-caps +sys_admin --ambient-caps +sys_admin $LP bus-probe 2>&1)
  ev="$ev uid 1000 WITH ambient CAP_SYS_ADMIN: $n;"
  ev="$ev polkit: $(command -v pkaction || echo not-installed)"
  rec P05 "$ok" "$ev"
}

# P05B: the mitigation the lab shows to be necessary: hide the bus sockets from the runner unit.
p05b() {
  local ok=PASS ev="" rb
  mkdir -p /etc/systemd/system/webkit-runner.service.d
  printf '[Service]\nInaccessiblePaths=/run/dbus /run/systemd/private\n' > /etc/systemd/system/webkit-runner.service.d/lab-hide-bus.conf
  systemctl daemon-reload; restart_runner; sleep 2
  cp $RUN/busprobe.json "$OUT/p05b-busprobe-hardened-unit.json"
  rb=$(routes $RUN/busprobe.json)
  echo "$rb" | grep -q 'ALLOWED' && ok=FAIL
  ev="runner unit + InaccessiblePaths=/run/dbus /run/systemd/private: $rb;"
  # the launcher flow must keep working for such a runner
  job p05b-flow labacct 'echo flow-ok' '{"kill_after_ms":20000}'
  res p05b-flow 30
  jres p05b-flow 'd["output"]' | grep -q flow-ok || { ok=FAIL; ev="$ev launcher flow BROKEN: $(jres p05b-flow 'd["outcome"]');"; }
  ev="$ev launcher flow with the hardened runner: $(jres p05b-flow 'd["output"]'|tr -d '\n');"
  rm -f /etc/systemd/system/webkit-runner.service.d/lab-hide-bus.conf; systemctl daemon-reload; restart_runner
  rec P05B "$ok" "$ev"
}

# ---------------------------------------------------------------- P06 interpreters after uid drop, exit/signal reporting
p06() {
  local ok=PASS ev="" n o kl bg
  job p06-sh labacct 'echo "sh uid=$(id -u) procowner=$(stat -L -c %U /proc/self)"' '{"interpreter":"/bin/sh","kill_after_ms":20000}'
  job p06-bash labacct 'echo "bash uid=$(id -u) procowner=$(stat -L -c %U /proc/self)"' '{"interpreter":"/bin/bash","kill_after_ms":20000}'
  job p06-py labacct 'import os; print("python uid=%d procowner=%s" % (os.getuid(), os.stat("/proc/self").st_uid))' '{"interpreter":"/usr/bin/python3","kill_after_ms":20000}'
  job p06-foreign labacct 'echo "foreign-uid-spec uid=$(id -u)"' '{"foreign_uid":0,"kill_after_ms":20000}'
  job p06-exit labacct 'exit 3' '{"kill_after_ms":20000}'
  job p06-sig labacct 'kill -9 $$' '{"kill_after_ms":20000}'
  job p06-kill labacct 'echo before; sleep 100; echo after' '{"kill_after_ms":3000,"deadline_seconds":60}'
  job p06-bg labacct 'sleep 200 & echo $! > /srv/lab-work/bgpid; echo bg-started; exit 0' '{"kill_after_ms":20000}'
  for n in sh bash py foreign exit sig kill bg; do res p06-$n 30 || { ok=FAIL; ev="$ev p06-$n no result;"; }; done
  for n in sh bash py; do
    o=$(jres p06-$n 'd["output"]'|head -1)
    echo "$o" | grep -q "uid=$LABUID " || ok=FAIL
    echo "$o" | grep -q "procowner=labuser\|procowner=$LABUID" || ok=FAIL
    ev="$ev $n:[$o] exit=$(jres p06-$n 'd["final_status"]["exit_code"]');"
  done
  jres p06-foreign 'd["output"]' | grep -q "uid=$LABUID" || ok=FAIL
  ev="$ev foreign-uid-in-spec: [$(jres p06-foreign 'd["output"]'|head -1)];"
  [ "$(jres p06-exit 'd["final_status"]["exit_code"]')" = 3 ] || ok=FAIL
  [ "$(jres p06-sig 'd["final_status"]["signal"]')" = "killed" ] || ok=FAIL
  kl=$(jres p06-kill 'd["final_status"]["signal"]+" outcome="+d["outcome"]+" out="+repr(d["output"])+" took_ms="+str(d["duration_ms"])' 2>&1)
  echo "$kl" | grep -q '^killed' || ok=FAIL
  ev="$ev exit3=$(jres p06-exit 'd["final_status"]["exit_code"]') sig9=$(jres p06-sig 'd["final_status"]["signal"]') kill-msg: $kl;"
  sleep 1
  bg=$(cat /srv/lab-work/bgpid 2>/dev/null)
  if [ -n "$bg" ] && kill -0 "$bg" 2>/dev/null; then ok=FAIL; ev="$ev background child survived unit end (pid $bg);"; else ev="$ev background child killed with the unit (KillMode=control-group);"; fi
  rec P06 "$ok" "$ev"
}

# ---------------------------------------------------------------- P07 MemoryMax / TasksMax enforcement
p07() {
  local ok=PASS ev="" u so fo n f d
  job p07-prop labacct 'sleep 30' '{"deadline_seconds":60,"no_kill":true}'
  sleep 3
  u=$(task_units | head -1)
  { systemctl show "$u" -p MemoryMax -p MemoryLimit -p TasksMax -p CollectMode -p RuntimeMaxUSec -p BindsTo -p After -p KillMode -p NoNewPrivileges -p ProtectControlGroups -p ProtectSystem -p ReadWritePaths -p Type -p CapabilityBoundingSet -p ProtectHome -p PrivateTmp
    echo "-- cgroupfs:"
    for d in /sys/fs/cgroup/system.slice/$u /sys/fs/cgroup/memory/system.slice/$u /sys/fs/cgroup/pids/system.slice/$u; do
      for f in memory.max pids.max memory.limit_in_bytes; do [ -r $d/$f ] && echo "$d/$f=$(cat $d/$f)"; done; done; } > "$OUT/p07-unit-props.txt" 2>&1
  ev="applied: $(grep -E '^(MemoryMax|MemoryLimit|TasksMax)=|=[0-9max]+$' $OUT/p07-unit-props.txt | tr '\n' ' ');"
  systemctl kill -s KILL "$u" 2>/dev/null; res p07-prop 20; sleep 1
  job p07-oom labacct 'b = b"x" * (400 << 20)
print("allocated", len(b))' '{"interpreter":"/usr/bin/python3","kill_after_ms":30000}'
  job p07-mem-ctl labacct 'b = b"x" * (40 << 20)
print("allocated", len(b))' '{"interpreter":"/usr/bin/python3","kill_after_ms":30000}'
  res p07-oom 40; res p07-mem-ctl 40
  journalctl -o cat --no-pager | grep -E "$(jres p07-oom 'd["unit"]'): .*(OOM|oom)" > "$OUT/p07-oom-journal.txt"
  # systemd >= 243 (OOMPolicy=stop default) stops the whole unit, helper included: outcome unknown + journal "oom-kill".
  # systemd < 243 (no OOMPolicy): only the script is killed, the helper survives and reports signal "killed".
  if jres p07-oom 'd["outcome"]' | grep -q unknown; then grep -q oom "$OUT/p07-oom-journal.txt" || ok=FAIL
  else [ "$(jres p07-oom 'd["final_status"]["signal"]')" = killed ] || ok=FAIL; fi
  jres p07-mem-ctl 'd["output"]' | grep -q 'allocated' || ok=FAIL
  ev="$ev 400MiB alloc under MemoryMax=128M (default OOMPolicy): runner sees outcome=$(jres p07-oom 'd["outcome"]') output=[$(jres p07-oom 'd["output"]')]; unit journal: $(tr '\n' '|' < $OUT/p07-oom-journal.txt | head -c 300); 40MiB control: $(jres p07-mem-ctl 'd["output"]'|tr -d '\n');"
  job p07-forks labacct 'import os, time
pids = []
fail = None
for i in range(300):
    try:
        p = os.fork()
    except OSError as e:
        fail = (i, str(e)); break
    if p == 0:
        time.sleep(30); os._exit(0)
    pids.append(p)
print("forked", len(pids), "first failure", fail)
for p in pids:
    os.kill(p, 9)' '{"interpreter":"/usr/bin/python3","kill_after_ms":40000}'
  res p07-forks 60
  fo=$(jres p07-forks 'd["output"]')
  n=$(echo "$fo" | sed -n 's/^forked \([0-9]*\).*/\1/p')
  { [ -n "$n" ] && [ "$n" -lt 40 ] && echo "$fo" | grep -q 'first failure (' ; } || ok=FAIL
  ev="$ev fork bomb under TasksMax=32: [$fo];"
  # recommendation test: OOMPolicy=continue keeps the helper alive so it can report "killed"
  launcher_args "--lab-oom-continue"
  job p07-oom2 labacct 'b = b"x" * (400 << 20)
print("allocated", len(b))' '{"interpreter":"/usr/bin/python3","kill_after_ms":30000}'
  res p07-oom2 40
  ev="$ev with OOMPolicy=continue: final_status=$(jres p07-oom2 'd["final_status"]') outcome=$(jres p07-oom2 'd["outcome"]') (informational; needs systemd >= 243);"
  launcher_args ""
  rec P07 "$ok" "$ev"
}

# ---------------------------------------------------------------- P08 RuntimeMaxSec with the other two mechanisms disabled
p08() {
  launcher_args "--lab-helper-extra=--no-eof-kill --lab-runtime-extra 5 --lab-min-deadline 5"
  restart_runner
  job p08 labacct 'echo started; sleep 300' '{"deadline_seconds":5,"no_kill":true}'
  local t0 took u props ok=PASS
  t0=$(date +%s)
  sleep 2
  u=$(task_units | head -1)
  props=$(systemctl show "$u" -p RuntimeMaxUSec 2>&1)
  res p08 60
  took=$(( $(date +%s) - t0 ))
  journalctl -o cat --no-pager 2>/dev/null | grep -iE "cronhub-task-.*runtime" | tail -3 > "$OUT/p08-journal.txt"
  [ "$took" -ge 8 ] && [ "$took" -le 20 ] || ok=FAIL
  systemctl is-active "$u" >/dev/null 2>&1 && ok=FAIL
  rec P08 "$ok" "kill message disabled (no_kill), EOF-kill disabled (--no-eof-kill): unit gone after ~${took}s (deadline 5 + 5 s lab margin); $props; outcome=$(jres p08 'd["outcome"]') status=$(jres p08 'd["final_status"]'); journal: $(head -c 300 $OUT/p08-journal.txt | tr '\n' '|')"
  launcher_args ""
}

# ---------------------------------------------------------------- P09 runner SIGKILL, BindsTo, auto-restart, sweep
observe() { # observe <task-unit> <seconds>
  local u=$1 n=$2 i=0
  while [ $i -lt $n ]; do
    echo "t+${i}s runner=$(systemctl is-active webkit-runner.service)/$(systemctl show -p SubState --value webkit-runner.service) task=$(systemctl is-active $u 2>&1)"
    sleep 1; i=$((i+1)); done
}
p09() {
  local ok=PASS ev="" ua ub uc ta during stopped_early sw
  launcher_args ""; restart_runner
  job p09a labacct 'echo started; sleep 300' '{"deadline_seconds":120,"no_kill":true}'
  sleep 3
  ua=$(task_units | head -1)
  systemctl kill -s KILL --kill-who=main webkit-runner.service
  observe "$ua" 14 > "$OUT/p09a-timeline.txt"
  ta=$(grep -m1 'task=inactive\|task=failed' "$OUT/p09a-timeline.txt")
  [ -n "$ta" ] || ok=FAIL
  ev="(a) all mechanisms on, runner SIGKILL: task ended at [$ta]; journal: $(journalctl -o cat --no-pager 2>/dev/null | grep -E 'task-exec: EOF' | tail -1 | head -c 120);"
  sleep 6
  launcher_args "--lab-helper-extra=--no-eof-kill"; restart_runner
  job p09b labacct 'echo started; sleep 300' '{"deadline_seconds":120,"no_kill":true}'
  sleep 3
  ub=$(task_units | head -1)
  rm -f /var/lib/webkit-runner/sweep.json
  systemctl kill -s KILL --kill-who=main webkit-runner.service
  observe "$ub" 8 > "$OUT/p09b-timeline.txt"
  during=$(grep -c 'runner=activating/auto-restart.*task=active' "$OUT/p09b-timeline.txt")
  stopped_early=$(grep -c 'runner=activating/auto-restart.*task=\(inactive\|failed\)' "$OUT/p09b-timeline.txt")
  ev="$ev (b) EOF-kill off, runner SIGKILL: during auto-restart the task was active in $during samples and inactive in $stopped_early, so BindsTo $([ "$stopped_early" -gt 0 ] && echo 'DID stop the task' || echo 'did NOT stop the task');"
  wait_file $RUN/sweep.json 30; sleep 2
  sw=$(get $RUN/sweep.json 'str(d["ok"])+" found="+str(d.get("found"))')
  systemctl is-active "$ub" >/dev/null 2>&1 && { ok=FAIL; ev="$ev task STILL ACTIVE after sweep;"; }
  ev="$ev sweep on runner restart: ok=$sw; task afterwards: $(systemctl is-active $ub 2>&1);"
  # (c) the case the ADR relies on the sweep for: neither BindsTo nor EOF-kill acts (lab flags), runner SIGKILLed
  launcher_args "--lab-helper-extra=--no-eof-kill --lab-no-bindsto"; restart_runner
  job p09c labacct 'echo started; sleep 300' '{"deadline_seconds":120,"no_kill":true}'
  sleep 3
  uc=$(task_units | head -1)
  rm -f /var/lib/webkit-runner/sweep.json
  systemctl kill -s KILL --kill-who=main webkit-runner.service
  observe "$uc" 8 > "$OUT/p09c-timeline.txt"
  during=$(grep -c 'runner=activating/auto-restart.*task=active' "$OUT/p09c-timeline.txt")
  job p09c-after labacct 'echo claimed-after-sweep' '{"kill_after_ms":20000}'
  wait_file $RUN/sweep.json 30; res p09c-after 30; sleep 1
  sw=$(get $RUN/sweep.json 'str(d["ok"])+" found="+str(d.get("found"))+" stopped_ok="+str([x["reply"]["ok"] for x in d["stopped"]])')
  systemctl is-active "$uc" >/dev/null 2>&1 && { ok=FAIL; ev="$ev (c) task STILL ACTIVE after sweep;"; }
  [ "$during" -ge 5 ] || { ok=FAIL; ev="$ev (c) lab flags did not keep the task alive;"; }
  grep -q "$uc" $RUN/sweep.json || ok=FAIL
  ev="$ev (c) neither BindsTo nor EOF-kill: task active in $during/8 samples during auto-restart; on restart sweep: $sw; task afterwards: $(systemctl is-active $uc 2>&1); next job ran only after the sweep: $(jres p09c-after 'd["output"]'|tr -d '\n');"
  launcher_args ""
  rec P09 "$ok" "$ev"
}

# ---------------------------------------------------------------- P10 ProtectControlGroups
p10() {
  local ok=PASS ev="" o1 o2 ctl scr
  scr='echo "id=$(id -u)"; mkdir /sys/fs/cgroup/lab-x 2>&1 && echo MKDIR-OK; mkdir /sys/fs/cgroup/systemd/lab-x 2>&1 && echo MKDIR-V1-OK; echo $$ > /sys/fs/cgroup/cgroup.procs 2>&1 && echo MOVE-OK; echo $$ > /sys/fs/cgroup/systemd/cgroup.procs 2>&1 && echo MOVE-V1-OK; grep -E " /sys/fs/cgroup" /proc/self/mountinfo | cut -d" " -f5,6 | head -3'
  job p10-root root "$scr" '{"kill_after_ms":20000}'
  job p10-acct labacct "$scr" '{"kill_after_ms":20000}'
  res p10-root; res p10-acct
  o1=$(jres p10-root 'd["output"]'); o2=$(jres p10-acct 'd["output"]')
  echo "$o1" | grep -q -- 'MKDIR-OK\|MOVE-OK\|MKDIR-V1-OK\|MOVE-V1-OK' && ok=FAIL
  echo "$o1" | grep -qi 'read-only' || ok=FAIL
  ev="root task unit: [$(echo $o1 | tr '\n' ' ')]; account task unit: [$(echo $o2 | tr '\n' ' ')];"
  ctl=$(systemd-run --pipe --wait --collect -q -p ProtectControlGroups=no sh -c 'mkdir /sys/fs/cgroup/lab-x 2>&1 && echo MKDIR-OK && rmdir /sys/fs/cgroup/lab-x; ls -d /sys/fs/cgroup/systemd 2>/dev/null && mkdir /sys/fs/cgroup/systemd/lab-x 2>&1 && echo MKDIR-V1-OK && rmdir /sys/fs/cgroup/systemd/lab-x' 2>&1)
  echo "$ctl" | grep -q 'MKDIR' || ok=FAIL
  ev="$ev control (same commands, ProtectControlGroups=no): [$(echo $ctl|tr '\n' ' ')]"
  rec P10 "$ok" "$ev"
}

# ---------------------------------------------------------------- P11 launcher refusals + config freshness
p11() {
  local ok=PASS ev="" r
  cp /etc/webkit-runner/runner.json $C/runner.json; rm -f $C/deny-root $C/deny-scripts
  start_l2 lab-l2 lab-op
  q() { cl /run/lab-l2.sock lab-op "$1" | head -c 200; }
  start() { echo "{\"v\":1,\"op\":\"start\",\"attempt_id\":\"$(newuuid)\",\"kind\":\"$2\",\"job_id\":\"$(newuuid)\",\"account\":\"$1\",\"deadline_seconds\":${3:-120}}"; }
  chk() { local rr; rr=$(q "$2"); if echo "$rr" | grep -q -- "$3"; then ev="$ev [$1 ok: $3]"; else ok=FAIL; ev="$ev [$1 WRONG: got $rr want $3]"; fi; }
  setcfg() { python3 -I -c '
import json,sys
c=json.load(open("/etc/webkit-runner/runner.json"))
exec(sys.argv[1])
json.dump(c,open("/etc/lab-cfg/runner.json","w"))' "$1"; chmod 0644 $C/runner.json; }
  chk acct-ok "$(start labacct script)" '"ok":true'
  cleanup_units
  setcfg 'del c["allow_root"]'
  chk root-without-allow_root "$(start root script)" root_not_allowed
  setcfg 'c["allow_root"]={"job_ids":[]}'
  chk root-after-adding-allow_root-no-launcher-restart "$(start root script)" '"ok":true'
  cleanup_units
  touch $C/deny-root
  chk deny-root "$(start root script)" deny_root
  rm -f $C/deny-root
  setcfg 'c["allow_root"]={"job_ids":["11111111-1111-4111-8111-111111111111"]}'
  chk job-not-in-allow_root "$(start root script)" job_not_in_allow_root
  setcfg 'c["allow_root"]={"job_ids":[]}'
  touch $C/deny-scripts
  chk deny-scripts "$(start labacct script)" deny_scripts
  chk deny-scripts-still-allows-catalog "$(start labacct catalog)" '"ok":true'
  cleanup_units
  rm -f $C/deny-scripts
  setcfg 'c["execution"]["managed_scripts"]=False'
  chk managed_scripts-false "$(start labacct script)" managed_scripts_disabled
  setcfg 'pass'
  chk unknown-account "$(start nosuch script)" unknown_account
  chk deadline-59 "$(start labacct script 59)" deadline_out_of_range
  chk deadline-361 "$(start labacct script 361)" deadline_out_of_range
  chk deadline-360-ok "$(start labacct script 360)" '"ok":true'
  cleanup_units
  chk malformed-json '{"v":1,"op":' malformed
  chk unknown-field '{"v":1,"op":"list","extra":1}' malformed
  chk trailing-object '{"v":1,"op":"list"}{"v":1,"op":"list"}' malformed
  chk version-2 '{"v":2,"op":"list"}' unsupported_version
  chk bad-op '{"v":1,"op":"reboot"}' unknown_op
  chk bad-attempt-id '{"v":1,"op":"stop","attempt_id":"../../x"}' bad_attempt_id
  python3 -I -c 'print("{\"v\":1,\"op\":\"list\",\"account\":\"" + "a"*5000 + "\"}")' > $OUT/oversized.json
  r=$(systemd-run --unit=lab-op --collect --pipe --wait -q $LP client --sock /run/lab-l2.sock --raw-file $OUT/oversized.json 2>&1 | head -c 200)
  echo "$r" | grep -q request_too_large && ev="$ev [oversized-5000B ok]" || { ok=FAIL; ev="$ev [oversized WRONG: $r]"; }
  chmod 0666 $C/runner.json
  chk config-perms-0666 "$(start labacct script)" 'trusted-file'
  chmod 0644 $C/runner.json
  cleanup_units
  rec P11 "$ok" "$ev"
  systemctl stop lab-l2.service 2>/dev/null
}

# ---------------------------------------------------------------- P12 launcher down / restart
p12() {
  local ok=PASS ev="" ua st
  launcher_args ""; restart_runner
  job p12-run labacct 'echo started; sleep 12; echo finished-after-launcher-restart' '{"deadline_seconds":60,"kill_after_ms":40000}'
  sleep 3
  ua=$(task_units | head -1)
  systemctl restart cronhub-task-launcher.service
  sleep 1
  systemctl is-active "$ua" >/dev/null || { ok=FAIL; ev="$ev launcher restart killed a task;"; }
  ev="$ev launcher restart during a run: task $ua still $(systemctl is-active $ua);"
  res p12-run 40
  jres p12-run 'd["output"]' | grep -q finished-after-launcher-restart || ok=FAIL
  ev="$ev its result: $(jres p12-run 'd["output"]'|tr '\n' ' ');"
  job p12-kill labacct 'echo started; sleep 300' '{"deadline_seconds":120,"kill_after_ms":6000}'
  sleep 3
  systemctl stop cronhub-task-launcher.socket cronhub-task-launcher.service
  res p12-kill 30
  [ "$(jres p12-kill 'd["final_status"]["signal"]')" = killed ] || ok=FAIL
  ev="$ev launcher stopped, kill via the exec socket: signal=$(jres p12-kill 'd["final_status"]["signal"]') outcome=$(jres p12-kill 'd["outcome"]');"
  rm -f /var/lib/webkit-runner/state.json
  systemctl restart webkit-runner.service; sleep 5
  st=$(get $RUN/state.json 'd["launcher"]')
  job p12-denied labacct 'echo should-not-run' '{"deadline_seconds":60}'
  sleep 5
  [ ! -e "$R/p12-denied.json" ] || ok=FAIL
  [ "$st" = False ] || ok=FAIL
  ev="$ev runner started with the launcher down: launcher=$st, job claimed=$([ -e $R/p12-denied.json ] && echo YES || echo no);"
  systemctl start cronhub-task-launcher.socket
  res p12-denied 30
  [ "$(jres p12-denied 'd["output"].strip()')" = "should-not-run" ] || ok=FAIL
  ev="$ev launcher socket back: sweep succeeds, queued job runs: $(jres p12-denied 'd["output"]'|tr -d '\n');"
  rec P12 "$ok" "$ev"
}

# ---------------------------------------------------------------- P13 SO_PEERPIDFD
p13() {
  local ok=PASS
  journalctl -o cat --no-pager 2>/dev/null | grep 'launcher peer ok' | tail -3 > "$OUT/p13-peer-ok.txt"
  grep -q 'via_pidfd=true' "$OUT/p13-peer-ok.txt" || ok=PARTIAL
  rec P13 "$ok" "kernel $(uname -r): $($LP env); real runner accepted by the launcher: $(tail -1 $OUT/p13-peer-ok.txt)"
}

setup
for p in e0 p01 p02 p03 p04 p05 p05b p06 p07 p08 p09 p10 p11 p12 p13; do
  id=$(echo $p | tr a-z A-Z)
  if want "$id"; then cleanup_units; echo "=== $id"; $p || rec "$id" ERROR "script error"; fi
done
chmod -R a+rX "$OUT"
echo "complete" > "$OUT/DONE"
