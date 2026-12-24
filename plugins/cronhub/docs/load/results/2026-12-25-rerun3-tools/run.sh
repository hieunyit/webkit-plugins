#!/usr/bin/env bash
# run.sh <label> <mode: run|ha|incidents> <load.sh args...>   (sampler + plugin metrics scraper + load.sh, project cronhub-ch14r3-<label>)
# env LOADGEN_ARGS is passed as CRONHUB_LOAD_LOADGEN_ARGS. Waits for a host without other CronHub load stacks and load1 < 8
# (a permanent QEMU/TCG lab container of another agent keeps load around 5, so the "quiet" bar is relative).
set -u
export PATH=/usr/local/go/bin:$PATH GOWORK=off
S=$(cat /tmp/claude-1000/s/657254658350/scratchpad/rerun3.path)
repo=/home/sysadmin/plugins/cronhub-rerun3
R=$repo/plugins/cronhub/docs/load/results
tools=$R/2026-12-24-dbprof-tools; t3=$R/2026-12-25-rerun3-tools
label="$1"; shift
out=$R/2026-12-25-rerun3-$label
mkdir -p "$out"
export CRONHUB_LOAD_PROJECT=cronhub-ch14r3 CRONHUB_LOAD_DB_PORT=59632 CRONHUB_LOAD_PORT1=59643 CRONHUB_LOAD_PORT2=59644 CRONHUB_LOAD_MAILPIT_PORT=59625
export DBPROF_DB_PORT=59632 CRONHUB_LOAD_DB_CPUS=12 CRONHUB_LOAD_CACHE=$S/cache
export WEBKIT_REF=e13b58b0fc4db7b8dadb90cb9d22958f27ed1b5b WEBKIT_REPO_URL=/home/sysadmin/webkit
[ -n "${LOADGEN_ARGS:-}" ] && export CRONHUB_LOAD_LOADGEN_ARGS="$LOADGEN_ARGS"
ok=0; waited=0
while [ $ok -lt 3 ]; do
  l=$(cut -d' ' -f1 /proc/loadavg); o=$(docker ps --format '{{.Names}}' | grep -E 'e2e|ch14|dbprof' | grep -v '^cronhub-ch14r3-' | wc -l)
  if awk "BEGIN{exit !($l<8)}" && [ "$o" = 0 ]; then ok=$((ok+1)); else ok=0; fi
  sleep 20; waited=$((waited+20)); [ $waited -gt 7200 ] && { echo "host never quiet" >> $S/chain.log; break; }
done
{ echo "start $(date -u +%FT%TZ) waited ${waited}s"; uptime; docker ps --format '{{.Names}} {{.Status}}'; docker stats --no-stream --format '{{.Name}} cpu={{.CPUPerc}}' $(docker ps -q); } > "$out/host-before.txt"
python3 $tools/sampler.py cronhub-ch14r3-$label "$out" &
spid=$!
python3 $t3/metrics.py cronhub-ch14r3-$label "$out/plugin-metrics.jsonl" &
mpid=$!
( while sleep 25; do echo "$(date +%s) load=$(cut -d' ' -f1-3 /proc/loadavg) $(vmstat 5 2 | tail -1 | awk '{print "cpu_us="$13" sy="$14" id="$15" wa="$16" st="$17}') qemu_top=$(top -bn1 -w 200 | awk '/qemu-system/ {print $9; exit}')"; done ) > "$out/hostload.log" &
lpid=$!
cd ${LOAD_REPO:-$repo}
echo "${LOADGEN_ARGS:+CRONHUB_LOAD_LOADGEN_ARGS=\"$LOADGEN_ARGS\" }scripts/load.sh $*  --label $label  --out <results>" > "$out/command.txt"
scripts/load.sh "$@" --label "$label" --out "$out" > "$out/load.log" 2>&1
rc=$?
kill $spid $mpid $lpid 2>/dev/null; wait $spid $mpid $lpid 2>/dev/null
{ echo "end $(date -u +%FT%TZ) rc=$rc"; uptime; } >> "$out/host-before.txt"
python3 $tools/analyze.py "$out" >/dev/null 2>&1; python3 $t3/groups2.py "$out" > "$out/groups.md" 2>&1
echo "$label rc=$rc $(date -u +%T)" >> $S/chain.log
exit $rc
