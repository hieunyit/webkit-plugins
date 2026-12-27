#!/usr/bin/env bash
# run.sh <label> <mode: run> <load.sh args...>     (soak driver, 2026-12-29, soak2; env: OUT, S, SESSION_ABSOLUTE, LOADGEN_ARGS, DRY_RENEW)
# Derived from the E1 driver (results/2026-12-27-e1-tools/run.sh). Changes: no chaos (the caller passes a step after the window, which the loadgen
# skips), no pkill (the log followers are stopped by PID), `scripts/load.sh --keep` so the DB can be read after the loadgen finishes, then the stack is
# removed by its own recorded down command; per-minute collectors instead of 2-20 s dumps (soak-metrics.py, soak-collector.py), session_absolute
# raised for runs longer than 12 h (CRONHUB_LOAD_SESSION_ABSOLUTE, docker-compose.load.yml); run under nice with GOMAXPROCS 4.
# Touches only containers of its own compose project (cronhub-soak2-<label>) and its own sidecar.
set -u
export PATH=/usr/local/go/bin:$PATH GOWORK=off GOMAXPROCS=4
repo=$(git -C "$(dirname "$(readlink -f "$0")")" rev-parse --show-toplevel) || exit 2
: "${S:?set S to a scratch directory that holds ports.env (CRONHUB_LOAD_DB_PORT, CRONHUB_LOAD_PORT1, CRONHUB_LOAD_PORT2, CRONHUB_LOAD_MAILPIT_PORT)}"
: "${CRONHUB_LOAD_CACHE:?set CRONHUB_LOAD_CACHE to the Webkit stage/image cache directory}"
R=$repo/plugins/cronhub/docs/load/results
tools=$R/2026-12-29-soak2-tools
label="$1"; shift
out=${OUT:-$R/2026-12-29-soak2}
mkdir -p "$out"
P=cronhub-soak2-$label
. $S/ports.env
export CRONHUB_LOAD_PROJECT=cronhub-soak2
export DBPROF_DB_PORT=$CRONHUB_LOAD_DB_PORT CRONHUB_LOAD_DB_CPUS=12 
export CRONHUB_LOAD_CACHE
export CRONHUB_LOAD_SESSION_ABSOLUTE=${SESSION_ABSOLUTE:-18h}
export WEBKIT_REPO_URL=${WEBKIT_REPO_URL:?set WEBKIT_REPO_URL to the Webkit checkout or URL} WEBKIT_REF=cab60665d1f3c365026df46d9708bd38b2e1e0de
[ -n "${LOADGEN_ARGS:-}" ] && export CRONHUB_LOAD_LOADGEN_ARGS="$LOADGEN_ARGS"
ok=0; waited=0
while [ $ok -lt 15 ]; do
  l=$(cut -d' ' -f1 /proc/loadavg); q=$(pgrep -c qemu || true); v=$(docker ps --format '{{.Names}}' | grep -c '^cronhub-vm-'); o=$(docker ps --format '{{.Names}}' | grep -E 'e2e|ch14|dbprof|e1-' | grep -v "^cronhub-soak2-" | wc -l)
  # SKIP_QUIET=1 (soak real run): a coordinator-owned QEMU VM lab (cronhub-p3vm-*, --cpus=2, nice 10) runs on the host for hours and must not be touched; only the foreign-stack check is kept, the host load is recorded instead
  if [ "${SKIP_QUIET:-0}" = 1 ]; then if [ "$o" = 0 ]; then ok=$((ok+1)); else ok=0; fi
  elif awk "BEGIN{exit !($l<3)}" && [ "${q:-0}" = 0 ] && [ "$v" = 0 ] && [ "$o" = 0 ]; then ok=$((ok+1)); else ok=0; fi
  sleep 20; waited=$((waited+20)); [ $((waited % 600)) = 0 ] && echo "$(date -u +%T) $label waiting: load1=$l qemu=$q vm=$v foreign=$o ok=$ok" >> $S/run.log
  [ -f $S/ABORT ] && exit 3
done
{ echo "start $(date -u +%FT%TZ) waited ${waited}s"; uptime; echo "idle: $(vmstat 5 2 | tail -1 | awk '{print $15}') %"; docker ps --format '{{.Names}} {{.Status}}'; } > "$out/host-before.txt"
pids=()
python3 $tools/sampler.py $P "$out" --interval 30 --stat-every 40 & pids+=($!); spid=$!
python3 $tools/soak-metrics.py $P "$out/soak-metrics.jsonl" "$out/metric-names.txt" & pids+=($!)
python3 $tools/soak-collector.py $P "$out" & pids+=($!)
( while sleep 60; do echo "$(date +%s) load=$(cut -d' ' -f1-3 /proc/loadavg) $(vmstat 5 2 | tail -1 | awk '{print "cpu_us="$13" sy="$14" id="$15" wa="$16" st="$17}') qemu=$(pgrep -c qemu || true)"; done ) > "$out/hostload.log" & pids+=($!)
logpat='"job failed"|"job panicked"|"job lease lost"|job lease lost|job failed|job panicked|plugin_unavailable|audit|backpressure|not chained|breaker|circuit|panic|"status":5[0-9][0-9]|"level":"(ERROR|WARN)"|machine exchange'
flog() { # <service>: follow one replica container (it survives restarts), keep the lines of interest, count every msg
  local svc=$1 c=$P-$1-1 since=0
  while sleep 1; do
    docker inspect $c >/dev/null 2>&1 || { [ -f "$out/.stop" ] && break; continue; }
    docker logs -f -t --since "$since" $c 2>&1 | awk -v pat="$logpat" -v keep="$out/server-logs-$svc.log" -v cnt="$out/server-logmsgs-$svc.txt" '
      { if (match($0, /"msg":"[^"]*"/)) m[substr($0, RSTART+7, RLENGTH-8)]++; else m["(no msg)"]++; n++
        if ($0 ~ pat && $0 !~ /"msg":"http request".*"status":(200|204|304)/) { print $0 >> keep; fflush(keep) } }
      END { print "# stream ended " n " lines" >> cnt; for (k in m) print m[k], k >> cnt }'
    since=$(date -u +%FT%TZ)
    [ -f "$out/.stop" ] && break
  done
}
rm -f "$out/.stop"
flog webkit & pids+=($!)
flog webkit2 & pids+=($!)
# verify that the published ports belong to this run's own containers (docker port), log the result
( for i in $(seq 1 90); do docker inspect $P-db-1 >/dev/null 2>&1 && break; sleep 5; done; sleep 120
  { echo "db: $(docker port $P-db-1 5432/tcp 2>&1) (expect 127.0.0.1:$CRONHUB_LOAD_DB_PORT)"; echo "webkit: $(docker port $P-webkit-1 2>&1 | tr '\n' ' ')"; echo "webkit2: $(docker port $P-webkit2-1 2>&1 | tr '\n' ' ')"; } > "$out/ports-verified.txt"
  docker top $P-webkit-1 > "$out/docker-top-webkit.txt" 2>&1; docker top $P-webkit2-1 > "$out/docker-top-webkit2.txt" 2>&1 ) & pids+=($!)
if [ "${DRY_RENEW:-0}" = 1 ]; then
  # dry-run only: a credential is renewable only in its last 12 h; pull every credential of this throwaway DB into that window so the renewal path can be exercised early
  ( for i in $(seq 1 400); do n=$(docker exec $P-sidecar psql -h 127.0.0.1 -p $DBPROF_DB_PORT -U webkit -d webkit -At -c "SELECT count(*) FROM core.machine_credentials" 2>/dev/null); [ "${n:-0}" -ge 300 ] && break; sleep 5; done
    sleep 20; docker exec $P-sidecar psql -h 127.0.0.1 -p $DBPROF_DB_PORT -U webkit -d webkit -At -c "UPDATE core.machine_credentials SET expires_at = now() + interval '11 hours'" > "$out/dry-renew-update.txt" 2>&1 ) & pids+=($!)
fi
cd $repo
echo "GOMAXPROCS=4 CRONHUB_LOAD_SESSION_ABSOLUTE=$CRONHUB_LOAD_SESSION_ABSOLUTE ${LOADGEN_ARGS:+CRONHUB_LOAD_LOADGEN_ARGS=\"$LOADGEN_ARGS\" }nice -n 10 scripts/load.sh $* --keep --label $label --out <results>" > "$out/command.txt"
nice -n 10 scripts/load.sh "$@" --keep --label "$label" --out "$out" > "$out/load.log" 2>&1
rc=$?
echo "load.sh finished rc=$rc $(date -u +%FT%TZ)" >> "$out/host-before.txt"
# final reads while the DB is still up
sleep 70
ONCE=1 python3 $tools/soak-collector.py $P "$out"
q() { docker exec $P-sidecar psql -h 127.0.0.1 -p $DBPROF_DB_PORT -U webkit -d webkit -X -q "$@"; }
{ echo "# top tables by size"; q -c "SELECT s.schemaname||'.'||s.relname rel, pg_size_pretty(pg_total_relation_size(s.relid)) total, s.n_live_tup live, s.n_dead_tup dead, s.autovacuum_count av, s.autoanalyze_count aa, s.last_autovacuum FROM pg_stat_user_tables s ORDER BY pg_total_relation_size(s.relid) DESC LIMIT 40"
  echo "# machine credentials (server side)"; q -c "SELECT count(*), min(generation), max(generation), min(expires_at), max(expires_at), now() FROM core.machine_credentials"
  echo "# auth.machine_issued audit events per hour"; q -c "SELECT date_trunc('hour', occurred_at) h, count(*) FROM core.audit_events WHERE action='auth.machine_issued' GROUP BY 1 ORDER BY 1"
  echo "# database size"; q -c "SELECT pg_size_pretty(pg_database_size('webkit'))"; } > "$out/final-db.txt" 2>&1
docker logs $P-db-1 2>&1 | grep -E "automatic (vacuum|analyze)|deadlock|lock timeout|ERROR|FATAL|PANIC" > "$out/db-log-filtered.txt"
{ echo "autovacuum runs by table:"; grep -o 'automatic vacuum of table "[^"]*"' "$out/db-log-filtered.txt" | sort | uniq -c | sort -rn | head -30
  echo "autoanalyze runs by table:"; grep -o 'automatic analyze of table "[^"]*"' "$out/db-log-filtered.txt" | sort | uniq -c | sort -rn | head -30
  echo "errors/deadlocks:"; grep -cE "deadlock|lock timeout|ERROR|FATAL|PANIC" "$out/db-log-filtered.txt"; } > "$out/db-log-summary.txt"
for c in webkit webkit2; do docker inspect -f '{{.State.StartedAt}} restarts={{.RestartCount}} oom={{.State.OOMKilled}}' $P-$c-1 >> "$out/replica-final-state.txt" 2>&1; done
touch "$out/.stop"
# stop our own helpers by PID, then remove the stack by the command load.sh --keep printed
for p in "${pids[@]}"; do kill $p 2>/dev/null; done
sleep 3
downcmd=$(grep -A1 "Remove it with" "$out/load.log" | tail -1 | sed 's/^ *//')
if [ -n "$downcmd" ]; then eval "$downcmd" >> "$out/teardown.log" 2>&1; else echo "no down command found in load.log" >> "$out/teardown.log"; fi
certs=$(echo "$downcmd" | grep -o 'CRONHUB_LOAD_CERTS=[^ ]*' | cut -d= -f2); d=$(dirname "$certs")
case "$d" in /tmp/cronhub-load.*) rm -rf "$d" ;; esac
docker rm -f $P-sidecar >/dev/null 2>&1
for p in "${pids[@]}"; do kill $p 2>/dev/null; done
wait 2>/dev/null
rm -f "$out/.stop"
{ echo "end $(date -u +%FT%TZ) rc=$rc"; uptime; } >> "$out/host-before.txt"
python3 $tools/analyze.py "$out" >/dev/null 2>&1; python3 $tools/groups2.py "$out" > "$out/groups.md" 2>&1
echo "$label rc=$rc $(date -u +%T)" >> $S/run.log
exit $rc
