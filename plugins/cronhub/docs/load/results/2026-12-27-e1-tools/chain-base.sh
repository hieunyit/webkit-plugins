#!/usr/bin/env bash
# Baseline: the same tree with limits.db_pool removed from plugin.yaml (tier default pool 4), same fixed loadgen. The manifest is
# restored from git afterwards.
S=/tmp/claude-1000/s/657254658350/scratchpad/e1
r=$(dirname "$(readlink -f "$0")")/run.sh
y=$(git -C "$(dirname "$(readlink -f "$0")")" rev-parse --show-toplevel)/plugins/cronhub/plugin.yaml
trap 'git -C "$(dirname "$y")" checkout -- plugin.yaml' EXIT
sed -i '/^  db_pool: 8$/d' "$y"
grep -c db_pool "$y" > $S/base-dbpool-count.txt
JOBDUMP=1 $r base1000 run --hosts 1000 --poll 5s --duration 15m --warmup 3m --chaos "5m:restart:webkit2,10m:restart:webkit"
JOBDUMP=1 $r base300 run --hosts 300 --poll 5s --duration 10m --warmup 3m --chaos "4m:restart:webkit2,7m:restart:webkit"
echo "chain-base done" >> $S/chain.log
