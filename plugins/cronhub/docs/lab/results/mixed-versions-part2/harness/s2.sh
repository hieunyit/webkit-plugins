#!/usr/bin/env bash
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"; . $S/h/lib.sh; ports
E=$S/evidence; OUT=$E/s2-null-held-switch.txt
{
echo "## S2 (a): runners hold their own NULL-runner_id attempts (created by the p2 replica after 00036), then all traffic moves to the current replica"
echo "schema: cronhub max migration $(pq 'select max(version_id) from cronhub.goose_db_version where is_applied'); runner_id column present: $(hascol); LB target: p2 replica"
echo "task starts before: $(execs p2a cura curb)"
for n in p2a cura curb; do ./rn.sh hang-on $n; done
MIX_POLICY=queue mx $OLD mkjob ja mix.task 1.0.0 mix-policy 1.0.0 p2a cura curb >/dev/null
echo "job ja: concurrency_policy=$(pq "select r.concurrency_policy||' max_parallel='||r.max_parallel from cronhub.job_revisions r join cronhub.jobs j on j.id=r.job_id where j.slug='ja'")"
mx $OLD run ja >/dev/null
waitstatus ja running 3 40
echo "first run (created and claimed and started through the p2 replica):"; attempts ja
A1=$(aids ja | tr '\n' ' ')
echo "attempt ids: $A1"
RIDB=$(mx $OLD runner-id curb)
echo "== switch: LB -> current replica"
TS=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ); lbto webkit-new
sleep 3
mx $NEW run ja >/dev/null
echo "second run created through the CURRENT replica (queue policy: one pending attempt per machine):"; attempts ja
echo "-- observation (bounded: until every first attempt had a renew 200 on the current replica, at most 110 s)"
i=0; while [ $i -lt 110 ]; do
  ok=1; for a in $A1; do [ "$(nreq new $a renew 200)" -ge 1 ] || ok=0; done
  [ $ok = 1 ] && break; sleep 2; i=$((i+2))
  [ $((i%20)) = 0 ] && echo "   t+${i}s statuses: $(pq "select t.runner_name||':'||a.status from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.jobs j on j.id=t.job_id where j.slug='ja' order by a.attempt_no, t.runner_name, a.id" | tr '\n' ' ')"
done
echo "observation ended after ${i}s; renew 200 seen on the current replica for every first attempt: $([ $ok = 1 ] && echo yes || echo NO)"
echo "claim polls of curb (slots 2, free slot, queued second attempt waiting) on the current replica since the switch: 204=$(docker logs ${PROJ}-webkit-new-1 2>&1 | grep "runners/$RIDB/claim\"" | grep -c '"status":204') 200=$(docker logs ${PROJ}-webkit-new-1 2>&1 | grep "runners/$RIDB/claim\"" | grep -c '"status":200')"
echo "state before release (second attempts must still be queued, first running):"; attempts ja
echo "task starts before release: $(execs p2a cura curb) (3 more than before expected, none for the queued attempts)"
echo "-- release"
for n in p2a cura curb; do ./rn.sh hang-off $n; done
waitfinal ja 6 120
attempts ja
echo "task starts after: $(execs p2a cura curb) (each +2 over the 'before' line)"
echo "runner_id of the first attempts after the run: $(pq "select count(*) filter (where a.runner_id is null) from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.jobs j on j.id=t.job_id where j.slug='ja'") NULL of $(pq "select count(*) from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.jobs j on j.id=t.job_id where j.slug='ja'")"
echo "-- per attempt, requests per replica (path suffix, status), first run:"; routes $A1
echo "-- second run:"; routes $(aids ja | tail -3)
echo "-- check requests on the current replica carrying the NULL attempts: $(docker logs ${PROJ}-webkit-new-1 2>&1 | python3 -I $S/h/reqs.py "$TS" 2999 'attempts/check')"
integrity
} > $OUT 2>&1
echo DONE >> $OUT
