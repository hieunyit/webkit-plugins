#!/usr/bin/env bash
. $S/lib.sh
{
echo "## P3-3 cancel across replicas: attempt created by the p2 replica (NULL runner_id), runners on the CURRENT replica, cancel issued on the CURRENT replica"
for n in p2a cura; do ./rn.sh stop $n; ./rn.sh server $n webkit-new; ./rn.sh hang-on $n; done; sleep 3
mx $OLD run jc >/dev/null
echo "queued: $(pq "select count(*) from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.job_executions e on e.id=t.execution_id join cronhub.jobs j on j.id=e.job_id where j.slug='jc' and a.finished_at is null and a.runner_id is null") attempts with runner_id NULL"
for n in p2a cura; do ./rn.sh start $n; done
waitstatus jc running 2 40
echo "task processes before cancel: p2a=$(procs p2a) cura=$(procs cura)"
cancelall $NEW jc
waitstatus jc cancelled 4 60
attempts jc | tail -2
echo "task processes after cancel: p2a=$(procs p2a) cura=$(procs cura)"
for n in p2a cura; do ./rn.sh hang-off $n; done
echo
leaseloss P3-4 $OLD jl2 p2a cura
} > $S/evidence/p3-cancel-lease.txt 2>&1
echo DONE >> $S/evidence/p3-cancel-lease.txt
