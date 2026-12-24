2026-12-25-rerun3-run1000b: toplevel statement time over 895 s (counters since the window-start reset): 808 s = 0.90 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 245169 | 0 | 271 | 271 | 33 % | 0.30 | 112.4 |
| scope provider lookup (groups_public/runners) | 494345 | 0 | 141 | 141 | 17 % | 0.16 | 0.0 |
| audit queue drain poll + chain append | 352973 | 27 | 66 | 93 | 12 % | 0.10 | 42.6 |
| claim query (CronHub) | 174105 | 5 | 82 | 87 | 11 % | 0.10 | 1.9 |
| machine credential lookup (core) | 255690 | 0 | 52 | 52 | 6 % | 0.06 | 0.0 |
| ledger (start/result/renew/check statements) | 133666 | 6 | 34 | 40 | 5 % | 0.04 | 27.2 |
| other | 500053 | 5 | 32 | 37 | 5 % | 0.04 | 11.1 |
| runner/binding FOR UPDATE + heartbeat updates | 342036 | 0 | 30 | 31 | 4 % | 0.03 | 19.8 |
| machine proof insert (Webkit, own commit) | 245167 | 0 | 28 | 28 | 3 % | 0.03 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 245873 | 0 | 18 | 18 | 2 % | 0.02 | 0.0 |
| transaction control (BEGIN/COMMIT/SET) | 1327934 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |
| incident mirror + incident job | 1087 | 1 | 4 | 5 | 1 % | 0.01 | 0.6 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 245169 | 0.00 | 1.10 | 271 | 0.302 | `SELECT core_api.machine_require($1)` |
| 494345 | 0.00 | 0.29 | 141 | 0.158 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 174105 | 0.03 | 0.47 | 87 | 0.097 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 255690 | 0.00 | 0.20 | 52 | 0.059 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 15383 | 0.00 | 1.89 | 29 | 0.032 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 245167 | 0.00 | 0.11 | 28 | 0.031 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 14541 | 1.82 | 0.05 | 27 | 0.030 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 245866 | 0.00 | 0.08 | 20 | 0.023 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 277738 | 0.00 | 0.07 | 19 | 0.022 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
| 245873 | 0.00 | 0.07 | 18 | 0.020 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
