2026-12-25-rerun3-run300: toplevel statement time over 586 s (counters since the window-start reset): 196 s = 0.33 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 51304 | 0 | 54 | 54 | 28 % | 0.09 | 22.9 |
| claim query (CronHub) | 36913 | 2 | 42 | 44 | 22 % | 0.07 | 0.3 |
| scope provider lookup (groups_public/runners) | 104429 | 0 | 29 | 29 | 15 % | 0.05 | 0.0 |
| audit queue drain poll + chain append | 74083 | 6 | 12 | 18 | 9 % | 0.03 | 8.7 |
| other | 108973 | 3 | 11 | 14 | 7 % | 0.02 | 2.3 |
| machine credential lookup (core) | 51385 | 0 | 10 | 10 | 5 % | 0.02 | 0.0 |
| ledger (start/result/renew/check statements) | 26235 | 2 | 6 | 8 | 4 % | 0.01 | 5.3 |
| runner/binding FOR UPDATE + heartbeat updates | 70699 | 0 | 6 | 6 | 3 % | 0.01 | 3.9 |
| machine proof insert (Webkit, own commit) | 51304 | 0 | 6 | 6 | 3 % | 0.01 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 51340 | 0 | 3 | 4 | 2 % | 0.01 | 0.0 |
| incident mirror + incident job | 727 | 0 | 2 | 2 | 1 % | 0.00 | 0.2 |
| transaction control (BEGIN/COMMIT/SET) | 279262 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 51304 | 0.00 | 1.06 | 54 | 0.093 | `SELECT core_api.machine_require($1)` |
| 36913 | 0.05 | 1.13 | 44 | 0.075 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 104429 | 0.00 | 0.28 | 29 | 0.050 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 51385 | 0.01 | 0.19 | 10 | 0.018 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 51304 | 0.00 | 0.11 | 6 | 0.010 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 3087 | 0.00 | 1.82 | 6 | 0.010 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 2971 | 1.84 | 0.05 | 6 | 0.010 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 51323 | 0.00 | 0.08 | 4 | 0.007 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 51340 | 0.00 | 0.07 | 4 | 0.006 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
| 58878 | 0.00 | 0.06 | 4 | 0.006 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
