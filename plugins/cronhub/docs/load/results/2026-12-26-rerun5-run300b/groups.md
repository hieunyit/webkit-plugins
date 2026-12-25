2026-12-26-rerun5-run300b: toplevel statement time over 599 s (counters since the window-start reset): 137 s = 0.23 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 52669 | 1 | 52 | 54 | 39 % | 0.09 | 3.0 |
| claim query (CronHub) | 37942 | 2 | 17 | 18 | 13 % | 0.03 | 0.3 |
| machine credential lookup (core) | 52696 | 1 | 17 | 18 | 13 % | 0.03 | 0.0 |
| audit queue drain poll + chain append | 20427 | 5 | 9 | 15 | 11 % | 0.02 | 8.7 |
| other | 58975 | 3 | 11 | 14 | 10 % | 0.02 | 2.2 |
| ledger (start/result/renew/check statements) | 26298 | 2 | 6 | 8 | 6 % | 0.01 | 5.4 |
| runner/binding FOR UPDATE + heartbeat updates | 72544 | 0 | 6 | 6 | 5 % | 0.01 | 4.2 |
| incident mirror + incident job | 748 | 0 | 2 | 2 | 1 % | 0.00 | 0.2 |
| transaction control (BEGIN/COMMIT/SET) | 174043 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 1788 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 52669 | 0.03 | 0.99 | 54 | 0.090 | `SELECT core_api.machine_require($1)` |
| 37942 | 0.05 | 0.44 | 18 | 0.031 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 48903 | 0.01 | 0.32 | 16 | 0.027 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 3078 | 0.00 | 1.85 | 6 | 0.010 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 2741 | 1.66 | 0.04 | 5 | 0.008 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 52682 | 0.00 | 0.08 | 4 | 0.007 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 4809 | 0.08 | 0.47 | 3 | 0.004 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 596 | 0.22 | 3.88 | 2 | 0.004 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 596 | 0.18 | 3.79 | 2 | 0.004 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
| 3079 | 0.00 | 0.62 | 2 | 0.003 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
