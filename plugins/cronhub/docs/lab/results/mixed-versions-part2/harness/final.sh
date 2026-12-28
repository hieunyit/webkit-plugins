#!/usr/bin/env bash
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"; . $S/h/lib.sh; ports
E=$S/evidence
{
integrity
echo
echo "open attempts now: $(pq 'select count(*) from cronhub.execution_attempts where finished_at is null')"
echo "status counts of attempts created in this lab (not the 200 000 seeded history rows, which are all succeeded):"
pq "select status||'|'||n from (select a.status, count(*) n from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id join cronhub.job_executions e on e.id=t.execution_id where e.created_at > now() - interval '3 hours' group by 1) x order by 1"
echo "executions by job (lab jobs):"
pq "select slug||'|'||ex||'|'||att from (select j.slug, count(distinct e.id) ex, count(a.id) att from cronhub.jobs j join cronhub.job_executions e on e.job_id=j.id join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id where e.created_at > now() - interval '3 hours' group by 1) x order by 1"
echo "runner_id of lab attempts (created after the migration; NULL = written by the p2 replica, until the last backfill): none NULL now: $(pq "select count(*) from cronhub.execution_attempts where runner_id is null") NULL"
echo "audit (cronhub.* and auth.machine_issued):"
pq "select action||'|'||n from (select action, count(*) n from core.audit_events where action like 'cronhub.%' or action='auth.machine_issued' group by 1) x order by 1"
echo "plugin quarantine / capability_violation rows: $(pq 'select count(*) from core.audit_plugin_quarantine')"
echo "core.jobs cronhub.*:"
pq "select name||'|'||status||'|'||n from (select name, status, count(*) n from core.jobs where name like 'cronhub.%' group by 1,2) x order by 1" 2>&1 | head -8
echo
echo "migrations: cronhub max $(pq 'select max(version_id) from cronhub.goose_db_version where is_applied'), invalid indexes in schema cronhub: $(pq "select count(*) from pg_index i join pg_class c on c.oid=i.indexrelid join pg_namespace n on n.oid=c.relnamespace where n.nspname='cronhub' and not i.indisvalid")"
} > $E/final-integrity.txt 2>&1
{
for r in old new; do
echo "== replica-$r (old = p2 plugin dabe590, new = current c113c52): requests by method, route, status (all modules)"
docker logs ${PROJ}-webkit-$r-1 2>&1 | jq -r 'select(.msg=="http request") | [.method, .route, .status]|@tsv' | sort | uniq -c | sort -rn | awk '{printf "%7d %-6s %s %s\n",$1,$2,$3,$4}'
echo "   responses with status 5xx: $(docker logs ${PROJ}-webkit-$r-1 2>&1 | grep -c '"msg":"http request".*"status":5[0-9][0-9]')"
echo
done
echo "== operator driver log (every request, no retries): $(wc -l < $E/operator-requests.log) lines"
} > $E/http-statuses.txt 2>&1
echo done
