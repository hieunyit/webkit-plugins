# LAB ONLY: memory policy proofs M1..M5, M7 (PR #39), appended after extra-proofs.sh by run-proofs.sh (uses its helpers and
# lab/r3r4/proofs.sh's: want, record, claim_script, CTLPY, wait_active, jget, write_config, cgfile, extra_prep).
#   /opt/lab-bin-old/webkit-runner: the launcher of an older commit (M5), optional.
# A claim carries memory_max when LAB_MEMORY_MAX (bytes) is set (labctl.py claim).
mem_total() { awk '/^MemTotal:/ {print $2*1024}' /proc/meminfo; }
pct() { python3 -c "import sys; t=int(sys.argv[1]); n=int(sys.argv[2]); print(t//100*n + t%100*n//100)" "$1" "$2"; }
mem_config() { # limits-json-or-empty: rewrite execution.limits only, keep the rest of runner.json
  python3 - "$1" <<'PY'
import json, sys
p = "/etc/webkit-runner/runner.json"; c = json.load(open(p))
if sys.argv[1]: c["execution"]["limits"] = json.loads(sys.argv[1])
else: c["execution"].pop("limits", None)
json.dump(c, open(p, "w"), indent=1)
PY
  chmod 0644 /etc/webkit-runner/runner.json
  systemctl restart webkit-runner.service
  $CTLPY wait-heartbeat "'managed_script/1' in caps and p.get('launcher') is True" 120 >/dev/null
}
unit_limits() { # unit -> "MemoryMax=.. MemoryLimit=.. MemorySwapMax=.. cgroup=.."
  local u=$1
  echo "$(systemctl show -p MemoryMax -p MemoryLimit -p MemorySwapMax "$u" | tr '\n' ' ')cg.memory.limit_in_bytes=$(cgfile memory memory.limit_in_bytes $u) cg.memory.max=$(cgfile memory memory.max $u) cg.memory.swap.max=$(cgfile memory memory.swap.max $u)"
}
unit_cap() { # the effective limit the unit got: MemoryLimit (v1/hybrid), else MemoryMax
  local u=$1 l m; l=$(systemctl show -p MemoryLimit --value "$u"); m=$(systemctl show -p MemoryMax --value "$u")
  if [ "$(stat -fc %T /sys/fs/cgroup)" = cgroup2fs ]; then echo "$m"; else echo "$l"; fi
}
mem_run() { # job-memory-bytes-or-empty -> prints "<attempt> <unit limits> <cap>" while a sleeping script runs
  local a u
  a=$(LAB_MEMORY_MAX=$1 claim_script labacct bash 'sleep 20'); $CTLPY wait-start "$a" 60; wait_active "$a"; u=cronhub-task-$a.service
  echo "$a|$(unit_limits $u)|$(unit_cap $u)"
  $CTLPY cancel "$a"; $CTLPY wait-result "$a" 60 >/dev/null
}

if want M1; then
  mem_config ""; tot=$(mem_total); exp=$(pct "$tot" 80)
  res=$(mem_run ""); IFS='|' read -r a lim cap <<<"$res"
  [ "$cap" = "$exp" ]
  record M1 $? "MemTotal=$tot B; 80% = $exp B; unit cap=$cap; $lim (no runner.json limits: the launcher computes the default; MemorySwapMax is not set)"
fi

if want M2; then
  tot=$(mem_total); mem_config '{"non_root":{"memory_max":"50%","tasks_max":64},"root":{"memory_max":"50%","tasks_max":64}}'
  e1=$(pct "$tot" 50); res=$(mem_run ""); IFS='|' read -r a lim cap1 <<<"$res"; l1=$lim
  mem_config '{"non_root":{"memory_max":"512M","tasks_max":64},"root":{"memory_max":"512M","tasks_max":64}}'
  res=$(mem_run ""); IFS='|' read -r a lim cap2 <<<"$res"; l2=$lim
  [ "$cap1" = "$e1" ] && [ "$cap2" = 536870912 ]
  record M2 $? "memory_max \"50%\": expected $e1 got $cap1 ($l1); \"512M\": expected 536870912 got $cap2 ($l2)"
fi

if want M3; then
  tot=$(mem_total); mach=$(pct "$tot" 80); mem_config ""
  t0=$(date +%s); hb=$($CTLPY wait-heartbeat "'memory_max/1' in caps" 90); hrc=$?
  res=$(mem_run 268435456); IFS='|' read -r a lim cap <<<"$res"
  mem_config '{"non_root":{"memory_max":"128M","tasks_max":64},"root":{"memory_max":"128M","tasks_max":64}}'
  res=$(mem_run 268435456); IFS='|' read -r a2 lim2 cap2 <<<"$res"
  mem_config ""
  # ordering: no heartbeat advertises memory_max/1 before the runner logged the launcher's features reply
  python3 - "$OUT/heartbeats.jsonl" > /tmp/m3-order.txt <<'PY'
import json, sys
rows = [json.loads(l) for l in open(sys.argv[1]) if l.strip()]
seq = ["Y" if "memory_max/1" in (r.get("capabilities") or []) else "n" for r in rows]
print("".join(seq))
PY
  journalctl -u webkit-runner -o short-unix --no-pager | grep -E "task launcher (supports|does not support) per-job memory|runner (starting|started)|serving|startup sweep" | tail -12 > /tmp/m3-journal.txt
  [ $hrc = 0 ] && [ "$cap" = 268435456 ] && [ "$cap2" = 134217728 ]
  record M3 $? "job memory_max 256 MiB (cap $mach): unit cap=$cap ($lim); machine cap fixed 128M < job 256M: unit cap=$cap2 ($lim2); memory_max/1 in heartbeat after the features reply: rc=$hrc; heartbeat history (n=without memory_max/1, Y=with; oldest first): $(tail -c 300 /tmp/m3-order.txt); runner log: $(tr '\n' '|' < /tmp/m3-journal.txt)"
fi

if want M4; then
  tot=$(mem_total); swaps=$(swapon --show --noheadings 2>/dev/null | tr '\n' ';'); swaps=${swaps:-none}
  mem_config ""
  # a job limit of 256 MiB, 450 MiB allocated and touched, no swap in the guest
  swapoff -a 2>/dev/null; before=$(date '+%Y-%m-%d %H:%M:%S')
  b=$(LAB_MEMORY_MAX=268435456 claim_script labacct python3 'print("allocating", flush=True)
x = bytearray(450 * 1024 * 1024)
for i in range(0, len(x), 4096):
    x[i] = 1
print("survived", flush=True)'); rb=$($CTLPY wait-result "$b" 240); sleep 2
  oom=$(dmesg 2>/dev/null | grep -iE "oom-kill|out of memory: killed process|memory cgroup out of memory" | grep -i "cronhub-task-$b" | head -2 | cut -c1-260 | tr '\n' '|')
  [ -n "$oom" ] || oom=$(dmesg 2>/dev/null | grep -iE "memory cgroup out of memory|oom-kill" | tail -2 | cut -c1-260 | tr '\n' '|')
  st=$(jget "$rb" "d['status']" 2>/dev/null)
  [ "$st" = failed ] && [[ $oom == *[Oo]om* || $oom == *"out of memory"* ]] && [[ $rb != *survived* ]]
  record M4 $? "no swap ($swaps -> swapoff); job memory_max 256 MiB, 450 MiB touched: status=$st; result=$(echo "$rb" | cut -c1-300); kernel: $oom"
fi

if want M4S; then
  # swap present: v1/hybrid (MemoryLimit= does not cover swap) lets the task live; on v2 the default sets no MemorySwapMax
  # (memory.swap.max = max), so a limit of 256 MiB with swap on also lets 400 MiB live: swap is usable by the job.
  v2=0; [ "$(stat -fc %T /sys/fs/cgroup)" = cgroup2fs ] && v2=1
  mem_config ""
  [ -e /lab-swap ] || { dd if=/dev/zero of=/lab-swap bs=1M count=1024 status=none; chmod 0600 /lab-swap; mkswap /lab-swap >/dev/null; }
  swapon /lab-swap; sw=$(swapon --show --noheadings | tr '\n' ';')
  b=$(LAB_MEMORY_MAX=268435456 claim_script labacct python3 'import time
x = bytearray(400 * 1024 * 1024)
for i in range(0, len(x), 4096):
    x[i] = 1
print("survived", flush=True)
time.sleep(12)'); $CTLPY wait-start "$b" 120; wait_active "$b"; ub=cronhub-task-$b.service
  swmax=n/a; swcur=n/a; peak=0
  for _ in $(seq 1 100); do
    swcur=$(cgfile memory memory.swap.current $ub); [ "$swcur" != n/a ] && [ "$swcur" -gt "$peak" ] 2>/dev/null && peak=$swcur
    [ "$peak" -gt 0 ] && break; [ "$(unit_state "$b")" = active ] || break; sleep 0.5
  done
  lim=$(unit_limits $ub); swmax=$(cgfile memory memory.swap.max $ub)
  rb=$($CTLPY wait-result "$b" 300); sleep 1
  st=$(jget "$rb" "d['status']" 2>/dev/null); swpused=$(awk '/^SwapTotal|^SwapFree/ {printf "%s %s;", $1, $2}' /proc/meminfo)
  swapoff /lab-swap; rm -f /lab-swap
  if [ $v2 = 1 ]; then [ "$st" = succeeded ] && [[ $rb == *survived* ]] && [ "$swmax" = max ] && [ "$peak" -gt 0 ] 2>/dev/null
  else [ "$st" = succeeded ] && [[ $rb == *survived* ]]; fi
  record M4S $? "swap on ($sw), job memory_max 256 MiB, 400 MiB touched: status=$st result=$(echo "$rb" | cut -c1-200); while running: $lim; memory.swap.max=$swmax; peak memory.swap.current=$peak B; meminfo after: $swpused; hierarchy $(stat -fc %T /sys/fs/cgroup) (v2=$v2)"
fi

if want M6; then
  # LAB ONLY drop-in: the launcher cannot read MemTotal (/proc/meminfo inaccessible) and cannot call sysinfo(2)
  d=/etc/systemd/system/cronhub-task-launcher.service.d; mkdir -p $d
  printf '[Service]\nInaccessiblePaths=/proc/meminfo\nSystemCallFilter=~sysinfo\nSystemCallErrorNumber=EPERM\n' > $d/lab-m6.conf
  systemctl daemon-reload; mem_config ""; systemctl restart cronhub-task-launcher.service
  $CTLPY wait-heartbeat "'managed_script/1' in caps" 120 >/dev/null; sleep 2
  lp=$(launcher_pid); cantread=$(nsenter -t "$lp" -m cat /proc/meminfo 2>&1 | head -1)
  mark=$(date '+%Y-%m-%d %H:%M:%S')
  m6run() { # label -> prints "<status>/<reason>"
    local a r; a=$(claim_script labacct bash 'echo ran; sleep 2'); r=$($CTLPY wait-result "$a" 90); echo "$a $(jget "$r" "d['status']")/$(jget "$r" "d.get('reason')")"
  }
  mem_config ""; r1=$(m6run); mem_config '{"non_root":{"memory_max":"50%","tasks_max":64},"root":{"memory_max":"50%","tasks_max":64}}'; r2=$(m6run)
  mem_config '{"non_root":{"memory_max":"512M","tasks_max":64},"root":{"memory_max":"512M","tasks_max":64}}'; r3=$(m6run)
  a4=$(LAB_MEMORY_MAX=268435456 claim_script labacct bash 'echo ran; sleep 2'); r4=$($CTLPY wait-result "$a4" 90); r4s="$(jget "$r4" "d['status']")/$(jget "$r4" "d.get('reason')")"
  mem_config ""; a5=$(LAB_MEMORY_MAX=268435456 claim_script labacct bash 'echo ran; sleep 2'); r5=$($CTLPY wait-result "$a5" 90); r5s="$(jget "$r5" "d['status']")/$(jget "$r5" "d.get('reason')")"
  jl=$(journalctl -u cronhub-task-launcher.service -o cat --no-pager --since "$mark" | grep -E "cannot read the host memory|refused start" | sed -E 's/[0-9a-f]{8}-[0-9a-f-]{27}/<attempt>/' | sort | uniq -c | tr '\n' '|')
  rm -f $d/lab-m6.conf; rmdir $d; systemctl daemon-reload; systemctl restart cronhub-task-launcher.service
  $CTLPY wait-heartbeat "'managed_script/1' in caps and p.get('launcher') is True" 120 >/dev/null
  res=$(mem_run ""); IFS='|' read -r a lim cap <<<"$res"; exp=$(pct "$(mem_total)" 80)
  # the center result of a refused start is plain "failed" (no reason); the launcher's reply shows in the runner log
  refused() { journalctl -u webkit-runner -o cat --no-pager --since "$mark" | grep -c "task $1: the launcher refused the unit: memory_cap_unknown"; }
  n1=$(refused "${r1%% *}"); n2=$(refused "${r2%% *}"); n3=$(refused "${r3%% *}"); n5=$(refused "${a5}")
  ok=0; [ "$n1" = 1 ] && [ "$n2" = 1 ] && [ "$n3" = 0 ] && [ "$n5" = 1 ] || ok=1
  [ "$ok" = 0 ] && [[ ${r3#* } == succeeded/* ]] && [ "$cap" = "$exp" ]
  record M6 $? "launcher with InaccessiblePaths=/proc/meminfo + SystemCallFilter=~sysinfo (reading /proc/meminfo in its namespace: '$cantread'); default cap: ${r1#* } (memory_cap_unknown in the runner log: $n1); machine \"50%\": ${r2#* }; fixed 512M: ${r3#* }; fixed 512M + job 256 MiB: $r4s; default + job 256 MiB (no machine cap known, job limit alone): $r5s (log: $n5); launcher log: $jl; drop-in removed: default cap back to $cap (expected $exp)"
fi

if want C12; then
  # R12's task (sleep 300 & wait) cancelled by the operator: PR #52 makes the outcome "cancelled" whichever poll comes first;
  # the fake center answers an explicit cancel's check "canceled" and its renew 409 lease_lost (renews.jsonl)
  a=$(claim_script labacct bash 'sleep 300 & wait'); $CTLPY wait-start "$a" 60; wait_active "$a"; sleep 1
  $CTLPY cancel "$a"; r=$($CTLPY wait-result "$a" 180); st=$(jget "$r" "d['status']"); rn=$(grep -c "$a" "$OUT/renews.jsonl" 2>/dev/null)
  left=$(pgrep -u labuser -f 'sleep 300' | wc -l)
  # direct probe of the lab fake center: explicit cancel -> check says canceled, renew says 409 lease_lost
  fa=$(uuid); touch /run/lab-center/cancel/$fa; C=/opt/lab-certs; U=https://127.0.0.1:8443/api/v1/cronhub/runners/$RUNNER/attempts/$fa
  pr=$(curl -s -o /tmp/pr.out -w '%{http_code}' --cacert $C/ca.pem --cert $C/client.pem --key $C/client.key -X POST -H 'Content-Type: application/json' -d '{"renewal_no":1}' $U/renew); pb=$(cat /tmp/pr.out)
  pc=$(curl -s --cacert $C/ca.pem --cert $C/client.pem --key $C/client.key -X POST -H 'Content-Type: application/json' -d '{}' $U/check)
  [ "$st" = cancelled ] && [ "$left" = 0 ] && [ "$pr" = 409 ] && [[ $pb == *lease_lost* ]] && [[ $pc == *'"canceled": true'* || $pc == *'"canceled":true'* ]]
  record C12 $? "operator cancel of a running script: result=$(echo "$r" | cut -c1-200); renew answered 409 lease_lost for this attempt: ${rn:-0} time(s) (renews.jsonl; 0 means the check poll came first); sleeping children left=$left; direct fake-center probe for an explicitly cancelled attempt: renew=$pr $pb, check=$pc"
fi

if want M5; then
  mem_config ""
  OLD=/opt/lab-bin-old/webkit-runner; NEW=/opt/lab-bin/webkit-runner
  if [ ! -x $OLD ]; then record M5 1 "old binary $OLD missing"; else
    systemctl stop webkit-runner.service; systemctl stop cronhub-task-launcher.service
    install -m 0755 $OLD /usr/local/bin/webkit-runner.new && mv -f /usr/local/bin/webkit-runner.new /usr/local/bin/webkit-runner   # atomic: no exec of a half-installed file
    mark=$(date -u +%Y-%m-%dT%H:%M:%S)
    systemctl start webkit-runner.service
    # a heartbeat of THIS runner process with the launcher up (an older heartbeat would match at once)
    $CTLPY wait-heartbeat "h['at'] > '$mark' and 'managed_script/1' in caps and p.get('launcher') is True" 180 >/dev/null
    for _ in $(seq 1 30); do [ "$(launcher_pid)" -gt 1 ] 2>/dev/null && break; sleep 1; done
    oldlp=$(launcher_pid); oldver=$(journalctl -u cronhub-task-launcher.service -o cat --no-pager | grep 'serving launcher/' | tail -1)
    # the launcher process stays the OLD binary; the runner is replaced by the new one
    install -m 0755 $NEW /usr/local/bin/webkit-runner.new && mv -f /usr/local/bin/webkit-runner.new /usr/local/bin/webkit-runner
    mark=$(date -u +%Y-%m-%dT%H:%M:%S); systemctl restart webkit-runner.service
    $CTLPY wait-heartbeat "h['at'] > '$mark' and 'managed_script/1' in caps" 180 >/dev/null; t_new=$(date +%s)
    lp1=$(launcher_pid); exe1=$(readlink /proc/$lp1/exe)
    sleep 40   # longer than one probe interval (30 s)
    hb_old=$(python3 - "$OUT/heartbeats.jsonl" "$t_new" <<'PY'
import json, sys, calendar, time
t = int(sys.argv[2]); n = y = 0
for l in open(sys.argv[1]):
    r = json.loads(l); ts = calendar.timegm(time.strptime(r["at"][:19], "%Y-%m-%dT%H:%M:%S"))
    if ts >= t - 1:
        if "memory_max/1" in (r.get("capabilities") or []): y += 1
        else: n += 1
print("%d %d" % (n, y))
PY
)
    rlog1=$(journalctl -u webkit-runner -o cat --no-pager --since "@$t_new" | grep -E "per-job memory" | tail -2 | tr '\n' '|')
    # upgrade: restart the launcher (it runs the new binary on its next activation); measure until advertised
    t1=$(date +%s); systemctl restart cronhub-task-launcher.service
    $CTLPY wait-heartbeat "'memory_max/1' in caps" 90 >/dev/null; rc=$?; t2=$(date +%s)
    lp2=$(launcher_pid); rlog2=$(journalctl -u webkit-runner -o cat --no-pager --since "@$t1" | grep -E "per-job memory" | tail -2 | tr '\n' '|')
    # a limit job now works through the upgraded launcher
    res=$(mem_run 268435456); IFS='|' read -r a lim cap <<<"$res"
    set -- $hb_old
    [ "$1" -ge 1 ] && [ "$2" = 0 ] && [ $rc = 0 ] && [ $((t2 - t1)) -le 45 ] && [ "$cap" = 268435456 ]
    record M5 $? "old launcher (pid $oldlp, '$oldver') + new runner: heartbeats after runner start without/with memory_max/1 = $1/$2 over 40+ s (launcher pid $lp1 exe $exe1); runner log: $rlog1 | launcher restarted: memory_max/1 advertised after $((t2 - t1)) s (rc=$rc, launcher pid $lp2); runner log: $rlog2; job memory_max 256 MiB then gets cap=$cap"
  fi
fi

if want M7 && [ "$(getenforce 2>/dev/null)" = Enforcing ]; then
  grep 'type=AVC' /var/log/audit/audit.log 2>/dev/null | sed -E 's/^type=AVC msg=audit\([0-9.:]+\): //; s/ pid=[0-9]+//; s/ ino=[0-9]+//; s/ dev="[a-z0-9]+"//' | sort | uniq -c | sort -rn > /results/avc-summary.txt
  sestatus > /results/sestatus.txt 2>&1; ps -eZ > /results/ps-eZ.txt 2>&1
  related=$(grep -ciE 'webkit|cronhub|labuser|labacct|unconfined_service_t|task-exec|lab-' /results/avc-summary.txt)
  total=$(grep -c 'type=AVC' /var/log/audit/audit.log 2>/dev/null)
  [ "$related" = 0 ]
  record M7 $? "SELinux Enforcing after the memory proofs: AVC lines in audit.log of this boot: ${total:-0}; mentioning CronHub contexts/comms: $related (avc-summary.txt)"
fi
