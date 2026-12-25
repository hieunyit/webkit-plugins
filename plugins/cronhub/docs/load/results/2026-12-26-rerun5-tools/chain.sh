#!/usr/bin/env bash
S=/tmp/claude-1000/s/657254658350/scratchpad/pin5
r=$(dirname "$(readlink -f "$0")")/run.sh
JOBDUMP=1 $r run1000 run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
JOBDUMP=1 $r run1000b run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
JOBDUMP=1 $r run300 run --hosts 300 --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"
JOBDUMP=1 $r ha300 run --hosts 300 --poll 5s --duration 12m --warmup 3m --chaos "2m:kill:webkit2,3m30s:start:webkit2,6m:kill:webkit,7m30s:start:webkit"
$r run100 run --hosts 100 --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"
echo "chain done" >> $S/chain.log
