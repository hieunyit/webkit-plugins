#!/usr/bin/env bash
S=/tmp/claude-1000/s/657254658350/scratchpad/rerun2-3988099
$S/run.sh run1000p5 run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
$S/run.sh ha ha
$S/run.sh ha300 run --hosts 300 --poll 10s --duration 12m --warmup 3m --chaos "2m:kill:webkit2,3m30s:start:webkit2,6m:kill:webkit,7m30s:start:webkit"
$S/run.sh incidents incidents
echo "phase2 done" >> $S/chain.log
