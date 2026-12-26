2026-12-27-e1-run1000a: toplevel statement time over 886 s (counters since the window-start reset): 731 s = 0.82 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 260785 | 8 | 317 | 325 | 45 % | 0.37 | 14.8 |
| claim query (CronHub) | 187428 | 12 | 103 | 115 | 16 % | 0.13 | 1.8 |
| machine credential lookup (core) | 260793 | 1 | 94 | 95 | 13 % | 0.11 | 0.0 |
| audit queue drain poll + chain append | 86014 | 19 | 49 | 69 | 9 % | 0.08 | 42.0 |
| ledger (start/result/renew/check statements) | 130168 | 7 | 35 | 42 | 6 % | 0.05 | 28.1 |
| other | 277792 | 6 | 31 | 38 | 5 % | 0.04 | 10.6 |
| runner/binding FOR UPDATE + heartbeat updates | 359319 | 0 | 34 | 34 | 5 % | 0.04 | 19.7 |
| incident mirror + incident job | 1104 | 1 | 6 | 7 | 1 % | 0.01 | 0.5 |
| transaction control (BEGIN/COMMIT/SET) | 835277 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |
| scope provider lookup (groups_public/runners) | 2652 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 260785 | 0.03 | 1.22 | 325 | 0.367 | `SELECT core_api.machine_require($1)` |
| 187428 | 0.06 | 0.55 | 115 | 0.129 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 252228 | 0.00 | 0.36 | 91 | 0.103 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 15220 | 0.00 | 1.97 | 30 | 0.034 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 260789 | 0.00 | 0.09 | 23 | 0.026 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 9600 | 1.76 | 0.05 | 17 | 0.020 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 24097 | 0.05 | 0.59 | 15 | 0.017 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 15221 | 0.00 | 0.63 | 10 | 0.011 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
| 49265 | 0.00 | 0.18 | 9 | 0.010 | `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1` |
| 187428 | 0.00 | 0.04 | 7 | 0.008 | `SELECT CASE WHEN capabilities @> ARRAY[$2::text] AND jsonb_typeof(profile->'slots')='number' THEN least(greate` |
