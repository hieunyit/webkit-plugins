#!/usr/bin/env bash
# LAB ONLY: R3/R4 proofs with the REAL webkit-runner binary (runner, launcher, task-exec, setup) in a systemd container.
#   proofs.sh /results [R03 R04 ...]
set -uo pipefail
RES=$1; shift; ONLY="$*"
LAB=/opt/lab-r3r4; BIN=/opt/lab-bin; CERTS=/opt/lab-certs
export CTL=/run/lab-center OUT=$RES/center
RUNNER=11111111-1111-4111-8111-111111111111 SCOPE=22222222-2222-4222-8222-222222222222 ENVN=lab
JOB=44444444-4444-4444-8444-444444444444 OTHERJOB=66666666-6666-4666-8666-666666666666
CTLPY="python3 $LAB/labctl.py"
mkdir -p "$OUT"; : > "$RES/proofs.jsonl"

want() { [ -z "$ONLY" ] || [[ " $ONLY " == *" $1 "* ]]; }
record() { # id pass(0/1) evidence
  python3 - "$1" "$2" "$3" >> "$RES/proofs.jsonl" <<'EOF'
import json, sys
print(json.dumps({"proof": sys.argv[1], "pass": sys.argv[2] == "0", "evidence": sys.argv[3]}))
EOF
  if [ "$2" = 0 ]; then echo "[PASS] $1: $3"; else echo "[FAIL] $1: $3"; fi
}
jget() { python3 -c "import json,sys; d=json.loads(sys.argv[1]); print(eval(sys.argv[2],{},{'d':d}))" "$1" "$2"; }
uuid() { $CTLPY uuid; }
script() { # version interp content -> "sha size"
  printf '%s' "$3" > /tmp/lab-script; $CTLPY script "$1" "$2" /tmp/lab-script
}
# claim_script run_as interp content [max_run] [args] [job] -> attempt id (on stdout)
claim_script() {
  local run_as=$1 interp=$2 content=$3 max=${4:-600} args=${5:-'{}'} job=${6:-$JOB}
  local v a sha size; v=$(uuid); a=$(uuid)
  read -r sha size < <(script "$v" "$interp" "$content")
  $CTLPY claim "$a" "$v" "$sha" "$size" "$interp" "$run_as" "$max" "$args" "$job"
  echo "$a"
}
unit_state() { systemctl show -p ActiveState --value "cronhub-task-$1.service" 2>/dev/null; }
task_units() { systemctl list-units --all --no-legend --plain 'cronhub-task-*' 2>/dev/null | grep -v cronhub-task-launcher | awk '{print $1" "$3" "$4}' | tr '\n' ';'; }
wait_active() { for _ in $(seq 1 60); do [ "$(unit_state "$1")" = active ] && return 0; sleep 0.5; done; return 1; }
write_config() { # extra-execution-json-fragment
  local uid gid; uid=$(id -u labuser); gid=$(id -g labuser)
  cat > /etc/webkit-runner/runner.json <<EOF
{
  "server": "https://127.0.0.1:8443", "runner_id": "$RUNNER", "scope_id": "$SCOPE", "environment": "$ENVN",
  "ca_file": "/etc/webkit-runner/ca.pem", "state_dir": "/var/lib/webkit-runner", "poll_seconds": 1, "log_limit_bytes": 4096,
  "local_schedule": true,
  "execution": {
    "max_run_seconds": 3600, "managed_scripts": true, "capture_script_output": true,
    "interpreters": {"bash": "$(readlink -f /bin/bash)", "sh": "$(readlink -f /bin/sh)", "python3": "$(readlink -f "$(command -v python3)")"},
    "accounts": [{"name": "labacct", "uid": $uid, "gid": $gid, "working_directory": "/srv/labacct", "read_write_paths": ["/srv/labshared"]}],
    "limits": {"non_root": {"memory_max": "64M", "tasks_max": 64}, "root": {"memory_max": "256M", "tasks_max": 256}},
    "allow_root": {"scope_ids": ["$SCOPE"], "environments": ["$ENVN"], "job_ids": ["$JOB"], "working_directory": "/root"}
    $1
  },
  "tasks": []
}
EOF
  chmod 0644 /etc/webkit-runner/runner.json
}

# ---------------------------------------------------------------- setup
install -m 0755 -o root -g root "$BIN/webkit-runner" /usr/local/bin/webkit-runner
install -m 0644 "$BIN/webkit-runner.service" /etc/systemd/system/webkit-runner.service
install -d -m 0755 /etc/webkit-runner; install -m 0644 "$CERTS/ca.pem" /etc/webkit-runner/ca.pem
install -d -m 0700 /var/lib/webkit-runner
install -d -m 0700 -o labuser -g labuser /srv/labacct; install -d -m 0777 /srv/labshared
python3 - "$CERTS" "$RUNNER" "$SCOPE" "$ENVN" > /var/lib/webkit-runner/credentials.json <<'EOF'
import base64, json, os, sys
from datetime import datetime, timedelta, timezone
d, runner, scope, env = sys.argv[1:]
print(json.dumps({"certificate_pem": open(d + "/client.pem").read(), "key_pem": open(d + "/client.key").read(),
  "token": "wkmt_" + base64.urlsafe_b64encode(os.urandom(32)).decode().rstrip("="),
  "expires_at": (datetime.now(timezone.utc) + timedelta(hours=23)).strftime("%Y-%m-%dT%H:%M:%SZ"), "generation": 1,
  "runner_id": runner, "scope_id": scope, "environment": env}))
EOF
chmod 0600 /var/lib/webkit-runner/credentials.json
systemd-run --unit lab-center -E CTL=$CTL -E OUT=$OUT python3 $LAB/fakecenter.py $CERTS/server.pem $CERTS/server.key $CERTS/ca.pem >/dev/null
# the probe unit: the product runner unit with the probe as ExecStart (same user, capabilities, mounts, seccomp)
sed -e 's#^ExecStart=.*#ExecStart=/usr/bin/python3 /opt/lab-r3r4/probe.py $PROBE_ARGS#' -e 's/^Type=exec/Type=oneshot/' \
    -e '/^Restart/d' -e '/^RuntimeDirectory/d' -e 's/^StateDirectory=.*/StateDirectory=lab-probe/' \
    "$BIN/webkit-runner.service" > /etc/systemd/system/lab-runner-probe.service
systemctl daemon-reload
probe() { # args...
  systemctl set-environment PROBE_ARGS="$*"; systemctl start lab-runner-probe.service
  journalctl -u lab-runner-probe.service -o cat --no-pager | grep '^PROBE ' | tail -1 | cut -c7-
  systemctl unset-environment PROBE_ARGS
}
{
  echo "systemd: $(systemctl --version | head -1)"; echo "kernel: $(uname -r)"; echo "cgroup: $(stat -fc %T /sys/fs/cgroup)"
  grep -h PRETTY_NAME /etc/os-release; echo "dbus: $(systemctl show -p Id --value dbus.service)"
  echo "interpreters: bash=$(readlink -f /bin/bash) sh=$(readlink -f /bin/sh) python3=$(readlink -f "$(command -v python3)")"
  /usr/local/bin/webkit-runner 2>&1 | head -1
} > "$RES/env.txt"

# ---------------------------------------------------------------- R01 setup (opt-in packaging)
if want R01; then
  write_config ""
  python3 - <<'EOF'
import json; p="/etc/webkit-runner/runner.json"; c=json.load(open(p))
c["execution"]={"max_run_seconds":3600}; json.dump(c,open(p,"w"))
EOF
  o1=$(webkit-runner setup --config /etc/webkit-runner/runner.json 2>&1); e1=$(systemctl is-enabled cronhub-task-launcher.socket 2>&1)
  write_config ""
  o2=$(webkit-runner setup --config /etc/webkit-runner/runner.json 2>&1)
  e2=$(systemctl is-enabled cronhub-task-launcher.socket 2>&1); a2=$(systemctl is-active cronhub-task-launcher.socket)
  cap=$(systemctl show -p CapabilityBoundingSet --value cronhub-task-launcher.service)
  mode=$(stat -c %a /run/cronhub-task-launcher.sock)
  [[ $o1 == *"not installed"* && $e1 != enabled && $e2 == enabled && $a2 == active && $cap == cap_wake_alarm && $mode == 600 ]]
  record R01 $? "not opted in: '$o1' ($e1); opted in: '$o2' socket=$e2/$a2 mode=$mode launcher CapabilityBoundingSet=$cap"
else write_config ""; webkit-runner setup --config /etc/webkit-runner/runner.json >/dev/null; fi

# ---------------------------------------------------------------- R02 runner start, sweep, advertisement
systemctl start webkit-runner.service
if want R02; then
  hb=$($CTLPY wait-heartbeat "'managed_script/1' in caps and p.get('launcher') is True and p.get('root') is True" 60); rc=$?
  st=$(systemctl is-active webkit-runner); es=$(stat -c '%a %U' /run/webkit-runner/exec.sock 2>&1); ds=$(stat -c %a /run/webkit-runner)
  [ $rc = 0 ] && [ "$st" = active ] && [ "$es" = "600 root" ] && [ "$ds" = 700 ]
  record R02 $? "runner=$st exec.sock=$es dir=$ds heartbeat=$hb"
else $CTLPY wait-heartbeat "'managed_script/1' in caps" 60 >/dev/null; fi

# ---------------------------------------------------------------- R03 account script end to end
if want R03; then
  a=$(claim_script labacct bash 'echo "uid=$(id -u) gid=$(id -g) groups=$(id -G) param=$CRONHUB_PARAM_GREETING n=$CRONHUB_PARAM_N job=$CRONHUB_JOB_ID home=$HOME"
grep -E "^(CapBnd|NoNewPrivs)" /proc/self/status
echo "$(id -u) $CRONHUB_PARAM_GREETING" > "$HOME/r03.out"; touch /srv/labshared/r03; touch /etc/r03-must-fail 2>/dev/null && echo ETC-WRITABLE
env | sort | grep -v -E "^(PWD|SHLVL|_)=" | tr "\n" " "; exit 0' 600 '{"greeting":"xin-chao","n":9007199254740993}')
  r=$($CTLPY wait-result "$a" 60); sleep 2
  f=$(cat /srv/labacct/r03.out 2>&1); u=$(task_units); jl=$(journalctl -o cat --no-pager | grep "op=start attempt=$a" | head -1)
  [ "$(jget "$r" "d['status']")" = succeeded ] && [ "$f" = "$(id -u labuser) xin-chao" ] && [[ $r == *"n=9007199254740993"* ]] && [[ $r != *ETC-WRITABLE* ]] && [ -e /srv/labshared/r03 ] && [ -z "$u" ] && [[ $jl == *outcome=ok* ]]
  record R03 $? "result=$r file='$f' units_after='$u' launcher_log='$jl'"
fi

# ---------------------------------------------------------------- R04 root script
if want R04; then
  a=$(claim_script root bash 'id -u; grep CapEff /proc/self/status; echo root > /root/r04.out; touch /etc/r04-root-writable && echo ETC-OK; mkdir /sys/fs/cgroup/r04 2>&1 | head -1')
  r=$($CTLPY wait-result "$a" 60); f=$(cat /root/r04.out 2>&1)
  a2=$(claim_script root bash 'id -u' 600 '{}' "$OTHERJOB"); r2=$($CTLPY wait-result "$a2" 60)
  [ "$(jget "$r" "d['status']")" = succeeded ] && [[ $r == *'"log": "0'* ]] && [ "$f" = root ] && [[ $r == *ETC-OK* ]] && [[ $r == *"Read-only file system"* ]] && [ "$(jget "$r2" "d['status']")" = policy_denied ]
  record R04 $? "root=$r ; job outside allow_root.job_ids=$r2"
fi

# ---------------------------------------------------------------- R05 digest verification
if want R05; then
  v=$(uuid); a=$(uuid); read -r sha size < <(script "$v" bash 'echo should-never-run > /srv/labshared/r05')
  bad=$(printf 'echo something-else-run > /srv/labshared/r05' | sha256sum | cut -d' ' -f1)
  $CTLPY claim "$a" "$v" "$bad" "$size" bash labacct 600 '{}'
  r=$($CTLPY wait-result "$a" 60); started=$(grep -c "$a" "$OUT/starts.jsonl"); unit=$(journalctl -o cat --no-pager | grep -c "op=start attempt=$a")
  # tampered cache: change the cached copy of a known script; it is detected, removed and fetched again
  a2=$(claim_script labacct bash 'echo cache-ok'); r2=$($CTLPY wait-result "$a2" 60)
  sha2=$(printf 'echo cache-ok' | sha256sum | cut -d' ' -f1); echo 'echo TAMPERED' > /var/lib/webkit-runner/scripts/$sha2
  v3=$(grep -l '"echo cache-ok"' $CTL/scripts/* | head -1 | xargs basename); a3=$(uuid)
  $CTLPY claim "$a3" "$v3" "$sha2" 13 bash labacct 600 '{}'; r3=$($CTLPY wait-result "$a3" 60)
  [ "$(jget "$r" "d['status']")" = policy_denied ] && [ "$started" = 0 ] && [ "$unit" = 0 ] && [ ! -e /srv/labshared/r05 ] && [[ $r3 == *cache-ok* ]] && [[ $r3 != *TAMPERED* ]]
  record R05 $? "mismatch=$r (start sent: $started, launcher starts: $unit); after tampering the cache: $r3"
fi

# ---------------------------------------------------------------- R06 kill message (cancel)
if want R06; then
  a=$(claim_script labacct bash 'echo started; sleep 300 & wait')
  $CTLPY wait-start "$a" 30; wait_active "$a"; sleep 3; t0=$(date +%s.%N); $CTLPY cancel "$a"
  r=$($CTLPY wait-result "$a" 60); t1=$(date +%s.%N); sleep 1
  left=$(pgrep -u labuser -f 'sleep 300' | wc -l); js=$(journalctl -o cat --no-pager | grep -c "op=stop attempt=$a")
  [ "$(jget "$r" "d['status']")" = cancelled ] && [ "$left" = 0 ] && [ -z "$(task_units)" ]
  record R06 $? "result=$r after $(python3 -c "print(round($t1-$t0,1))")s; sleeping children left=$left; launcher stop calls=$js"
fi

# ---------------------------------------------------------------- R07 timeout (run maximum)
if want R07; then
  a=$(claim_script labacct bash 'sleep 200' 60); t0=$(date +%s); r=$($CTLPY wait-result "$a" 120); t1=$(date +%s)
  [ "$(jget "$r" "d['status']")" = timed_out ] && [ $((t1-t0)) -ge 55 ] && [ $((t1-t0)) -le 80 ]
  record R07 $? "result=$r after $((t1-t0))s (max_run_seconds=60)"
fi

# ---------------------------------------------------------------- R08 OOM
if want R08; then
  a=$(claim_script labacct python3 'import sys
print("allocating", flush=True)
x = b"\x01" * (300 * 1024 * 1024)
print("survived")')
  r=$($CTLPY wait-result "$a" 90); sleep 1
  oom=$(systemctl show -p OOMPolicy --value "cronhub-task-$a.service" 2>/dev/null); jr=$(journalctl -o cat --no-pager -u "cronhub-task-$a.service" | grep -iE "oom|memory" | head -2 | tr '\n' ' ')
  [ "$(jget "$r" "d['status']")" = failed ] && [[ $r != *survived* ]] && [ -z "$(task_units)" ]
  record R08 $? "result=$r journal='$jr' units_after='$(task_units)'"
fi

# ---------------------------------------------------------------- R09 runner SIGKILL: EOF kill, unknown, startup sweep
if want R09; then
  a=$(claim_script labacct bash 'sleep 300 & wait'); $CTLPY wait-start "$a" 30; wait_active "$a"; sleep 2
  systemctl kill -s SIGKILL webkit-runner.service; sleep 2
  s1=$(unit_state "$a"); left=$(pgrep -u labuser -f 'sleep 300' | wc -l)
  r=$($CTLPY wait-result "$a" 90)
  # sweep alone: a leftover cronhub-task unit that nothing else stops (no BindsTo, no helper) is stopped at start
  systemctl stop webkit-runner.service; lu=$(uuid)
  systemd-run --unit "cronhub-task-$lu" sleep 1000 >/dev/null 2>&1; s2=$(unit_state "$lu")
  systemctl start webkit-runner.service; $CTLPY wait-heartbeat "'managed_script/1' in caps" 60 >/dev/null
  s3=$(unit_state "$lu"); sw=$(journalctl -u webkit-runner -o cat --no-pager | grep "startup sweep stopped cronhub-task-$lu" | head -1)
  [ "$s1" != active ] && [ "$left" = 0 ] && [ "$(jget "$r" "d['status']")" = unknown ] && [ "$s2" = active ] && [ "$s3" != active ] && [ -n "$sw" ]
  record R09 $? "after runner SIGKILL: task unit=$s1 sleeping children=$left result=$r; leftover unit $s2 -> $s3 '$sw'"
fi

# ---------------------------------------------------------------- R10 launcher unavailable: gating, kill without launcher
if want R10; then
  a=$(claim_script labacct bash 'sleep 300 & wait'); $CTLPY wait-start "$a" 30; wait_active "$a"
  systemctl stop cronhub-task-launcher.socket cronhub-task-launcher.service
  hb=$($CTLPY wait-heartbeat "'managed_script/1' not in caps and p.get('launcher') is False and p.get('root') is False" 60); h=$?
  alive=$(unit_state "$a"); $CTLPY cancel "$a"; rk=$($CTLPY wait-result "$a" 60)
  b=$(claim_script labacct bash 'echo should-not-run'); rb=$($CTLPY wait-result "$b" 60)
  systemctl start cronhub-task-launcher.socket
  hb2=$($CTLPY wait-heartbeat "'managed_script/1' in caps and p.get('launcher') is True" 60); h2=$?
  c=$(claim_script labacct bash 'echo back'); rc=$($CTLPY wait-result "$c" 60)
  [ $h = 0 ] && [ "$alive" = active ] && [ "$(jget "$rk" "d['status']")" = cancelled ] && [ "$(jget "$rb" "d['status']")" = policy_denied ] && [ "$(jget "$rb" "d.get('reason')")" = launcher_unavailable ] && [ $h2 = 0 ] && [ "$(jget "$rc" "d['status']")" = succeeded ]
  record R10 $? "launcher stopped: heartbeat=$hb; running task=$alive, cancel without launcher=$rk; new claim=$rb; launcher back: $rc"
fi

# ---------------------------------------------------------------- R11 kill switch files
if want R11; then
  a=$(claim_script labacct bash 'sleep 300 & wait'); $CTLPY wait-start "$a" 30; wait_active "$a"; sleep 1
  t0=$(date +%s.%N); touch /etc/webkit-runner/deny-scripts; r=$($CTLPY wait-result "$a" 30); t1=$(date +%s.%N)
  hb=$($CTLPY wait-heartbeat "'managed_script/1' not in caps and p.get('managed_scripts') is False" 30); h=$?
  b=$(claim_script labacct bash 'echo no'); rb=$($CTLPY wait-result "$b" 30)
  rm -f /etc/webkit-runner/deny-scripts; touch /etc/webkit-runner/deny-root; chmod 000 /etc/webkit-runner/deny-root
  c=$(claim_script root bash 'id -u'); rc=$($CTLPY wait-result "$c" 30)
  rm -f /etc/webkit-runner/deny-root; $CTLPY wait-heartbeat "'managed_script/1' in caps and p.get('root') is True" 30 >/dev/null; h2=$?
  [ "$(jget "$r" "d['status']")" = failed ] && [ "$(jget "$r" "d.get('reason')")" = kill_switch ] && [ $h = 0 ] && [ "$(jget "$rb" "d.get('reason')")" = kill_switch ] && [ "$(jget "$rc" "d['status']")" = policy_denied ] && [ "$(jget "$rc" "d.get('reason')")" = kill_switch ] && [ $h2 = 0 ]
  record R11 $? "deny-scripts on a running task: $r after $(python3 -c "print(round($t1-$t0,1))")s; heartbeat=$hb; new script=$rb; deny-root (mode 000) root claim=$rc"
fi

# ---------------------------------------------------------------- R12 bus denial for the runner sandbox (real units)
if want R12; then
  a=$(claim_script labacct bash 'sleep 300 & wait'); $CTLPY wait-start "$a" 30; wait_active "$a"; sleep 1
  lp=$(systemctl show -p MainPID --value cronhub-task-launcher.service); hp=$(systemctl show -p MainPID --value "cronhub-task-$a.service")
  p1=$(probe connect "$lp" "$hp")
  systemctl daemon-reexec; sleep 2; p2=$(probe connect "$lp" "$hp")
  systemctl restart dbus.service 2>/dev/null || systemctl restart dbus-broker.service; sleep 2; p3=$(probe connect "$lp" "$hp")
  rst=$(systemctl is-active webkit-runner)
  lcap=$(grep CapBnd /proc/$lp/status | awk '{print $2}'); hcap=$(grep CapBnd /proc/$hp/status | awk '{print $2}')
  $CTLPY cancel "$a"; $CTLPY wait-result "$a" 30 >/dev/null
  ! echo "$p1$p2$p3" | grep -q CONNECTED && [ -n "$p1" ] && [ -n "$p3" ] && [ "$rst" = active ] && [ "$lcap" = 0000000800000000 ] && [ "$hcap" = 00000008000000c0 ]
  record R12 $? "launcher CapBnd=$lcap helper CapBnd=$hcap runner after reexec+dbus restart=$rst | start: $p1 | after daemon-reexec: $p2 | after dbus restart: $p3"
fi

# ---------------------------------------------------------------- R13 exec-to-prctl race probe (launcher and helpers while starting)
if want R13; then
  systemctl set-environment PROBE_ARGS="race 12 cronhub-task-launcher.service cronhub-task-"
  systemctl start --no-block lab-runner-probe.service; sleep 0.5
  for i in 1 2 3 4; do systemctl restart cronhub-task-launcher.service; claim_script labacct bash 'sleep 0.5' >/dev/null; sleep 1.5; done
  while [ "$(systemctl is-active lab-runner-probe.service)" = activating ]; do sleep 0.5; done
  systemctl unset-environment PROBE_ARGS
  $CTLPY wait-heartbeat "p.get('launcher') is True" 60 >/dev/null
  p=$(journalctl -u lab-runner-probe.service -o cat --no-pager | grep '^PROBE ' | tail -1 | cut -c7-)
  [ "$(jget "$p" "len(d['allowed'])")" = 0 ] && [ "$(jget "$p" "d['attempts'] > 0 and len(d['pids_seen']) >= 3")" = True ]
  record R13 $? "$p"
fi

# ---------------------------------------------------------------- R14 helper SIGKILLed: status from the failed unit, reset
if want R14; then
  a=$(claim_script labacct bash 'sleep 300 & wait'); $CTLPY wait-start "$a" 30; wait_active "$a"; sleep 1
  hp=$(systemctl show -p MainPID --value "cronhub-task-$a.service"); [ "${hp:-0}" -gt 1 ] && kill -9 "$hp"
  r=$($CTLPY wait-result "$a" 60); sleep 1; left=$(pgrep -u labuser -f 'sleep 300' | wc -l)
  jl=$(journalctl -o cat --no-pager | grep -E "op=(status|stop) attempt=$a" | tr '\n' ' ')
  [ "$(jget "$r" "d['status']")" = failed ] && [ -z "$(task_units)" ] && [ "$left" = 0 ]
  record R14 $? "result=$r units_after='$(task_units)' children=$left launcher='$jl'"
fi

# ---------------------------------------------------------------- R15 Local script: grant, verified cache, tick; launcher down -> policy_denied
if want R15; then
  lj=77777777-7777-4777-8777-777777777777; v=$(uuid)
  read -r sha size < <(script "$v" sh 'echo local-run $CRONHUB_JOB_ID $CRONHUB_SCHEDULED_FOR $(id -u)')
  $CTLPY grant "$lj" "$v" "$sha" "$size" sh labacct offer 600 '{}'
  for i in $(seq 1 90); do grep -q "$lj" "$OUT/syncs.jsonl" 2>/dev/null && python3 -c "
import json,sys
s=[json.loads(l) for l in open('$OUT/syncs.jsonl')]
sys.exit(0 if any(h.get('job_id')=='$lj' for x in s for h in (x.get('holdings') or [])) else 1)" && break; sleep 1; done
  cached=$(ls /var/lib/webkit-runner/scripts/ | grep -c "$sha")
  $CTLPY grant "$lj" "$v" "$sha" "$size" sh labacct run 600 '{}'
  r=$($CTLPY wait-report "$lj" succeeded 200)
  systemctl stop cronhub-task-launcher.socket cronhub-task-launcher.service
  r2=$($CTLPY wait-report "$lj" policy_denied 150)
  systemctl start cronhub-task-launcher.socket
  $CTLPY wait-heartbeat "p.get('launcher') is True" 60 >/dev/null
  [ "$cached" = 1 ] && [[ $r == *"local-run $lj"* ]] && [ "$(jget "$r2" "d.get('reason')")" = launcher_unavailable ]
  record R15 $? "cached before holding=$cached; tick=$r; launcher down=$r2"
fi

# ---------------------------------------------------------------- R16 /tmp account path refused (runner and launcher)
if want R16; then
  cp /etc/webkit-runner/runner.json /tmp/good.json
  python3 - <<'EOF'
import json; p="/etc/webkit-runner/runner.json"; c=json.load(open(p))
c["execution"]["accounts"][0]["read_write_paths"]=["/var/tmp/x"]; json.dump(c,open(p,"w"))
EOF
  o=$(webkit-runner drain --wait --timeout 0 --config /etc/webkit-runner/runner.json 2>&1)
  a=$(claim_script labacct bash 'echo no'); r=$($CTLPY wait-result "$a" 60)
  jl=$(journalctl -o cat --no-pager | grep "op=start attempt=$a" | head -1)
  cp /tmp/good.json /etc/webkit-runner/runner.json; chmod 0644 /etc/webkit-runner/runner.json
  [[ $o == *"/var/tmp/x"* ]] && [ "$(jget "$r" "d['status']")" = failed ] && [[ $jl == *outcome=config_invalid* ]]
  record R16 $? "config load: '$o'; the running runner asks, the launcher re-reads per request: $jl -> $r"
fi

# ---------------------------------------------------------------- R17 foreign root peers
if want R17; then
  f1=$(systemd-run --wait --pipe -q python3 -c '
import socket; s=socket.socket(socket.AF_UNIX); s.connect("/run/cronhub-task-launcher.sock"); s.sendall(b"{\"v\":1,\"op\":\"list\"}"); s.shutdown(socket.SHUT_WR); print(s.recv(4096).decode().strip())' 2>&1)
  f2=$(systemd-run --wait --pipe -q python3 -c '
import socket; s=socket.socket(socket.AF_UNIX, socket.SOCK_SEQPACKET); s.connect("/run/webkit-runner/exec.sock"); s.settimeout(5); print("read", repr(s.recv(4096)))' 2>&1)
  jr=$(journalctl -u webkit-runner -o cat --no-pager | grep "exec socket: refused" | tail -1)
  [[ $f1 == *peer_refused* ]] && [[ $f2 == *"read b''"* ]] && [ -n "$jr" ]
  record R17 $? "launcher from another root unit: $f1 | exec.sock from another root unit: $f2 | runner: $jr"
fi

# ---------------------------------------------------------------- R19 root catalog task without managed scripts, deny-scripts on
if want R19; then
  install -d -m 0755 /usr/local/libexec/lab; printf '#!/bin/sh\nid -u; echo root-catalog\n' > /usr/local/libexec/lab/root-task; chmod 0755 /usr/local/libexec/lab/root-task
  cp /etc/webkit-runner/runner.json /tmp/good19.json
  python3 - <<'EOF'
import json; p="/etc/webkit-runner/runner.json"; c=json.load(open(p))
c["execution"]["managed_scripts"]=False
c["tasks"]=[{"id":"root.task","version":"1","policy_id":"lab-policy","policy_version":"1","executable":"/usr/local/libexec/lab/root-task",
  "working_directory":"/root","uid":0,"gid":0,"timeout_seconds":60,"capture_output":True}]
json.dump(c,open(p,"w"))
EOF
  touch /etc/webkit-runner/deny-scripts; systemctl restart webkit-runner
  hb=$($CTLPY wait-heartbeat "'task_launcher/1' in caps and 'managed_script/1' not in caps and p.get('root') is True" 60); h=$?
  a=$(uuid); $CTLPY claim-catalog "$a" root.task 1; r=$($CTLPY wait-result "$a" 60)
  touch /etc/webkit-runner/deny-root; sleep 3; b=$(uuid); $CTLPY claim-catalog "$b" root.task 1; rb=$($CTLPY wait-result "$b" 60)
  rm -f /etc/webkit-runner/deny-root /etc/webkit-runner/deny-scripts
  cp /tmp/good19.json /etc/webkit-runner/runner.json; chmod 0644 /etc/webkit-runner/runner.json; systemctl restart webkit-runner
  $CTLPY wait-heartbeat "'managed_script/1' in caps" 60 >/dev/null
  [ $h = 0 ] && [ "$(jget "$r" "d['status']")" = succeeded ] && [[ $r == *'"log": "0\nroot-catalog'* ]] && [ "$(jget "$rb" "d['status']")" = policy_denied ]
  record R19 $? "root catalog entry, managed_scripts false, deny-scripts on: heartbeat=$hb -> $r ; with deny-root: $rb"
fi

# ---------------------------------------------------------------- R18 setup removes the launcher when not opted in
if want R18; then
  systemctl stop webkit-runner.service
  python3 - <<'EOF'
import json; p="/etc/webkit-runner/runner.json"; c=json.load(open(p))
c["execution"]={"max_run_seconds":3600}; json.dump(c,open(p,"w"))
EOF
  o=$(webkit-runner setup --config /etc/webkit-runner/runner.json 2>&1)
  ls /etc/systemd/system/cronhub-task-launcher.* >/dev/null 2>&1; gone=$?
  [ $gone != 0 ] && [[ $o == *"disabled and removed"* ]] && [ "$(systemctl is-active cronhub-task-launcher.socket)" != active ]
  record R18 $? "$o; unit files present=$([ $gone = 0 ] && echo yes || echo no)"
fi
echo "=== done"
