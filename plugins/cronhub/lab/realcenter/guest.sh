#!/usr/bin/env bash
# LAB ONLY, runs as root INSIDE a throwaway guest (VM or systemd container): the guest half of run.sh.
set -uo pipefail; export PATH=/usr/local/sbin:/usr/local/bin:$PATH   # sudo on Rocky leaves /usr/local/bin out
if ! systemd-detect-virt >/dev/null 2>&1; then echo "guest.sh: guest only" >&2; exit 2; fi
CFG=/etc/webkit-runner/runner.json; UNITD=/etc/systemd/system/webkit-runner.service.d
pid() { systemctl show -p MainPID --value webkit-runner.service; }
# Staged-guest guard. The lab host may itself be a VM, so "is a VM" proves nothing. Every command that changes the machine runs only in a
# guest that run.sh staged: this script is installed at $LAB_ROOT/lab-guest.sh (the path of run.sh's `put`) and run.sh, from outside, created
# the marker $LAB_ROOT/lab-guest.staged (`stage_marker` in run.sh; no guest.sh command creates it). Same idea as /opt/p3vm in
# lab/vm/p3vm-proofs.sh. LAB_ROOT (default /opt) and LAB_SYSROOT (default empty, prefix of the hide-container leftovers) exist for guard-test.sh.
LAB_ROOT=${LAB_ROOT:-/opt}; LAB_SYSROOT=${LAB_SYSROOT:-}
refuse() { echo "guest.sh $cmd: refused, $1" >&2; exit 2; }
require_staged() {
  [ "$(readlink -f "$0")" = "$LAB_ROOT/lab-guest.sh" ] || refuse "not run as $LAB_ROOT/lab-guest.sh, the path run.sh installs"
  [ -f "$LAB_ROOT/lab-guest.staged" ] || refuse "this guest was not staged by run.sh (no $LAB_ROOT/lab-guest.staged): not a disposable lab guest"
}
# The destructive network cut additionally needs a real qemu VM of lab/vm/vm.sh with its own network stack: a container started with
# --network host shares the lab host's network, and hide-container leftovers mean a container guest.
require_vm() {
  local virt cont
  require_staged
  virt=$(systemd-detect-virt --vm 2>/dev/null) || virt=none; cont=$(systemd-detect-virt --container 2>/dev/null) || cont=none
  if [ "$virt" != qemu ] || [ "$cont" != none ]; then refuse "this is not a lab VM of vm.sh (vm=$virt container=$cont)"; fi
  if [ -e "$LAB_SYSROOT/run/systemd/container.lab" ] || [ -e "$LAB_SYSROOT/.dockerenv.lab" ]; then refuse "hide-container leftovers: this is a container guest"; fi
}
cmd=$1; shift
case $cmd in state|procs|watch-gone|now|avc|journal) ;; *) require_staged;; esac   # read-only commands stay unguarded
case $cmd in
require-vm) require_vm;;   # run.sh asks before it starts a destructive step
check-staged) ;;   # the guard above is the whole command; guard-test.sh uses it
hide-container) # container guests only: the signals `setup` reads (see lab/phase3/body.sh)
  [ ! -e /run/systemd/container ] || mv /run/systemd/container /run/systemd/container.lab; [ ! -e /.dockerenv ] || mv /.dockerenv /.dockerenv.lab
  : > /run/lab-empty-environ; mount --bind /run/lab-empty-environ /proc/1/environ;;
prep) # server runner_id scope_id root_job_id   (CA on stdin)
  id labuser >/dev/null 2>&1 || useradd -m -s /bin/sh labuser
  install -d -m 0755 /etc/webkit-runner /usr/local/libexec/lab; cat > /etc/webkit-runner/ca.pem; chmod 0644 /etc/webkit-runner/ca.pem
  install -d -m 0700 /var/lib/webkit-runner   # docs/runbooks: the state directory exists before enroll
  install -d -m 0700 -o labuser -g labuser /srv/labacct
  printf '#!/bin/sh\necho "catalog uid=$(id -u)"\n[ ! -e /srv/lab-hang ] || exec sleep 777\n' > /usr/local/libexec/lab/task; chmod 0755 /usr/local/libexec/lab/task
  u=$(id -u labuser) g=$(id -g labuser)
  cat > $CFG <<J
{"server": "$1", "runner_id": "$2", "scope_id": "$3", "environment": "dev", "ca_file": "/etc/webkit-runner/ca.pem", "state_dir": "/var/lib/webkit-runner",
 "poll_seconds": 1, "log_limit_bytes": 16384,
 "execution": {"max_run_seconds": 3600, "managed_scripts": true, "capture_script_output": true, "interpreters": {"bash": "$(readlink -f /bin/bash)", "sh": "$(readlink -f /bin/sh)"},
  "accounts": [{"name": "labacct", "uid": $u, "gid": $g, "working_directory": "/srv/labacct"}],
  "limits": {"non_root": {"memory_max": "64M", "tasks_max": 64}, "root": {"memory_max": "256M", "tasks_max": 256}},
  "allow_root": {"scope_ids": ["$3"], "environments": ["dev"], "job_ids": ["$4"], "working_directory": "/root"}},
 "tasks": [{"id": "lab.task", "version": "1.0.0", "policy_id": "lab-policy", "policy_version": "1.0.0", "executable": "/usr/local/libexec/lab/task", "args": [],
  "working_directory": "/srv/labacct", "uid": $u, "gid": $g, "timeout_seconds": 1200, "capture_output": true}]}
J
  chmod 0644 $CFG;;
root-job) # job id
  sed -i -E "s/\"job_ids\": \[\"[^\"]*\"\]/\"job_ids\": [\"$1\"]/" $CFG; systemctl restart webkit-runner.service;;
install) # deb or rpm, with the guest's package manager
  case $1 in *.rpm) dnf -y --disablerepo='*' install "$1" 2>&1; echo "package rc=$?";; *) DEBIAN_FRONTEND=noninteractive dpkg -i "$1" 2>&1; echo "package rc=$?";; esac;;
enroll) # token on stdin
  umask 077; cat > /run/lab-token; webkit-runner enroll --config $CFG --token-file /run/lab-token 2>&1; echo "enroll rc=$?"; rm -f /run/lab-token;;
fresh-mark) install -m 0644 -o root -g root /etc/machine-id /etc/webkit-runner/fresh-install;;   # what the one-line installer leaves on a new host
fresh-state) echo "p2=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no) p3=$([ -e $UNITD/20-runner-user.conf ] && echo yes || echo no) marker=$([ -e /etc/webkit-runner/fresh-install ] && echo yes || echo no) active=$(systemctl is-active webkit-runner.service)";;
start) systemctl enable --now webkit-runner.service 2>&1;;
phase2) webkit-runner setup --catalog-launcher --config $CFG 2>&1; echo "phase2 rc=$?"; systemctl restart webkit-runner.service;;
undo) webkit-runner setup --runner-user --undo --config $CFG 2>&1; echo "undo rc=$?";;
state) # one line: user, capabilities, drop-ins, state owner, binary
  p=$(pid); echo "kernel=$(uname -r) selinux=$(getenforce 2>/dev/null || echo none) systemd=$(systemctl --version | awk 'NR==1{print $2}') active=$(systemctl is-active webkit-runner.service) user=$(ps -o user:20= -p "$p" | tr -d ' ') CapEff=$(awk '/CapEff/{print $2}' /proc/$p/status) CapBnd=$(awk '/CapBnd/{print $2}' /proc/$p/status) p2=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no) p3=$([ -e $UNITD/20-runner-user.conf ] && echo yes || echo no) credentials=$(stat -c %U:%a /var/lib/webkit-runner/credentials.json) run=$(stat -c %a:%U:%G /run/webkit-runner 2>&1)";;
procs) pgrep -fc '^sleep 77[78]$';;   # long tasks of the lab still alive (0 = stopped)
watch-gone) # waits (at most $1 s) until no long task is left; prints the epoch in ms
  for _ in $(seq 1 $(($1 * 10))); do pgrep -f '^sleep 77[78]$' >/dev/null || { date +%s%3N; exit 0; }; sleep 0.1; done; echo timeout; exit 1;;
hang) if [ "$1" = on ]; then touch /srv/lab-hang; else rm -f /srv/lab-hang; fi;;
expire) # the credential becomes due for renewal (inside the 11 h window); the runner stays stopped until run.sh has moved the server's row
  systemctl stop webkit-runner.service
  "$(command -v python3 || echo /usr/libexec/platform-python)" - <<'P'
import json, os
from datetime import datetime, timedelta, timezone
p = "/var/lib/webkit-runner/credentials.json"; c = json.load(open(p)); st = os.stat(p)
c["expires_at"] = (datetime.now(timezone.utc) + timedelta(hours=9)).strftime("%Y-%m-%dT%H:%M:%SZ")
open(p, "w").write(json.dumps(c)); os.chown(p, st.st_uid, st.st_gid)
P
  ;;
net) # off|on port : drop only the traffic to the center
  require_vm
  if command -v iptables >/dev/null; then
    if [ "$1" = off ]; then iptables -I OUTPUT -p tcp --dport "$2" -j DROP; else iptables -D OUTPUT -p tcp --dport "$2" -j DROP; fi
  elif command -v nft >/dev/null; then
    if [ "$1" = off ]; then nft add table inet lab; nft 'add chain inet lab out { type filter hook output priority 0; }'; nft add rule inet lab out tcp dport "$2" drop; else nft delete table inet lab; fi
  else   # Rocky cloud images have neither: a policy rule that drops packets to the center's port (kernel 4.17+)
    ip rule "$([ "$1" = off ] && echo add || echo del)" ipproto tcp dport "$2" pref 10 blackhole; ip route flush cache
  fi;;
now) date +%s%3N;;
avc) # SELinux denials that name the runner, its launcher or its tasks, since boot
  [ -r /var/log/audit/audit.log ] || { echo "no audit log"; exit 0; }
  grep 'avc: *denied' /var/log/audit/audit.log | grep -cE 'webkit|cronhub|lab-task|/srv/lab';;
journal) journalctl -u webkit-runner.service -u cronhub-task-launcher.service --no-pager -o short-iso | tail -n "${1:-60}";;
*) echo "unknown $cmd" >&2; exit 2;;
esac
