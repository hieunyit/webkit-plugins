#!/usr/bin/env bash
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"; . $S/h/lib.sh; ports
E=$S/evidence; OUT=$E/s1-migrate-live.txt
{
echo "## S1: migrate 00030 -> current while attempts run (p2 replica serving, LB -> p2 replica, runner p2a = p2 build, cura = current build)"
echo "ledger before: $(pq 'select count(*) from cronhub.execution_attempts') attempts, max cronhub migration $(pq 'select max(version_id) from cronhub.goose_db_version where is_applied'), runner_id column present: $(hascol)"
for n in p2a cura; do ./rn.sh hang-on $n; done
mx $OLD mkjob js1 mix.task 1.0.0 mix-policy 1.0.0 p2a cura >/dev/null; mx $OLD run js1 >/dev/null
waitstatus js1 running 2 40
attempts js1
T0=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)
# let each attempt see its first renewal, then start the migration about 33 s later so that the next renewal (about 40 s after) lands inside it
i=0; while [ $i -lt 90 ]; do n=$(docker logs ${PROJ}-webkit-old-1 2>&1 | grep '"http request"' | grep -c '/attempts/[0-9a-f-]*/renew"'); [ "$n" -ge 2 ] && break; sleep 1; i=$((i+1)); done
echo "first renewals observed on the p2 replica: $n after ${i}s"; sleep 33
rm -f $E/.s1stop; $S/h/sampler.sh $E/s1-locks.raw $E/.s1stop & SP=$!; $S/h/probe.sh $E/s1-probe.raw $E/.s1stop $OLD & PP=$!
sleep 2
lsn0=$(pq "select pg_current_wal_lsn()")
TM0=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ); a=$(date +%s%N)
dc run --rm -T migrate-new 2>&1 | tail -2
b=$(date +%s%N); TM1=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)
echo "migrate-new (00030 -> current) took $(( (b-a)/1000000 )) ms wall clock (container start included); window $TM0 .. $TM1"
echo "WAL written during the migration: $(pq "select pg_size_pretty(pg_wal_lsn_diff(pg_current_wal_lsn(),'$lsn0'))")"
sleep 6; touch $E/.s1stop; wait $SP $PP 2>/dev/null
echo "max cronhub migration now: $(pq 'select max(version_id) from cronhub.goose_db_version where is_applied'); invalid indexes: $(pq "select count(*) from pg_index i join pg_class c on c.oid=i.indexrelid join pg_namespace n on n.oid=c.relnamespace where n.nspname='cronhub' and not i.indisvalid"); attempts_open_by_runner present: $(pq "select count(*) from pg_indexes where indexname='attempts_open_by_runner'")"
echo "NULL runner_id after migrate: $(pq 'select count(*) from cronhub.execution_attempts where runner_id is null') of $(pq 'select count(*) from cronhub.execution_attempts'); js1 attempts (open at migrate time):"
attempts js1
echo "-- p2 replica requests during the migration window (+-3 s), all cronhub routes"
docker logs ${PROJ}-webkit-old-1 2>&1 | python3 -I $S/h/reqs.py "$TM0" "$TM1"
echo "-- of which renew and check, line by line (UTC time, status, duration ms, route)"
docker logs ${PROJ}-webkit-old-1 2>&1 | python3 -I $S/h/reqs.py "$TM0" "$TM1" 'renew|check$' -v | grep -v '^  '
echo "-- samples (time, sessions waiting on a lock, ungranted pg_locks, longest ALTER/UPDATE/INDEX statement running):"
echo "   samples: $(wc -l < $E/s1-locks.raw); samples with a waiting session: $(awk '$2>0||$3>0' $E/s1-locks.raw | wc -l); max waiting sessions: $(awk 'BEGIN{m=0}{if($2>m)m=$2}END{print m}' $E/s1-locks.raw)"
awk '$4!="-"' $E/s1-locks.raw | head -4; echo "   ... (statements seen:)"; awk '$4!="-"{ $1="";$2="";$3=""; print}' $E/s1-locks.raw | sed 's/^ *[0-9.]* //' | sort | uniq -c | sort -rn | head -8
echo "-- operator API probe through the migration: $(wc -l < $E/s1-probe.raw) calls, non-200: $(grep -vc 'status=200' $E/s1-probe.raw), max latency $(sed 's/.*latency_ms=//' $E/s1-probe.raw | sort -n | tail -1) ms, median $(sed 's/.*latency_ms=//' $E/s1-probe.raw | sort -n | awk '{a[NR]=$1}END{print a[int((NR+1)/2)]}') ms"
echo "-- postgres log: lock waits and deadlocks since the start of the run: $(docker logs ${PROJ}-db-1 2>&1 | grep -c 'still waiting for'), deadlocks: $(docker logs ${PROJ}-db-1 2>&1 | grep -c 'deadlock detected'); slow statements >=500 ms:"
docker logs ${PROJ}-db-1 2>&1 | grep 'duration:' | sed 's/^[0-9: .-]*UTC \[[0-9]*\] //' | cut -c1-160 | head -12
echo "-- release the hold: attempts finish through the p2 replica"
for n in p2a cura; do ./rn.sh hang-off $n; done
waitfinal js1 2 90
attempts js1
echo "renew/check/result of js1 attempts, per replica:"; routes $(pq "select a.id from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.jobs j on j.id=t.job_id where j.slug='js1'")
echo "task starts: p2a=$(./rn.sh execs p2a) cura=$(./rn.sh execs cura) (jseed 1 each + js1 1 each = 2 each expected)"
} > $OUT 2>&1
echo DONE >> $OUT
