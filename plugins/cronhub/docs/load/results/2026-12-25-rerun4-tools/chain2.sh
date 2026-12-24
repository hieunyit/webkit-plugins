#!/usr/bin/env bash
# 1000 / 5 s repeat (owner rule: run again if the first 1000 / 5 s run still fails R3 or D5), with the core.jobs dump.
r=$(dirname "$(readlink -f "$0")")/run.sh
S=/tmp/claude-1000/s/657254658350/scratchpad/rerun4
while kill -0 2750168 2>/dev/null; do sleep 20; done
JOBDUMP=1 $r run1000b run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
echo "chain2 done" >> $S/chain.log
