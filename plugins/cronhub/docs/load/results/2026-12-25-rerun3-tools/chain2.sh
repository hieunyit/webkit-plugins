#!/usr/bin/env bash
S=/tmp/claude-1000/s/657254658350/scratchpad/rerun3-784043
r=$(dirname $0)/run.sh
# wait for chain.sh to finish
while pgrep -f 'rerun3-tools/chain.sh' >/dev/null; do sleep 20; done
$r run1000b run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
LOADGEN_ARGS="-runner-jitter=false" $r run1000nj-b run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
LOAD_REPO=$S/conc $r run1000-conc128 run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
echo "chain2 done" >> $S/chain.log
