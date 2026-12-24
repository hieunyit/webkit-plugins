#!/usr/bin/env bash
S=/tmp/claude-1000/s/657254658350/scratchpad/rerun2-3988099
$S/run.sh run300 run --hosts 300 --poll 10s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"
$S/run.sh run1000 run --hosts 1000 --poll 15s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
echo "phase1 done" >> $S/chain.log
