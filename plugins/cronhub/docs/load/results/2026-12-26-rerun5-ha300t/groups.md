2026-12-26-rerun5-ha300t: toplevel statement time over 586 s (counters since the window-start reset): 128 s = 0.22 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 51317 | 1 | 51 | 53 | 41 % | 0.09 | 2.9 |
| machine credential lookup (core) | 51343 | 0 | 17 | 17 | 13 % | 0.03 | 0.0 |
| audit queue drain poll + chain append | 20242 | 5 | 10 | 15 | 12 % | 0.03 | 8.5 |
| other | 56791 | 3 | 10 | 13 | 10 % | 0.02 | 2.2 |
| claim query (CronHub) | 36692 | 1 | 12 | 13 | 10 % | 0.02 | 0.3 |
| ledger (start/result/renew/check statements) | 26503 | 1 | 6 | 8 | 6 % | 0.01 | 5.0 |
| runner/binding FOR UPDATE + heartbeat updates | 70888 | 0 | 6 | 6 | 5 % | 0.01 | 4.1 |
| incident mirror + incident job | 630 | 0 | 1 | 1 | 1 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 169351 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 1482 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 51317 | 0.03 | 1.00 | 53 | 0.090 | `SELECT core_api.machine_require($1)` |
| 46257 | 0.00 | 0.33 | 15 | 0.026 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 36692 | 0.03 | 0.33 | 13 | 0.023 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 3111 | 0.00 | 1.86 | 6 | 0.010 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 2735 | 1.67 | 0.05 | 5 | 0.008 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 51330 | 0.00 | 0.08 | 4 | 0.007 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 4860 | 0.05 | 0.47 | 3 | 0.004 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 494 | 0.18 | 4.44 | 2 | 0.004 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 494 | 0.12 | 3.90 | 2 | 0.003 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
| 3112 | 0.00 | 0.62 | 2 | 0.003 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
