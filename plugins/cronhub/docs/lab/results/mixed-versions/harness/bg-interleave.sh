#!/usr/bin/env bash
. $S/lib.sh
{
echo "## P3-6 interleaved fleet: 2 runners (p2a p2b) on the p2 replica, 3 (cura curb v0b) on the current replica; operator runs alternate between the replicas"
for n in p2a cura p2b curb v0b; do ./rn.sh stop $n; done
for n in p2a p2b; do ./rn.sh server $n webkit-old; done
for n in cura curb v0b; do ./rn.sh server $n webkit-new; done
sleep 2; for n in p2a cura p2b curb v0b; do ./rn.sh start $n; done; sleep 4
pre=$(for n in p2a cura p2b curb v0b; do echo -n "$n=$(./rn.sh execs $n) "; done); echo "task starts before: $pre"
mx $NEW mkjob jall mix.task 1.0.0 mix-policy 1.0.0 p2a cura p2b curb v0b >/dev/null
total=0
for k in 1 2 3 4 5 6; do
  b=$OLD; [ $((k%2)) = 0 ] && b=$NEW
  mx $b run jall >/dev/null; total=$((total+5)); waitfinal jall $total 40 >/dev/null || echo "run $k not settled"
done
attempts jall | awk -F'|' '{c[$2" "$5]++} END{for(k in c) print "   "k": "c[k]}' | sort
echo "attempts of jall: $(pq "select count(*) from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id join cronhub.jobs j on j.id=e.job_id where j.slug='jall'") ; succeeded: $(cnt jall succeeded)"
post=$(for n in p2a cura p2b curb v0b; do echo -n "$n=$(./rn.sh execs $n) "; done); echo "task starts after:  $post (each +6 expected)"
echo "NULL runner_id attempts among jall: $(pq "select count(*) from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.jobs j on j.id=t.job_id where j.slug='jall' and a.runner_id is null"), set: $(pq "select count(*) from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.jobs j on j.id=t.job_id where j.slug='jall' and a.runner_id is not null")"
} > $S/evidence/p3-interleave.txt 2>&1
echo DONE >> $S/evidence/p3-interleave.txt
