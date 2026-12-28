#!/usr/bin/env bash
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"; . $S/h/lib.sh; ports
E=$S/evidence; OUT=$E/s4-null-unknown-block.txt
{
echo "## S4 (a, unknown block): a runner holds a NULL-runner_id attempt A1 (created by the p2 replica) of a queue job, A2 of the same job is queued behind it (created by the current replica); the runner is cut off until A1 is unknown; the current replica must not hand out A2 while A1 is unknown"
lbto webkit-new; ./rn.sh hang-on curb
MIX_POLICY=queue mx $OLD mkjob jq2 mix.task 1.0.0 mix-policy 1.0.0 curb >/dev/null
mx $OLD run jq2 >/dev/null; waitstatus jq2 running 1 40
mx $NEW run jq2 >/dev/null
echo "state:"; attempts jq2
A1=$(aids jq2 | head -1); A2=$(aids jq2 | tail -1); RID=$(mx $NEW runner-id curb)
echo "A1=$A1 (NULL, running) A2=$A2 (queued)"
echo "task starts of curb: $(./rn.sh execs curb)"
echo "== cut curb from the network (lease 120 s)"; TC=$(date -u +%H:%M:%S); docker network disconnect $NET ${PROJ}-rn-curb
i=0; while [ $i -lt 300 ]; do [ "$(pq "select status from cronhub.execution_attempts where id='$A1'")" = unknown ] && break; sleep 1; i=$((i+1)); done
echo "A1 status after ${i}s of cut (bounded wait, limit 300 s): $(pq "select status from cronhub.execution_attempts where id='$A1'"); task processes in curb while cut: $(procs curb)"
echo "A2 while A1 is unknown and the runner is still cut: $(pq "select status from cronhub.execution_attempts where id='$A2'")"
./rn.sh hang-off curb
docker network connect $NET ${PROJ}-rn-curb; TR=$(date -u +%Y-%m-%dT%H:%M:%SZ); echo "== reconnected"
sleep 25
echo "after 25 s of reconnected polling (curb has a free slot): A1=$(pq "select status from cronhub.execution_attempts where id='$A1'") A2=$(pq "select status from cronhub.execution_attempts where id='$A2'")"
echo "claim polls of curb on the current replica since reconnect: 204=$(docker logs --since $TR ${PROJ}-webkit-new-1 2>&1 | grep "runners/$RID/claim\"" | grep -c '"status":204') 200=$(docker logs --since $TR ${PROJ}-webkit-new-1 2>&1 | grep "runners/$RID/claim\"" | grep -c '"status":200'); task starts of curb: $(./rn.sh execs curb) (1 expected, A2 not started)"
attempts jq2
V=$(pq "select version from cronhub.execution_attempts where id='$A1'")
echo "== operator reconcile A1 through the current replica: $(mx $NEW reconcile $A1 $V failed | tr -d '\n' | cut -c1-100)"
waitfinal jq2 2 60
attempts jq2
echo "task starts of curb: $(./rn.sh execs curb) (2 expected: A1 once, A2 once)"
tl $A1 $A2
integrity
} > $OUT 2>&1
echo DONE >> $OUT
