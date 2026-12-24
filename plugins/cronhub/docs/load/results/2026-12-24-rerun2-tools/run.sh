#!/usr/bin/env bash
# run.sh <label> <mode: run|ha|incidents> <loadsh args...>   (sampler + load.sh, project cronhub-ch14r2-<label>)
set -u
export PATH=/usr/local/go/bin:$PATH GOWORK=off
S=/tmp/claude-1000/s/657254658350/scratchpad/rerun2-3988099
repo=/home/sysadmin/plugins/cronhub-rerun2
tools=$repo/plugins/cronhub/docs/load/results/2026-12-24-dbprof-tools
label="$1"; shift
out=$repo/plugins/cronhub/docs/load/results/2026-12-24-rerun2-$label
mkdir -p "$out"
export CRONHUB_LOAD_PROJECT=cronhub-ch14r2 CRONHUB_LOAD_DB_PORT=49632 CRONHUB_LOAD_PORT1=49643 CRONHUB_LOAD_PORT2=49644 CRONHUB_LOAD_MAILPIT_PORT=49625
export DBPROF_DB_PORT=49632 CRONHUB_LOAD_DB_CPUS=12 CRONHUB_LOAD_CACHE=$S/cache
export WEBKIT_REF=e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b WEBKIT_REPO_URL=/home/sysadmin/webkit
# wait for a quiet host: load1 < 6 three times 20 s apart, no e2e containers, no other lab stack besides the permanent ones
ok=0; waited=0
while [ $ok -lt 3 ]; do
  l=$(cut -d' ' -f1 /proc/loadavg); o=$(docker ps --format '{{.Names}}' | grep -vE '^(webkit-(redis|mailpit|db)-1|cronhub-ch14r2-.*)$' | grep -E 'e2e|ch14|dbprof' | wc -l)
  if awk "BEGIN{exit !($l<6)}" && [ "$o" = 0 ]; then ok=$((ok+1)); else ok=0; fi
  sleep 20; waited=$((waited+20)); [ $waited -gt 5400 ] && { echo "host never quiet" >> $S/chain.log; break; }
done
{ echo "start $(date -u +%FT%TZ) waited ${waited}s"; uptime; docker ps --format '{{.Names}}'; } > "$out/host-before.txt"
python3 $tools/sampler.py cronhub-ch14r2-$label "$out" &
spid=$!
cd $repo
echo "scripts/load.sh $*  --label $label  --out <results>" > "$out/command.txt"
scripts/load.sh "$@" --label "$label" --out "$out" > "$out/load.log" 2>&1
rc=$?
kill $spid 2>/dev/null; wait $spid 2>/dev/null
{ echo "end $(date -u +%FT%TZ) rc=$rc"; uptime; } >> "$out/host-before.txt"
python3 $tools/analyze.py "$out" >/dev/null 2>&1; python3 $tools/groups.py "$out" > "$out/groups.md" 2>&1
echo "$label rc=$rc $(date -u +%T)" >> $S/chain.log
exit $rc
