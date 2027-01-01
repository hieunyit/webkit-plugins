#!/usr/bin/env bash
# LAB ONLY: a Phase 3 runner against the REAL backend (backend.sh up). The guest is a VM of lab/vm/vm.sh or a systemd container.
#   run.sh vm <vm name> <results dir> [STEP...]          center at https://10.0.2.2:$BE_PORT
#   run.sh container <container> <results dir> [STEP...] center at https://127.0.0.1:$BE_PORT (start it with --network host)
# Steps, in order: p2 up runs cancel renew longrun leaseloss undo   (leaseloss needs a guest with its own network: VM only)
# On another new guest, fresh replaces p2 and up.
# Env: BE_WORK; DEB_P2 (package of the Phase 2 tree) and DEB_CUR (tree under test), .deb or .rpm, paths on this host; VM_WORK for VMs.
set -uo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); KIND=$1; G=$2; RES=$3; shift 3; STEPS=("$@"); [ $# -gt 0 ] || STEPS=(p2 up runs cancel renew longrun leaseloss undo)
. "$BE_WORK/env.sh"; mkdir -p "$RES"   # one operator state for all guests (its recovery codes are single-use); op() takes a lock
if [ "$KIND" = vm ]; then
  SRV=https://10.0.2.2:$BE_PORT; V=$HERE/../vm/vm.sh
  g() { "$V" ssh "$G" sudo bash /opt/lab-guest.sh "$@"; }
  stage_marker() { "$V" ssh "$G" sudo touch /opt/lab-guest.staged; }   # only this creates the marker that guest.sh demands
  put() { "$V" scp "$G" "$1" "/tmp/$(basename "$2")" && "$V" ssh "$G" sudo install -m 0755 "/tmp/$(basename "$2")" "$2"; }
else
  SRV=https://127.0.0.1:$BE_PORT
  g() { docker exec -i "$G" bash /opt/lab-guest.sh "$@"; }
  stage_marker() { docker exec "$G" touch /opt/lab-guest.staged; }
  put() { docker cp -q "$1" "$G:$2"; }
fi
R=rc-${RC_NAME:-$G}   # RC_NAME: another runner name, for a second fresh guest against the same backend
record() { # id rc evidence
  python3 -c 'import json,sys; print(json.dumps({"proof":sys.argv[1],"result":["PASS","FAIL"][sys.argv[2]!="0"],"evidence":sys.argv[3]}))' "$1" "$2" "$3" >> "$RES/proofs.jsonl"
  echo "[$([ "$2" = 0 ] && echo PASS || echo FAIL)] $1: $3"
}
AT="from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id join cronhub.jobs j on j.id=e.job_id"
last() { pq "select $2 $AT where j.slug='$1' order by e.created_at desc limit 1"; }   # job, columns of its newest attempt
start() { local n0 i; n0=$(pq "select count(*) $AT where j.slug='$1'"); op run "$1" >/dev/null || return 1; for i in $(seq 1 60); do [ "$(pq "select count(*) $AT where j.slug='$1'")" -gt "$n0" ] && return 0; sleep 0.5; done; return 1; }
wait_st() { local i; for i in $(seq 1 "$3"); do case " $2 " in *" $(last "$1" a.status) "*) return 0;; esac; sleep 1; done; return 1; }   # job, statuses, seconds
logof() { op get "/cronhub/attempts/$(last "$1" a.id)/logs" | tr -d '\n' | cut -c1-400; }
# never the status of an earlier attempt: a run that did not start says so
one() { start "$1" || { echo "$1=not-started"; return; }; wait_st "$1" "succeeded failed timed_out unknown cancelled" "${2:-120}"; echo "$1=$(last "$1" a.status)"; }
all_runs() { echo "$(one "$R-cat") $(one "$R-acct") $(one "$R-root")"; }
GOOD="$R-cat=succeeded $R-acct=succeeded $R-root=succeeded"
online() { # waits until the center hears from the runner again
  local i t n; t=$(pq "select now()"); for i in $(seq 1 "${1:-120}"); do n=$(pq "select count(*) from cronhub.runners where id='$RID' and last_seen_at>'$t'") || return 2; [ "$n" = 1 ] && return 0; sleep 1; done; return 1
}
caps() { pq "select array_to_string(capabilities,',') from cronhub.runner_bindings where runner_id='$RID'"; }
RID=$(op runner-id "$R" 2>/dev/null || true)

mkjobs() { # the scripts and jobs every step uses
  printf '#!/bin/bash\necho "script uid=$(id -u) capeff=$(awk "/CapEff/{print \\$2}" /proc/self/status)"\n' > "$RES/.id.sh"; printf '#!/bin/bash\necho started; exec sleep 778\n' > "$RES/.long.sh"; printf '#!/bin/bash\nsleep 170; echo done-after-170\n' > "$RES/.170.sh"
  op mkscript "$R-id" "$RES/.id.sh" >/dev/null; op mkscript "$R-long" "$RES/.long.sh" >/dev/null; op mkscript "$R-170" "$RES/.170.sh" >/dev/null; rm -f "$RES"/.*.sh
  op mkjob "$R-cat" lab.task 1.0.0 lab-policy 1.0.0 "$R" >/dev/null
  op mkscriptjob "$R-acct" "$R-id" labacct lab-policy 1.0.0 "$R" >/dev/null; op mkscriptjob "$R-root" "$R-id" root lab-policy 1.0.0 "$R" >/dev/null
  op mkscriptjob "$R-hang" "$R-long" labacct lab-policy 1.0.0 "$R" >/dev/null; op mkscriptjob "$R-170" "$R-170" labacct lab-policy 1.0.0 "$R" >/dev/null
}
step_p2() { # Phase 2 host, real enrollment, real jobs
  local o e f s r
  put "$HERE/guest.sh" /opt/lab-guest.sh; stage_marker; [ "$KIND" = vm ] || g hide-container
  put "$DEB_P2" "/opt/p2.${DEB_P2##*.}"; put "$DEB_CUR" "/opt/cur.${DEB_CUR##*.}"
  RID=$(op mkrunner "$R"); op catalog lab.task 1.0.0 lab-policy 1.0.0 >/dev/null
  g prep "$SRV" "$RID" "$(op scope)" 00000000-0000-4000-8000-000000000001 < "$BE_WORK/certs/server-ca.crt"
  o=$(g install "/opt/p2.${DEB_P2##*.}" | tee "$RES/install-p2.log" | tail -1); e=$(op token "$R" | g enroll | tee "$RES/enroll.log" | tail -1); g start >/dev/null; online 90 || { record RC-P2 1 "runner not online after: $o, $e"; exit 1; }
  f=$(g phase2 | tee "$RES/setup-p2.log" | tail -1); online 180
  mkjobs
  g root-job "$(op job-id "$R-root")"; online 180; s=$(g state); r=$(all_runs)
  [[ $o == "package rc=0" && $e == "enroll rc=0" && $f == "phase2 rc=0" && $s == *"user=root "* && $s == *"p2=yes p3=no"* && $r == "$GOOD" ]]
  record RC-P2 $? "Phase 2 package: $o, real enrollment: $e, setup --catalog-launcher: $f; $s; runs through the real center: $r; capabilities: $(caps)"
}
step_fresh() { # instead of p2 and up: a new host with the fresh-host marker goes straight to Phase 3 (postinst step 2c), then the real enrollment
  local o e s r m t
  put "$HERE/guest.sh" /opt/lab-guest.sh; stage_marker; [ "$KIND" = vm ] || g hide-container
  put "$DEB_CUR" "/opt/cur.${DEB_CUR##*.}"; RID=$(op mkrunner "$R"); op catalog lab.task 1.0.0 lab-policy 1.0.0 >/dev/null
  g prep "$SRV" "$RID" "$(op scope)" 00000000-0000-4000-8000-000000000001 < "$BE_WORK/certs/server-ca.crt"; g fresh-mark
  o=$(g install "/opt/cur.${DEB_CUR##*.}" | tee "$RES/install-fresh.log" | tail -1); m=$(g fresh-state)
  e=$(op token "$R" | g enroll | tee "$RES/enroll.log" | tail -1); g start >/dev/null; online 90 || { record RC-FRESH 1 "runner not online after: $o, $m, $e"; exit 1; }
  # the first heartbeat may come before the runner has asked its launcher: a job is accepted only once catalog and managed_script/1 are known
  t=$(date +%s); for _ in $(seq 1 120); do [ "$(pq "select jsonb_array_length(catalog)>0 and 'managed_script/1'=any(capabilities) from cronhub.runner_bindings where runner_id='$RID'")" = t ] && break; sleep 1; done; t=$(( $(date +%s) - t ))
  mkjobs; g root-job "$(op job-id "$R-root")"; online 180; s=$(g state); r=$(all_runs)
  [[ $o == "package rc=0" && $m == "p2=yes p3=yes marker=no active=inactive" && $e == "enroll rc=0" && $r == "$GOOD" ]] &&
    [[ $s == *"user=webkit-runner CapEff=0000000000000000 CapBnd=0000000000000000 p2=yes p3=yes credentials=webkit-runner:600 run=2750:webkit-runner:root"* ]]
  record RC-FRESH $? "fresh host with the marker: $o; before the first start: $m; real enrollment: $e; catalog and managed_script/1 in the center ${t}s after the first contact; $s; runs: $r"
}
step_up() { # the package upgrade to the tree under test: Phase 3
  local o s; o=$(g install "/opt/cur.${DEB_CUR##*.}" | tee "$RES/install-cur.log" | tail -1); online 240; s=$(g state)
  [[ $o == "package rc=0" && $s == *"user=webkit-runner CapEff=0000000000000000 CapBnd=0000000000000000 p2=yes p3=yes credentials=webkit-runner:600 run=2750:webkit-runner:root"* ]]
  record RC-UPGRADE $? "upgrade to the tree under test: $o; $s; capabilities in the center: $(caps)"
}
step_runs() {
  local r l1 l2 l3 f; r=$(all_runs); l1=$(logof "$R-cat"); l2=$(logof "$R-acct"); l3=$(logof "$R-root"); f=$(op get "/cronhub/runners?page_size=50" | grep -o 'catalog_launcher/1' | head -1)
  [[ $r == "$GOOD" && $l1 == *"catalog uid="[1-9]* && $l2 == *"script uid="[1-9]* && $l3 == *"script uid=0"* && -n $f ]]
  record RC-RUNS $? "Phase 3 runner, real center: $r; logs read back through the API: cat: $l1 | acct: $l2 | root: $l3; fleet view shows $f"
}
cancel_one() { # job -> prints "status ms-until-process-gone ms-until-final"
  local t0 tg tf i; start "$1" && wait_st "$1" running 60 || { echo "not-running 0 0"; return; }
  for i in $(seq 1 60); do [ "$(g procs)" -gt 0 ] && break; sleep 1; done; sleep 3
  g watch-gone 90 > "$RES/.gone" & local w=$!; sleep 2
  local id v off; id=$(last "$1" a.id); v=$(last "$1" a.version); off=$(( $(g now) - $(date +%s%3N) ))
  t0=$(date +%s%3N); op cancel "$id" "$v" >/dev/null || { echo "cancel-refused 0 0"; kill $w; return; }
  tf=timeout; for i in $(seq 1 450); do [ "$(last "$1" a.status)" = cancelled ] && { tf=$(( $(date +%s%3N) - t0 )); break; }; sleep 0.2; done
  wait $w; tg=$(cat "$RES/.gone"); rm -f "$RES/.gone"; [ "$tg" = timeout ] || tg=$((tg - off - t0)); echo "$(last "$1" a.status) $tg $tf"
}
step_cancel() { # PR #91: a cancel stops the task through the check (every 2 s), not through the refused lease renewal (37 to 38 s before the fix)
  local a b c x k ok=0 js; a=$(cancel_one "$R-hang"); b=$(cancel_one "$R-hang"); g hang on; c=$(cancel_one "$R-cat"); g hang off; k=$(g procs)
  for x in "$a" "$b" "$c"; do set -- $x; [[ $1 == cancelled && $2 =~ ^-?[0-9]+$ && $3 =~ ^[0-9]+$ ]] && [ "$2" -lt "${CANCEL_MAX_MS:-10000}" ] || ok=1; done
  js=$(g journal 60 | grep -iE 'cancel' | tail -3 | tr '\n' '|' | cut -c1-500)
  record RC-CANCEL "$ok" "status, ms from the operator's request until the task process is gone, ms until the center shows cancelled: script [$a] [$b], catalog [$c]; long tasks left: $k; journal: $js"
}
step_renew() {
  local g0 g1 i s r; g0=$(pq "select generation from core.machine_credentials where runner_id='$RID'"); g expire
  pq "update core.machine_credentials set expires_at=now()+interval '9 hours' where runner_id='$RID'" >/dev/null; g start >/dev/null
  for i in $(seq 1 120); do g1=$(pq "select generation from core.machine_credentials where runner_id='$RID'"); [ "$g1" != "$g0" ] && break; sleep 1; done; online 120; s=$(g state); r=$(one "$R-acct")
  [ "$g1" != "$g0" ] && [[ $s == *"credentials=webkit-runner:600"* && $r == *succeeded ]]
  record RC-RENEW $? "credential made due on both sides (now+9 h): generation $g0 -> $g1 by the real renewal route; $s; next run: $r; server row expires $(pq "select expires_at from core.machine_credentials where runner_id='$RID'")"
}
step_longrun() { # longer than the 120 s lease: a renewal that succeeds
  local r id n; r=$(one "$R-170" 420); id=$(last "$R-170" a.id); n=$(grep "attempts/$id/renew" "$BE_WORK/server.log" | grep -c '"status":200')
  [[ $r == *succeeded ]] && [ "$n" -ge 1 ]; record RC-LONGRUN $? "a 170 s script under the 120 s lease: $r; renewals answered 200: $n; log: $(logof "$R-170")"
}
step_leaseloss() {
  # cuts the guest's network: a VM of lab/vm/vm.sh only (guest.sh `net` checks again, inside the guest)
  if [ "$KIND" != vm ]; then record RC-LEASELOSS 1 "refused: leaseloss runs only in a lab VM, not in kind=$KIND"; return 1; fi
  g require-vm || { record RC-LEASELOSS 1 "refused: the guest is not a staged lab VM"; return 1; }
  local id t0 t1 s1 k s2; start "$R-hang" && wait_st "$R-hang" running 60; sleep 5; id=$(last "$R-hang" a.id); g net off "$BE_PORT"; t0=$(date +%s)
  wait_st "$R-hang" unknown 300; t1=$(( $(date +%s) - t0 )); s1=$(last "$R-hang" a.status); k=$(g procs); g net on "$BE_PORT"; online 180
  op reconcile "$id" "$(last "$R-hang" a.version)" failed >/dev/null; s2=$(last "$R-hang" a.status); local r; r=$(one "$R-acct")
  [ "$s1" = unknown ] && [ "$k" = 0 ] && [ "$s2" = failed ] && [[ $r == *succeeded ]]
  record RC-LEASELOSS $? "traffic to the center dropped: attempt $s1 after ${t1}s, long tasks left on the host while cut: $k; after reconcile: $s2; next run: $r"
}
step_undo() {
  local o s r; o=$(g undo | tail -1); online 180; s=$(g state); r=$(all_runs); [[ $o == "undo rc=0" && $s == *"user=root "* && $s == *"p3=no"* && $r == "$GOOD" ]]
  record RC-UNDO $? "$o; $s; runs: $r"
}
for s in "${STEPS[@]}"; do "step_$s"; done
g journal 400 > "$RES/journal.txt"
echo "SELinux denials that name the runner: $(g avc)" | tee -a "$RES/summary.txt"
echo "5xx answers in the server log: $(grep -c '"msg":"http request".*"status":5[0-9][0-9]' "$BE_WORK/server.log")" | tee -a "$RES/summary.txt"
