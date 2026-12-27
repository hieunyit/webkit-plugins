#!/usr/bin/env bash
. $S/lib.sh
{
echo "## P4 old replica retired: only the current replica serves; every runner re-routed to it"
echo "NULL runner_id attempts left by the p2 replica (00033 not rerun): $(pq 'select count(*) from cronhub.execution_attempts where runner_id is null') of $(pq 'select count(*) from cronhub.execution_attempts')"
echo "NULL by status: $(pq "select status||'='||count(*) from cronhub.execution_attempts where runner_id is null group by status" | tr '\n' ' ')"
dc stop webkit-old 2>&1 | tail -1
for n in p2a cura p2b curb v0b; do ./rn.sh stop $n; ./rn.sh server $n webkit-new; done
SC=$(mx $NEW scope)
./rn.sh create p2c p2; rid=$(mx $NEW mkrunner p2c); ./rn.sh config p2c $rid $SC webkit-new p2; ./rn.sh enroll p2c "$(mx $NEW token p2c)" 2>&1 | tail -1; ./rn.sh start p2c
sleep 2; for n in p2a cura p2b curb v0b; do ./rn.sh start $n; done; sleep 5
echo "enrolled p2 runner p2c against the current backend alone; heartbeat ages: $(pq "select name||'='||round(extract(epoch from now()-last_seen_at)::numeric,0)||'s' from cronhub.runners order by name" | tr '\n' ' ')"
echo "## P4 renewal against the current backend: p2 runner, v0 runner"
renewcred p2b $NEW | grep -v "lease renewal"; renewcred v0b $NEW | grep -v "lease renewal"
mx $NEW mkjob jfin mix.task 1.0.0 mix-policy 1.0.0 p2a cura p2b curb v0b p2c >/dev/null
for k in 1 2; do mx $NEW run jfin >/dev/null; waitfinal jfin $((6*k)) 40; done
echo "jfin: $(cnt jfin succeeded) succeeded of $(pq "select count(*) from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id join cronhub.jobs j on j.id=e.job_id where j.slug='jfin'")"
echo "## P4 cancel on the current backend for every runner version (p2, v0, current)"
for n in p2a cura p2b curb v0b p2c; do ./rn.sh hang-on $n; done
mx $NEW mkjob jcf mix.task 1.0.0 mix-policy 1.0.0 p2a cura p2b curb v0b p2c >/dev/null; mx $NEW run jcf >/dev/null
waitstatus jcf running 6 40; cancelall $NEW jcf >/dev/null; waitstatus jcf cancelled 6 90
attempts jcf | awk -F'|' '{print "   "$2" "$5}'
for n in p2a cura p2b curb v0b p2c; do echo "   task processes in $n: $(procs $n)"; ./rn.sh hang-off $n; done
echo "NULL runner_id attempts at the end: $(pq 'select count(*) from cronhub.execution_attempts where runner_id is null') of $(pq 'select count(*) from cronhub.execution_attempts'); open attempts: $(pq 'select count(*) from cronhub.execution_attempts where finished_at is null')"
} > $S/evidence/p4-final.txt 2>&1
echo DONE >> $S/evidence/p4-final.txt
