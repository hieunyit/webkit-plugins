2026-12-26-rerun5-run1000: toplevel statement time over 895 s (counters since the window-start reset): 667 s = 0.75 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 258438 | 7 | 302 | 309 | 46 % | 0.35 | 14.6 |
| machine credential lookup (core) | 261922 | 1 | 97 | 98 | 15 % | 0.11 | 0.0 |
| audit queue drain poll + chain append | 94868 | 22 | 49 | 71 | 11 % | 0.08 | 42.0 |
| claim query (CronHub) | 185190 | 4 | 60 | 64 | 10 % | 0.07 | 1.7 |
| other | 269770 | 6 | 34 | 40 | 6 % | 0.04 | 10.7 |
| ledger (start/result/renew/check statements) | 132440 | 5 | 34 | 39 | 6 % | 0.04 | 26.1 |
| runner/binding FOR UPDATE + heartbeat updates | 357466 | 0 | 34 | 34 | 5 % | 0.04 | 20.9 |
| incident mirror + incident job | 1107 | 1 | 4 | 5 | 1 % | 0.01 | 0.6 |
| transaction control (BEGIN/COMMIT/SET) | 839849 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |
| scope provider lookup (groups_public/runners) | 2660 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 258438 | 0.03 | 1.17 | 309 | 0.345 | `SELECT core_api.machine_require($1)` |
| 259225 | 0.00 | 0.37 | 96 | 0.108 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 185190 | 0.02 | 0.32 | 64 | 0.072 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 15328 | 0.00 | 1.88 | 29 | 0.032 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 258830 | 0.00 | 0.09 | 23 | 0.026 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 11728 | 1.80 | 0.05 | 22 | 0.024 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 24322 | 0.03 | 0.56 | 14 | 0.016 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 15329 | 0.00 | 0.65 | 10 | 0.011 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
| 49318 | 0.00 | 0.18 | 9 | 0.010 | `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1` |
| 887 | 0.24 | 8.48 | 8 | 0.009 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
