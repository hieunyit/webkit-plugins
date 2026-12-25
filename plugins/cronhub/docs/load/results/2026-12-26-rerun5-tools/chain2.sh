#!/usr/bin/env bash
# second chain: targeted dispatch kill (lease test), then repeats of the runs that a host stall spoiled
S=/tmp/claude-1000/s/657254658350/scratchpad/pin5
r=$(dirname "$(readlink -f "$0")")/run.sh
while pgrep -f "rerun5-tools/chain.sh" >/dev/null; do sleep 15; done
KILLDISPATCH=1 JOBDUMP=1 $r ha300t run --hosts 300 --poll 5s --duration 10m --warmup 3m
JOBDUMP=1 $r run1000c run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
JOBDUMP=1 $r run300b run --hosts 300 --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"
echo "chain2 done" >> $S/chain.log
