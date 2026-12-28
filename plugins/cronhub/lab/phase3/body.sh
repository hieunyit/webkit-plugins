# LAB ONLY: the Phase 3 proofs (runner as the non-root user webkit-runner). Sourced by lab/phase3/proofs.sh (containers) and
# appended by lab/vm/run-proofs.sh (VMs). Needs from the caller: RES, BIN (webkit-runner, webkit-runner.service), P3
# (lab/phase3), P3U (lab/units), and the helpers want and record (id exit-status evidence).
#
# Three kinds of result, never mixed up:
#   BASE-*   observed on the CURRENT product unit and on the Phase 2 unit ("before" columns). Runs today.
#   *-FIX    the same probes from a Phase 3 FIXTURE unit (lab/units/webkit-runner.service.d/20-runner-user.conf, a stand-in
#            written from the ADR). It proves the systemd and kernel facts the design relies on; it is NOT proof of the product.
#   others   product proofs. They skip with "SKIP: needs 3A/3B/3C" until the runner has the feature (feature gates below).
set -u
P3=${P3:-/opt/lab-p3}; P3U=${P3U:-/opt/lab-p3-units}
skip() { # id reason
  python3 - "$1" "$2" >> "$RES/proofs.jsonl" <<'EOF'
import json, sys
print(json.dumps({"proof": sys.argv[1], "pass": None, "skip": sys.argv[2]}))
EOF
  echo "[SKIP] $1: SKIP: $2"
}
# ---- feature gates: by what the binary offers, never by version
feat_runner_user() { # setup --runner-user exists (3C): positive match only; any other outcome means "not there" (SKIP)
  local h c; h=$(webkit-runner setup --help 2>&1 || true)
  grep -q -- 'runner-user' <<<"$h" && ! grep -qi 'not defined' <<<"$h" && return 0
  c=$(webkit-runner setup --runner-user --check --config /etc/webkit-runner/runner.json 2>&1 || true)
  grep -qiE 'runner[- ]user' <<<"$c" && ! grep -qiE 'not defined|unknown|usage:' <<<"$c"
}
feat_migrate() { webkit-runner migrate-state --help 2>&1 | grep -qE -- "-+to-user"; }
NEED="needs 3A/3B/3C (runner has no setup --runner-user)"
NEED_MIG="needs 3A/3B/3C (runner has no migrate-state)"

# ---- identities and fixtures
# the account the package would create (postinst, README 'Prerequisites'): setup --runner-user refuses a home directory other than /nonexistent
id webkit-runner >/dev/null 2>&1 || useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin webkit-runner
id labuser >/dev/null 2>&1 || useradd -m -s /bin/sh labuser
getent group docker >/dev/null || groupadd docker
mkdir -p /srv/lab-work; chmod 0777 /srv/lab-work
install -m 0600 -o labuser -g labuser /dev/null /srv/lab-work/userfile
[ -e /etc/ssh/ssh_host_ed25519_key ] || { install -d -m 0755 /etc/ssh; printf 'LAB-DUMMY-NOT-A-KEY\n' > /etc/ssh/ssh_host_ed25519_key; chmod 0600 /etc/ssh/ssh_host_ed25519_key; P3_DUMMYKEY=1; }
[ -e /etc/shadow ] || { : > /etc/shadow; chmod 0640 /etc/shadow; }
systemd-run -q --unit lab-p3-userproc --uid=labuser sleep 3000 >/dev/null 2>&1
systemd-run -q --unit lab-p3-rootproc sleep 3000 >/dev/null 2>&1
systemd-run -q --unit lab-p3-docksock -p Group=docker python3 "$P3/listener.py" /run/docker.sock >/dev/null 2>&1
for _ in $(seq 1 20); do [ -S /run/docker.sock ] && break; sleep 0.25; done
chown root:docker /run/docker.sock 2>/dev/null; chmod 0660 /run/docker.sock 2>/dev/null
UPID=$(systemctl show -p MainPID --value lab-p3-userproc.service); RPID=$(systemctl show -p MainPID --value lab-p3-rootproc.service)

# SIGRTMIN+22 sets systemd's log level to debug, +23 restores info (bash's kill does not know RTMIN+N on every distro)
restore_loglevel() { python3 -c 'import os,signal; os.kill(1, signal.SIGRTMIN+23)'; sleep 1; }

# ---- probe units: a copy of a runner unit with the probe as ExecStart (same user, bounding set, mounts, seccomp)
mkprobe() { # name dropin-source-dir-or-empty   (base unit = $BIN/webkit-runner.service)
  local n=$1 d=${2:-}
  sed -e 's#^ExecStart=.*#ExecStart=/usr/bin/python3 /opt/lab-p3/probe3.py $PROBE_ARGS#' -e 's/^Type=exec/Type=oneshot/' \
      -e '/^Restart/d' -e '/^RuntimeDirectory/d' -e 's/^StateDirectory=.*/StateDirectory=lab-probe/' \
      "$BIN/webkit-runner.service" > "/etc/systemd/system/$n.service"
  rm -rf "/etc/systemd/system/$n.service.d"
  if [ -n "$d" ]; then mkdir -p "/etc/systemd/system/$n.service.d"; cp "$d"/*.conf "/etc/systemd/system/$n.service.d/"; fi
  systemctl daemon-reload
}
runprobe() { # unit args... -> prints the PROBE json (empty when the unit failed to start)
  local u=$1; shift
  systemctl set-environment PROBE_ARGS="$*"; systemctl reset-failed "$u.service" 2>/dev/null
  systemctl start "$u.service" >/dev/null 2>&1
  if ! journalctl -u "$u.service" -o cat --no-pager | grep -q '^PROBE '; then sleep 2; systemctl reset-failed "$u.service" 2>/dev/null; systemctl start "$u.service" >/dev/null 2>&1; fi  # one retry: seen once on Rocky 8 after the SIGRTMIN+22 probe
  journalctl -u "$u.service" -o cat --no-pager | grep '^PROBE ' | tail -1 | cut -c7-
  systemctl is-failed --quiet "$u.service" && journalctl -u "$u.service" -o cat --no-pager | tail -8 >&2   # to proofs.log
  systemctl unset-environment PROBE_ARGS
}
# verdict stage json -> prints mismatches (empty = all as expected). Stages: P1 current unit, P2 Phase 2 unit, P3 Phase 3 unit.
verdict() {
  python3 - "$1" "$2" <<'EOF'
import json, sys
stage, raw = sys.argv[1], sys.argv[2]
if not raw: print("probe unit did not start"); sys.exit()
d = json.loads(raw); p = d["probes"]; bad = []
A = {"kill0_pid1", "kill0_root_process", "connect_docker_sock", "read_ssh_host_key", "read_shadow"}  # allowed in P1/P2
D = {"connect_bus", "connect_systemd_private", "connect_bus_via_proc_root", "open_w_rootfile_via_proc_root", "open_w_userfile_via_proc_root", "chmod_u_s_statefile"}
def ok(v): return v == "ok" or v.startswith("ok")
for k, v in p.items():
    if k == "connect_journal_varlink" and stage != "P3": continue  # informational: root may connect (ENOENT on Rocky 8)
    if k == "kill0_all_minus1" or (k == "read_shadow" and stage != "P3"): continue  # kill(-1,0): reaches own uid only, informational;  # shadow is mode 0000 on RHEL (EACCES even for root without DAC override): informational
    want_allowed = stage in ("P1", "P2") and k in A
    got = ok(v) and not (k.startswith("connect_") and "error" in v)
    if got != want_allowed: bad.append("%s=%s (expected %s)" % (k, v, "allowed" if want_allowed else "denied"))
caps0 = "0000000000000000"
if stage == "P1" and d["CapBnd"] != "00000000000000e0": bad.append("CapBnd=%s (expected SETUID SETGID KILL = e0)" % d["CapBnd"])
if stage == "P2" and (d["CapBnd"] != caps0 or d["uid"] != 0): bad.append("CapBnd=%s uid=%s (expected 0 and uid 0)" % (d["CapBnd"], d["uid"]))
if stage == "P3":
    for k in ("CapBnd", "CapEff", "CapPrm"):
        if d[k] != caps0: bad.append("%s=%s (expected 0)" % (k, d[k]))
    if d["uid"] == 0: bad.append("uid 0")
    if d["NoNewPrivs"] != "1": bad.append("NoNewPrivs=" + d["NoNewPrivs"])
    if d["Seccomp"] != "2": bad.append("Seccomp=" + d["Seccomp"])
print("; ".join(bad))
EOF
}
brief() { python3 - "$1" <<'EOF'
import json, sys
d = json.loads(sys.argv[1]) if sys.argv[1] else {}
p = d.get("probes", {})
print("uid=%s CapBnd=%s CapEff=%s NoNewPrivs=%s Seccomp=%s %s" % (d.get("uid"), d.get("CapBnd"), d.get("CapEff"), d.get("NoNewPrivs"), d.get("Seccomp"), " ".join("%s=%s" % kv for kv in sorted(p.items()))))
EOF
}
PROBE_COMMON="all --root-pid $RPID --user-pid $UPID --journal --statefile /var/lib/lab-probe/suidfile"
save() { printf '%s\n' "$2" > "$RES/probe-$1.json"; }

# ---------------------------------------------------------------- BASE-P1, BASE-P2 (run now): the "before" columns
if want BASE-P1; then
  mkprobe lab-p3-cur ""; j=$(runprobe lab-p3-cur $PROBE_COMMON); save base-p1 "$j"
  v=$(verdict P1 "$j"); [ -z "$v" ]; record BASE-P1 $? "current product unit (CapabilityBoundingSet=SETUID SETGID KILL, uid 0): ${v:-all as expected}; $(brief "$j")"
fi
if want BASE-P2; then
  mkdir -p /tmp/p2d; printf '[Service]\nCapabilityBoundingSet=\n' > /tmp/p2d/10-catalog-launcher.conf
  mkprobe lab-p3-p2 /tmp/p2d; j=$(runprobe lab-p3-p2 $PROBE_COMMON); save base-p2 "$j"
  v=$(verdict P2 "$j"); [ -z "$v" ]; record BASE-P2 $? "Phase 2 unit (empty CapabilityBoundingSet=, uid 0): ${v:-all as expected}; $(brief "$j")"
fi

# the product proofs start from a Phase 2 host (setup --runner-user checks for the 10-catalog-launcher.conf drop-in and its effect)
CFG=/etc/webkit-runner/runner.json
phase2_up() {
  [ -e /etc/systemd/system/webkit-runner.service.d/10-catalog-launcher.conf ] && return 0
  { echo "== setup --catalog-launcher"; webkit-runner setup --catalog-launcher --config $CFG 2>&1; echo "rc=$?"; } >> "$RES/setup.log"
  sleep 3
}
# ---------------------------------------------------------------- F3, F4, L-255: Phase 3 unit (fixture now, product when 3C exists)
p3_probe() { # tag dropin-dir
  mkprobe "lab-p3-$1" "$2"; runprobe "lab-p3-$1" $PROBE_COMMON --pid1-sig 22; restore_loglevel
}
if want F3-FIX || want F4-FIX || want L255-FIX; then
  jf=$(p3_probe fix "$P3U/webkit-runner.service.d"); save p3-fixture "$jf"; vf=$(verdict P3 "$jf")
  want F3-FIX && { [ -z "$vf" ]; record F3-FIX $? "FIXTURE Phase 3 unit (User=webkit-runner, empty bounding set): privileged probes denied (docker.sock, ssh host key, shadow, bus, proc-root routes, journal connect-only). ${vf:-all denied}; $(brief "$jf")"; }
  want F4-FIX && { k0=$(python3 -c 'import json,sys; p=json.loads(sys.argv[1])["probes"]; print(p.get("kill0_pid1"), p.get("kill_pid1_rtmin22"), p.get("kill0_root_process"))' "${jf:-null}" 2>/dev/null)
    [ "$k0" = "EPERM EPERM EPERM" ]; record F4-FIX $? "FIXTURE Phase 3 unit: kill(1,0) kill(1,SIGRTMIN+22; sent only after the EPERM) kill(root fixture,0) = $k0 (expected EPERM x3)"; }
  want L255-FIX && { c=$(python3 -c 'import json,sys; d=json.loads(sys.argv[1]); print(d["uid"],d["CapBnd"],d["CapEff"],d["CapPrm"],d["NoNewPrivs"],d["Seccomp"])' "${jf:-null}" 2>/dev/null)
    [ "$c" = "$(id -u webkit-runner) 0000000000000000 0000000000000000 0000000000000000 1 2" ]; record L255-FIX $? "FIXTURE: User=webkit-runner with an empty bounding set starts and shows uid CapBnd CapEff CapPrm NoNewPrivs Seccomp = $c on $(systemctl --version | head -1)"; }
fi
if want F3 || want F4 || want L255; then
  if feat_runner_user; then
    # product: install the real Phase 3 unit text (setup --runner-user), then probe a copy of it
    phase2_up
    { echo "== setup --runner-user --no-restart"; webkit-runner setup --runner-user --config $CFG --no-restart 2>&1; echo "rc=$?"; } >> "$RES/setup.log"
    jp=$(p3_probe prod /etc/systemd/system/webkit-runner.service.d); save p3-product "$jp"; vp=$(verdict P3 "$jp")
    want F3 && { [ -z "$vp" ]; record F3 $? "PRODUCT Phase 3 unit: ${vp:-all denied}; $(brief "$jp")"; }
    want F4 && { k=$(python3 -c 'import json,sys; p=json.loads(sys.argv[1])["probes"]; print(p.get("kill0_pid1"), p.get("kill_pid1_rtmin22"), p.get("kill0_root_process"))' "$jp" 2>/dev/null); [ "$k" = "EPERM EPERM EPERM" ]; record F4 $? "PRODUCT Phase 3 unit kill(1,0) kill(1,RTMIN+22) kill(root,0) = $k"; }
    want L255 && { c=$(python3 -c 'import json,sys; d=json.loads(sys.argv[1]); print(d["CapBnd"],d["CapEff"],d["NoNewPrivs"],d["Seccomp"])' "$jp" 2>/dev/null); [ "$c" = "0000000000000000 0000000000000000 1 2" ]; record L255 $? "PRODUCT Phase 3 unit caps/flags: $c"; }
  else want F3 && skip F3 "$NEED"; want F4 && skip F4 "$NEED"; want L255 && skip L255 "$NEED"; fi
fi

# ---------------------------------------------------------------- SOCK: exec socket permission matrix
try_connect() { # path then systemd-run properties...
  local path=$1; shift; local pr=(); for x in "$@"; do pr+=(-p "$x"); done
  systemd-run -q --pipe --wait --collect "${pr[@]}" /usr/bin/python3 "$P3/connect.py" "$path" 2>&1 | grep '^CONNECT' | awk '{print $3}'
}
sock_matrix() { # dir socket -> prints evidence, returns 0 when as the ADR says
  local d=$1 s=$2 st ss helper lab full
  st=$(stat -c '%a %U:%G' "$d"); ss=$(stat -c '%a %U:%G' "$s" 2>/dev/null || echo missing)
  helper=$(try_connect "$s" "CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_WAKE_ALARM")   # non-root task unit helper: uid 0, no DAC override
  lab=$(try_connect "$s" User=labuser)
  full=$(try_connect "$s")                                                                  # root with the default full capability set
  echo "dir=$d $st socket=$ss helper(uid0, bounded)=$helper labuser=$lab other-root-service=$full (its refusal comes from the peer check, not DAC)"
  [ "$st" = "2750 webkit-runner:root" ] && [ "$ss" = "660 webkit-runner:root" ] && [ "$helper" = ok ] && [ "$lab" = EACCES ] && [ "$full" = ok ]
}
UNITD=/etc/systemd/system/webkit-runner.service.d
runner_user_now() { ps -o user= -p "$(systemctl show -p MainPID --value webkit-runner.service)" 2>/dev/null | tr -d ' '; }
wait_runner() { for _ in $(seq 1 40); do [ "$(systemctl is-active webkit-runner.service)" = active ] && [ -n "$(runner_user_now)" ] && return 0; sleep 1; done; return 1; }
slog() { { echo "== $*"; "$@" 2>&1; echo "rc=$?"; } >> "$RES/setup.log"; }
p3_up() { phase2_up; [ -e $UNITD/20-runner-user.conf ] || slog webkit-runner setup --runner-user --config $CFG; systemctl is-active -q webkit-runner.service || systemctl start webkit-runner.service; wait_runner; }
p3_down() { [ -e $UNITD/20-runner-user.conf ] && slog webkit-runner setup --runner-user --undo --config $CFG; return 0; }
to_phase2() { p3_down; phase2_up; systemctl is-active -q webkit-runner.service || systemctl start webkit-runner.service; wait_runner; }
to_phase1() { p3_down; [ -e $UNITD/10-catalog-launcher.conf ] && slog webkit-runner setup --catalog-launcher --undo --config $CFG; systemctl is-active -q webkit-runner.service || systemctl start webkit-runner.service; wait_runner; }
if want SOCK-FIX; then
  systemctl stop webkit-runner.service; [ ! -e /etc/tmpfiles.d/webkit-runner.conf ] || mv /etc/tmpfiles.d/webkit-runner.conf /tmp/p3-tmpfiles.saved   # the fixture needs the socket path free
  rm -rf /run/webkit-runner
  install -m 0644 "$P3U/tmpfiles.d/webkit-runner.conf" /etc/tmpfiles.d/webkit-runner.conf; systemd-tmpfiles --create /etc/tmpfiles.d/webkit-runner.conf
  systemd-run -q --unit lab-p3-execsock -p User=webkit-runner python3 "$P3/listener.py" /run/webkit-runner/exec.sock >/dev/null 2>&1
  for _ in $(seq 1 20); do [ -S /run/webkit-runner/exec.sock ] && break; sleep 0.25; done
  e=$(sock_matrix /run/webkit-runner /run/webkit-runner/exec.sock); record SOCK-FIX $? "FIXTURE (tmpfiles 2750 + stand-in listener as webkit-runner): $e"
  systemctl stop lab-p3-execsock.service 2>/dev/null; rm -f /etc/tmpfiles.d/webkit-runner.conf; rm -rf /run/webkit-runner
  [ ! -e /tmp/p3-tmpfiles.saved ] || mv /tmp/p3-tmpfiles.saved /etc/tmpfiles.d/webkit-runner.conf
  systemd-tmpfiles --create 2>/dev/null; systemctl start webkit-runner.service
fi
if want SOCK; then
  if feat_runner_user; then
    p3_up; systemd-tmpfiles --create 2>/dev/null; systemctl restart webkit-runner.service; wait_runner; sleep 2
    e=$(sock_matrix /run/webkit-runner /run/webkit-runner/exec.sock); record SOCK $? "PRODUCT runner under the Phase 3 unit: $e"
  else skip SOCK "$NEED"; fi
fi

# ---------------------------------------------------------------- STATE: StateDirectory= recursive chown skip (finding 0.1)
if want STATE-FIX; then
  sd=/var/lib/lab-p3-state; rm -rf "$sd"
  printf '[Service]\nType=oneshot\nUser=webkit-runner\nStateDirectory=lab-p3-state\nExecStart=/bin/true\n' > /etc/systemd/system/lab-p3-state-user.service
  printf '[Service]\nType=oneshot\nStateDirectory=lab-p3-state\nExecStart=/bin/true\n' > /etc/systemd/system/lab-p3-state-root.service
  systemctl daemon-reload
  systemctl start lab-p3-state-user.service; o1=$(stat -c %U "$sd")
  touch "$sd/rootfile"; mkdir "$sd/sub"; touch "$sd/sub/rootfile2"; install -o webkit-runner -g webkit-runner -m 0600 /dev/null "$sd/runnerfile"
  chown root:root "$sd/rootfile" "$sd/sub" "$sd/sub/rootfile2"
  systemctl start lab-p3-state-user.service
  o2="top=$(stat -c %U "$sd") rootfile=$(stat -c %U "$sd/rootfile") sub/rootfile2=$(stat -c %U "$sd/sub/rootfile2")"
  systemctl start lab-p3-state-root.service
  o3="top=$(stat -c %U "$sd") rootfile=$(stat -c %U "$sd/rootfile") runnerfile=$(stat -c %U "$sd/runnerfile")"
  [ "$o1" = webkit-runner ] && [ "$o2" = "top=webkit-runner rootfile=root sub/rootfile2=root" ] && [ "$o3" = "top=root rootfile=root runnerfile=root" ]
  record STATE-FIX $? "$(systemctl --version | head -1): fresh dir -> $o1; after a root-created file/subdir inside the runner-owned top and a restart (shortcut: nothing re-chowned) -> $o2; back under a unit without User= (recursive chown to root) -> $o3"
  rm -rf "$sd" /etc/systemd/system/lab-p3-state-*.service
fi
if want STATE-REFUSE; then
  if feat_runner_user; then
    p3_up; sd=/var/lib/webkit-runner; systemctl stop webkit-runner.service
    touch "$sd/lab-root-created"; chown root:root "$sd/lab-root-created"; systemctl start webkit-runner.service; sleep 5
    st=$(systemctl is-active webkit-runner.service); lg=$(journalctl -u webkit-runner.service -o cat --no-pager | grep -i 'lab-root-created' | tail -1)
    own=$(stat -c %U "$sd/lab-root-created")
    [ "$own" = root ] && [ "$st" != active ] && [ -n "$lg" ]; record STATE-REFUSE $? "root-created file stays $own; runner is $st and names it: '$lg'"
    systemctl stop webkit-runner.service; rm -f "$sd/lab-root-created"; systemctl reset-failed webkit-runner.service; systemctl start webkit-runner.service; wait_runner
  else skip STATE-REFUSE "$NEED"; fi
fi

# ---------------------------------------------------------------- product-only: migration, rollback, upgrade with attempts in flight
if want MIG; then
  if feat_migrate; then
    # migrate-state refuses while the unit is active, and reads a config from a root-protected directory
    systemctl stop webkit-runner.service
    MC=/etc/webkit-runner/runner-mig.json
    python3 - "$CFG" "$MC" <<'EOF'
import json, sys
c = json.load(open(sys.argv[1])); c["state_dir"] = "/srv/lab-state"; json.dump(c, open(sys.argv[2], "w")); 
EOF
    chmod 0644 $MC
    S=/srv/lab-state; N=/srv/lab-sentinel; rm -rf "$S" "$N"; install -d -m 0700 "$S" "$N"; echo sentinel > "$N/target"; ln "$N/target" "$N/target.hl" 2>/dev/null
    base_owner=$(stat -c %u "$N/target"); pw_owner=$(stat -c %u /etc/passwd); r=""; okc=0; tot=0
    mig() { webkit-runner migrate-state "$1" --config $MC >> "$RES/migrate.log" 2>&1; }
    echo "== attack fixtures" > "$RES/migrate.log"
    for kind in symlink hardlink fifo setuid; do
      case $kind in symlink) ln -s /etc/passwd "$S/x";; hardlink) ln "$N/target" "$S/x";; fifo) mkfifo "$S/x";; setuid) install -m 4755 /dev/null "$S/x";; esac
      tot=$((tot+1)); if mig --to-user; then r="$r $kind=ACCEPTED"; else r="$r $kind=refused"; okc=$((okc+1)); fi
      [ "$(stat -c %u "$N/target")" = "$base_owner" ] && [ "$(stat -c %u /etc/passwd)" = "$pw_owner" ] || r="$r $kind=OUTSIDE-CHANGED"
      [ "$(stat -c %U "$S")" = root ] || r="$r $kind=DIR-CHANGED"
      rm -f "$S/x"
    done
    systemd-run -q --unit lab-p3-runner-uid -p User=webkit-runner sleep 30 >/dev/null 2>&1; tot=$((tot+1)); if mig --to-user; then r="$r runner-uid-process=ACCEPTED"; else r="$r runner-uid-process=refused"; okc=$((okc+1)); fi
    systemctl stop lab-p3-runner-uid.service
    echo "== clean dir with group/other-writable entries and a POSIX ACL (#69 repair)" >> "$RES/migrate.log"
    echo data > "$S/f"; echo w > "$S/w"; chmod 0666 "$S/w"; mkdir "$S/d"; chmod 0777 "$S/d"; echo n > "$S/d/n"; chmod 0664 "$S/d/n"
    acl=skipped; if command -v setfacl >/dev/null; then echo a > "$S/a"; setfacl -m u:labuser:rw "$S/a"; setfacl -m u:labuser:rwx "$S/d"; acl=1; fi
    pre=$(stat -c '%a' "$S/w" "$S/d" "$S/d/n" | tr '\n' ' ')
    mig --to-user; a=$(stat -c %U "$S" "$S/f" "$S/w" "$S/d" "$S/d/n" | tr '\n' ' '); modes=$(stat -c '%a' "$S" "$S/f" "$S/w" "$S/d" "$S/d/n" | tr '\n' ' ')
    aclleft=none; [ "$acl" = 1 ] && aclleft=$(getfacl -p -R "$S" 2>/dev/null | grep -c '^user:labuser')
    rep=$(grep -o 'repaired [0-9]* group- or other-writable entr[a-z()]* and [0-9]* POSIX ACL' "$RES/migrate.log" | tail -1)
    mig --to-root; b=$(stat -c %U "$S" "$S/f" "$S/w" "$S/d" "$S/d/n" | tr '\n' ' ')
    [ "$okc" = "$tot" ] && [[ $a == "webkit-runner webkit-runner webkit-runner webkit-runner webkit-runner " ]] && [ "$modes" = "700 600 600 700 600 " ] && [ "$b" = "root root root root root " ] && [[ $r != *OUTSIDE* && $r != *CHANGED* ]] && { [ "$acl" = skipped ] || [ "$aclleft" = 0 ]; }
    record MIG $? "state_dir /srv/lab-state via a config copy: refusals$r (nothing outside changed, dir stayed root); modes before repair (w d d/n) $pre; to-user owners: $a modes (dir f w d d/n): $modes; ACL entries left: $aclleft; ${rep:-no repair line}; to-root: $b"
    rm -f $MC
    systemctl start webkit-runner.service; wait_runner
  else skip MIG "$NEED_MIG"; fi
fi
if want ROLLBACK; then
  if feat_runner_user; then
    p3_up; ru=$(runner_user_now); so=$(stat -c %U /var/lib/webkit-runner); sg=$(stat -c '%a %U:%G' /run/webkit-runner)
    slog webkit-runner setup --runner-user --undo --config $CFG; wait_runner
    ru2=$(runner_user_now); so2=$(stat -c %U /var/lib/webkit-runner); caps2=$(grep CapEff /proc/$(systemctl show -p MainPID --value webkit-runner.service)/status | awk '{print $2}')
    left=""; for f in $UNITD/20-runner-user.conf /etc/tmpfiles.d/webkit-runner.conf; do [ -e $f ] && left="$left $(basename $f)"; done
    grep -q 'SocketGroup=webkit-runner' /etc/systemd/system/cronhub-task-launcher.socket 2>/dev/null && left="$left socket-variant"
    sm=$(stat -c '%a %U' /run/cronhub-task-launcher.sock 2>&1)
    slog webkit-runner setup --catalog-launcher --undo --config $CFG; wait_runner
    ru3=$(runner_user_now); cb3=$(grep CapBnd /proc/$(systemctl show -p MainPID --value webkit-runner.service)/status | awk '{print $2}')
    [ "$ru" = webkit-runner ] && [ "$so" = webkit-runner ] && [ "$sg" = "2750 webkit-runner:root" ] && [ "$ru2" = root ] && [ "$so2" = root ] && [ -z "$left" ] && [ "$caps2" = 0000000000000000 ] && [ ! -e $UNITD/10-catalog-launcher.conf ] && [ "$cb3" = 00000000000000e0 ]
    record ROLLBACK $? "Phase 3: runner user=$ru state owner=$so /run/webkit-runner=$sg; after setup --runner-user --undo: runner user=$ru2 CapEff=$caps2 state owner=$so2 leftovers='${left:-none}' launcher socket='$sm'; after setup --catalog-launcher --undo: runner user=$ru3 CapBnd=$cb3 (Phase 1). Old-binary downgrade: VM/manual, not run here"
  else skip ROLLBACK "$NEED"; fi
fi
if want UPGRADE; then
  if feat_runner_user && declare -F claim_script >/dev/null; then
    to_phase2; slog webkit-runner setup --runner-user --check --config $CFG
    a=$(claim_script labacct bash 'echo "uid=$(id -u) in-flight attempt finished"; sleep 25'); $CTLPY wait-start "$a" 60 >/dev/null; t0=$(date +%s)
    webkit-runner drain --wait --timeout 90s --config $CFG >> "$RES/setup.log" 2>&1; rc=$?; dt=$(( $(date +%s) - t0 ))
    slog webkit-runner setup --runner-user --config $CFG; systemctl is-active -q webkit-runner.service || systemctl start webkit-runner.service; wait_runner
    res=$($CTLPY wait-result "$a" 60 2>&1 | tail -1); ru=$(runner_user_now); co=$(stat -c %U /var/lib/webkit-runner/credentials.json)
    a2=$(claim_script labacct bash 'echo "after uid=$(id -u)"'); res2=$($CTLPY wait-result "$a2" 60 2>&1 | tail -1)
    [ "$rc" = 0 ] && [ "$dt" -ge 15 ] && [ "$(jget "$res" "d['status']")" = succeeded ] && [ "$ru" = webkit-runner ] && [ "$co" = webkit-runner ] && [ "$(jget "$res2" "d['status']")" = succeeded ]
    record UPGRADE $? "drain --wait returned $rc after ${dt}s with a 25 s attempt in flight; that attempt status=$(jget "$res" "d.get('status')") log=$(jget "$res" "d.get('log')"); after the flip runner user=$ru credentials.json owner=$co; a new script after the flip status=$(jget "$res2" "d.get('status')") (credential renewal and the spool: manual steps, see docs/lab/phase3-lab-plan.md)"
  else skip UPGRADE "$NEED"; fi
fi

# ---------------------------------------------------------------- POSTINST, Q4: the package post-install script (3D) on the real binary
# The postinst gate skips the flips in a container, by the marker /etc/webkit-runner/container that `setup` writes (N5): that is the product
# behaviour and is proven first. The positive path then runs the REAL postinst with ONLY the three signals hidden that `setup` derives the
# marker from (detectContainerKind): /run/systemd/container, /.dockerenv and container= in PID 1's environment. `setup` then removes the marker
# by itself, as on a host. They are hidden in the mount namespace of PID 1, so the ExecStartPre= refresh of the marker sees the same.
# Everything else (setup, useradd, the drop-ins, the drain probe, the single restart) is the product. Not a substitute for the VM run on a real host.
PKG=/opt/lab-pkg/postinst; SHIM=/opt/lab-shim
container_hide() {
  [ ! -e /run/systemd/container ] || mv /run/systemd/container /run/systemd/container.lab
  [ ! -e /.dockerenv ] || mv /.dockerenv /.dockerenv.lab
  : > /run/lab-empty-environ; mount --bind /run/lab-empty-environ /proc/1/environ
}
container_show() {
  umount /proc/1/environ
  [ ! -e /run/systemd/container.lab ] || mv /run/systemd/container.lab /run/systemd/container
  [ ! -e /.dockerenv.lab ] || mv /.dockerenv.lab /.dockerenv
}
runpost() { # label [w] -> runs the postinst with the container signals hidden (and, with w, a systemctl wrapper that waits 2 s after the launcher
  # try-restart: lab-only, to step around the race documented in the plan), output in $RES/postinst-<label>.log; prints the exit status
  mkdir -p $SHIM; rm -f $SHIM/systemctl
  if [ "${2:-}" = w ]; then printf '#!/bin/sh\n%s "$@"; rc=$?\ncase "$*" in "try-restart cronhub-task-launcher.service") sleep 2;; esac\nexit $rc\n' "$(command -v systemctl)" > $SHIM/systemctl; chmod 0755 $SHIM/systemctl; fi
  container_hide || return 1
  # the proofs before this one restart the launcher many times within seconds; clear systemd's start counter (5 in 10 s), which would fail the
  # postinst's try-restart with start-limit-hit
  systemctl reset-failed cronhub-task-launcher.service cronhub-task-launcher.socket 2>/dev/null || true
  PATH=$SHIM:$PATH sh $PKG > "$RES/postinst-$1.log" 2>&1; local rc=$?
  container_show
  echo $rc
}
started_since() { journalctl -u webkit-runner.service --since "@$1" -o cat --no-pager | grep -c '^Started .*Webkit CronHub runner'; }
runner_caps() { grep CapEff /proc/$(systemctl show -p MainPID --value webkit-runner.service)/status | awk '{print $2}'; }
catalog_setup() { # a catalog entry run as labuser, so that "the catalog works through the launcher" can be shown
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
catalog_run() { a=$(uuid); $CTLPY claim-catalog "$a" c.p3 1; $CTLPY wait-result "$a" 60 | tail -1; }
reset_user() { systemctl stop webkit-runner.service; userdel webkit-runner 2>/dev/null; groupdel webkit-runner 2>/dev/null; rm -rf /var/lib/webkit-runner/lab-*
  rm -f /etc/webkit-runner/runner-user.disabled; }   # left by an earlier --undo (N2): it would keep postinst from the Phase 3 flip
postinst_proof() { # id w
  local ID=$1 W=${2:-}
  if want $ID; then
  if feat_runner_user && [ -r $PKG ]; then
    catalog_setup; to_phase2; reset_user; systemctl start webkit-runner.service; wait_runner
    # (a) unmodified postinst in the container: skips the flip and creates no user
    unmod=$(sh $PKG 2>&1); skipmsg=$(grep -c 'runner-user flip skipped: setup recorded that this host is a container' <<<"$unmod"); ucr=$(getent passwd webkit-runner >/dev/null && echo created || echo absent)
    # (b) the Phase 2 host as an upgrade from Phase 2 leaves it
    pre="runner user=$(runner_user_now) phase2-dropin=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no) phase3-dropin=$([ -e $UNITD/20-runner-user.conf ] && echo yes || echo no) user=$ucr"
    sleep 2; t0=$(date +%s); sleep 1; rc=$(runpost upgrade$W $W); wait_runner; sleep 2
    n=$(started_since $t0); ru=$(runner_user_now); caps=$(runner_caps); dm=$(stat -c '%a %U:%G' /run/webkit-runner)
    pw=$(getent passwd webkit-runner); gr=$(id -Gn webkit-runner 2>/dev/null)
    cat=$(catalog_run); hb=$($CTLPY wait-heartbeat "p.get('launcher') is True and 'task_launcher/1' in caps" 30 2>&1 | tail -1 | cut -c1-200)
    [ "$skipmsg" = 1 ] && [ "$ucr" = absent ] && [ "$rc" = 0 ] && [ "$n" = 1 ] && [ "$ru" = webkit-runner ] && [ "$caps" = 0000000000000000 ] && [ "$dm" = "2750 webkit-runner:root" ] \
      && [ "$(jget "$cat" "d['status']")" = succeeded ] && [[ $(jget "$cat" "d['log']") == "$(id -u labuser)"* ]] && [ "$gr" = webkit-runner ] && [[ $pw == webkit-runner:*:/nonexistent:/*nologin ]]
    record $ID $? "container gate (unmodified postinst, nothing stubbed): flip skipped message=$skipmsg, user $ucr. Then, from a Phase 2 host ($pre), the postinst with the container signals hidden: exit $rc; the runner restarted $n time(s); runner user=$ru CapEff=$caps; /run/webkit-runner=$dm; passwd='$pw' groups='$gr'; catalog task as labuser status=$(jget "$cat" "d['status']") log=$(jget "$cat" "d['log']" | tr '\\n' ' '); heartbeat: launcher advertised; launcher-restart race in the postinst log (setup saw the launcher before its exec): $(grep -c 'does not run the installed' "$RES/postinst-upgrade$W.log") time(s)"
  else skip $ID "$NEED (or the packaging directory is not mounted)"; fi
  fi
}
q4_proof() { # id w
  local ID=$1 W=${2:-}
  if want $ID; then
  if feat_runner_user && [ -r $PKG ]; then
    catalog_setup; to_phase1; reset_user; systemctl start webkit-runner.service; wait_runner
    pre="runner user=$(runner_user_now) CapBnd=$(grep CapBnd /proc/$(systemctl show -p MainPID --value webkit-runner.service)/status | awk '{print $2}') phase2-dropin=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no)"
    sleep 2; t1=$(date +%s); sleep 1; rc1=$(runpost first$W $W); wait_runner; sleep 2
    n1=$(started_since $t1); u1=$(runner_user_now); c1=$(runner_caps); cb1=$(grep CapBnd /proc/$(systemctl show -p MainPID --value webkit-runner.service)/status | awk '{print $2}')
    p2=$([ -e $UNITD/10-catalog-launcher.conf ] && echo yes || echo no); p3=$([ -e $UNITD/20-runner-user.conf ] && echo yes || echo no); ux=$(getent passwd webkit-runner >/dev/null && echo created || echo absent)
    msg=$(grep -c 'runner-user flip skipped: this run just switched the host to Phase 2' "$RES/postinst-first$W.log")
    cat1=$(catalog_run)
    sleep 2; t2=$(date +%s); sleep 1; rc2=$(runpost second$W $W); wait_runner; sleep 2
    n2=$(started_since $t2); u2=$(runner_user_now); c2=$(runner_caps); p3b=$([ -e $UNITD/20-runner-user.conf ] && echo yes || echo no); ux2=$(getent passwd webkit-runner >/dev/null && echo created || echo absent)
    cat2=$(catalog_run)
    [ "$rc1" = 0 ] && [ "$n1" = 1 ] && [ "$u1" = root ] && [ "$p2" = yes ] && [ "$p3" = no ] && [ "$ux" = absent ] && [ "$msg" = 1 ] && [ "$cb1" = 0000000000000000 ] \
      && [ "$rc2" = 0 ] && [ "$n2" = 1 ] && [ "$u2" = webkit-runner ] && [ "$c2" = 0000000000000000 ] && [ "$p3b" = yes ] && [ "$ux2" = created ] \
      && [ "$(jget "$cat1" "d['status']")" = succeeded ] && [ "$(jget "$cat2" "d['status']")" = succeeded ]
    record $ID $? "pre-Phase-2 host ($pre). First postinst: exit $rc1, runner restarts=$n1, Phase 2 drop-in=$p2, Phase 3 drop-in=$p3, user=$ux, 'just switched to Phase 2' message=$msg, runner user=$u1 CapBnd=$cb1, catalog task=$(jget "$cat1" "d['status']"). Second postinst: exit $rc2, restarts=$n2, Phase 3 drop-in=$p3b, user=$ux2, runner user=$u2 CapEff=$c2, catalog task=$(jget "$cat2" "d['status']")"
  else skip $ID "$NEED (or the packaging directory is not mounted)"; fi
  fi
}
postinst_proof POSTINST; postinst_proof POSTINST-W w; q4_proof Q4; q4_proof Q4-W w

# ---------------------------------------------------------------- SELINUX (VM only: Rocky with SELinux enforcing)
if want SELINUX; then
  if [ "$(getenforce 2>/dev/null)" != Enforcing ]; then skip SELINUX "SELinux is not enforcing here (use the Rocky VM: lab/vm)"
  elif ! feat_runner_user; then skip SELINUX "$NEED"
  else
    t0=$(date '+%H:%M:%S'); systemd-tmpfiles --create; systemctl restart cronhub-task-launcher.socket webkit-runner.service; sleep 5
    lab=$(ls -dZ /run/webkit-runner 2>&1); avc=$(ausearch -m avc,user_avc,selinux_err -ts "$t0" 2>&1 | grep -c 'type=AVC')
    [ "$avc" = 0 ]; record SELINUX $? "label of /run/webkit-runner: $lab; AVC denials since $t0 (tmpfiles labelling, helper connect through the setgid dir, runner connect to the group socket): $avc"
  fi
fi
