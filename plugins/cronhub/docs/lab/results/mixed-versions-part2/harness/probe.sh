#!/usr/bin/env bash
# probe.sh <outfile> <flagfile> <base> : operator API probe every 0.5 s (GET /cronhub/runners): UTC time, HTTP status, latency ms
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"
out=$1; flag=$2; base=$3; : > $out
while [ ! -e $flag ]; do
  a=$(date +%s%N); r=$(mx $base get /cronhub/runners 2>&1 | head -c 12 | awk '{print $1}'); b=$(date +%s%N)
  echo "$(date -u +%H:%M:%S.%3N) status=$r latency_ms=$(( (b-a)/1000000 ))" >> $out; sleep 0.5
done
