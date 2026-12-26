2026-12-27-e1-run300: toplevel statement time over 590 s (counters since the window-start reset): 150 s = 0.25 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 52029 | 2 | 58 | 60 | 40 % | 0.10 | 2.9 |
| machine credential lookup (core) | 52055 | 1 | 19 | 20 | 13 % | 0.03 | 0.0 |
| claim query (CronHub) | 37316 | 4 | 15 | 18 | 12 % | 0.03 | 0.3 |
| audit queue drain poll + chain append | 20274 | 6 | 10 | 16 | 11 % | 0.03 | 8.6 |
| other | 60451 | 4 | 12 | 16 | 11 % | 0.03 | 2.3 |
| ledger (start/result/renew/check statements) | 26439 | 3 | 7 | 9 | 6 % | 0.02 | 5.4 |
| runner/binding FOR UPDATE + heartbeat updates | 71706 | 0 | 7 | 7 | 5 % | 0.01 | 4.0 |
| incident mirror + incident job | 731 | 1 | 2 | 2 | 1 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 171937 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 1761 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 52029 | 0.03 | 1.11 | 60 | 0.101 | `SELECT core_api.machine_require($1)` |
| 51126 | 0.01 | 0.36 | 19 | 0.032 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 37316 | 0.10 | 0.39 | 18 | 0.031 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 3084 | 0.00 | 2.10 | 6 | 0.011 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 2721 | 1.86 | 0.05 | 5 | 0.009 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 52042 | 0.00 | 0.09 | 5 | 0.008 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 4894 | 0.15 | 0.48 | 3 | 0.005 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 587 | 0.43 | 4.27 | 3 | 0.005 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 587 | 0.60 | 4.01 | 3 | 0.005 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
| 3085 | 0.00 | 0.64 | 2 | 0.003 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
