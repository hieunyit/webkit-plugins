#!/usr/bin/env bash
# LAB ONLY (Phase 3 VM lab, docs/lab/phase3-vm-lab-2026-12-28.md): runs INSIDE a VM as root, step by step, with a REAL package manager.
#   p3vm-proofs.sh <deb|rpm> <results-dir> STEP...
# Steps (state persists in the guest between calls; order matters): prep install0 up1 up2 runs cgroup renew mixed reboot-pre reboot-post undo avc; round 2/3: fresh reset2 f2 hidepid2 hidepid3 hidepid4 sandbox-probe n4
# Needs /opt/p3vm: bin/{v0,p2,cur}, certs, r3r4, pkg/ (webkit-runner_<ver>.deb|rpm: 0.5.0 = pre-Phase-2 tree, 0.8.0 = Phase 2 tree,
# 0.9.0 and 0.9.1 = the tree under test), and (rpm) rpm-deps/ with python3 and its dependencies.
# The package layout is the lab's (README: /usr/local/bin/webkit-runner, /etc/systemd/system/webkit-runner.service); the postinst is the product's.
# Guest-only guard: this script installs packages, remounts /proc and changes system state; refuse anywhere but the staged VM.
if ! systemd-detect-virt --vm >/dev/null 2>&1 || [ ! -d /opt/p3vm ]; then echo "p3vm-proofs.sh: guest only" >&2; exit 2; fi
set -uo pipefail
KIND=$1; RES=$2; shift 2; STEPS=("$@")
export PATH=/usr/local/bin:$PATH
P=/opt/p3vm; PK=$P/pkg; CTLPY="python3 $P/r3r4/labctl.py"; CFG=/etc/webkit-runner/runner.json; UNITD=/etc/systemd/system/webkit-runner.service.d
mkdir -p "$RES"; touch "$RES/proofs.jsonl"
# helpers (up to the setup section) of the R3/R4 lab: write_config, claim_script, jget, uuid, task_units, labctl
sed '/^# -* setup$/,$d' $P/r3r4/proofs.sh | sed -e '/^RES=/d' -e '/^mkdir -p "\$OUT"/d' > /tmp/p3vm-helpers.sh
export CTL=/run/lab-center OUT=$RES/center
RUNNER=11111111-1111-4111-8111-111111111111 SCOPE=22222222-2222-4222-8222-222222222222 ENVN=lab
JOB=44444444-4444-4444-8444-444444444444 OTHERJOB=66666666-6666-4666-8666-666666666666
ONLY=""; set -- "$RES"; . /tmp/p3vm-helpers.sh "$RES"; ln -sfn $P/r3r4 /opt/lab-r3r4; CTLPY="python3 $P/r3r4/labctl.py"
jget() { python3 -c "import json,sys
try: d=json.loads(sys.argv[1])
except Exception: print('n/a'); sys.exit(0)
print(eval(sys.argv[2],{},{'d':d}))" "$1" "$2" 2>/dev/null || echo n/a; }
record() { # id status(0 pass,1 fail,2 not-run) evidence
  python3 - "$1" "$2" "$3" >> "$RES/proofs.jsonl" <<'PY'
import json, sys
print(json.dumps({"proof": sys.argv[1], "result": ["PASS", "FAIL", "NOT-RUN"][int(sys.argv[2])], "evidence": sys.argv[3]}))
PY
  echo "[$([ "$2" = 0 ] && echo PASS || { [ "$2" = 2 ] && echo NOT-RUN || echo FAIL; })] $1: $3"
}
log() { echo "== $*" >> "$RES/steps.log"; "$@" >> "$RES/steps.log" 2>&1; local rc=$?; echo "rc=$rc" >> "$RES/steps.log"; return $rc; }
runner_pid() { systemctl show -p MainPID --value webkit-runner.service; }
runner_user() { ps -o user= -p "$(runner_pid)" 2>/dev/null | tr -d ' '; }
status_of() { grep "^$1" /proc/$(runner_pid)/status | awk '{print $2}'; }
wait_runner() { for _ in $(seq 1 90); do [ "$(systemctl is-active webkit-runner.service)" = active ] && [ -n "$(runner_user)" ] && $CTLPY wait-heartbeat "'managed_script/1' in caps" 5 >/dev/null 2>&1 && return 0; sleep 1; done; return 1; }
starts_since() { journalctl -u webkit-runner.service --since "@$1" -o cat --no-pager | grep -c '^Started .*Webkit CronHub runner'; }
pkg_install() { # version -> installs/upgrades the lab package with the real package manager (output in $RES/pkg-<ver>.log), prints rc
  local v=$1 rc
  if [ "$KIND" = deb ]; then DEBIAN_FRONTEND=noninteractive apt-get install -y --allow-downgrades "$PK/webkit-runner_${v}_amd64.deb" > "$RES/pkg-$v.log" 2>&1; rc=$?
  else dnf -y --disablerepo='*' install "$PK/webkit-runner-$v-1.x86_64.rpm" > "$RES/pkg-$v.log" 2>&1; rc=$?; fi
  echo $rc
}
pkg_downgrade() { local v=$1 rc
  if [ "$KIND" = deb ]; then DEBIAN_FRONTEND=noninteractive apt-get install -y --allow-downgrades "$PK/webkit-runner_${v}_amd64.deb" > "$RES/pkg-$v.log" 2>&1; rc=$?
  else dnf -y --disablerepo='*' downgrade "$PK/webkit-runner-$v-1.x86_64.rpm" > "$RES/pkg-$v.log" 2>&1; rc=$?; fi
  echo $rc
}
AVCQ='ausearch --input-logs -m avc,user_avc,selinux_err'
selinux_on() { [ "$(getenforce 2>/dev/null)" = Enforcing ]; }
catalog_setup() { # a catalog entry run as labuser (as the product lab does), through the launcher
  install -d -m 0755 /usr/local/libexec/lab; printf '#!/bin/sh\nid -u\ngrep CapEff /proc/self/status\n' > /usr/local/libexec/lab/p3cat; chmod 0755 /usr/local/libexec/lab/p3cat
  python3 - "$CFG" "$(id -u labuser)" "$(id -g labuser)" <<'EOF'
import json, sys
c = json.load(open(sys.argv[1]))
c["tasks"] = [{"id": "c.p3", "version": "1", "policy_id": "lab-policy", "policy_version": "1", "executable": "/usr/local/libexec/lab/p3cat", "args": [],
               "working_directory": "/srv/labacct", "uid": int(sys.argv[2]), "gid": int(sys.argv[3]), "timeout_seconds": 60, "capture_output": True}]
json.dump(c, open(sys.argv[1], "w"), indent=1)
EOF
  chmod 0644 $CFG
}
catalog_run() { local a; a=$(uuid); $CTLPY claim-catalog "$a" c.p3 1; $CTLPY wait-result "$a" 90 | tail -1; }
acct_run() { local a; a=$(claim_script labacct bash "$1"); $CTLPY wait-result "$a" 90 | tail -1; }
root_run() { local a; a=$(claim_script root bash "$1"); $CTLPY wait-result "$a" 90 | tail -1; }
runs_ok() { # prints "acct=<status>/<uid> root=<status>/<uid> catalog=<status>/<uid>" (catalog only when runner.json has catalog entries)
  local a r c; a=$(acct_run 'id -u; grep CapEff /proc/self/status'); r=$(root_run 'id -u')
  if grep -q '"c.p3"' $CFG; then c=$(catalog_run); else c="{\"status\":\"succeeded\",\"log\":\"$(id -u labuser) (no catalog entry in runner.json)\"}"; fi
  echo "acct=$(jget "$a" "d['status']") log='$(jget "$a" "d.get('log','')" | tr '\n' ' ' | cut -c1-60)' root=$(jget "$r" "d['status']") log='$(jget "$r" "d.get('log','')" | tr '\n' ' ' | cut -c1-30)' catalog=$(jget "$c" "d['status']") log='$(jget "$c" "d.get('log','')" | tr '\n' ' ' | cut -c1-60)'"
}
runs_good() { [[ $1 == *"acct=succeeded log='$(id -u labuser)"* && $1 == *"root=succeeded log='0"* && $1 == *"catalog=succeeded log='$(id -u labuser)"* ]]; }

step_prep() {
  { echo "kernel: $(uname -r)"; echo "systemd: $(systemctl --version | head -1)"; echo "cgroup fs: $(stat -fc %T /sys/fs/cgroup)"; grep -h PRETTY_NAME /etc/os-release
    echo "mounts: $(grep -c ' cgroup2\? ' /proc/mounts) cgroup mounts: $(awk '$3 ~ /^cgroup/ {print $2":"$3}' /proc/mounts | tr '\n' ' ')"
    echo "virt: $(systemd-detect-virt) container: $(systemd-detect-virt --container; true)"; echo "selinux: $(getenforce 2>&1)"; echo "cmdline: $(cat /proc/cmdline)"; echo "memory: $(free -m | tr '\n' ';')"; echo "swap: $(swapon --noheadings --show | wc -l) devices"; } > "$RES/env.txt"
  if [ "$KIND" = deb ]; then   # LAB harness: under TCG cloud-init, apt-daily and unattended-upgrades hold the dpkg lock and the CPU
    cloud-init status --wait > "$RES/cloud-init-status.txt" 2>&1 || true
    systemctl mask --now apt-daily.timer apt-daily-upgrade.timer apt-daily.service apt-daily-upgrade.service unattended-upgrades.service >/dev/null 2>&1
    echo "harness: cloud-init waited, apt-daily*/unattended-upgrades masked" >> "$RES/steps.log"
  fi
  if [ "$KIND" = rpm ]; then   # LAB harness: keep the journal across the reboot (Rocky cloud images log to /run only)
    mkdir -p /var/log/journal; systemctl restart systemd-journald; echo "harness: persistent journal enabled" >> "$RES/steps.log"
  fi
  if [ "$KIND" = rpm ]; then
    command -v python3 >/dev/null || dnf -y --disablerepo='*' install "$P"/rpm-deps/*.rpm > "$RES/prep-deps.log" 2>&1 || true
    systemctl mask --now dnf-makecache.timer dnf-makecache.service >/dev/null 2>&1   # a metadata refresh in TCG holds the dnf lock for 10+ minutes
    selinux_on && { semodule -DB; echo "semodule -DB done (dontaudit rules off)" >> "$RES/steps.log"; }
  fi
  id labuser >/dev/null 2>&1 || useradd -m -s /bin/sh labuser
  install -d -m 0755 /etc/webkit-runner; install -m 0644 $P/certs/ca.pem /etc/webkit-runner/ca.pem
  install -d -m 0700 /var/lib/webkit-runner; install -d -m 0700 -o labuser -g labuser /srv/labacct; install -d -m 0777 /srv/labshared
  python3 - $P/certs $RUNNER $SCOPE $ENVN > /var/lib/webkit-runner/credentials.json <<'EOF'
import base64, json, os, sys
from datetime import datetime, timedelta, timezone
d, runner, scope, env = sys.argv[1:]
print(json.dumps({"certificate_pem": open(d + "/client.pem").read(), "key_pem": open(d + "/client.key").read(),
  "token": "wkmt_" + base64.urlsafe_b64encode(os.urandom(32)).decode().rstrip("="),
  "expires_at": (datetime.now(timezone.utc) + timedelta(hours=23)).strftime("%Y-%m-%dT%H:%M:%SZ"), "generation": 1,
  "runner_id": runner, "scope_id": scope, "environment": env}))
EOF
  chmod 0600 /var/lib/webkit-runner/credentials.json
  mkdir -p "$OUT"
  systemd-run --unit lab-center -E CTL=$CTL -E OUT=$OUT python3 $P/r3r4/fakecenter.py $P/certs/server.pem $P/certs/server.key $P/certs/ca.pem >/dev/null
  write_config ""; chmod 0644 $CFG
  date +%s > "$RES/t0"; date '+%m/%d/%Y %H:%M:%S' > "$RES/t0.avc"
  record PREP 0 "$(tr '\n' ';' < "$RES/env.txt" | cut -c1-600)"
}
step_install0() { # item 2: the pre-Phase-2 host from the real package
  local rc; rc=$(pkg_install 0.5.0); systemctl enable --now webkit-runner.service >/dev/null 2>&1; wait_runner; local w=$?
  log webkit-runner setup --config $CFG; systemctl try-restart cronhub-task-launcher.service; systemctl restart webkit-runner.service; wait_runner; w=$?
  local r; r=$(runs_ok)
  [ "$rc" = 0 ] && [ "$w" = 0 ] && [ "$(runner_user)" = root ] && [ ! -e $UNITD/10-catalog-launcher.conf ] && [ "$(status_of CapBnd)" = 00000000000000e0 ] && runs_good "$r"
  record INSTALL0 $? "package 0.5.0 (tree 336b506, before the Phase 2 mechanism) installed rc=$rc; runner user=$(runner_user) CapBnd=$(status_of CapBnd) phase2-dropin=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no); runs: $r"
}
step_up1() { # Q4, first upgrade: Phase 2 only
  sleep 1; local t1; t1=$(date +%s); local rc; rc=$(pkg_install 0.9.0); wait_runner; sleep 3; wait_runner
  local n u c cb p2 p3 ux msg r
  n=$(starts_since "$t1"); u=$(runner_user); c=$(status_of CapEff); cb=$(status_of CapBnd)
  p2=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no); p3=$([ -e $UNITD/20-runner-user.conf ] && echo yes || echo no); ux=$(getent passwd webkit-runner >/dev/null && echo created || echo absent)
  msg=$(grep -c 'runner-user flip skipped: this run just switched the host to Phase 2' "$RES/pkg-0.9.0.log")
  r=$(runs_ok)
  [ "$rc" = 0 ] && [ "$n" = 1 ] && [ "$u" = root ] && [ "$p2" = yes ] && [ "$p3" = no ] && [ "$ux" = absent ] && [ "$msg" = 1 ] && [ "$cb" = 0000000000000000 ] && runs_good "$r"
  record Q4-UP1 $? "first upgrade 0.5.0 -> 0.9.0 rc=$rc: runner restarts=$n, Phase 2 drop-in=$p2, Phase 3 drop-in=$p3, user=$ux, 'just switched to Phase 2' message=$msg, runner user=$u CapBnd=$cb; race text 'does not run the installed' in the log: $(grep -c 'does not run the installed' "$RES/pkg-0.9.0.log"); runs: $r"
}
step_up2() { # Q4, second upgrade: Phase 3
  sleep 1; local t2; t2=$(date +%s); local rc; rc=$(pkg_install 0.9.1); wait_runner; sleep 3; wait_runner
  local n u c p3 ux dm pw so co r pre
  n=$(starts_since "$t2"); u=$(runner_user); c=$(status_of CapEff); p3=$([ -e $UNITD/20-runner-user.conf ] && echo yes || echo no); ux=$(getent passwd webkit-runner >/dev/null && echo created || echo absent)
  dm=$(stat -c '%a %U:%G' /run/webkit-runner); pw=$(getent passwd webkit-runner); so=$(stat -c %U /var/lib/webkit-runner); co=$(stat -c %U /var/lib/webkit-runner/credentials.json); r=$(runs_ok)
  [ "$rc" = 0 ] && [ "$n" = 1 ] && [ "$u" = webkit-runner ] && [ "$c" = 0000000000000000 ] && [ "$p3" = yes ] && [ "$ux" = created ] && [ "$dm" = "2750 webkit-runner:root" ] && [ "$so" = webkit-runner ] && [ "$co" = webkit-runner ] && runs_good "$r"
  record Q4-UP2 $? "second upgrade 0.9.0 -> 0.9.1 rc=$rc: runner restarts=$n, Phase 3 drop-in=$p3, user=$ux ($pw), runner user=$u CapEff=$c, /run/webkit-runner=$dm, state owner=$so credentials.json owner=$co; runs: $r"
  { echo "--- postinst output, first upgrade"; cat "$RES/pkg-0.9.0.log"; echo "--- postinst output, second upgrade"; cat "$RES/pkg-0.9.1.log"; } > "$RES/postinst-output.txt"
}
step_up1_entries() { # the Phase 1 host WITH catalog entries (in_process model) upgraded straight to the Phase 3 tree: documented refusal, then the documented recovery
  local rc ds ru0 cb0 rec rc2 ds2 p2 p3 ux u cat
  catalog_setup; systemctl restart webkit-runner.service; wait_runner
  rc=$(pkg_install 0.9.0); ds=$(dpkg -s webkit-runner | grep -E '^(Status|Version)' | tr '\n' ' '); ru0=$(runner_user); cb0=$(status_of CapBnd)
  [ "$rc" != 0 ] && grep -q 'setup --catalog-launcher' "$RES/pkg-0.9.0.log"
  record Q4-ENTRIES-REFUSE $? "Phase 1 host (package 0.5.0) WITH a catalog entry, install 0.9.0: package manager rc=$rc, dpkg status: $ds; the old runner kept running as $ru0 CapBnd=$cb0; message: '$(grep -E 'refuses the in-process|failed \(see above\)|NOT restarted' "$RES/pkg-0.9.0.log" | cut -c1-200 | tr '\n' '|')'"
  # recovery by hand, as the message says, then the package manager finishes the configure
  log webkit-runner setup --catalog-launcher --config $CFG; rec=$?
  local rec1=$rec rec2s
  if [ "$rec" != 0 ]; then   # the message's own advice failed (the launcher unit differs: it says run plain setup, which refuses): README route, catalog_exec "launcher"
    python3 - <<'EOF2'
import json; p = "/etc/webkit-runner/runner.json"; c = json.load(open(p)); c["execution"]["catalog_exec"] = "launcher"; json.dump(c, open(p, "w"), indent=1)
EOF2
    log webkit-runner setup --config $CFG; rec2s=$?; systemctl restart cronhub-task-launcher.service; log webkit-runner setup --catalog-launcher --config $CFG; rec=$?
    echo "plain setup after catalog_exec=launcher rc=$rec2s" >> "$RES/steps.log"
  fi
  if [ "$KIND" = deb ]; then dpkg --configure -a > "$RES/pkg-0.9.0-reconfigure.log" 2>&1; rc2=$?; else rc2=NA; fi
  wait_runner; ds2=$(dpkg -s webkit-runner 2>/dev/null | grep -E '^Status' | tr '\n' ' ')
  p2=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no); p3=$([ -e $UNITD/20-runner-user.conf ] && echo yes || echo no); ux=$(getent passwd webkit-runner >/dev/null && echo created || echo absent); u=$(runner_user); cat=$(runs_ok)
  record Q4-ENTRIES-RECOVER 2 "'setup --catalog-launcher' as the message says: rc=$rec1; then with catalog_exec=launcher in runner.json: plain setup rc=${rec2s:-NA}, setup --catalog-launcher rc=$rec; package manager re-run and the package manager's re-run of the postinst (rc=$rc2, $ds2): Phase 2 drop-in=$p2 Phase 3 drop-in=$p3 user=$ux runner user=$u; runs: $cat. (informational: the README says the re-run finishes Phase 3 in the same upgrade when the Phase 2 drop-in already exists)"
}
step_reset() { # back to a clean Phase 1 host without catalog entries: undo, downgrade to 0.5.0, state to root
  webkit-runner setup --runner-user --undo --config $CFG >> "$RES/steps.log" 2>&1; webkit-runner setup --catalog-launcher --undo --config $CFG >> "$RES/steps.log" 2>&1
  systemctl stop webkit-runner.service
  [ -d /var/lib/webkit-runner ] && chown -R root:root /var/lib/webkit-runner; chmod 0700 /var/lib/webkit-runner
  write_config ""; chmod 0644 $CFG
  rm -f /etc/webkit-runner/container; userdel webkit-runner 2>/dev/null; groupdel webkit-runner 2>/dev/null
  local rc; rc=$(pkg_downgrade 0.5.0); systemctl restart cronhub-task-launcher.service; systemctl start webkit-runner.service; wait_runner
  record RESET $([ "$rc" = 0 ] && [ "$(runner_user)" = root ] && [ "$(status_of CapBnd)" = 00000000000000e0 ] && [ ! -e $UNITD/10-catalog-launcher.conf ]; echo $?) "clean Phase 1 host again: package 0.5.0 rc=$rc, runner $(runner_user) CapBnd=$(status_of CapBnd), drop-ins: $(ls $UNITD 2>&1 | tr '\n' ' '), user: $(getent passwd webkit-runner >/dev/null && echo present || echo absent)"
}
step_runs() {
  grep -q '"c.p3"' $CFG || { catalog_setup; systemctl restart cronhub-task-launcher.service webkit-runner.service; wait_runner; } # item 1/2 functional: script runs and catalog under Phase 3, plus SELinux labels
  local r; r=$(runs_ok); runs_good "$r"; record RUNS-P3 $? "Phase 3 (runner $(runner_user)): $r"
  if selinux_on; then
    record SELINUX-LABELS 0 "$(ls -dZ /run/webkit-runner /run/webkit-runner/* /run/cronhub-task-launcher.sock /var/lib/webkit-runner /usr/local/bin/webkit-runner 2>&1 | tr '\n' ';'); runner proc: $(ps -o label= -p "$(runner_pid)"); launcher proc: $(ps -o label= -p "$(systemctl show -p MainPID --value cronhub-task-launcher.service)" 2>&1); socket units: $(ls -dZ /run/webkit-runner /run/webkit-runner/exec.sock 2>&1 | tr '\n' ';')"
  fi
}
step_cgroup() { # item 3: detection and behaviour on v1 / hybrid
  local fs h unit rcg lim a r
  fs=$(stat -fc %T /sys/fs/cgroup); h=$(awk '$3 ~ /^cgroup/ {print $2":"$3}' /proc/mounts | head -8 | tr '\n' ' ')
  rcg=$(cat /proc/$(runner_pid)/cgroup | head -3 | tr '\n' ' ')
  webkit-runner setup --runner-user --check --config $CFG > "$RES/runner-user-check.txt" 2>&1; local crc=$?
  # an account script that reports its own cgroup lines, and one that exceeds the 64M non-root limit (R08 on this host)
  a=$(acct_run 'cat /proc/self/cgroup | head -4; echo done')
  r=$(acct_run 'python3 -c "x=bytearray(300*1024*1024); print(len(x))"')
  lim=$(journalctl -u cronhub-task-launcher.service --no-pager -o cat | grep -i 'memory\|MemoryLimit\|cgroup' | tail -3 | tr '\n' ';' | cut -c1-300)
  [ "$(jget "$a" "d['status']")" = succeeded ] && [ "$(jget "$r" "d['status']")" = failed ]
  record CGROUP $? "/sys/fs/cgroup fs=$fs; mounts: $h; runner cgroup: $rcg; setup --runner-user --check rc=$crc; account script (cgroup lines) status=$(jget "$a" "d['status']") log='$(jget "$a" "d.get('log','')" | tr '\n' ' ' | cut -c1-200)'; 300M allocation under the 64M limit: status=$(jget "$r" "d['status']") log='$(jget "$r" "d.get('log','')" | tr '\n' ' ' | cut -c1-80)'; launcher journal: $lim"
}
step_renew() { # item 7: renewal after the state went to webkit-runner (migrate-state --to-user is part of the flip)
  local own0 gen0 gen1 own1 mode1 n ren hb
  systemctl stop webkit-runner.service
  own0=$(stat -c %U /var/lib/webkit-runner/credentials.json)
  python3 - <<'EOF'
import json, os
from datetime import datetime, timedelta, timezone
p = "/var/lib/webkit-runner/credentials.json"; st = os.stat(p); c = json.load(open(p))
c["expires_at"] = (datetime.now(timezone.utc) + timedelta(hours=9)).strftime("%Y-%m-%dT%H:%M:%SZ")   # inside the 11 h renewal window
with open(p, "w") as f: json.dump(c, f)
os.chown(p, st.st_uid, st.st_gid); os.chmod(p, st.st_mode & 0o7777)
EOF
  gen0=$(python3 -c 'import json;print(json.load(open("/var/lib/webkit-runner/credentials.json"))["generation"])')
  echo 86400 > $CTL/renew-life; systemctl start webkit-runner.service
  for _ in $(seq 1 90); do [ -s "$OUT/renewals.jsonl" ] && break; sleep 1; done
  wait_runner; sleep 2
  gen1=$(python3 -c 'import json;print(json.load(open("/var/lib/webkit-runner/credentials.json"))["generation"])'); own1=$(stat -c '%U %a' /var/lib/webkit-runner/credentials.json)
  ren=$(tail -1 "$OUT/renewals.jsonl" 2>/dev/null | cut -c1-150); hb=$($CTLPY wait-heartbeat "True" 30 2>&1 | tail -1 | cut -c1-80)
  local r; r=$(acct_run 'id -u'); local ex; ex=$(python3 -c 'import json;print(json.load(open("/var/lib/webkit-runner/credentials.json"))["expires_at"])')
  [ "$gen1" -gt "$gen0" ] && [ "$own1" = "webkit-runner 600" ] && [ "$(runner_user)" = webkit-runner ] && [ "$(jget "$r" "d['status']")" = succeeded ]
  record RENEW $? "runner $(runner_user); credentials.json owner $own0 before; expires_at set to now+9h (renewal window is 11 h) with the runner stopped; after start: generation $gen0 -> $gen1, owner/mode '$own1', new expires_at $ex; center saw: $ren; heartbeat after renewal: $hb; script after renewal status=$(jget "$r" "d['status']"); journal: $(journalctl -u webkit-runner.service --no-pager -o cat | grep -i 'renew' | tail -2 | tr '\n' ';' | cut -c1-250)"
}
step_hidepid() { # item 4
  local gid out1 st1 r1 blocked r2 out3
  mount -o remount,hidepid=2 /proc; out1=$(findmnt -no OPTIONS /proc)
  systemctl restart cronhub-task-launcher.service 2>/dev/null; systemctl restart webkit-runner.service; sleep 5
  st1=$(systemctl is-active webkit-runner.service); blocked=$(journalctl -u webkit-runner.service --no-pager -o cat --since '-1min' | grep -i 'hidepid' | tail -2 | tr '\n' ';' | cut -c1-400)
  webkit-runner setup --runner-user --check --config $CFG > "$RES/hidepid-check.txt" 2>&1; local crc=$?; hc=$(grep -i hidepid "$RES/hidepid-check.txt" | head -2 | tr '\n' ';' | cut -c1-300)
  r1=$(acct_run 'id -u' 2>&1 | tail -1 | cut -c1-200); hb=$($CTLPY wait-heartbeat "True" 20 2>&1 | tail -1 | cut -c1-200)
  # the documented exemption: gid= naming the runner's group
  gid=$(getent group webkit-runner | cut -d: -f3); mount -o remount,hidepid=2,gid=$gid /proc; out3=$(findmnt -no OPTIONS /proc)
  systemctl restart cronhub-task-launcher.service 2>/dev/null; systemctl restart webkit-runner.service; wait_runner; r2=$(runs_ok)
  mount -o remount,hidepid=0,gid=0 /proc; systemctl restart cronhub-task-launcher.service 2>/dev/null; systemctl restart webkit-runner.service; wait_runner; local rr; rr=$(runs_ok)
  { grep -qi hidepid <<<"$blocked$hc" && runs_good "$r2" && runs_good "$rr"; } ; record HIDEPID $? "/proc $out1: runner is-active=$st1, journal: '$blocked'; setup --check (rc=$crc): '$hc'; script run while hidden: '$r1'; heartbeat: '$hb'. With $out3 (gid of webkit-runner): $r2. After restoring hidepid=0: $rr (/proc now $(findmnt -no OPTIONS /proc))"
}
step_hidepid_launcher() { # LAB EXPERIMENT (not a product configuration): is the launcher (uid 0, CAP_WAKE_ALARM only) what hidepid=2,gid=<runner group> still hides?
  local gid d=/etc/systemd/system/cronhub-task-launcher.service.d r jn
  gid=$(getent group webkit-runner | cut -d: -f3); mount -o remount,hidepid=2,gid=$gid /proc
  mkdir -p $d; printf '[Service]\nSupplementaryGroups=webkit-runner\n' > $d/90-lab-group.conf; systemctl daemon-reload
  systemctl restart cronhub-task-launcher.service; systemctl restart webkit-runner.service; wait_runner; r=$(runs_ok)
  jn=$(journalctl -u cronhub-task-launcher -u webkit-runner --since '-3min' --no-pager -o cat | grep -c 'peer_refused')
  rm -rf $d; systemctl daemon-reload; mount -o remount,hidepid=0,gid=0 /proc; systemctl restart cronhub-task-launcher.service; systemctl restart webkit-runner.service; wait_runner
  runs_good "$r"; record HIDEPID-LAB-GROUP $? "lab experiment: /proc hidepid=2,gid=$gid plus SupplementaryGroups=webkit-runner on the launcher unit (drop-in removed afterwards): $r; peer_refused lines in the last 3 min: $jn"
}
step_mixed() { # item 6: runner/launcher skew with REAL binaries; the center is the stand-in (runner<->server skew is not covered)
  local cur=$P/bin/cur/webkit-runner p2=$P/bin/p2/webkit-runner a b r
  cp /usr/local/bin/webkit-runner /root/webkit-runner.cur
  # B: the Phase 3 runner (uid webkit-runner) against a PHASE 2 launcher (restart only the launcher with the old binary)
  install -m 0755 $p2 /usr/local/bin/webkit-runner; systemctl restart cronhub-task-launcher.socket cronhub-task-launcher.service 2>/dev/null; sleep 3
  b=$(acct_run 'id -u'); local bj; bj=$(journalctl -u cronhub-task-launcher.service -u webkit-runner.service --no-pager -o cat --since '-2min' | grep -iE 'refus|denied|peer|uid|launcher_unavailable|unavailable' | tail -4 | tr '\n' ';' | cut -c1-500)
  # restore the launcher
  install -m 0755 /root/webkit-runner.cur /usr/local/bin/webkit-runner; systemctl restart cronhub-task-launcher.socket cronhub-task-launcher.service 2>/dev/null; sleep 2; wait_runner
  # A: a Phase 2 ROOT runner (old binary) against the CURRENT launcher: undo Phase 3 (current binary), run the old runner binary only
  log webkit-runner setup --runner-user --undo --config $CFG; wait_runner
  install -m 0755 $p2 /usr/local/bin/webkit-runner; systemctl restart webkit-runner.service; wait_runner   # launcher keeps running the current image
  a=$(acct_run 'id -u'); r=$(root_run 'id -u'); local lp; lp=$(readlink /proc/$(systemctl show -p MainPID --value cronhub-task-launcher.service)/exe 2>&1)
  local au; au=$(runner_user)
  install -m 0755 /root/webkit-runner.cur /usr/local/bin/webkit-runner; systemctl restart cronhub-task-launcher.service; log webkit-runner setup --runner-user --config $CFG; systemctl restart webkit-runner.service; wait_runner
  local after; after=$(runs_ok)
  record MIXED-B $([ "$(jget "$b" "d['status']")" != succeeded ]; echo $?) "Phase 3 runner (uid webkit-runner, current) vs a Phase 2 launcher (binary dabe590): script status=$(jget "$b" "d['status']") log='$(jget "$b" "d.get('log','')" | cut -c1-120)'; journal: $bj. Expectation is a refusal with a reason, not success"
  record MIXED-A $([ "$(jget "$a" "d['status']")" = succeeded ] && [ "$(jget "$r" "d['status']")" = succeeded ]; echo $?) "Phase 2 root runner (binary dabe590, user $au, drop-in 10 only) vs the CURRENT launcher (process image $lp): account script status=$(jget "$a" "d['status']"), root script status=$(jget "$r" "d['status']"). Restored to the current tree + Phase 3: $after"
}
step_reboot_pre() {
  systemctl enable webkit-runner.service >/dev/null 2>&1; systemctl is-enabled cronhub-task-launcher.socket webkit-runner.service > "$RES/reboot-pre-enabled.txt" 2>&1
  { echo "boot_id=$(cat /proc/sys/kernel/random/boot_id)"; stat -c '%a %U:%G' /run/webkit-runner; ls -la /etc/webkit-runner/; } > "$RES/reboot-pre.txt" 2>&1
}
step_reboot_post() { # item 5
  local bid0 bid1 ord dm sm u mark vc cc tmp sock runr c1 c2 ts
  bid0=$(grep boot_id "$RES/reboot-pre.txt" | cut -d= -f2); bid1=$(cat /proc/sys/kernel/random/boot_id)
  dm=$(stat -c '%a %U:%G' /run/webkit-runner); sm=$(stat -c '%a %U:%G' /run/webkit-runner/exec.sock 2>&1); u=$(runner_user)
  vc=$(systemd-detect-virt); cc=$(systemd-detect-virt --container 2>&1); mark=$(ls /etc/webkit-runner/container 2>&1 | head -1)
  journalctl -b -o short-monotonic --no-pager > "$RES/boot-journal.txt" 2>&1
  tmp=$(systemctl show -p ExecMainStartTimestampMonotonic --value systemd-tmpfiles-setup.service); sock=$(systemctl show -p ActiveEnterTimestampMonotonic --value cronhub-task-launcher.socket); runr=$(systemctl show -p ActiveEnterTimestampMonotonic --value webkit-runner.service)
  { echo "tmpfiles-setup start(us)=$tmp socket listening(us)=$sock runner active(us)=$runr"; systemctl show -p After,Requires,Wants webkit-runner.service | head -5; systemctl list-dependencies --after webkit-runner.service --plain 2>/dev/null | grep -E 'launcher|tmpfiles' ; } > "$RES/boot-order.txt" 2>&1
  # the center is a transient unit on /run: start it again, then a script must run (the runner reconnects by itself)
  systemd-run --unit lab-center -E CTL=$CTL -E OUT=$OUT python3 $P/r3r4/fakecenter.py $P/certs/server.pem $P/certs/server.key $P/certs/ca.pem >/dev/null 2>&1
  for _ in $(seq 1 60); do [ -d $CTL/scripts ] && [ -d $CTL/queue ] && break; sleep 1; done
  wait_runner; local r; r=$(runs_ok)
  [ "$bid0" != "$bid1" ] && [ "$dm" = "2750 webkit-runner:root" ] && [ "$u" = webkit-runner ] && [ "$tmp" -lt "$sock" ] && [ "$sock" -le "$runr" ] && [ "$cc" = none ] && [[ $mark == *"No such file"* ]] && runs_good "$r"
  record REBOOT $? "boot id changed=$([ "$bid0" != "$bid1" ] && echo yes || echo no); /run/webkit-runner=$dm exec.sock=$sm; runner user=$u; order (monotonic us): tmpfiles-setup $tmp < launcher socket active $sock <= runner active $runr; virt=$vc container=$cc; /etc/webkit-runner/container: '$mark'; enabled: $(tr '\n' ' ' < "$RES/reboot-pre-enabled.txt"); runs after reboot: $r"
}
step_undo() { # item 2 rollback
  local u0 so0 u1 so1 l1 d r1 cb
  u0=$(runner_user); so0=$(stat -c %U /var/lib/webkit-runner)
  log webkit-runner setup --runner-user --undo --config $CFG; wait_runner
  u1=$(runner_user); so1=$(stat -c %U /var/lib/webkit-runner); cb=$(status_of CapBnd)
  l=""; for f in $UNITD/20-runner-user.conf /etc/tmpfiles.d/webkit-runner.conf; do [ -e $f ] && l="$l $(basename $f)"; done
  d=$(stat -c '%a %U:%G' /run/webkit-runner); r1=$(runs_ok)
  [ "$u0" = webkit-runner ] && [ "$u1" = root ] && [ "$so1" = root ] && [ -z "$l" ] && [ -e $UNITD/10-catalog-launcher.conf ] && runs_good "$r1"
  record UNDO $? "before: runner $u0, state owner $so0; setup --runner-user --undo: runner $u1, state owner $so1, CapBnd=$cb, leftovers='${l:-none}', Phase 2 drop-in kept=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no), /run/webkit-runner=$d; runs: $r1"
  # package downgrade to the Phase 2 tree after the undo (the README rollback)
  local rc; rc=$(pkg_downgrade 0.8.0); wait_runner; r1=$(runs_ok)
  runs_good "$r1" && [ "$rc" = 0 ]; record DOWNGRADE $? "package 0.9.1 -> 0.8.0 (Phase 2 tree, dabe590) rc=$rc after the undo: runner $(runner_user); runs: $r1; postinst: $(grep -c 'runner-user' "$RES/pkg-0.8.0.log") runner-user lines (the Phase 2 postinst knows no Phase 3)"
}
step_avc() { # dontaudit is off (semodule -DB), so stock-OS noise shows too; the criterion is no record naming a CronHub domain, binary or path
  if selinux_on; then
    local t0 tot since mine k
    t0=$(cat "$RES/t0")
    cat /var/log/audit/audit.log* 2>/dev/null | grep -E 'type=(AVC|USER_AVC|SELINUX_ERR)' > "$RES/avc-all.txt"
    tot=$(wc -l < "$RES/avc-all.txt")
    since=$(awk -v t="$t0" '{ match($0,/audit\(([0-9]+)/,m); if (m[1]+0 >= t) c++ } END {print c+0}' "$RES/avc-all.txt")
    awk -v t="$t0" '{ match($0,/audit\(([0-9]+)/,m); if (m[1]+0 >= t) print }' "$RES/avc-all.txt" | sed -E 's/.*denied +(\{[^}]*\}).*comm="([^"]*)".*scontext=([^ ]*) .*tclass=([^ ]*).*/\1 \2 \3 \4/' | sort | uniq -c | sort -rn > "$RES/avc-summary.txt"
    mine=$(grep -ciE 'webkit|cronhub|launcher|unconfined_service_t|python|labctl|p3cat|task-exec|lab-center|exec.sock|var_run_t.*webkit' "$RES/avc-all.txt")
    k=$(journalctl --no-pager 2>/dev/null | grep -c 'avc:  denied')
    ausearch --input-logs -m avc,user_avc,selinux_err > "$RES/ausearch.txt" 2>&1 || true
    journalctl --no-pager -k 2>/dev/null | grep -E 'avc: +denied' > "$RES/avc-journal.txt" 2>&1 || true
    grep -iE 'webkit|cronhub|launcher|unconfined_service_t|python|labctl|p3cat|task-exec|lab-center|exec.sock|var_run_t.*webkit' "$RES/ausearch.txt" > "$RES/avc-cronhub-matches.txt" 2>&1 || true
    [ "$mine" = 0 ]; record AVC $? "SELinux $(getenforce), dontaudit off (semodule -DB), auditd active; AVC/USER_AVC/SELINUX_ERR records in /var/log/audit/audit.log*: $tot, since the lab started: $since; records naming webkit|cronhub|launcher|unconfined_service_t|python|labctl|task-exec: $mine. The $since records are stock-OS inherited-state denials (siginh/rlimitinh/noatsecure of sshd, NetworkManager hooks, useradd/groupadd, net_admin of polkitd/tmpfiles): avc-summary.txt"
  else record AVC 2 "no SELinux on this guest"; fi
}

# ---------------------------------------------------------------- follow-up round: the e412a18 tree (#71 fix round), packages 1.0.0 .. 1.0.3
pkg_reinstall() { local v=$1 rc
  if [ "$KIND" = deb ]; then DEBIAN_FRONTEND=noninteractive apt-get install -y --reinstall "$PK/webkit-runner_${v}_amd64.deb" > "$RES/pkg-$v-re$2.log" 2>&1; rc=$?
  else dnf -y --disablerepo='*' reinstall "$PK/webkit-runner-$v-1.x86_64.rpm" > "$RES/pkg-$v-re$2.log" 2>&1; rc=$?; fi
  echo $rc
}
phase_now() { echo "runner=$(runner_user) CapBnd=$(status_of CapBnd) p2drop=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no) p3drop=$([ -e $UNITD/20-runner-user.conf ] && echo yes || echo no) user=$(getent passwd webkit-runner >/dev/null && echo yes || echo no) marker=$([ -e /etc/webkit-runner/runner-user.disabled ] && echo yes || echo no)"; }
LGD=/etc/systemd/system/cronhub-task-launcher.service.d/20-runner-group.conf
step_fresh() { # B1 and N5: a FRESH host (no earlier package, no units) with catalog entries and a runner.json; installs 1.0.0, starts the runner by hand, then upgrades to 1.0.1
  local rc1 rc2 n a b ds
  catalog_setup   # runner.json has a catalog entry; /usr/local/libexec/lab/p3cat
  [ ! -e /usr/local/bin/webkit-runner ] && [ ! -e /etc/systemd/system/webkit-runner.service ]; local fresh=$?
  rc1=$(pkg_install 1.0.0); ds=$(dpkg -s webkit-runner 2>/dev/null | grep '^Status' | tr '\n' ' ')
  a=$(phase_now); local m1; m1=$(ls /etc/webkit-runner/container 2>&1 | head -1)
  systemctl enable --now webkit-runner.service >/dev/null 2>&1; wait_runner; local w=$?
  local r1; r1=$(runs_ok)
  [ "$fresh" = 0 ] && [ "$rc1" = 0 ] && [ "$w" = 0 ] && [[ $(phase_now) == "runner=root CapBnd=0000000000000000 p2drop=yes"* ]] && runs_good "$r1"
  record B1-FRESH-INSTALL $? "fresh host (no binary, no unit before; catalog entry in runner.json): install 1.0.0 rc=$rc1 ($ds); right after postinst: $a; N5 container marker /etc/webkit-runner/container: '$m1' (absent on a VM) and the postinst flipped Phase 2 (flip_gate read setup's verdict); runner started by hand: ready=$w, $(phase_now); runs: $r1; postinst lines: $(grep -E 'flip|Phase|container' "$RES/pkg-1.0.0.log" | cut -c1-160 | tr '\n' '|')"
  local t2; t2=$(date +%s); rc2=$(pkg_install 1.0.1); wait_runner; n=$(starts_since "$t2"); b=$(runs_ok)
  [ "$rc2" = 0 ] && [ "$n" = 1 ] && [[ $(phase_now) == "runner=webkit-runner CapBnd=0000000000000000 p2drop=yes p3drop=yes user=yes"* ]] && [ "$(stat -c %a:%U:%G /run/webkit-runner)" = "2750:webkit-runner:root" ] && runs_good "$b"
  record B1-FRESH-UP2 $? "second upgrade 1.0.0 -> 1.0.1 rc=$rc2: runner restarts=$n, $(phase_now), /run/webkit-runner=$(stat -c '%a %U:%G' /run/webkit-runner); runs: $b"
}
step_reset2() { # back to Phase 1 (0.5.0, in-process catalog model, WITH the catalog entry), clean user/markers
  systemctl stop webkit-runner.service
  webkit-runner setup --runner-user --undo --config $CFG >> "$RES/steps.log" 2>&1; webkit-runner setup --catalog-launcher --undo --no-restart --config $CFG >> "$RES/steps.log" 2>&1
  systemctl stop webkit-runner.service; chown -R root:root /var/lib/webkit-runner; chmod 0700 /var/lib/webkit-runner
  rm -f /etc/webkit-runner/container /etc/webkit-runner/runner-user.disabled; userdel webkit-runner 2>/dev/null; groupdel webkit-runner 2>/dev/null
  write_config ""; catalog_setup
  local rc; rc=$(pkg_downgrade 0.5.0); systemctl restart cronhub-task-launcher.service; systemctl start webkit-runner.service; wait_runner
  record RESET2 $([ "$rc" = 0 ] && [ "$(runner_user)" = root ] && [ "$(status_of CapBnd)" = 00000000000000e0 ]; echo $?) "Phase 1 host with a catalog entry: 0.5.0 rc=$rc, $(phase_now); entry in runner.json: $(grep -c '"c.p3"' $CFG); dropins: $(ls $UNITD | tr '\n' ' ')"
}
step_f2() { # F2: Phase 1 host WITH catalog entries straight to the e412a18 tree
  local t1 rc ds n r rc2 n2
  t1=$(date +%s); rc=$(pkg_install 1.0.2); ds=$(dpkg -s webkit-runner 2>/dev/null | grep '^Status' | tr '\n' ' '); wait_runner; n=$(starts_since "$t1"); r=$(runs_ok)
  [ "$rc" = 0 ] && [[ $ds == *"install ok installed"* || $KIND = rpm ]] && [[ $(phase_now) == "runner=root CapBnd=0000000000000000 p2drop=yes p3drop=no user=no"* ]] && runs_good "$r"
  record F2-UP1 $? "Phase 1 host with a catalog entry, 0.5.0 -> 1.0.2: rc=$rc, dpkg: $ds, restarts=$n, $(phase_now); runs: $r; postinst: $(grep -E 'refus|flip|Phase|fail' "$RES/pkg-1.0.2.log" | cut -c1-170 | tr '\n' '|')"
  local t2; t2=$(date +%s); rc2=$(pkg_install 1.0.3); wait_runner; n2=$(starts_since "$t2"); r=$(runs_ok)
  [ "$rc2" = 0 ] && [ "$n2" = 1 ] && [[ $(phase_now) == "runner=webkit-runner CapBnd=0000000000000000 p2drop=yes p3drop=yes user=yes"* ]] && runs_good "$r"
  record F2-UP2 $? "next upgrade 1.0.2 -> 1.0.3 rc=$rc2: restarts=$n2, $(phase_now); runs: $r"
}
step_hidepid2() { # F1: gid exemption with the launcher drop-in; undo removes it; plain hidepid=2; then re-enable Phase 3
  local gid r1 dropin gstat jn r2 plain msg crc
  gid=$(getent group webkit-runner | cut -d: -f3); dropin=$([ -e $LGD ] && echo present || echo ABSENT); gstat=$(cat $LGD 2>/dev/null | tr '\n' ' ')
  mount -o remount,hidepid=2,gid=$gid /proc; systemctl restart cronhub-task-launcher.service; systemctl restart webkit-runner.service; wait_runner; r1=$(runs_ok)
  jn=$(journalctl -u cronhub-task-launcher -u webkit-runner --since '-4min' --no-pager -o cat | grep -c 'peer_refused')
  runs_good "$r1" && [ "$dropin" = present ]
  record F1-GID-EXEMPTION $? "Phase 3, $(findmnt -no OPTIONS /proc): 20-runner-group.conf $dropin ($gstat); launcher+runner restarted: $r1; peer_refused lines in 4 min: $jn"
  mount -o remount,hidepid=0,gid=0 /proc; systemctl restart cronhub-task-launcher.service; systemctl restart webkit-runner.service; wait_runner
  mount -o remount,hidepid=2 /proc; systemctl restart webkit-runner.service; sleep 4
  msg=$(journalctl -u webkit-runner.service --since '-1min' --no-pager -o cat | grep -i 'proc_hidepid' | tail -1 | cut -c1-260); webkit-runner setup --runner-user --check --config $CFG > "$RES/hidepid2-check.txt" 2>&1; crc=$?
  # a runner with a procfs of its own (systemd 247+, kernel 5.8+; finding F3) is not affected: then no message and a passing check are right
  local own; own=$(awk '$5=="/proc"' /proc/$(runner_pid)/mountinfo | grep -q hidepid && echo no || echo yes)
  if [ "$own" = yes ]; then [ -z "$msg" ] && [ "$crc" = 0 ]; else [ -n "$msg" ] && [ "$crc" != 0 ]; fi
  record F1-PLAIN $? "runner has a procfs of its own: $own (yes: no message and check rc 0 expected; no: message and rc != 0). plain $(findmnt -no OPTIONS /proc): runner journal: '$msg'; setup --runner-user --check rc=$crc: $(grep -i hidepid "$RES/hidepid2-check.txt" | head -1 | cut -c1-200)"
  mount -o remount,hidepid=0,gid=0 /proc; systemctl restart webkit-runner.service; wait_runner
  log webkit-runner setup --runner-user --undo --config $CFG; wait_runner
  local gone la; gone=$([ -e $LGD ] && echo STILL-THERE || echo gone); la=$(systemctl is-active cronhub-task-launcher.service cronhub-task-launcher.socket | tr '\n' ' '); r2=$(runs_ok)
  [ "$gone" = gone ] && runs_good "$r2"; record F1-UNDO $? "after setup --runner-user --undo: 20-runner-group.conf $gone; launcher/socket active: $la; $(phase_now); runs: $r2"
  log webkit-runner setup --runner-user --config $CFG; systemctl restart webkit-runner.service; wait_runner
}
step_hidepid3() { # follow-up of F1-PLAIN on systemd >= 247: does the host's plain hidepid=2 reach the runner at all? Observation plus the real outcome (runs)
  local mi_host mi_run r crc p
  mount -o remount,hidepid=2,gid=0 /proc; systemctl restart cronhub-task-launcher.service; systemctl restart webkit-runner.service; wait_runner; r=$(runs_ok)
  p=$(runner_pid); mi_host=$(awk '$5=="/proc"' /proc/self/mountinfo | cut -c1-200); mi_run=$(awk '$5=="/proc"' /proc/$p/mountinfo | cut -c1-200)
  webkit-runner setup --runner-user --check --config $CFG > "$RES/hidepid3-check.txt" 2>&1; crc=$?
  mount -o remount,hidepid=0,gid=0 /proc; systemctl restart cronhub-task-launcher.service; systemctl restart webkit-runner.service; wait_runner
  runs_good "$r"; record F1-PLAIN-NS $? "plain hidepid=2 on $(uname -r) systemd $(systemctl --version | awk 'NR==1{print $2}'): host /proc line: '$mi_host'; the runner's own /proc line: '$mi_run'; setup --runner-user --check rc=$crc; runs with the runner and launcher restarted under that mount: $r; which sandbox property gives a unit a fresh /proc: hidepid3-sandbox-probe.txt (step sandbox-probe)"
}
step_hidepid4() { # F3 fix (#94, #95), on a host whose units have a procfs of their own (systemd 247+, kernel 5.8+): plain host hidepid=2 no longer blocks Phase 3
  local out=$RES/hidepid4.txt mi c1 c2 c3 f1 f2 u1 r r2 lp d=/etc/systemd/system/webkit-runner.service.d/90-lab-protectproc.conf
  chk() { echo "--- $1" >> "$out"; webkit-runner setup --runner-user --check --config $CFG >> "$out" 2>&1; echo $?; }
  : > "$out"; mount -o remount,hidepid=2,gid=0 /proc; systemctl restart cronhub-task-launcher.service webkit-runner.service; wait_runner; mi=$(findmnt -no OPTIONS /proc)
  c1=$(chk "plain hidepid=2, runner and launcher running")
  systemctl stop cronhub-task-launcher.service; lp=$(systemctl show -p MainPID --value cronhub-task-launcher.service); c2=$(chk "launcher stopped (MainPID=$lp)")
  # negative: a unit that hides /proc itself must still fail
  printf '[Service]\nProtectProc=invisible\n' > $d; systemctl daemon-reload; c3=$(chk "runner unit with ProtectProc=invisible"); rm -f $d; systemctl daemon-reload
  [ "$c1" = 0 ] && [ "$c2" = 0 ] && [ "$c3" != 0 ]
  record F3-CHECK $? "$(uname -r) systemd $(systemctl --version | awk 'NR==1{print $2}'), host /proc $mi: --check rc running=$c1, launcher stopped=$c2 (expected 0 0); with ProtectProc=invisible on the runner=$c3 (expected non-zero): hidepid4.txt"
  # the flip by hand and by the package under plain hidepid=2
  log webkit-runner setup --runner-user --undo --config $CFG; wait_runner; u1=$(runner_user)
  echo "--- setup --runner-user (flip under hidepid=2)" >> "$out"; webkit-runner setup --runner-user --config $CFG >> "$out" 2>&1; f1=$?; wait_runner; r=$(runs_ok); local u2; u2=$(runner_user)
  log webkit-runner setup --runner-user --undo --config $CFG; wait_runner; rm -f /etc/webkit-runner/runner-user.disabled
  f2=$(pkg_reinstall 1.0.3 hp4); wait_runner; r2=$(runs_ok)
  [ "$u1" = root ] && [ "$f1" = 0 ] && [ "$u2" = webkit-runner ] && runs_good "$r" && [ "$f2" = 0 ] && [ "$(runner_user)" = webkit-runner ] && runs_good "$r2"
  record F3-FLIP $? "plain hidepid=2 ($(findmnt -no OPTIONS /proc)): from Phase 2 (runner $u1) setup --runner-user rc=$f1, runner $u2, runs: $r; again from Phase 2 by the package (1.0.3 re-run) rc=$f2, runner $(runner_user), runs: $r2"
  mount -o remount,hidepid=0,gid=0 /proc; systemctl restart cronhub-task-launcher.service webkit-runner.service; wait_runner
}
step_hidepid5() { # check (g) of the launcher against what the launcher does: ProtectProc= on the launcher unit, launcher and socket stopped for the check
  local out=$RES/hidepid5.txt m c r bad=0 sum="" ld=/etc/systemd/system/cronhub-task-launcher.service.d/90-lab-protectproc.conf
  [[ $(phase_now) == *"runner=webkit-runner"* ]] || { log webkit-runner setup --runner-user --config $CFG; wait_runner; }
  : > "$out"; mkdir -p "$(dirname $ld)"
  for m in default invisible ptraceable; do
    printf '[Service]\nProtectProc=%s\n' $m > $ld; systemctl daemon-reload
    systemctl stop cronhub-task-launcher.socket cronhub-task-launcher.service; echo "--- launcher ProtectProc=$m, MainPID=$(systemctl show -p MainPID --value cronhub-task-launcher.service)" >> "$out"
    webkit-runner setup --runner-user --check --config $CFG >> "$out" 2>&1; c=$?
    systemctl reset-failed cronhub-task-launcher.socket cronhub-task-launcher.service; systemctl start cronhub-task-launcher.socket; systemctl restart webkit-runner.service
    # no wait_runner here: a runner that its launcher refuses never offers managed_script/1
    for _ in $(seq 1 6); do $CTLPY wait-heartbeat "'managed_script/1' in caps" 5 >/dev/null 2>&1 && break; done; r=$(runs_ok); echo "runs: $r" >> "$out"
    # the verdict must match the behaviour: check rc 0 exactly when the launcher accepts the runner
    if runs_good "$r"; then [ $c = 0 ] || bad=1; sum="$sum $m: check rc=$c, runs good;"; else [ $c != 0 ] || bad=1; sum="$sum $m: check rc=$c, runs refused;"; fi
  done
  rm -f $ld; systemctl daemon-reload; systemctl stop cronhub-task-launcher.service; systemctl restart webkit-runner.service; wait_runner; r=$(runs_ok); runs_good "$r" || bad=1
  record F3-LAUNCHER $bad "check verdict against real runs, ProtectProc= on the launcher unit:$sum drop-in removed: $r"
}
step_sandbox_probe() { # which unit sandbox property gives a service its own procfs instance (and so hides the host's hidepid from it)
  mount -o remount,hidepid=2,gid=0 /proc
  { echo "host: $(grep -E ' / /proc ' /proc/self/mountinfo | cut -c1-140)"
    for p in ProtectSystem=strict ProtectKernelTunables=yes ProtectKernelLogs=yes ProtectControlGroups=yes ProtectKernelModules=yes ProtectHome=yes PrivateTmp=yes; do
      echo "$p: $(systemd-run --quiet --wait --pipe -p $p sh -c 'grep -E " / /proc " /proc/self/mountinfo' 2>&1 | cut -c1-140)"; done; } > "$RES/hidepid3-sandbox-probe.txt"
  mount -o remount,hidepid=0,gid=0 /proc
}
step_n4() { # N2: rollback sticks across an upgrade, an explicit setup --runner-user lifts it
  local mk mkst rc msg r
  [[ $(phase_now) == *"runner=webkit-runner"* ]] || { log webkit-runner setup --runner-user --config $CFG; systemctl restart webkit-runner.service; wait_runner; }
  log webkit-runner setup --runner-user --undo --config $CFG; wait_runner
  mk=$([ -e /etc/webkit-runner/runner-user.disabled ] && echo present || echo ABSENT); mkst=$(stat -c '%a %U:%G' /etc/webkit-runner/runner-user.disabled 2>&1)
  rc=$(pkg_reinstall 1.0.3 1); wait_runner; msg=$(grep -c 'runner-user flip skipped: the operator rolled Phase 3 back' "$RES/pkg-1.0.3-re1.log"); r=$(runs_ok)
  [ "$mk" = present ] && [ "$rc" = 0 ] && [ "$msg" = 1 ] && [[ $(phase_now) == "runner=root"*"p3drop=no user=yes marker=yes" ]] && runs_good "$r"
  record N2-STICKS $? "after --undo: runner-user.disabled $mk ($mkst); package re-run (1.0.3 reinstall) rc=$rc: skip message count=$msg, $(phase_now); runs: $r"
  log webkit-runner setup --runner-user --config $CFG; systemctl restart webkit-runner.service; wait_runner; r=$(runs_ok)
  [[ $(phase_now) == "runner=webkit-runner"*"p3drop=yes user=yes marker=no" ]] && runs_good "$r"
  record N2-LIFTED $? "explicit setup --runner-user: $(phase_now); runs: $r"
}
for s in "${STEPS[@]}"; do "step_${s//-/_}"; done
