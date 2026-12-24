#!/usr/bin/env bash
# run.sh <label> <hosts> <poll> [sampler --set args...]
set -u
export PATH=/usr/local/go/bin:$PATH GOWORK=off
label="$1" hosts="$2" poll="$3"; shift 3
repo=/home/sysadmin/plugins/cronhub-dbprof
out=$repo/plugins/cronhub/docs/load/results/2026-12-24-dbprof-$label
mkdir -p "$out"
export CRONHUB_LOAD_PROJECT=cronhub-dbprof CRONHUB_LOAD_DB_PORT=39632 CRONHUB_LOAD_PORT1=39643 CRONHUB_LOAD_PORT2=39644 CRONHUB_LOAD_MAILPIT_PORT=39625
export DBPROF_DB_PORT=39632 CRONHUB_LOAD_DB_CPUS=12
export WEBKIT_REF=76cd01513760eda734601e9965224473f2fd9528 WEBKIT_REPO_URL=/home/sysadmin/webkit
{ echo "start $(date -u +%FT%TZ)"; uptime; docker ps --format '{{.Names}}'; } > "$out/host-before.txt"
python3 <tools dir>/sampler.py cronhub-dbprof-$label "$out" "$@" &
spid=$!
cd $repo
${LOADSH:-scripts/load.sh} run --hosts "$hosts" --poll "$poll" --duration 8m --warmup 2m --drain 1m --replicas 2 --label "$label" --out "$out" > "$out/load.log" 2>&1
rc=$?
kill $spid 2>/dev/null; wait $spid 2>/dev/null
{ echo "end $(date -u +%FT%TZ) rc=$rc"; uptime; } >> "$out/host-before.txt"
exit $rc
