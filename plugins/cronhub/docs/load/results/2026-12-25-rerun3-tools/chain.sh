#!/usr/bin/env bash
S=/tmp/claude-1000/s/657254658350/scratchpad/rerun3-784043
r=/home/sysadmin/plugins/cronhub-rerun3/plugins/cronhub/docs/load/results/2026-12-25-rerun3-tools/run.sh
$r run1000 run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
LOADGEN_ARGS="-runner-jitter=false" $r run1000nj run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
$r run300 run --hosts 300 --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"
$r run100 run --hosts 100 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
$r incidents incidents
$r ha300 run --hosts 300 --poll 5s --duration 12m --warmup 3m --chaos "2m:kill:webkit2,3m30s:start:webkit2,6m:kill:webkit,7m30s:start:webkit"
echo "chain done" >> $S/chain.log
