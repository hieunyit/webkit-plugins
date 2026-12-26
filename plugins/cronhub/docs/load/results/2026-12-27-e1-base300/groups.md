2026-12-27-e1-base300: toplevel statement time over 591 s (counters since the window-start reset): 149 s = 0.25 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 52131 | 2 | 55 | 56 | 38 % | 0.10 | 3.0 |
| claim query (CronHub) | 37411 | 2 | 24 | 26 | 17 % | 0.04 | 0.3 |
| machine credential lookup (core) | 52162 | 1 | 18 | 19 | 13 % | 0.03 | 0.0 |
| audit queue drain poll + chain append | 20752 | 5 | 10 | 15 | 10 % | 0.03 | 8.7 |
| other | 60576 | 3 | 12 | 15 | 10 % | 0.02 | 2.3 |
| ledger (start/result/renew/check statements) | 26510 | 2 | 6 | 8 | 5 % | 0.01 | 5.3 |
| runner/binding FOR UPDATE + heartbeat updates | 71901 | 0 | 7 | 7 | 5 % | 0.01 | 4.1 |
| incident mirror + incident job | 734 | 0 | 1 | 2 | 1 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 172634 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 1770 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 52131 | 0.03 | 1.05 | 56 | 0.096 | `SELECT core_api.machine_require($1)` |
| 37411 | 0.05 | 0.65 | 26 | 0.044 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 49723 | 0.01 | 0.34 | 17 | 0.030 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 3112 | 0.00 | 1.87 | 6 | 0.010 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 2785 | 1.75 | 0.05 | 5 | 0.008 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 52147 | 0.00 | 0.09 | 5 | 0.008 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 4859 | 0.07 | 0.51 | 3 | 0.005 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 590 | 0.26 | 4.38 | 3 | 0.005 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 590 | 0.17 | 3.87 | 2 | 0.004 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
| 3113 | 0.00 | 0.64 | 2 | 0.003 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
