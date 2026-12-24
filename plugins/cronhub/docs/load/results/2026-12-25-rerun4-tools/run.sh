#!/usr/bin/env bash
# run.sh <label> <mode: run|ha|incidents> <load.sh args...>
# Rerun 4 driver: sampler + plugin metrics scraper + host load logger + (with JOBDUMP=1) core.jobs dump and replica StartedAt log,
# then scripts/load.sh in compose project cronhub-ch14r4-<label>. env LOADGEN_ARGS -> CRONHUB_LOAD_LOADGEN_ARGS.
# Waits until load1 < 3 (3 consecutive 20 s checks), no qemu process and no foreign CronHub load stack. Never touches other containers.
set -u
export PATH=/usr/local/go/bin:$PATH GOWORK=off
S=/tmp/claude-1000/s/657254658350/scratchpad/rerun4
repo=/home/sysadmin/plugins/cronhub-rerun4
R=$repo/plugins/cronhub/docs/load/results
tools=$R/2026-12-24-dbprof-tools; t4=$R/2026-12-25-rerun4-tools
label="$1"; shift
out=$R/2026-12-25-rerun4-$label
mkdir -p "$out"
export CRONHUB_LOAD_PROJECT=cronhub-ch14r4 CRONHUB_LOAD_DB_PORT=59732 CRONHUB_LOAD_PORT1=59743 CRONHUB_LOAD_PORT2=59744 CRONHUB_LOAD_MAILPIT_PORT=59725
export DBPROF_DB_PORT=59732 CRONHUB_LOAD_DB_CPUS=12 CRONHUB_LOAD_CACHE=$S/cache
export WEBKIT_REPO_URL=/home/sysadmin/webkit WEBKIT_REF=3433d0d2cffce9cf8a6bcb7a66a236db3d235179   # full SHA of the go.mod pin 3433d0d2cffc (a local repo refuses fetch by short SHA)
[ -n "${LOADGEN_ARGS:-}" ] && export CRONHUB_LOAD_LOADGEN_ARGS="$LOADGEN_ARGS"
ok=0; waited=0
while [ $ok -lt 3 ]; do
  l=$(cut -d' ' -f1 /proc/loadavg); q=$(pgrep -c qemu || true); o=$(docker ps --format '{{.Names}}' | grep -E 'e2e|ch14|dbprof' | grep -v '^cronhub-ch14r4-' | wc -l)
  if awk "BEGIN{exit !($l<3)}" && [ "${q:-0}" = 0 ] && [ "$o" = 0 ]; then ok=$((ok+1)); else ok=0; fi
  sleep 20; waited=$((waited+20)); [ $waited -gt 7200 ] && { echo "$label: host never quiet (waited 2 h), starting anyway" >> $S/chain.log; break; }
done
{ echo "start $(date -u +%FT%TZ) waited ${waited}s"; uptime; echo "idle: $(vmstat 5 2 | tail -1 | awk '{print $15}') %"; docker ps --format '{{.Names}} {{.Status}}'; docker stats --no-stream --format '{{.Name}} cpu={{.CPUPerc}}' $(docker ps -q); } > "$out/host-before.txt"
python3 $tools/sampler.py cronhub-ch14r4-$label "$out" &
spid=$!
python3 $t4/metrics.py cronhub-ch14r4-$label "$out/plugin-metrics.jsonl" &
mpid=$!
( while sleep 25; do echo "$(date +%s) load=$(cut -d' ' -f1-3 /proc/loadavg) $(vmstat 5 2 | tail -1 | awk '{print "cpu_us="$13" sy="$14" id="$15" wa="$16" st="$17}') qemu=$(pgrep -c qemu || true)"; done ) > "$out/hostload.log" &
lpid=$!
jpid=""
if [ "${JOBDUMP:-0}" = 1 ]; then
  ( P=cronhub-ch14r4-$label
    while sleep 20; do
      for s in webkit webkit2; do
        st=$(docker inspect -f '{{.State.StartedAt}}' $P-$s-1 2>/dev/null) || continue
        last=$(grep " $s " "$out/replica-startedat.log" 2>/dev/null | tail -1 | awk '{print $NF}')
        [ "$st" != "$last" ] && echo "$(date -u +%FT%TZ) $s $st" >> "$out/replica-startedat.log"
      done
      docker exec $P-db-1 psql -U webkit -d webkit -At -F, -c "COPY (SELECT id,name,status,created_at,run_at,redis_published_at,started_at,finished_at,worker_id,attempt,max_attempts FROM core.jobs WHERE name LIKE 'cronhub.%' ORDER BY created_at) TO STDOUT WITH CSV HEADER" > "$out/core-jobs.csv.tmp" 2>/dev/null && [ -s "$out/core-jobs.csv.tmp" ] && mv "$out/core-jobs.csv.tmp" "$out/core-jobs.csv"
      docker exec $P-db-1 psql -U webkit -d webkit -At -F, -c "COPY (SELECT name,cron_expr,last_run_at,next_run_at FROM core.job_schedules WHERE name LIKE 'cronhub.%') TO STDOUT WITH CSV HEADER" > "$out/job-schedules.csv.tmp" 2>/dev/null && [ -s "$out/job-schedules.csv.tmp" ] && mv "$out/job-schedules.csv.tmp" "$out/job-schedules.csv"
    done ) &
  jpid=$!
fi
cd $repo
echo "${LOADGEN_ARGS:+CRONHUB_LOAD_LOADGEN_ARGS=\"$LOADGEN_ARGS\" }${JOBDUMP:+JOBDUMP=$JOBDUMP }scripts/load.sh $*  --label $label  --out <results>" > "$out/command.txt"
scripts/load.sh "$@" --label "$label" --out "$out" > "$out/load.log" 2>&1
rc=$?
kill $spid $mpid $lpid $jpid 2>/dev/null; wait $spid $mpid $lpid $jpid 2>/dev/null
{ echo "end $(date -u +%FT%TZ) rc=$rc"; uptime; } >> "$out/host-before.txt"
python3 $tools/analyze.py "$out" >/dev/null 2>&1; python3 $t4/groups2.py "$out" > "$out/groups.md" 2>&1
echo "$label rc=$rc $(date -u +%T)" >> $S/chain.log
exit $rc
