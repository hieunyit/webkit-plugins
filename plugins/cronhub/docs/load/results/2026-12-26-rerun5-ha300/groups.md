2026-12-26-rerun5-ha300: toplevel statement time over 713 s (counters since the window-start reset): 146 s = 0.21 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 62030 | 2 | 63 | 65 | 45 % | 0.09 | 3.6 |
| machine credential lookup (core) | 62068 | 1 | 20 | 21 | 14 % | 0.03 | 0.0 |
| other | 68905 | 4 | 14 | 18 | 12 % | 0.03 | 4.1 |
| audit queue drain poll + chain append | 21933 | 5 | 10 | 15 | 10 % | 0.02 | 9.7 |
| claim query (CronHub) | 45092 | 2 | 8 | 10 | 7 % | 0.01 | 0.3 |
| ledger (start/result/renew/check statements) | 28511 | 2 | 6 | 8 | 5 % | 0.01 | 6.2 |
| runner/binding FOR UPDATE + heartbeat updates | 85687 | 0 | 7 | 7 | 5 % | 0.01 | 4.8 |
| transaction control (BEGIN/COMMIT/SET) | 203279 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 1862 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| incident mirror + incident job | 160 | 0 | 0 | 0 | 0 % | 0.00 | 0.2 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 62030 | 0.03 | 1.02 | 65 | 0.092 | `SELECT core_api.machine_require($1)` |
| 55445 | 0.01 | 0.33 | 19 | 0.026 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 45092 | 0.04 | 0.18 | 10 | 0.014 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 3349 | 0.00 | 1.80 | 6 | 0.008 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 62049 | 0.00 | 0.08 | 5 | 0.007 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 2962 | 1.61 | 0.04 | 5 | 0.007 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 620 | 0.18 | 3.63 | 2 | 0.003 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 6623 | 0.03 | 0.32 | 2 | 0.003 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 5137 | 0.05 | 0.40 | 2 | 0.003 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 620 | 0.09 | 3.57 | 2 | 0.003 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
