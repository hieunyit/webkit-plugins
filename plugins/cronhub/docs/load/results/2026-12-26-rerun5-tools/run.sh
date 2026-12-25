#!/usr/bin/env bash
# run.sh <label> <mode: run|ha|incidents> <load.sh args...>
# Rerun 5 driver (Webkit cab6066): sampler + plugin/audit metrics scraper + host load logger + (with JOBDUMP=1) core.jobs dump and replica
# StartedAt log, then scripts/load.sh in compose project cronhub-ch14r6-<label>. env LOADGEN_ARGS -> CRONHUB_LOAD_LOADGEN_ARGS.
# New against rerun4: server log capture (filtered, per replica), audit_plugin_pending queue depth every 2 s, quiet-host wait of 5 minutes
# (load1 < 3 for 15 consecutive 20 s checks, no qemu process, no cronhub-vm-* container, no foreign ch14/e2e/dbprof stack).
# Touches only containers of its own compose project (cronhub-ch14r6-*).
set -u
export PATH=/usr/local/go/bin:$PATH GOWORK=off
S=/tmp/claude-1000/s/657254658350/scratchpad/pin5
repo=/home/sysadmin/plugins/cronhub-pin5
R=$repo/plugins/cronhub/docs/load/results
tools=$R/2026-12-24-dbprof-tools; t4=$R/2026-12-26-rerun5-tools
label="$1"; shift
out=$R/2026-12-26-rerun5-$label
mkdir -p "$out"
P=cronhub-ch14r6-$label
. $S/ports.env   # CRONHUB_LOAD_DB_PORT etc., random free ports chosen once, verified free with ss
export CRONHUB_LOAD_PROJECT=cronhub-ch14r6
export DBPROF_DB_PORT=$CRONHUB_LOAD_DB_PORT CRONHUB_LOAD_DB_CPUS=12 CRONHUB_LOAD_CACHE=$S/cache
export WEBKIT_REPO_URL=/home/sysadmin/webkit WEBKIT_REF=cab60665d1f3c365026df46d9708bd38b2e1e0de
[ -n "${LOADGEN_ARGS:-}" ] && export CRONHUB_LOAD_LOADGEN_ARGS="$LOADGEN_ARGS"
ok=0; waited=0
while [ $ok -lt 15 ]; do
  l=$(cut -d' ' -f1 /proc/loadavg); q=$(pgrep -c qemu || true); v=$(docker ps --format '{{.Names}}' | grep -c '^cronhub-vm-'); o=$(docker ps --format '{{.Names}}' | grep -E 'e2e|ch14|dbprof' | grep -v '^cronhub-ch14r6-' | wc -l)
  if awk "BEGIN{exit !($l<3)}" && [ "${q:-0}" = 0 ] && [ "$v" = 0 ] && [ "$o" = 0 ]; then ok=$((ok+1)); else ok=0; fi
  sleep 20; waited=$((waited+20)); [ $((waited % 600)) = 0 ] && echo "$(date -u +%T) $label waiting: load1=$l qemu=$q vm=$v foreign=$o ok=$ok" >> $S/chain.log
  [ -f $S/ABORT ] && exit 3
done
{ echo "start $(date -u +%FT%TZ) waited ${waited}s"; uptime; echo "idle: $(vmstat 5 2 | tail -1 | awk '{print $15}') %"; docker ps --format '{{.Names}} {{.Status}}'; docker stats --no-stream --format '{{.Name}} cpu={{.CPUPerc}}' $(docker ps -q); } > "$out/host-before.txt"
python3 $tools/sampler.py $P "$out" &
spid=$!
python3 $t4/metrics.py $P "$out/plugin-metrics.jsonl" &
mpid=$!
( while sleep 25; do echo "$(date +%s) load=$(cut -d' ' -f1-3 /proc/loadavg) $(vmstat 5 2 | tail -1 | awk '{print "cpu_us="$13" sy="$14" id="$15" wa="$16" st="$17}') qemu=$(pgrep -c qemu || true)"; done ) > "$out/hostload.log" &
lpid=$!
# server logs: follow each replica container (survives kill/restart because the container stays), keep only the lines of interest, count every msg
logpat='"job failed"|"job panicked"|"job lease lost"|job lease lost|job failed|job panicked|plugin_unavailable|audit|backpressure|not chained|"status":5[0-9][0-9]|"level":"(ERROR|WARN)"'   # 503 plugin_unavailable is logged as an ERROR http request with status 503
flog() { # <service>
  local svc=$1 c=$P-$1-1 since=0
  while sleep 1; do
    docker inspect $c >/dev/null 2>&1 || { [ -f "$out/.stop" ] && break; continue; }
    docker logs -f -t --since "$since" $c 2>&1 | awk -v pat="$logpat" -v keep="$out/server-logs-$svc.log" -v cnt="$out/server-logmsgs-$svc.txt" '
      { if (match($0, /"msg":"[^"]*"/)) m[substr($0, RSTART+7, RLENGTH-8)]++; else m["(no msg)"]++; n++
        if ($0 ~ pat) print $0 >> keep; fflush(keep) }
      END { print "# stream ended " n " lines" >> cnt; for (k in m) print m[k], k >> cnt }'
    since=$(date -u +%FT%TZ)
    [ -f "$out/.stop" ] && break
  done
}
rm -f "$out/.stop"
flog webkit & f1=$!
flog webkit2 & f2=$!
( while sleep 2; do echo "$(date +%s.%N | cut -c1-14),$(docker exec $P-db-1 psql -U webkit -d webkit -At -c 'SELECT count(*) FROM core.audit_plugin_pending' 2>/dev/null)"; done ) > "$out/audit-pending.csv" &
apid=$!
jpid=""
if [ "${JOBDUMP:-0}" = 1 ]; then
  ( while sleep 20; do
      for s in webkit webkit2; do
        st=$(docker inspect -f '{{.State.StartedAt}}' $P-$s-1 2>/dev/null) || continue
        last=$(grep " $s " "$out/replica-startedat.log" 2>/dev/null | tail -1 | awk '{print $NF}')
        [ "$st" != "$last" ] && echo "$(date -u +%FT%TZ) $s $st" >> "$out/replica-startedat.log"
      done
      docker exec $P-db-1 psql -U webkit -d webkit -At -F, -c "COPY (SELECT id,name,status,created_at,run_at,redis_published_at,started_at,finished_at,worker_id,attempt,max_attempts,lease_until,left(last_error::text,400) AS last_error FROM core.jobs WHERE name LIKE 'cronhub.%' ORDER BY created_at) TO STDOUT WITH CSV HEADER" > "$out/core-jobs.csv.tmp" 2>/dev/null && [ -s "$out/core-jobs.csv.tmp" ] && mv "$out/core-jobs.csv.tmp" "$out/core-jobs.csv"
      docker exec $P-db-1 psql -U webkit -d webkit -At -F, -c "COPY (SELECT name,cron_expr,last_run_at,next_run_at FROM core.job_schedules WHERE name LIKE 'cronhub.%') TO STDOUT WITH CSV HEADER" > "$out/job-schedules.csv.tmp" 2>/dev/null && [ -s "$out/job-schedules.csv.tmp" ] && mv "$out/job-schedules.csv.tmp" "$out/job-schedules.csv"
    done ) &
  jpid=$!
  bash $t4/execdump.sh $P "$out/exec-lag-by-minute.csv" &
  epid=$!
fi
# verify that the published ports belong to this run's own containers (docker port), log the result
( for i in $(seq 1 90); do docker inspect $P-db-1 >/dev/null 2>&1 && break; sleep 5; done; sleep 120
  { echo "db: $(docker port $P-db-1 5432/tcp 2>&1) (expect 127.0.0.1:$CRONHUB_LOAD_DB_PORT)"; echo "webkit: $(docker port $P-webkit-1 2>&1 | tr '\n' ' ')"; echo "webkit2: $(docker port $P-webkit2-1 2>&1 | tr '\n' ' ')"; } > "$out/ports-verified.txt" ) &
vpid=$!
if [ "${KILLDISPATCH:-0}" = 1 ]; then bash $t4/killer.sh $P "$out" & kpid=$!; fi
cd $repo
echo "${LOADGEN_ARGS:+CRONHUB_LOAD_LOADGEN_ARGS=\"$LOADGEN_ARGS\" }${JOBDUMP:+JOBDUMP=$JOBDUMP }scripts/load.sh $*  --label $label  --out <results>" > "$out/command.txt"
scripts/load.sh "$@" --label "$label" --out "$out" > "$out/load.log" 2>&1
rc=$?
touch "$out/.stop"
sleep 3
kill $spid $mpid $lpid $apid $jpid ${epid:-} 2>/dev/null; kill $f1 $f2 2>/dev/null; pkill -f "docker logs -f -t --since .* $P-" 2>/dev/null; kill $vpid ${kpid:-} 2>/dev/null; wait $spid $mpid $lpid $apid $jpid ${epid:-} $f1 $f2 2>/dev/null
rm -f "$out/.stop"
{ echo "end $(date -u +%FT%TZ) rc=$rc"; uptime; } >> "$out/host-before.txt"
python3 $tools/analyze.py "$out" >/dev/null 2>&1; python3 $t4/groups2.py "$out" > "$out/groups.md" 2>&1
echo "$label rc=$rc $(date -u +%T)" >> $S/chain.log
exit $rc
