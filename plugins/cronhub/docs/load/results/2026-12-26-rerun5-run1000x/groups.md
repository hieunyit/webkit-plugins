2026-12-26-rerun5-run1000: toplevel statement time over 899 s (counters since the window-start reset): 667 s = 0.74 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 259290 | 7 | 312 | 319 | 48 % | 0.36 | 14.7 |
| machine credential lookup (core) | 262418 | 1 | 96 | 98 | 15 % | 0.11 | 0.0 |
| audit queue drain poll + chain append | 93310 | 22 | 48 | 70 | 10 % | 0.08 | 42.3 |
| claim query (CronHub) | 186140 | 5 | 50 | 55 | 8 % | 0.06 | 1.7 |
| ledger (start/result/renew/check statements) | 131016 | 6 | 34 | 40 | 6 % | 0.04 | 27.7 |
| other | 269689 | 6 | 33 | 39 | 6 % | 0.04 | 10.7 |
| runner/binding FOR UPDATE + heartbeat updates | 358672 | 0 | 34 | 34 | 5 % | 0.04 | 20.9 |
| incident mirror + incident job | 1112 | 1 | 5 | 6 | 1 % | 0.01 | 0.7 |
| transaction control (BEGIN/COMMIT/SET) | 841005 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |
| scope provider lookup (groups_public/runners) | 2677 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 259290 | 0.03 | 1.20 | 319 | 0.356 | `SELECT core_api.machine_require($1)` |
| 256499 | 0.00 | 0.37 | 95 | 0.105 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 186140 | 0.03 | 0.27 | 55 | 0.062 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 15185 | 0.00 | 1.85 | 28 | 0.031 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 259616 | 0.00 | 0.09 | 23 | 0.026 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 11612 | 1.76 | 0.05 | 21 | 0.023 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 23950 | 0.02 | 0.53 | 13 | 0.015 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 15186 | 0.00 | 0.64 | 10 | 0.011 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
| 49528 | 0.00 | 0.18 | 9 | 0.010 | `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1` |
| 892 | 0.18 | 8.36 | 8 | 0.008 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
