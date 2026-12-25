#!/usr/bin/env bash
# execdump.sh <project> <outfile>: every 30 s dump per-minute execution lag and attempt outcomes of scheduled executions (read-only, own stack).
P=$1; out=$2
while sleep 30; do
  docker exec $P-db-1 psql -U webkit -d webkit -At -F, -c "COPY (
SELECT e.scheduled_for_utc, count(DISTINCT e.id) AS execs, count(*) AS attempts,
 round(min(extract(epoch FROM e.created_at-e.scheduled_for_utc))::numeric,2) AS lag_min, round(max(extract(epoch FROM e.created_at-e.scheduled_for_utc))::numeric,2) AS lag_max,
 count(*) FILTER (WHERE a.status='missed') AS missed, count(*) FILTER (WHERE a.status='skipped_overlap') AS skipped, count(*) FILTER (WHERE a.status IN ('succeeded','failed','unknown')) AS ran,
 count(*) FILTER (WHERE a.status IN ('queued','claimed','running')) AS open
FROM cronhub.job_executions e JOIN cronhub.execution_targets t ON t.execution_id=e.id JOIN cronhub.execution_attempts a ON a.target_id=t.id
WHERE e.trigger_kind='schedule' GROUP BY 1 ORDER BY 1) TO STDOUT WITH CSV HEADER" > "$out.tmp" 2>/dev/null && [ -s "$out.tmp" ] && mv "$out.tmp" "$out"
done
