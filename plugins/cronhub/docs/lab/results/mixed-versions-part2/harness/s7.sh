#!/usr/bin/env bash
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"; . $S/h/lib.sh; ports
E=$S/evidence; OUT=$E/s7-p2-restart-at-36.txt
{
echo "## S7: the p2 replica (dabe590, knows migrations up to 00030) is started FRESH on the database at 00036 (it had been stopped at the end of S5), serves the three runners and creates attempts"
echo "cronhub max migration before start: $(pq 'select max(version_id) from cronhub.goose_db_version where is_applied')"
T=$(date -u +%Y-%m-%dT%H:%M:%SZ); : > /dev/null
dc start webkit-old 2>&1 | tail -1; ports
for i in $(seq 1 40); do curl -sf --cacert $S/certs/server-ca.crt --resolve localhost:$OLDP:127.0.0.1 https://localhost:$OLDP/healthz >/dev/null && break; sleep 1; done
echo "healthy after ${i}s; startup lines at WARN/ERROR level since the start: $(docker logs --since $T ${PROJ}-webkit-old-1 2>&1 | grep -cE '"level":"(WARN|ERROR)"')"
docker logs --since $T ${PROJ}-webkit-old-1 2>&1 | grep -E '"level":"(WARN|ERROR)"' | cut -c1-260 | head -5
lbto webkit-old; sleep 3
mx $OLD mkjob jg mix.task 1.0.0 mix-policy 1.0.0 p2a cura curb >/dev/null; mx $OLD run jg >/dev/null; waitfinal jg 3 60; attempts jg
echo "task starts: $(execs p2a cura curb)"; tl $(aids jg)
echo "5xx on the restarted replica: $(docker logs --since $T ${PROJ}-webkit-old-1 2>&1 | grep -c '"msg":"http request".*"status":5[0-9][0-9]')"
echo "heartbeat profile capabilities now stored (after the runners talked to the p2 replica again):"; pq "select r.name||' '||b.capabilities::text from cronhub.runners r join cronhub.runner_bindings b on b.runner_id=r.id order by 1"
lbto webkit-new
} > $OUT 2>&1
echo DONE >> $OUT
