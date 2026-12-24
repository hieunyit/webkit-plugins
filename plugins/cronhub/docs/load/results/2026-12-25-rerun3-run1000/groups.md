2026-12-25-rerun3-run1000: toplevel statement time over 895 s (counters since the window-start reset): 876 s = 0.98 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 252002 | 0 | 304 | 304 | 35 % | 0.34 | 116.2 |
| scope provider lookup (groups_public/runners) | 507592 | 0 | 155 | 155 | 18 % | 0.17 | 0.0 |
| claim query (CronHub) | 180192 | 4 | 95 | 99 | 11 % | 0.11 | 1.8 |
| audit queue drain poll + chain append | 358283 | 26 | 66 | 92 | 11 % | 0.10 | 42.1 |
| machine credential lookup (core) | 258297 | 1 | 56 | 57 | 6 % | 0.06 | 0.0 |
| other | 512502 | 5 | 33 | 38 | 4 % | 0.04 | 10.2 |
| ledger (start/result/renew/check statements) | 131528 | 5 | 33 | 38 | 4 % | 0.04 | 26.2 |
| runner/binding FOR UPDATE + heartbeat updates | 349784 | 0 | 32 | 32 | 4 % | 0.04 | 20.8 |
| machine proof insert (Webkit, own commit) | 252001 | 0 | 30 | 30 | 3 % | 0.03 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 252478 | 0 | 20 | 20 | 2 % | 0.02 | 0.0 |
| transaction control (BEGIN/COMMIT/SET) | 1359630 | 0 | 6 | 6 | 1 % | 0.01 | 0.0 |
| incident mirror + incident job | 1102 | 1 | 4 | 5 | 1 % | 0.01 | 0.5 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 252002 | 0.00 | 1.20 | 304 | 0.339 | `SELECT core_api.machine_require($1)` |
| 507592 | 0.00 | 0.31 | 155 | 0.174 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 180192 | 0.02 | 0.53 | 99 | 0.111 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 258297 | 0.00 | 0.22 | 57 | 0.063 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 252001 | 0.00 | 0.12 | 30 | 0.034 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 15255 | 0.00 | 1.83 | 28 | 0.031 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 14293 | 1.80 | 0.05 | 26 | 0.029 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 252468 | 0.00 | 0.09 | 22 | 0.025 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 283932 | 0.00 | 0.07 | 21 | 0.024 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
| 252478 | 0.00 | 0.08 | 20 | 0.022 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
