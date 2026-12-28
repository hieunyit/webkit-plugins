#!/usr/bin/env bash
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"; . $S/h/lib.sh; ports
E=$S/evidence; OUT=$E/s3-midrun-switch.txt
rnds() { for n in p2a cura curb; do ./rn.sh $1 $n; done; }
{
echo "## S3 (b): mid-run replica switch. The LB moves every runner connection between the p2 replica (old) and the current replica (new) while attempts run; no runner restart"
echo "task starts before: $(execs p2a cura curb)"
echo
echo "### Round 1: start on OLD, renew on NEW, renew on OLD, result on NEW. jb (set runner_id, created by the current replica) on p2a+cura; jc (NULL runner_id, created by the p2 replica) on curb"
lbto webkit-old; sleep 3; rnds hang-on
mx $NEW mkjob jb mix.task 1.0.0 mix-policy 1.0.0 p2a cura >/dev/null; mx $OLD mkjob jc mix.task 1.0.0 mix-policy 1.0.0 curb >/dev/null
MARK=$(date -u +%Y-%m-%dT%H:%M:%SZ)
mx $NEW run jb >/dev/null; mx $OLD run jc >/dev/null
waitstatus jb running 2 40; waitstatus jc running 1 40
attempts jb; attempts jc
A=$(aids jb | tr '\n' ' ')$(aids jc | tr '\n' ' '); echo "attempts: $A"
waitreq old $A -- start 200 30
echo "== LB -> new"; MARK=$(date -u +%Y-%m-%dT%H:%M:%SZ); lbto webkit-new
waitreq new $A -- renew 200 80
echo "== LB -> old"; MARK=$(date -u +%Y-%m-%dT%H:%M:%SZ); lbto webkit-old
waitreq old $A -- renew 200 80
echo "== LB -> new, release the hold"; lbto webkit-new; sleep 1; rnds hang-off
waitfinal jb 2 60; waitfinal jc 1 60
attempts jb; attempts jc
echo "-- timeline of every request that named one of the attempts (UTC, replica, step, status):"; tl $A
echo "task starts after round 1: $(execs p2a cura curb) (each +1 expected)"
echo
echo "### Round 2: start on NEW, renew on OLD, renew on NEW, result on OLD. jd (set runner_id, created by the current replica) on all three runners"
lbto webkit-new; sleep 3; rnds hang-on
mx $NEW mkjob jd mix.task 1.0.0 mix-policy 1.0.0 p2a cura curb >/dev/null
mx $NEW run jd >/dev/null
waitstatus jd running 3 40; attempts jd
D=$(aids jd | tr '\n' ' '); echo "attempts: $D"
MARK=$(date -u +%Y-%m-%dT%H:%M:%SZ); waitreq new $D -- start 200 30
echo "== LB -> old"; MARK=$(date -u +%Y-%m-%dT%H:%M:%SZ); lbto webkit-old
waitreq old $D -- renew 200 80
echo "== LB -> new"; MARK=$(date -u +%Y-%m-%dT%H:%M:%SZ); lbto webkit-new
waitreq new $D -- renew 200 80
echo "== LB -> old, release the hold"; lbto webkit-old; sleep 1; rnds hang-off
waitfinal jd 3 60; attempts jd
echo "-- timeline:"; tl $D
echo "task starts after round 2: $(execs p2a cura curb) (each +2 over 'before' in total)"
echo
echo "NULL runner_id among the six attempts of jb jc jd: $(pq "select count(*) from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.jobs j on j.id=t.job_id where j.slug in ('jb','jc','jd') and a.runner_id is null") (expected 1: jc)"
lbto webkit-new
integrity
} > $OUT 2>&1
echo DONE >> $OUT
