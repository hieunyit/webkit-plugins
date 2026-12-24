# LAB ONLY: VM-only proofs V1, V2, V5, V6, appended to lab/r3r4/proofs.sh by run-proofs.sh (it uses that file's helpers:
# want, record, claim_script, CTLPY, wait_active, task_units, jget). Not runnable alone.
#   /opt/lab-vm/pidreuse.py, /opt/lab-bin/webkit-runner.test (go test -c of cmd/webkit-runner, optional)
cgfile() { # controller file unit -> content on v1/hybrid or v2
  local c=$1 f=$2 u=$3
  for p in "/sys/fs/cgroup/$c/system.slice/$u" "/sys/fs/cgroup/system.slice/$u"; do [ -r "$p/$f" ] && { cat "$p/$f"; return; }; done
  echo "n/a"
}
extra_prep() { # R18 (last in proofs.sh) leaves the runner opted out: opt in again, start, wait
  write_config ""; webkit-runner setup --config /etc/webkit-runner/runner.json >/dev/null
  systemctl restart webkit-runner.service; $CTLPY wait-heartbeat "'managed_script/1' in caps and p.get('launcher') is True" 120 >/dev/null
}
launcher_pid() { systemctl show -p MainPID --value cronhub-task-launcher.service; }

extra_prep
if want V1; then
  fst=$(stat -fc %T /sys/fs/cgroup); mode=v2
  if [ "$fst" != cgroup2fs ]; then if [ -d /sys/fs/cgroup/unified ]; then mode=hybrid; else mode=v1; fi; fi
  a=$(claim_script labacct bash 'sleep 20'); $CTLPY wait-start "$a" 30; wait_active "$a"
  lp=$(launcher_pid); rp=$(systemctl show -p MainPID --value webkit-runner.service); hp=$(systemctl show -p MainPID --value "cronhub-task-$a.service")
  cg_l=$(grep -E 'name=systemd|^0::' "/proc/$lp/cgroup" | tr '\n' ' '); cg_r=$(grep -E 'name=systemd|^0::' "/proc/$rp/cgroup" | tr '\n' ' '); cg_h=$(grep -E 'name=systemd|^0::' "/proc/$hp/cgroup" | tr '\n' ' ')
  full_r=$(tr '\n' ' ' < "/proc/$rp/cgroup")
  serving=$(journalctl -u cronhub-task-launcher.service -o cat --no-pager | grep -m1 'serving launcher/')
  okc=$(journalctl -o cat --no-pager | grep -c "op=start attempt=$a .*outcome=ok")
  $CTLPY cancel "$a"; $CTLPY wait-result "$a" 30 >/dev/null
  tests=n/a; trc=0
  if [ -x /opt/lab-bin/webkit-runner.test ]; then tests=$(cd /tmp && /opt/lab-bin/webkit-runner.test -test.run 'Cgroup|Peer|Pidfd' -test.v 2>&1 | grep -E '^(--- |ok|PASS|FAIL)' | tr '\n' ' '); case $tests in *FAIL*) trc=1;; esac; fi
  [ "$okc" = 1 ] && [[ $serving == *"for /system.slice/webkit-runner.service"* ]] && [ $trc = 0 ]
  record V1 $? "cgroup mode=$mode (fs $fst); runner cgroup lines: $cg_r | launcher: $cg_l | helper: $cg_h | full runner file: $full_r | launcher log: '$serving'; peer check accepted the runner's start (outcome=ok x$okc); go tests of cgroupOf/identifyPeer on this host: $tests"
fi

if want V2; then
  a=$(claim_script labacct bash 'echo up; sleep 25'); $CTLPY wait-start "$a" 30; wait_active "$a"; u=cronhub-task-$a.service
  sh=$(systemctl show -p MemoryMax -p MemoryLimit -p MemorySwapMax -p TasksMax -p OOMPolicy -p MemoryAccounting -p TasksAccounting "$u" | tr '\n' ' ')
  cgv="memory.limit_in_bytes=$(cgfile memory memory.limit_in_bytes $u) memory.memsw.limit_in_bytes=$(cgfile memory memory.memsw.limit_in_bytes $u) memory.max=$(cgfile memory memory.max $u) memory.swap.max=$(cgfile memory memory.swap.max $u) pids.max=$(cgfile pids pids.max $u)"
  $CTLPY cancel "$a"; $CTLPY wait-result "$a" 30 >/dev/null
  swaps=$(swapon --show --noheadings 2>/dev/null | tr '\n' ';'); swaps=${swaps:-none}
  # OOM inside the limit, swap off (the VM has no swap by default)
  swapoff -a 2>/dev/null
  b=$(claim_script labacct python3 'print("allocating", flush=True)
x = b"\x01" * (300 * 1024 * 1024)
print("survived")'); rb=$($CTLPY wait-result "$b" 150); sleep 1
  oomk=$(dmesg 2>/dev/null | grep -ciE "memory cgroup out of memory|oom-kill" ); ev=$(cgfile memory memory.oom_control cronhub-task-$b.service)
  # TasksMax 64: 200 forks from one task
  c=$(claim_script labacct python3 'import os, time
kids = []
fails = 0
for i in range(200):
    try:
        p = os.fork()
    except OSError:
        fails += 1
        continue
    if p == 0:
        time.sleep(20); os._exit(0)
    kids.append(p)
print("forked", len(kids), "refused", fails, flush=True)
for p in kids:
    try:
        os.kill(p, 9); os.waitpid(p, 0)
    except OSError:
        pass')
  rc=$($CTLPY wait-result "$c" 120)
  forked=$(echo "$rc" | python3 -c "import json,sys,re; d=json.load(sys.stdin); m=re.search(r'forked (\d+) refused (\d+)', d.get('log','')); print(m.group(1) if m else -1)")
  [ "$(jget "$rb" "d['status']")" = failed ] && [[ $rb != *survived* ]] && [ "$forked" -gt 0 ] && [ "$forked" -le 64 ]
  record V2 $? "unit properties: $sh | cgroup files: $cgv | swap on host: $swaps | 300MiB under 64M, swap off: $rb (kernel oom-kill lines in dmesg: $oomk; oom_control: $ev) | TasksMax=64, 200 forks: $rc"
fi

if want V2S; then
  # same allocation with swap present: does the limit bound memory + swap? (v1: MemoryLimit= only limits RAM)
  swapoff -a 2>/dev/null; rm -f /swapfile-lab; dd if=/dev/zero of=/swapfile-lab bs=1M count=1024 status=none; chmod 600 /swapfile-lab; mkswap /swapfile-lab >/dev/null; swapon /swapfile-lab
  b=$(claim_script labacct python3 'print("allocating", flush=True)
x = bytearray(b"\x01" * (300 * 1024 * 1024))
print("survived", len(x))'); rb=$($CTLPY wait-result "$b" 300); sw=$(swapon --show --noheadings | tr '\n' ';')
  swapoff /swapfile-lab; rm -f /swapfile-lab
  record V2S 0 "INFO (no pass criterion): with 1 GiB swap present, 300 MiB under the 64M limit: $rb (swap: $sw)"
fi

if want V5; then
  kern=$(uname -r)
  pf=$(python3 -c '
import socket, errno
a, b = socket.socketpair()
try:
    print("SO_PEERPIDFD ->", a.getsockopt(socket.SOL_SOCKET, 77, 4))
except OSError as e:
    print("SO_PEERPIDFD -> errno", errno.errorcode.get(e.errno, e.errno), e.strerror)')
  command -v strace >/dev/null || { (apt-get install -y strace >/dev/null 2>&1 || dnf -y install strace >/dev/null 2>&1) || true; }
  if command -v strace >/dev/null; then
    lp=$(launcher_pid); [ "${lp:-0}" -gt 1 ] || { systemctl start cronhub-task-launcher.service 2>/dev/null; lp=$(launcher_pid); }
    strace -f -tt -s 80 -e trace=getsockopt,openat,read -o /tmp/v5-strace.txt -p "$lp" & sp=$!
    sleep 1
    a=$(claim_script labacct bash 'echo v5'); r=$($CTLPY wait-result "$a" 90); sleep 1; kill $sp 2>/dev/null; wait $sp 2>/dev/null
    gs=$(grep -cE 'getsockopt\(.*SOL_SOCKET, (77|0x4d)' /tmp/v5-strace.txt); gs_err=$(grep -m1 -E 'SOL_SOCKET, (77|0x4d)' /tmp/v5-strace.txt | cut -c1-160)
    cg=$(grep -c 'openat(.*"/proc/[0-9]*/cgroup"' /tmp/v5-strace.txt)
    cgl=$(grep 'openat(.*"/proc/[0-9]*/cgroup"' /tmp/v5-strace.txt | head -4 | cut -c1-120 | tr '\n' '|')
    cp /tmp/v5-strace.txt /results/v5-strace.txt 2>/dev/null
  else gs=0; cg=0; gs_err="strace unavailable"; cgl=""; r="-"; fi
  [[ $pf == *errno* ]] && [ "${gs:-0}" -ge 1 ] && [ "${cg:-0}" -ge 2 ] && [ "$(jget "$r" "d['status']")" = succeeded ]
  record V5 $? "kernel $kern; $pf; launcher strace during one start request: SO_PEERPIDFD getsockopt x$gs ('$gs_err'); /proc/<pid>/cgroup opens x$cg ($cgl) (peer check + recheck, then the helper's connection); the start succeeded: $r"
fi

if want V6; then
  old=$(cat /proc/sys/kernel/pid_max); sysctl -qw kernel.pid_max=1000
  lp=$(launcher_pid); [ "${lp:-0}" -gt 1 ] || { $CTLPY wait-heartbeat "p.get('launcher') is True" 30 >/dev/null; systemctl start cronhub-task-launcher.service; lp=$(launcher_pid); }
  procs=$(for d in /sys/fs/cgroup/systemd/system.slice/webkit-runner.service /sys/fs/cgroup/unified/system.slice/webkit-runner.service /sys/fs/cgroup/system.slice/webkit-runner.service; do [ -d "$d" ] && echo "$d/cgroup.procs"; done | paste -sd,)
  # the attacker is a foreign root process in its own unit; the spawner moves itself into the runner's cgroup
  out=$(PIDREUSE_SECONDS=${PIDREUSE_SECONDS:-300} systemd-run --wait --pipe -q --unit lab-pidreuse python3 /opt/lab-vm/pidreuse.py "$lp" "$procs" ${PIDREUSE_ROUNDS:-20} 2>&1 | tail -3)
  sysctl -qw kernel.pid_max=$old
  acc=$(echo "$out" | python3 -c "import json,sys; print(json.loads(sys.stdin.read().strip().splitlines()[-1]).get('accepted_foreign',-1))" 2>/dev/null || echo -1)
  pfd=$(python3 -c '
import socket
a, b = socket.socketpair()
try: a.getsockopt(socket.SOL_SOCKET, 77, 4); print("pidfd")
except OSError: print("no-pidfd")')
  # honest outcome: pass = never authenticated; the record says what happened either way
  [ "$acc" = 0 ]
  record V6 $? "kernel $(uname -r) ($pfd), pid_max=1000, launcher SIGSTOPped while a foreign root peer's PID is reused by a process of the runner's cgroup: $out"
fi

if want V4; then
  # SELinux enforcing: contexts of every role while a script runs, and every AVC raised by this run (dontaudit rules off:
  # semodule -DB, so nothing is hidden). Pass = enforcing and no AVC whose source or target is a CronHub process or file.
  mode=$(getenforce 2>/dev/null || echo none)
  before=$(grep -c 'type=AVC' /var/log/audit/audit.log 2>/dev/null || echo 0); t0=$(date '+%H:%M:%S')
  a=$(claim_script labacct bash 'sleep 25'); $CTLPY wait-start "$a" 30; wait_active "$a"; sleep 1
  rp=$(systemctl show -p MainPID --value webkit-runner.service); lp=$(launcher_pid); hp=$(systemctl show -p MainPID --value "cronhub-task-$a.service")
  sp=$(pgrep -u labuser -f 'sleep 25' | head -1)
  ctx=$(ps -o label=,pid=,comm= -p "$rp,$lp,$hp,${sp:-1}" 2>/dev/null | tr '\n' ';')
  fdl=$(ls -l /proc/$hp/fd 2>/dev/null | grep -E 'memfd|socket' | awk '{print $9,$10,$11}' | head -3 | tr '\n' ';')
  lab=$(ls -Z /usr/local/bin/webkit-runner /run/cronhub-task-launcher.sock /run/webkit-runner/exec.sock /etc/webkit-runner/runner.json /var/lib/webkit-runner 2>&1 | tr '\n' ';')
  $CTLPY cancel "$a"; $CTLPY wait-result "$a" 30 >/dev/null
  # the whole audit log of this boot: unique AVCs with counts
  grep 'type=AVC' /var/log/audit/audit.log | sed -E 's/^type=AVC msg=audit\([0-9.:]+\): //; s/ pid=[0-9]+//; s/ ino=[0-9]+//; s/ dev="[a-z0-9]+"//' | sort | uniq -c | sort -rn > /results/avc-summary.txt
  sestatus > /results/sestatus.txt 2>&1; ps -eZ > /results/ps-eZ.txt 2>&1
  related=$(grep -ciE 'webkit|cronhub|labuser|labacct|unconfined_service_t|task-exec|lab-' /results/avc-summary.txt)
  [ "$mode" = Enforcing ] && [ "$related" = 0 ]
  record V4 $? "mode=$mode; contexts (label pid comm): $ctx; helper fds: $fdl; labels: $lab; AVC lines in audit.log: $before before the check; AVCs mentioning CronHub contexts/comms: $related (full unique list: avc-summary.txt)"
fi
