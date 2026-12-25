#!/usr/bin/env bash
# killer.sh <project> <outdir>: targeted replica kill during a cronhub.dispatch run (tests the 20 s job lease).
# Webkit's job worker id is "worker-<8 random hex>/<uuid>" and is not the container hostname, so the owner of a prefix is learned:
# at minute+0.02 s it reads the running cronhub.dispatch from core.jobs (the query lands at about +0.3 s, dispatch runs 0.3-1 s at 300 hosts) and kills
# the container it believes owns that prefix (a guess, webkit2, while unknown); a kill is a HIT when the next minute's dispatch runs under another
# prefix (the owner is gone), a MISS when the same prefix runs again (then the prefix is mapped to the other container). Killed containers are started
# again after 90 s (their prefix changes, so their mapping is dropped). Kills start 2 minutes into the measured window, 2 minutes apart, at most 4.
# Only containers of project $1 are touched.
P=$1; out=$2; log=$out/kill-log.txt
: > "$log"
while ! grep -q "\] measured window" "$out/load.log" 2>/dev/null; do sleep 2; done
ws=$(grep "\] measured window" "$out/load.log" | head -1 | sed 's/.*measured window \([0-9:]*\) .*/\1/')
wsec=$(date -u -d "$(date -u +%F) $ws" +%s)
next=$((wsec + 120)); kills=0; hits=0
declare -A MAP; pend_p=""; pend_c=""
other() { if [ "$1" = "$P-webkit-1" ]; then echo $P-webkit2-1; else echo $P-webkit-1; fi; }
L() { echo "$(date -u +%T.%N | cut -c1-12) $*" >> "$log"; }
while [ $kills -lt 4 ] && [ $hits -lt 2 ] && [ ! -f "$out/.stop" ] && [ $(date +%s) -lt $((wsec + 560)) ]; do
  now=$(date +%s.%N); tgt=$(( (${now%.*} / 60 + 1) * 60 ))
  sleep $(awk "BEGIN{d=$tgt+0.02-$now; print (d>0?d:0)}")
  row=$(docker exec $P-db-1 psql -U webkit -d webkit -At -F, -c "SELECT id,worker_id FROM core.jobs WHERE name='cronhub.dispatch' AND status='running' AND created_at > now()-interval '5 s' LIMIT 1" 2>/dev/null)
  if [ -z "$row" ]; then L "minute $(date -u -d @$tgt +%T): no running dispatch seen"; continue; fi
  wid=${row#*,}; p=${wid#worker-}; p=${p%%/*}
  if [ -n "$pend_p" ]; then
    if [ "$p" = "$pend_p" ]; then L "check: prefix $pend_p still runs dispatch -> MISS ($pend_c was not its owner)"; MAP[$pend_p]=$(other $pend_c)
    else L "check: prefix $pend_p gone, now $p -> HIT ($pend_c owned $pend_p)"; hits=$((hits+1)); MAP[$p]=$(other $pend_c); fi
    pend_p=""
  fi
  if [ $(date +%s) -lt $next ]; then L "minute $(date -u -d @$tgt +%T): dispatch under prefix $p (no kill yet)"; continue; fi
  c=${MAP[$p]:-$P-webkit2-1}
  L "minute $(date -u -d @$tgt +%T): dispatch ${row%%,*} running under prefix $p (mapped=${MAP[$p]:-no}); KILL $c"
  docker kill $c >/dev/null 2>&1; L "killed $c"
  ( sleep 90; docker start $c >/dev/null 2>&1; L "started $c" ) &
  for k in "${!MAP[@]}"; do [ "${MAP[$k]}" = "$c" ] && unset MAP[$k]; done
  kills=$((kills+1)); pend_p=$p; pend_c=$c; next=$(( $(date +%s) + 100 ))
done
wait
L "done kills=$kills hits=$hits"
