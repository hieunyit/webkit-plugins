
\pset pager off
\echo === role/db settings
SELECT rolname, rolconfig FROM pg_roles WHERE rolconfig IS NOT NULL;
SELECT * FROM pg_db_role_setting;
\echo === row counts and indexes of claim tables
SELECT c.relname, c.reltuples::bigint, (SELECT count(*) FROM pg_index i WHERE i.indrelid=c.oid) idx, c.relrowsecurity rls FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='cronhub' AND c.relname IN ('execution_attempts','execution_targets','job_executions','job_revisions','jobs','runner_bindings','scope_settings','online_claims') ORDER BY 1;
\echo === RLS in core tables used by machine_require
SELECT relname, relrowsecurity, relforcerowsecurity FROM pg_class WHERE relnamespace='core'::regnamespace AND relname IN ('plugins','plugin_grants','machine_tx_proofs','machine_credentials','service_accounts','users','role_bindings','role_permissions','permissions');
SELECT proname, prosecdef, proconfig, provolatile FROM pg_proc WHERE proname IN ('machine_require','plugin_caller') ;
\echo === claim: planning time over 8 executions of a prepared statement (as webkit plugin role, no rows locked: rolled back)
SELECT r.id AS runner, r.scope_id AS scope, r.env, b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings b ON b.runner_id=r.id LIMIT 1 \gset
BEGIN;
PREPARE claimq(uuid,uuid,text,bigint,int,text) AS SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::text],a.lease_until
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id JOIN cronhub.job_revisions r ON r.id=t.revision_id
 JOIN cronhub.jobs j ON j.id=e.job_id
 JOIN cronhub.runner_bindings b ON b.runner_id=t.runner_id
 JOIN cronhub.scope_settings s ON s.scope_id=t.scope_id AND (s.catalog_id,s.catalog_version,s.policy_id,s.policy_version)=(r.catalog_id,r.catalog_version,r.policy_id,r.policy_version)
 LEFT JOIN cronhub.online_claims c ON c.attempt_id=a.id
 WHERE t.runner_id=$1 AND t.scope_id=$2 AND t.env=$3
 AND ((a.status='queued' AND (e.scheduled_for_utc IS NULL OR e.scheduled_for_utc>=date_trunc('minute',clock_timestamp())))
      OR (a.status='claimed' AND c.generation=$4 AND a.lease_until>clock_timestamp()))
 AND j.active_revision_id=r.id AND j.pause_requested_at IS NULL AND j.archived_at IS NULL AND r.mode<>'local'
 AND b.catalog @> jsonb_build_array(jsonb_build_object('task_id',r.catalog_id,'task_version',r.catalog_version,'policy_id',r.policy_id,'policy_version',r.policy_version))
 AND (r.max_run_seconds=$5 OR b.capabilities @> ARRAY[$6::text]) AND r.max_run_seconds<=s.max_run_cap_seconds
 AND NOT EXISTS(SELECT FROM cronhub.execution_attempts other JOIN cronhub.execution_targets ot ON ot.id=other.target_id
                WHERE ot.runner_id=$1 AND other.lease_until IS NOT NULL AND other.id<>a.id)
 ORDER BY e.created_at,a.id LIMIT 1 FOR UPDATE OF a,j SKIP LOCKED FOR SHARE OF s SKIP LOCKED;
EXPLAIN (ANALYZE, SUMMARY, COSTS OFF, TIMING OFF) EXECUTE claimq(:'runner',:'scope',:'env',:'generation',3600,'long_run/1');
EXPLAIN (ANALYZE, SUMMARY, COSTS OFF, TIMING OFF) EXECUTE claimq(:'runner',:'scope',:'env',:'generation',3600,'long_run/1');
EXPLAIN (ANALYZE, SUMMARY, COSTS OFF, TIMING OFF) EXECUTE claimq(:'runner',:'scope',:'env',:'generation',3600,'long_run/1');
EXPLAIN (ANALYZE, SUMMARY, COSTS OFF, TIMING OFF) EXECUTE claimq(:'runner',:'scope',:'env',:'generation',3600,'long_run/1');
EXPLAIN (ANALYZE, SUMMARY, COSTS OFF, TIMING OFF) EXECUTE claimq(:'runner',:'scope',:'env',:'generation',3600,'long_run/1');
EXPLAIN (ANALYZE, SUMMARY, COSTS OFF, TIMING OFF) EXECUTE claimq(:'runner',:'scope',:'env',:'generation',3600,'long_run/1');
EXPLAIN (ANALYZE, SUMMARY, COSTS OFF, TIMING OFF) EXECUTE claimq(:'runner',:'scope',:'env',:'generation',3600,'long_run/1');
EXPLAIN (ANALYZE, SUMMARY, COSTS OFF, TIMING OFF) EXECUTE claimq(:'runner',:'scope',:'env',:'generation',3600,'long_run/1');
ROLLBACK;
\echo === same statement, planning-time sensitivity
BEGIN;
PREPARE c2(uuid,uuid,text,bigint,int,text) AS SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::text],a.lease_until
 FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id
 JOIN cronhub.job_executions e ON e.id=t.execution_id JOIN cronhub.job_revisions r ON r.id=t.revision_id
 JOIN cronhub.jobs j ON j.id=e.job_id
 JOIN cronhub.runner_bindings b ON b.runner_id=t.runner_id
 JOIN cronhub.scope_settings s ON s.scope_id=t.scope_id AND (s.catalog_id,s.catalog_version,s.policy_id,s.policy_version)=(r.catalog_id,r.catalog_version,r.policy_id,r.policy_version)
 LEFT JOIN cronhub.online_claims c ON c.attempt_id=a.id
 WHERE t.runner_id=$1 AND t.scope_id=$2 AND t.env=$3
 AND ((a.status='queued' AND (e.scheduled_for_utc IS NULL OR e.scheduled_for_utc>=date_trunc('minute',clock_timestamp())))
      OR (a.status='claimed' AND c.generation=$4 AND a.lease_until>clock_timestamp()))
 AND j.active_revision_id=r.id AND j.pause_requested_at IS NULL AND j.archived_at IS NULL AND r.mode<>'local'
 AND b.catalog @> jsonb_build_array(jsonb_build_object('task_id',r.catalog_id,'task_version',r.catalog_version,'policy_id',r.policy_id,'policy_version',r.policy_version))
 AND (r.max_run_seconds=$5 OR b.capabilities @> ARRAY[$6::text]) AND r.max_run_seconds<=s.max_run_cap_seconds
 AND NOT EXISTS(SELECT FROM cronhub.execution_attempts other JOIN cronhub.execution_targets ot ON ot.id=other.target_id
                WHERE ot.runner_id=$1 AND other.lease_until IS NOT NULL AND other.id<>a.id)
 ORDER BY e.created_at,a.id LIMIT 1 FOR UPDATE OF a,j SKIP LOCKED FOR SHARE OF s SKIP LOCKED;
SET LOCAL join_collapse_limit=1; SET LOCAL from_collapse_limit=1;
EXPLAIN (SUMMARY, COSTS OFF) EXECUTE c2(:'runner',:'scope',:'env',:'generation',3600,'long_run/1');
ROLLBACK;
