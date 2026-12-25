2026-12-27-e1-base1000: toplevel statement time over 895 s (counters since the window-start reset): 686 s = 0.77 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 261160 | 7 | 304 | 311 | 45 % | 0.35 | 14.8 |
| machine credential lookup (core) | 262900 | 1 | 96 | 97 | 14 % | 0.11 | 0.0 |
| claim query (CronHub) | 187568 | 5 | 79 | 83 | 12 % | 0.09 | 1.8 |
| audit queue drain poll + chain append | 94426 | 23 | 46 | 70 | 10 % | 0.08 | 42.4 |
| other | 280203 | 5 | 34 | 39 | 6 % | 0.04 | 10.8 |
| ledger (start/result/renew/check statements) | 131034 | 5 | 34 | 39 | 6 % | 0.04 | 27.2 |
| runner/binding FOR UPDATE + heartbeat updates | 360607 | 0 | 34 | 34 | 5 % | 0.04 | 21.2 |
| incident mirror + incident job | 1102 | 1 | 5 | 6 | 1 % | 0.01 | 0.4 |
| transaction control (BEGIN/COMMIT/SET) | 846823 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |
| scope provider lookup (groups_public/runners) | 2672 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 261160 | 0.03 | 1.16 | 311 | 0.348 | `SELECT core_api.machine_require($1)` |
| 255680 | 0.00 | 0.36 | 94 | 0.105 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 187568 | 0.03 | 0.42 | 83 | 0.093 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 15268 | 0.00 | 1.78 | 27 | 0.030 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 261363 | 0.00 | 0.09 | 23 | 0.026 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 11511 | 1.74 | 0.05 | 21 | 0.023 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 24173 | 0.02 | 0.57 | 14 | 0.016 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 15268 | 0.00 | 0.62 | 9 | 0.011 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
| 49622 | 0.00 | 0.18 | 9 | 0.010 | `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1` |
| 891 | 0.23 | 8.27 | 8 | 0.008 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
