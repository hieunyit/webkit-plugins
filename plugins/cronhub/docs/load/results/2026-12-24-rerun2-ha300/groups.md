2026-12-24-rerun2-ha300: toplevel statement time over 713 s (counters since the window-start reset): 169 s = 0.24 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| claim query (CronHub) | 19910 | 2 | 49 | 51 | 30 % | 0.07 | 0.3 |
| machine_require (Webkit, incl. its nested statements) | 35320 | 0 | 38 | 38 | 22 % | 0.05 | 16.1 |
| scope provider lookup (groups_public/runners) | 72614 | 0 | 20 | 21 | 12 % | 0.03 | 0.0 |
| audit queue drain poll + chain append | 58173 | 6 | 12 | 17 | 10 % | 0.02 | 9.8 |
| other | 78581 | 3 | 12 | 16 | 9 % | 0.02 | 4.0 |
| machine credential lookup (core) | 35542 | 0 | 7 | 7 | 4 % | 0.01 | 0.0 |
| ledger (start/result/renew/check statements) | 28464 | 2 | 6 | 7 | 4 % | 0.01 | 6.2 |
| runner/binding FOR UPDATE + heartbeat updates | 56143 | 0 | 5 | 5 | 3 % | 0.01 | 3.3 |
| machine proof insert (Webkit, own commit) | 35321 | 0 | 4 | 4 | 2 % | 0.01 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 35376 | 0 | 2 | 2 | 1 % | 0.00 | 0.0 |
| transaction control (BEGIN/COMMIT/SET) | 197619 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| incident mirror + incident job | 168 | 0 | 0 | 0 | 0 % | 0.00 | 0.2 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 19910 | 0.08 | 2.47 | 51 | 0.071 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 35320 | 0.00 | 1.08 | 38 | 0.053 | `SELECT core_api.machine_require($1)` |
| 72612 | 0.00 | 0.28 | 21 | 0.029 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 35542 | 0.01 | 0.20 | 7 | 0.010 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 3355 | 0.00 | 1.82 | 6 | 0.009 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 3282 | 1.65 | 0.04 | 6 | 0.008 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 35321 | 0.00 | 0.11 | 4 | 0.005 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 35351 | 0.00 | 0.08 | 3 | 0.004 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 41538 | 0.01 | 0.06 | 3 | 0.004 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
| 35376 | 0.00 | 0.06 | 2 | 0.003 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
