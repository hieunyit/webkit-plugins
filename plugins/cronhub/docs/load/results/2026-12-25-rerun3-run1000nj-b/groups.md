2026-12-25-rerun3-run1000nj-b: toplevel statement time over 896 s (counters since the window-start reset): 794 s = 0.89 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 242522 | 0 | 260 | 260 | 33 % | 0.29 | 111.2 |
| scope provider lookup (groups_public/runners) | 488644 | 0 | 139 | 139 | 17 % | 0.15 | 0.0 |
| audit queue drain poll + chain append | 351329 | 28 | 65 | 93 | 12 % | 0.10 | 43.4 |
| claim query (CronHub) | 162132 | 4 | 85 | 89 | 11 % | 0.10 | 1.8 |
| machine credential lookup (core) | 249082 | 1 | 49 | 50 | 6 % | 0.06 | 0.0 |
| ledger (start/result/renew/check statements) | 133773 | 6 | 35 | 40 | 5 % | 0.04 | 28.1 |
| other | 485866 | 5 | 31 | 36 | 5 % | 0.04 | 11.2 |
| runner/binding FOR UPDATE + heartbeat updates | 356995 | 0 | 32 | 32 | 4 % | 0.04 | 20.5 |
| machine proof insert (Webkit, own commit) | 242521 | 0 | 27 | 27 | 3 % | 0.03 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 243013 | 0 | 17 | 17 | 2 % | 0.02 | 0.0 |
| transaction control (BEGIN/COMMIT/SET) | 1314705 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |
| incident mirror + incident job | 1094 | 1 | 4 | 5 | 1 % | 0.01 | 0.6 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 242522 | 0.00 | 1.07 | 260 | 0.290 | `SELECT core_api.machine_require($1)` |
| 488644 | 0.00 | 0.28 | 139 | 0.155 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 162132 | 0.03 | 0.52 | 89 | 0.100 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 249082 | 0.00 | 0.20 | 50 | 0.056 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 15559 | 0.00 | 1.88 | 29 | 0.033 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 14696 | 1.82 | 0.05 | 28 | 0.031 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 242521 | 0.00 | 0.11 | 27 | 0.031 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 243005 | 0.00 | 0.08 | 20 | 0.022 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 275258 | 0.00 | 0.07 | 19 | 0.021 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
| 243013 | 0.00 | 0.07 | 17 | 0.019 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
