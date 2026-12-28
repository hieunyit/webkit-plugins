#!/usr/bin/env bash
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"; . $S/h/lib.sh; ports
E=$S/evidence; OUT=$E/s6-o2-cancel.txt
now() { date +%s.%N; }
{
echo "## S6: O2 re-run, operator cancel latency with the #91 fix. Everything through the current replica. cura, curb = current runner (has the fix); p2a = p2 runner (dabe590, before the fix: control)"
lbto webkit-new; sleep 2
for n in p2a cura curb; do ./rn.sh hang-on $n; done
mx $NEW mkjob jo2 mix.task 1.0.0 mix-policy 1.0.0 p2a cura curb >/dev/null; mx $NEW run jo2 >/dev/null
waitstatus jo2 running 3 40
for n in p2a cura curb; do ./rn.sh log $n > $E/.log0-$n; done
pq "select t.runner_name, a.id, a.version from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.job_executions e on e.id=t.execution_id join cronhub.jobs j on j.id=e.job_id where j.slug='jo2' and a.finished_at is null order by 1" > $E/.jo2
sleep 6   # the batched check is every 2 s: run a few checks first
T0=$(now)
while IFS='|' read -r name id ver; do mx $NEW cancel $id $ver >/dev/null; done < $E/.jo2
T1=$(now)
echo "operator cancel requests (3 attempts, sequential API calls) took $(echo "$T1 - $T0" | bc) s"
for n in p2a cura curb; do ( while [ "$(procs $n)" != 0 ]; do sleep 0.2; [ $(echo "$(now) - $T0 > 90" | bc) = 1 ] && { echo "$n: task still running after 90 s (limit)"; exit; }; done; echo "$n: task process gone $(echo "$(now) - $T0" | bc) s after the first cancel request was sent, $(echo "$(now) - $T1" | bc) s after the last was answered" ) & done; wait
waitstatus jo2 cancelled 3 90
attempts jo2
for n in p2a cura curb; do echo "-- runner log of $n from the cancel on:"; ./rn.sh log $n | tail -n +$(( $(wc -l < $E/.log0-$n) + 1 )) | cut -c1-220 | head -14; done
echo "-- server side: check answers canceled / renew refusals (replica new), per attempt:"; tl $(aids jo2)
for n in p2a cura curb; do ./rn.sh hang-off $n; done
} > $OUT 2>&1
echo DONE >> $OUT
