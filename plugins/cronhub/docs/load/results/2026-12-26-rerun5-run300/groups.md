2026-12-26-rerun5-run300: toplevel statement time over 589 s (counters since the window-start reset): 96 s = 0.16 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 24021 | 1 | 32 | 33 | 34 % | 0.06 | 1.4 |
| machine credential lookup (core) | 44278 | 1 | 19 | 20 | 21 % | 0.03 | 0.0 |
| other | 30871 | 3 | 10 | 13 | 14 % | 0.02 | 2.1 |
| claim query (CronHub) | 17121 | 2 | 9 | 11 | 11 % | 0.02 | 0.2 |
| audit queue drain poll + chain append | 10863 | 3 | 6 | 9 | 9 % | 0.02 | 4.7 |
| ledger (start/result/renew/check statements) | 16259 | 1 | 4 | 5 | 6 % | 0.01 | 3.5 |
| runner/binding FOR UPDATE + heartbeat updates | 33572 | 0 | 4 | 4 | 4 % | 0.01 | 2.1 |
| transaction control (BEGIN/COMMIT/SET) | 81683 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 813 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| incident mirror + incident job | 92 | 0 | 0 | 0 | 0 % | 0.00 | 0.1 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 24021 | 0.04 | 1.31 | 33 | 0.055 | `SELECT core_api.machine_require($1)` |
| 39797 | 0.01 | 0.46 | 19 | 0.032 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 17121 | 0.10 | 0.53 | 11 | 0.018 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 1507 | 0.00 | 2.13 | 3 | 0.005 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 1299 | 1.99 | 0.05 | 3 | 0.005 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 24150 | 0.01 | 0.10 | 3 | 0.004 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 235 | 0.00 | 7.24 | 2 | 0.003 | `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plu` |
| 4481 | 0.08 | 0.26 | 2 | 0.003 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 271 | 0.37 | 4.93 | 1 | 0.002 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
| 2316 | 0.11 | 0.50 | 1 | 0.002 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
