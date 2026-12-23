SELECT e.id,t.id,a.id,r.id,coalesce(r.catalog_id,''),coalesce(r.catalog_version,''),r.policy_id,r.policy_version,r.max_run_seconds,b.capabilities @> ARRAY[$6::text],a.lease_until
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
 ORDER BY e.created_at,a.id LIMIT 1 FOR UPDATE OF a,j SKIP LOCKED FOR SHARE OF s SKIP LOCKED