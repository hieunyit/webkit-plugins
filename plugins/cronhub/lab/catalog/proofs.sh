#!/usr/bin/env bash
# LAB ONLY: catalog_exec=launcher functional and latency lab (docs/lab/catalog-launcher-lab-2026-12-25.md), run inside a
# systemd container with the REAL webkit-runner (runner, launcher, task-exec). Reuses lab/r3r4 (fakecenter, labctl).
#   proofs.sh /results [P1 P2 ...]     groups: SETUP PARITY ADV LAT
set -uo pipefail
RES=$1; shift; ONLY="$*"
LAB=/opt/lab-r3r4; CAT=/opt/lab-catalog; BIN=/opt/lab-bin; CERTS=/opt/lab-certs
export CTL=/run/lab-center OUT=$RES/center
RUNNER=11111111-1111-4111-8111-111111111111 SCOPE=22222222-2222-4222-8222-222222222222 ENVN=lab
JOB=44444444-4444-4444-8444-444444444444 LOCALJOB=77777777-7777-4777-8777-777777777777
CTLPY="python3 $LAB/labctl.py"
NTASKS=11
mkdir -p "$OUT" "$RES/parity/launcher" "$RES/parity/in_process"; : > "$RES/proofs.jsonl"

LATN=50; for t in $ONLY; do case $t in LATN=*) LATN=${t#LATN=};; esac; done
want() { [ -z "$ONLY" ] || [[ " $ONLY " == *" $1 "* ]]; }
record() { # id pass(0/1) evidence
  python3 - "$1" "$2" "$3" >> "$RES/proofs.jsonl" <<'PY'
import json, sys
print(json.dumps({"proof": sys.argv[1], "pass": sys.argv[2] == "0", "evidence": sys.argv[3]}))
PY
  if [ "$2" = 0 ]; then echo "[PASS] $1: ${3:0:300}"; else echo "[FAIL] $1: ${3:0:600}"; fi
}
jget() { python3 -c "import json,sys; d=json.loads(sys.argv[1]); print(eval(sys.argv[2],{'d':d}))" "$1" "$2"; }
uuid() { $CTLPY uuid; }
now() { date +%s.%N; }
task_units() { systemctl list-units --all --no-legend --plain 'cronhub-task-*' 2>/dev/null | grep -v cronhub-task-launcher | awk '{print $1" "$3" "$4}' | tr '\n' ';'; }
run_task() { # task_id [timeout] -> result json on stdout; attempt id in /tmp/last-attempt
  local a; a=$(uuid); echo "$a" > /tmp/last-attempt; $CTLPY claim-catalog "$a" "$1" 1; $CTLPY wait-result "$a" "${2:-60}"
}
save() { # mode name json
  python3 - "$RES/parity/$1/$2.json" "$3" <<'PY'
import json, sys
d = json.loads(sys.argv[2]) if sys.argv[2].startswith("{") else {"raw": sys.argv[2]}
keep = dict((k, d.get(k)) for k in ("status", "exit_code", "log", "log_truncated", "reason") if k in d)
json.dump(keep, open(sys.argv[1], "w"), indent=1, sort_keys=True)
PY
}

write_config() { # mode(in_process|launcher)
  python3 - "$1" "$(id -u labuser)" "$(id -g labuser)" "$RUNNER" "$SCOPE" "$ENVN" "$JOB" <<'PY'
import json, sys
mode, uid, gid, runner, scope, env, job = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), *sys.argv[4:8]
X = "/usr/local/libexec/lab/parity"
def entry(i, arg, root=False, timeout=600):
    t = {"id": i, "version": "1", "policy_id": "lab-policy", "policy_version": "1", "executable": X, "args": [arg],
         "working_directory": "/root" if root else "/srv/labacct", "uid": 0 if root else uid, "gid": 0 if root else gid,
         "timeout_seconds": timeout, "capture_output": True}
    if not root:
        t["read_write_paths"] = ["/srv/labrw"]
    return t
tasks = [entry("c.lat", "stamp", timeout=60), entry("c.ok", "ok", timeout=60), entry("c.fail", "fail", timeout=60),
         entry("c.sig", "sig", timeout=60), entry("c.sleep", "sleep"), entry("c.timeout", "sleep", timeout=5),
         entry("c.big", "big", timeout=60), entry("c.write", "write", timeout=60), entry("c.bus", "bus", timeout=60),
         entry("c.root", "root", root=True, timeout=60), entry("c.rootbus", "bus", root=True, timeout=60)]
ex = {"max_run_seconds": 3600, "allow_root": {"scope_ids": [scope], "environments": [env], "job_ids": [job], "working_directory": "/root"}}
if mode == "launcher":
    ex["catalog_exec"] = "launcher"
cfg = {"server": "https://127.0.0.1:8443", "runner_id": runner, "scope_id": scope, "environment": env,
       "ca_file": "/etc/webkit-runner/ca.pem", "state_dir": "/var/lib/webkit-runner", "poll_seconds": 1, "log_limit_bytes": 4096,
       "local_schedule": True, "execution": ex, "tasks": tasks}
json.dump(cfg, open("/etc/webkit-runner/runner.json", "w"), indent=1)
PY
  chmod 0644 /etc/webkit-runner/runner.json
}
ready() { # mode since -> heartbeat json (waits for a heartbeat newer than since)
  if [ "$1" = launcher ]; then
    $CTLPY wait-heartbeat "h['ts']>$2 and 'catalog_launcher/1' in caps and 'task_launcher/1' in caps and len(h.get('tasks') or [])>=$NTASKS" 120
  else
    $CTLPY wait-heartbeat "h['ts']>$2 and 'catalog_launcher/1' not in caps and len(h.get('tasks') or [])>=$NTASKS" 120
  fi
}
AMBDROP=/etc/systemd/system/webkit-runner.service.d/20-lab-ambient.conf
set_mode() { # mode
  local since rc m=$1; since=$(now)
  if [ "$m" = launcher ]; then rm -f $AMBDROP; elif [ -e /tmp/lab-amb-needed ]; then printf '[Service]\nAmbientCapabilities=CAP_SETUID CAP_SETGID CAP_KILL\n' > $AMBDROP; fi
  systemctl daemon-reload; write_config "$m"; systemctl restart webkit-runner.service; ready "$m" "$since" > /tmp/ready.json; rc=$?
  if [ "$m" = in_process ] && [ ! -e /tmp/lab-amb-checked ]; then
    # Lab environment check. In the Ubuntu 24.04 container (systemd 255) the shipped unit's in-process setuid() fails with
    # EPERM; the cause is UNEXPLAINED (see the report's baseline note; not shown to be harmless to the product). When the
    # in-process drop cannot work, the in_process baseline runs with AmbientCapabilities=CAP_SETUID CAP_SETGID CAP_KILL in
    # a lab drop-in, and the runner's CapPrm and the error line are recorded in env.txt.
    touch /tmp/lab-amb-checked; local r; r=$(run_task c.lat 30)
    if [ "$(jget "$r" "d['status']")" != succeeded ]; then
      touch /tmp/lab-amb-needed
      { echo "in_process fallback evidence: runner MainPID=$(systemctl show -p MainPID --value webkit-runner.service)"
        grep -E '^(CapPrm|CapEff|CapBnd|NoNewPrivs)' /proc/$(systemctl show -p MainPID --value webkit-runner.service)/status
        echo "runner log: $(journalctl -u webkit-runner.service -o cat --no-pager -n 50 | grep -i -E 'setuid|operation not permitted|fail' | tail -1)"; } >> "$RES/env.txt" 2>&1
      echo "in_process baseline: shipped unit cannot setuid in this container; AmbientCapabilities drop-in used (first try: $(jget "$r" "d['status']"))" | tee -a "$RES/env.txt"
      since=$(now); printf '[Service]\nAmbientCapabilities=CAP_SETUID CAP_SETGID CAP_KILL\n' > $AMBDROP; systemctl daemon-reload; systemctl restart webkit-runner.service; ready "$m" "$since" > /tmp/ready.json; rc=$?
    else
      echo "in_process baseline: shipped unit as is (setuid works in this container)" | tee -a "$RES/env.txt"
    fi
  fi
  echo "set_mode $m rc=$rc"; return $rc
}

# ---------------------------------------------------------------- setup
install -m 0755 -o root -g root "$BIN/webkit-runner" /usr/local/bin/webkit-runner
install -m 0644 "$BIN/webkit-runner.service" /etc/systemd/system/webkit-runner.service
install -d -m 0755 /etc/webkit-runner; install -m 0644 "$CERTS/ca.pem" /etc/webkit-runner/ca.pem
install -d -m 0700 /var/lib/webkit-runner
install -d -m 0700 -o labuser -g labuser /srv/labacct; install -d -m 0777 /srv/labrw /srv/labother
install -d -m 0755 /usr/local/libexec/lab; install -m 0755 $CAT/fixtures/parity /usr/local/libexec/lab/parity
python3 - "$CERTS" "$RUNNER" "$SCOPE" "$ENVN" > /var/lib/webkit-runner/credentials.json <<'PY'
import base64, json, os, sys
from datetime import datetime, timedelta, timezone
d, runner, scope, env = sys.argv[1:]
print(json.dumps({"certificate_pem": open(d + "/client.pem").read(), "key_pem": open(d + "/client.key").read(),
  "token": "wkmt_" + base64.urlsafe_b64encode(os.urandom(32)).decode().rstrip("="),
  "expires_at": (datetime.now(timezone.utc) + timedelta(hours=23)).strftime("%Y-%m-%dT%H:%M:%SZ"), "generation": 1,
  "runner_id": runner, "scope_id": scope, "environment": env}))
PY
chmod 0600 /var/lib/webkit-runner/credentials.json
# in_process catalog entries write where the runner unit's ReadWritePaths= override allows (the launcher model needs none)
mkdir -p /etc/systemd/system/webkit-runner.service.d
printf '[Service]\nReadWritePaths=/srv/labrw\n' > /etc/systemd/system/webkit-runner.service.d/10-lab-rw.conf
systemd-run --unit lab-center -E CTL=$CTL -E OUT=$OUT python3 $LAB/fakecenter.py $CERTS/server.pem $CERTS/server.key $CERTS/ca.pem >/dev/null
{
  echo "systemd: $(systemctl --version | head -1)"; echo "kernel: $(uname -r)"; echo "cgroup: $(stat -fc %T /sys/fs/cgroup)"
  grep -h PRETTY_NAME /etc/os-release; echo "dbus: $(systemctl show -p Id --value dbus.service)"; echo "nproc: $(nproc) loadavg(start): $(cut -d' ' -f1-3 /proc/loadavg)"
  /usr/local/bin/webkit-runner 2>&1 | head -1
} > "$RES/env.txt"

write_config launcher
o=$(webkit-runner setup --config /etc/webkit-runner/runner.json 2>&1)
systemctl daemon-reload
since=$(now); systemctl start webkit-runner.service
hb=$(ready launcher "$since"); rc=$?
st=$(systemctl is-active webkit-runner); la=$(systemctl is-active cronhub-task-launcher.socket)
if want SETUP; then
  [ $rc = 0 ] && [ "$st" = active ] && [ "$la" = active ]
  record C00 $? "setup: $o | runner=$st launcher.socket=$la heartbeat=$hb"
fi

# ---------------------------------------------------------------- parity scenarios, one mode at a time
scenarios() { # mode
  local m=$1 a r t0 t1 pre
  r=$(run_task c.ok);       save "$m" ok "$r"
  r=$(run_task c.fail);     save "$m" fail "$r"
  r=$(run_task c.sig);      save "$m" sig "$r"
  t0=$(now); r=$(run_task c.timeout 90); t1=$(now); save "$m" timeout "$r"; echo "$(python3 -c "print(round($t1-$t0,1))")" > "$RES/parity/$m/timeout.seconds"
  sleep 1; pgrep -f 'sleep 4321' >/dev/null && echo leftover > "$RES/parity/$m/timeout.leftover" || echo none > "$RES/parity/$m/timeout.leftover"
  pgrep -f 'sleep 4322' >/dev/null && echo escaped-survivor >> "$RES/parity/$m/timeout.leftover"; pkill -f 'sleep 432[12]' || true
  r=$(run_task c.big);      save "$m" big "$r"
  r=$(run_task c.write);    save "$m" write "$r"
  { echo "labrw: $(ls /srv/labrw 2>&1 | tr '\n' ' ')"; echo "labother: $(ls /srv/labother 2>&1 | tr '\n' ' ')"; } > "$RES/parity/$m/write.host-view"; rm -f /srv/labrw/lab-write-probe /srv/labother/lab-write-probe
  r=$(run_task c.bus);      save "$m" bus "$r"
  r=$(run_task c.root);     save "$m" root "$r"; [ -e /etc/lab-root-ok ] && echo yes > "$RES/parity/$m/root.etc-file" || echo no > "$RES/parity/$m/root.etc-file"; rm -f /etc/lab-root-ok
  r=$(run_task c.rootbus);  save "$m" rootbus "$r"
  touch /etc/webkit-runner/deny-root; sleep 3; r=$(run_task c.root 60); save "$m" root-denied "$r"; rm -f /etc/webkit-runner/deny-root
  # cancel: start a long run, cancel it, time the kill, look for survivors
  a=$(uuid); echo "$a" > /tmp/last-attempt; $CTLPY claim-catalog "$a" c.sleep 1; $CTLPY wait-start "$a" 30; sleep 3
  if [ "$m" = launcher ]; then
    systemctl show "cronhub-task-$a.service" -p ActiveState -p MainPID -p User -p ProtectSystem -p ReadWritePaths -p CapabilityBoundingSet -p NoNewPrivileges -p ExecStart > "$RES/l8-task-unit.txt" 2>&1
    pid=$(systemctl show -p MainPID --value "cronhub-task-$a.service"); { echo "--- /proc/$pid/status (task process while running)"; grep -E '^(Uid|Gid|CapEff|CapBnd|NoNewPrivs)' /proc/$pid/status; echo "--- runner.json mode: $(stat -c '%a %U' /etc/webkit-runner/runner.json)"; } >> "$RES/l8-task-unit.txt" 2>&1
  fi
  pre=$(pgrep -f 'sleep 4321' | wc -l); $CTLPY cancel "$a"; t0=$(now); r=$($CTLPY wait-result "$a" 90); t1=$(now); save "$m" cancel "$r"
  echo "$(python3 -c "print(round($t1-$t0,1))")" > "$RES/parity/$m/cancel.seconds"; sleep 1
  { pgrep -f 'sleep 4321' >/dev/null && echo "task-leftover" || echo "task-gone"; pgrep -f 'sleep 4322' >/dev/null && echo "escaped-survivor" || echo "escaped-gone"; echo "units: $(task_units)"; } > "$RES/parity/$m/cancel.after"
  echo "running-before-cancel=$pre" >> "$RES/parity/$m/cancel.after"; pkill -f 'sleep 432[12]' || true
}
if want PARITY || want LAT || want ADV; then :; fi

if want PARITY; then
  echo "--- launcher mode scenarios"; scenarios launcher
  # L8: the helper read runner.json inside a real non-root unit with the file at mode 0600 (root-owned): the entry still runs
  chmod 0600 /etc/webkit-runner/runner.json; echo "runner.json during the run: $(stat -c '%a %U:%G' /etc/webkit-runner/runner.json)" > "$RES/l8-runnerjson-mode.txt"; r=$(run_task c.ok); chmod 0644 /etc/webkit-runner/runner.json; save launcher ok-runnerjson-0600 "$r"
  # T21: launcher/1 catalog start from the runner's own identity is refused on a catalog_exec=launcher machine
  systemctl stop webkit-runner.service
  python3 - > /etc/lab-lcall.json <<PY
import json, uuid
print(json.dumps([
  {"v": 1, "op": "start", "attempt_id": str(uuid.uuid4()), "kind": "catalog", "account": "root", "job_id": "$JOB", "deadline_seconds": 60},
  {"v": 2, "op": "features"},
  {"v": 2, "op": "start", "attempt_id": str(uuid.uuid4()), "kind": "catalog", "task": {"task_id": "no.such", "task_version": "1", "policy_id": "lab-policy", "policy_version": "1"}},
]))
PY
  mkdir -p /etc/systemd/system/webkit-runner.service.d
  printf '[Service]\nType=oneshot\nRestart=no\nExecStart=\nExecStart=/usr/bin/python3 %s/fixtures/lcall.py /etc/lab-lcall.json\n' "$CAT" > /etc/systemd/system/webkit-runner.service.d/99-lcall.conf
  systemctl daemon-reload; since_j=$(date '+%Y-%m-%d %H:%M:%S'); systemctl start webkit-runner.service
  journalctl -u webkit-runner.service -o cat --no-pager --since "$since_j" | grep '^LCALL' > "$RES/t21-lcall.txt"
  rm -f /etc/systemd/system/webkit-runner.service.d/99-lcall.conf; systemctl daemon-reload
  journalctl -u cronhub-task-launcher.service -o cat --no-pager --since "$since_j" | grep -E 'launcher: v=' | grep -v -E 'op=(list|features) ' | tail -5 >> "$RES/t21-lcall.txt"
  since=$(now); systemctl start webkit-runner.service; ready launcher "$since" > /tmp/ready.json
  echo "--- in_process mode scenarios"; set_mode in_process; scenarios in_process
  set_mode launcher
fi

if want PARITY; then
  python3 $CAT/fixtures/parity_eval.py "$RES" > /tmp/parity-proofs.jsonl
  while IFS= read -r line; do
    echo "$line" >> "$RES/proofs.jsonl"
    python3 -c "import json,sys; d=json.loads(sys.argv[1]); print('[%s] %s: %s' % ('PASS' if d['pass'] else 'FAIL', d['proof'], d['evidence'][:400]))" "$line"
  done < /tmp/parity-proofs.jsonl
fi

# ---------------------------------------------------------------- advertisement: launcher stopped, launcher downgraded to the pre-#47 build
tick_report() { # status since -> report json
  $CTLPY wait-report-since "$LOCALJOB" "$1" 150 "$2"
}
if want ADV; then
  set_mode launcher >/dev/null
  # A1 advertisement with the launcher up
  hb=$($CTLPY wait-heartbeat "'catalog_launcher/1' in caps and 'task_launcher/1' in caps and len(h.get('tasks') or [])>=$NTASKS" 30); rc=$?
  profile=$(jget "$hb" "d.get('profile')")
  record A1-advertise-launcher-up $? "caps=$(jget "$hb" "[c for c in d['capabilities'] if 'launcher' in c]") tasks=$(jget "$hb" "len(d['tasks'])") profile=$profile"
  $CTLPY grant-catalog "$LOCALJOB" c.ok 1 run
  # A2 launcher stopped
  since=$(now); systemctl stop cronhub-task-launcher.socket cronhub-task-launcher.service
  hb=$($CTLPY wait-heartbeat "h['ts']>$since and 'task_launcher/1' not in caps and 'catalog_launcher/1' in caps and not (h.get('tasks'))" 90); rc=$?
  t_down=$(python3 -c "import json,sys; print(round(json.loads(sys.argv[1])['ts']-$since,1))" "${hb:-{\}}" 2>/dev/null || echo "?")
  record A2-launcher-stopped-withdraws $rc "within ${t_down}s: caps=$(jget "${hb:-{\}}" "d.get('capabilities')" 2>/dev/null) tasks=$(jget "${hb:-{\}}" "d.get('tasks')" 2>/dev/null)"
  rep=$(tick_report policy_denied "$since"); rc=$?
  [ $rc = 0 ] && [ "$(jget "$rep" "d.get('reason')")" = launcher_unavailable ]
  record A3-local-tick-launcher-stopped $? "report=$(jget "${rep:-{\}}" "dict((k, d.get(k)) for k in ('status','reason'))" 2>/dev/null)"
  # recovery
  since=$(now); systemctl start cronhub-task-launcher.socket
  hb=$($CTLPY wait-heartbeat "h['ts']>$since and 'task_launcher/1' in caps and len(h.get('tasks') or [])>=$NTASKS" 90); rc=$?
  rep=$(tick_report succeeded "$since"); rc2=$?
  record A4-launcher-restored $((rc||rc2)) "heartbeat recovered rc=$rc; next Local tick: $(jget "${rep:-{\}}" "dict((k, d.get(k)) for k in ('status','exit_code','reason'))" 2>/dev/null)"
  # A5 pre-#47 launcher binary (commit 96a6df1) under the running runner
  install -m 0755 "$BIN/webkit-runner-old" /usr/local/bin/webkit-runner.old && mv -f /usr/local/bin/webkit-runner.old /usr/local/bin/webkit-runner
  since=$(now); since_j=$(date '+%Y-%m-%d %H:%M:%S'); systemctl restart cronhub-task-launcher.service
  hb=$($CTLPY wait-heartbeat "h['ts']>$since and 'task_launcher/1' not in caps and 'catalog_launcher/1' in caps and not (h.get('tasks'))" 90); rc=$?
  rep=$(tick_report policy_denied "$since"); rc2=$?
  { journalctl -u webkit-runner.service -o cat --no-pager --since "$since_j" | grep -i -E 'launcher|unsupported' | sort | uniq -c | head -20
    echo "--- launcher service"; journalctl -u cronhub-task-launcher.service -o cat --no-pager --since "$since_j" | head -20
    echo "--- old binary: $(/usr/local/bin/webkit-runner 2>&1 | head -1)"; } > "$RES/a5-old-launcher.txt" 2>&1
  unsup=$(grep -c unsupported_version "$RES/a5-old-launcher.txt")
  [ $rc = 0 ] && [ $rc2 = 0 ] && [ "$(jget "${rep:-{\}}" "d.get('reason')")" = launcher_unavailable ] && [ "$unsup" -ge 1 ]
  record A5-old-launcher-unsupported-version $? "heartbeat withdrawn rc=$rc; caps=$(jget "${hb:-{\}}" "d.get('capabilities')" 2>/dev/null) tasks=$(jget "${hb:-{\}}" "d.get('tasks')" 2>/dev/null); Local tick: $(jget "${rep:-{\}}" "dict((k, d.get(k)) for k in ('status','reason'))" 2>/dev/null); unsupported_version log lines: $unsup (a5-old-launcher.txt)"
  # restore the shipped build
  install -m 0755 "$BIN/webkit-runner" /usr/local/bin/webkit-runner.new && mv -f /usr/local/bin/webkit-runner.new /usr/local/bin/webkit-runner
  since=$(now); systemctl restart cronhub-task-launcher.service
  hb=$($CTLPY wait-heartbeat "h['ts']>$since and 'task_launcher/1' in caps and len(h.get('tasks') or [])>=$NTASKS" 90); rc=$?
  record A6-launcher-restored-after-downgrade $rc "caps=$(jget "${hb:-{\}}" "[c for c in d['capabilities'] if 'launcher' in c]" 2>/dev/null)"
  echo '[]' > "$CTL/grants.json"
fi

# ---------------------------------------------------------------- Q11 latency: ABBA blocks of 50 so host-load drift hits both modes alike
if want LAT; then
  blk=0; CSV=$RES/latency.csv; rm -f "$CSV"; la0=$(cut -d' ' -f1 /proc/loadavg)
  # discard a warm-up run in each mode (first unit start after a runner restart)
  for m in launcher in_process launcher in_process in_process launcher launcher in_process; do
    set_mode $m >/dev/null || { echo "set_mode $m failed"; }
    run_task c.lat >/dev/null
    python3 $CAT/latency.py block $m "$m-$((++blk))" $LATN "$CSV"
  done
  stats=$(python3 $CAT/latency.py stats "$CSV"); echo "$stats" > "$RES/latency-stats.json"
  la1=$(cut -d' ' -f1 /proc/loadavg); echo "loadavg(1m) at start/end of latency run: $la0 / $la1" >> "$RES/env.txt"
  [ "$(jget "$stats" "d.get('q11_pass')")" = True ]
  record Q11-latency $? "$stats"
fi
echo "loadavg(end): $(cut -d' ' -f1-3 /proc/loadavg)" >> "$RES/env.txt"
echo "=== done"
