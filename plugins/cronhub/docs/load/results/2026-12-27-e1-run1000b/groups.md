2026-12-27-e1-run1000b: toplevel statement time over 893 s (counters since the window-start reset): 739 s = 0.83 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 262910 | 8 | 330 | 338 | 46 % | 0.38 | 14.9 |
| claim query (CronHub) | 188896 | 12 | 92 | 104 | 14 % | 0.12 | 1.8 |
| machine credential lookup (core) | 262930 | 1 | 96 | 97 | 13 % | 0.11 | 0.0 |
| audit queue drain poll + chain append | 88097 | 20 | 50 | 70 | 9 % | 0.08 | 42.8 |
| ledger (start/result/renew/check statements) | 132431 | 7 | 37 | 44 | 6 % | 0.05 | 28.1 |
| other | 280662 | 6 | 31 | 38 | 5 % | 0.04 | 11.4 |
| runner/binding FOR UPDATE + heartbeat updates | 361722 | 0 | 35 | 35 | 5 % | 0.04 | 20.8 |
| incident mirror + incident job | 1111 | 1 | 5 | 6 | 1 % | 0.01 | 0.6 |
| transaction control (BEGIN/COMMIT/SET) | 843321 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |
| scope provider lookup (groups_public/runners) | 2673 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 262910 | 0.03 | 1.26 | 338 | 0.379 | `SELECT core_api.machine_require($1)` |
| 188896 | 0.06 | 0.49 | 104 | 0.116 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 260721 | 0.00 | 0.36 | 96 | 0.107 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 15497 | 0.00 | 1.98 | 31 | 0.034 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 262920 | 0.00 | 0.09 | 24 | 0.027 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 9995 | 1.75 | 0.05 | 18 | 0.020 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 24623 | 0.06 | 0.60 | 16 | 0.018 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 15498 | 0.00 | 0.63 | 10 | 0.011 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
| 49401 | 0.00 | 0.19 | 9 | 0.011 | `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1` |
| 188896 | 0.00 | 0.04 | 7 | 0.008 | `SELECT CASE WHEN capabilities @> ARRAY[$2::text] AND jsonb_typeof(profile->'slots')='number' THEN least(greate` |
