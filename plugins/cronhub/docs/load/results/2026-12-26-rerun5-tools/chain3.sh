#!/usr/bin/env bash
# third chain: the 300-host repeat (run300 was spoiled by a host stall)
S=/tmp/claude-1000/s/657254658350/scratchpad/pin5
r=$(dirname "$(readlink -f "$0")")/run.sh
JOBDUMP=1 $r run300b run --hosts 300 --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"
echo "chain3 done" >> $S/chain.log
