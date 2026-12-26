2026-12-28-soak: toplevel statement time over 50188 s (counters since the window-start reset): 25288 s = 0.50 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| claim query (CronHub) | 3209736 | 12419 | 2167 | 14587 | 58 % | 0.29 | 23.5 |
| machine_require (Webkit, incl. its nested statements) | 4456225 | 132 | 4808 | 4940 | 20 % | 0.10 | 252.0 |
| machine credential lookup (core) | 4459172 | 49 | 1589 | 1638 | 6 % | 0.03 | 0.2 |
| audit queue drain poll + chain append | 1656605 | 480 | 831 | 1311 | 5 % | 0.03 | 1281.9 |
| other | 5088085 | 167 | 969 | 1136 | 4 % | 0.02 | 1447.2 |
| ledger (start/result/renew/check statements) | 2188617 | 124 | 641 | 765 | 3 % | 0.02 | 1951.8 |
| runner/binding FOR UPDATE + heartbeat updates | 6136262 | 12 | 572 | 584 | 2 % | 0.01 | 350.9 |
| incident mirror + incident job | 61833 | 46 | 127 | 172 | 1 % | 0.00 | 34.8 |
| transaction control (BEGIN/COMMIT/SET) | 14683553 | 0 | 99 | 99 | 0 % | 0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 150555 | 4 | 53 | 57 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 300 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 3209736 | 3.87 | 0.68 | 14587 | 0.291 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 4456225 | 0.03 | 1.08 | 4940 | 0.098 | `SELECT core_api.machine_require($1)` |
| 4319050 | 0.01 | 0.36 | 1563 | 0.031 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 253906 | 0.00 | 1.93 | 491 | 0.010 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 4457626 | 0.00 | 0.09 | 401 | 0.008 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 224133 | 1.72 | 0.05 | 397 | 0.008 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 50186 | 0.11 | 4.56 | 235 | 0.005 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 408721 | 0.04 | 0.53 | 233 | 0.005 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 50184 | 0.04 | 4.07 | 206 | 0.004 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
| 254212 | 0.00 | 0.63 | 161 | 0.003 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
