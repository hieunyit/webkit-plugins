#!/usr/bin/env bash
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"; . $S/h/lib.sh; ports
E=$S/evidence; OUT=$E/s5-backfill-live.txt
MIG=${MIG:?path of the migrations directory}
bf() { # run the statements of 00033 exactly as the file has them (goose directives dropped), autocommit, one statement at a time; print per-statement row counts and timing
  { echo '\timing on'; grep -v '^-- +goose' $MIG/00033_attempt_runner_backfill.sql; } | docker exec -i ${PROJ}-db-1 psql -U webkit -d webkit_test -v ON_ERROR_STOP=1 2>&1 | grep -E '^(UPDATE|Time|SELECT|ERROR)' | paste - - | awk '{print "   " $0}'
}
bfsum() { bf > $S/.bf.out; echo "   statements: $(grep -c '^   UPDATE' $S/.bf.out), rows updated in total: $(awk '/UPDATE/{s+=$2}END{print s+0}' $S/.bf.out), slowest statement: $(awk '/Time:/{for(i=1;i<=NF;i++) if($i=="Time:") print $(i+1)}' $S/.bf.out | sort -n | tail -1) ms"; }
nulls() { echo "NULL runner_id: $(pq 'select count(*) from cronhub.execution_attempts where runner_id is null') of $(pq 'select count(*) from cronhub.execution_attempts'); open NULL: $(pq 'select count(*) from cronhub.execution_attempts where runner_id is null and finished_at is null')"; }
rnds() { for n in p2a cura curb; do ./rn.sh $1 $n; done; }
{
echo "## S5: re-run of the 00033 backfill (statements taken from the migration file, goose directives removed, psql autocommit) on the live database"
echo "file: 00033_attempt_runner_backfill.sql, UPDATE statements in it: $(grep -c '^UPDATE' $MIG/00033_attempt_runner_backfill.sql)"
lbto webkit-new; ledger=$(pq 'select count(*) from cronhub.execution_attempts'); echo "ledger: $ledger attempts"
echo
echo "### S5-0: the table is in the state the aborted first attempt left it (every row NULL, no attempt open): backfill on a quiet database, as baseline"
nulls; l0=$(pq "select pg_current_wal_lsn()"); a=$(date +%s%N); bfsum; b=$(date +%s%N)
echo "wall clock $(( (b-a)/1000000 )) ms, WAL $(pq "select pg_size_pretty(pg_wal_lsn_diff(pg_current_wal_lsn(),'$l0'))")"; nulls
echo
echo "### S5a: realistic. The p2 replica is still up and has just created 3 attempts (NULL runner_id), the runners hold them (running); the backfill runs once, then again"
nulls; rnds hang-on
mx $OLD mkjob je2 mix.task 1.0.0 mix-policy 1.0.0 p2a cura curb >/dev/null; mx $OLD run je2 >/dev/null; waitstatus je2 running 3 40
nulls; attempts je2; E1=$(aids je2 | tr '\n' ' ')
echo "versions before: $(pq "select string_agg(version::text, ',' order by id) from cronhub.execution_attempts where id in ($(aids je2 | sed "s/.*/'&'/" | paste -sd,))")"
MARK=$(date -u +%Y-%m-%dT%H:%M:%SZ)
echo "-- first run"; bfsum; nulls
echo "-- second run (idempotent: expect 0 rows)"; bfsum; nulls
attempts je2
echo "versions after:  $(pq "select string_agg(version::text, ',' order by id) from cronhub.execution_attempts where id in ($(aids je2 | sed "s/.*/'&'/" | paste -sd,))") (the backfill does not bump the optimistic version)"
echo "wait (bounded, 90 s) for a renewal after the backfill: they were renewed through the runner_id = \$1 branch now"
waitreq new $E1 -- renew 200 90
rnds hang-off; waitfinal je2 3 60; attempts je2
echo "task starts: $(execs p2a cura curb)"
tl $E1
echo
echo "### S5b: stress, artificial. All ledger rows set back to NULL (as after a long p2-only period), 3 new NULL attempts held by the runners, backfill timed while renew/check/claim traffic and the operator probe run"
a=$(date +%s%N); l0=$(pq "select pg_current_wal_lsn()"); pq "update cronhub.execution_attempts set runner_id = null" >/dev/null; b=$(date +%s%N)
echo "preparation (not the backfill): set runner_id NULL on every row took $(( (b-a)/1000000 )) ms, WAL $(pq "select pg_size_pretty(pg_wal_lsn_diff(pg_current_wal_lsn(),'$l0'))")"
nulls; rnds hang-on
mx $OLD mkjob jf2 mix.task 1.0.0 mix-policy 1.0.0 p2a cura curb >/dev/null; mx $OLD run jf2 >/dev/null; waitstatus jf2 running 3 40
nulls; E2=$(aids jf2 | tr '\n' ' ')
i=0; while [ $i -lt 90 ]; do n=0; for a in $E2; do [ "$(nreq new $a renew 200)" -ge 1 ] && n=$((n+1)); done; [ $n -ge 3 ] && break; sleep 1; i=$((i+1)); done
echo "first renewals of jf seen after ${i}s (n=$n); sleeping 33 s so that the next renewal lands inside the backfill"; sleep 33
rm -f $E/.s5stop; $S/h/sampler.sh $E/s5-locks.raw $E/.s5stop & SP=$!; $S/h/probe.sh $E/s5-probe.raw $E/.s5stop $NEW & PP=$!
sleep 2; lsn0=$(pq "select pg_current_wal_lsn()"); T0=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ); a=$(date +%s%N)
echo "-- backfill, first run"; bfsum
b=$(date +%s%N); T1=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)
echo "wall clock $(( (b-a)/1000000 )) ms (window $T0 .. $T1), WAL $(pq "select pg_size_pretty(pg_wal_lsn_diff(pg_current_wal_lsn(),'$lsn0'))")"; nulls
sleep 5; echo "-- backfill, second run"; a=$(date +%s%N); bfsum; b=$(date +%s%N); echo "wall clock $(( (b-a)/1000000 )) ms"; nulls
touch $E/.s5stop; wait $SP $PP 2>/dev/null
echo "-- requests on the current replica during the first run, per route"; docker logs ${PROJ}-webkit-new-1 2>&1 | python3 -I $S/h/reqs.py "$T0" "$T1"
echo "-- renew lines in the window (UTC time, status, ms, route)"; docker logs ${PROJ}-webkit-new-1 2>&1 | python3 -I $S/h/reqs.py "$T0" "$T1" 'renew' -v | grep -v '^  '
echo "-- lock samples: $(wc -l < $E/s5-locks.raw) samples, with a lock-waiting session: $(awk '$2>0||$3>0' $E/s5-locks.raw | wc -l), max waiting sessions $(awk 'BEGIN{m=0}{if($2+0>m)m=$2+0}END{print m}' $E/s5-locks.raw), max ungranted locks $(awk 'BEGIN{m=0}{if($3+0>m)m=$3+0}END{print m}' $E/s5-locks.raw)"
echo "   statements seen by the sampler (longest running at sample time):"; awk '$4!="-"{ $1="";$2="";$3=""; print}' $E/s5-locks.raw | sed 's/^ *[0-9.]* //' | sort | uniq -c | sort -rn | head -4
echo "-- operator probe: $(wc -l < $E/s5-probe.raw) calls, non-200 $(grep -vc 'status=200' $E/s5-probe.raw), max $(sed 's/.*latency_ms=//' $E/s5-probe.raw | sort -n | tail -1) ms, median $(sed 's/.*latency_ms=//' $E/s5-probe.raw | sort -n | awk '{a[NR]=$1}END{print a[int((NR+1)/2)]}') ms"
echo "-- postgres log in the window: 'still waiting for' $(docker logs --since "$T0" ${PROJ}-db-1 2>&1 | grep -c 'still waiting for'), deadlock $(docker logs --since "$T0" ${PROJ}-db-1 2>&1 | grep -c 'deadlock detected'), statements over 500 ms (log_min_duration_statement):"
docker logs --since "$T0" ${PROJ}-db-1 2>&1 | grep 'duration:' | sed 's/^[0-9: .-]*UTC \[[0-9]*\] //' | cut -c1-120 | sort | uniq -c | sort -rn | head -6
rnds hang-off; waitfinal jf2 3 60; attempts jf2; echo "task starts: $(execs p2a cura curb)"; tl $E2
echo
echo "### S5c: after the last p2 replica: stop it, run the backfill once more, check the precondition of the follow-up release"
dc stop webkit-old 2>&1 | tail -1
nulls; echo "-- backfill"; bfsum; nulls
echo "-- dry run of the follow-up release's last step, rolled back (not the release's own migration): ALTER ... SET NOT NULL"
{ echo '\timing on'; echo 'BEGIN;'; echo 'ALTER TABLE cronhub.execution_attempts ALTER COLUMN runner_id SET NOT NULL;'; echo 'ROLLBACK;'; } | docker exec -i ${PROJ}-db-1 psql -U webkit -d webkit_test 2>&1 | grep -E 'ALTER|Time|ROLLBACK|ERROR' | sed 's/^/   /'
echo "column still nullable after the rollback: $(pq "select is_nullable from information_schema.columns where table_schema='cronhub' and table_name='execution_attempts' and column_name='runner_id'")"
integrity
} > $OUT 2>&1
echo DONE >> $OUT
