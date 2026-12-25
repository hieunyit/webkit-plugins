#!/usr/bin/env bash
# Recheck chain: D2 after the Webkit c20e969 bump (PR #178). 300 hosts (pilot profile), then 100 hosts, both with the core.jobs dump.
S=/tmp/claude-1000/s/657254658350/scratchpad/pin4
r=$(dirname "$(readlink -f "$0")")/run.sh
JOBDUMP=1 $r run300 run --hosts 300 --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"
JOBDUMP=1 $r run100 run --hosts 100 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
echo "chain done" >> $S/chain.log
