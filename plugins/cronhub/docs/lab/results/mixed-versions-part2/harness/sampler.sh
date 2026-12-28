#!/usr/bin/env bash
# sampler.sh <outfile> <flagfile> : every ~0.25 s, until <flagfile> exists, one line per sample: UTC time, sessions waiting on a lock
# (pg_stat_activity wait_event_type=Lock), ungranted pg_locks, and the longest running statement of the app/migrate sessions.
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"
out=$1; flag=$2; : > $out
while [ ! -e $flag ]; do
  r=$(docker exec ${PROJ}-db-1 psql -U webkit -d webkit_test -At -F' ' -c "select to_char(clock_timestamp(),'HH24:MI:SS.MS'), (select count(*) from pg_stat_activity where wait_event_type='Lock'), (select count(*) from pg_locks where not granted), coalesce((select round(extract(epoch from now()-query_start)::numeric,2)||' '||left(regexp_replace(query,'\s+',' ','g'),60) from pg_stat_activity where state='active' and pid<>pg_backend_pid() and query ~* '(ALTER|UPDATE cronhub|CREATE INDEX|DROP INDEX)' order by query_start limit 1),'-')" 2>&1)
  echo "$r" >> $out
done
