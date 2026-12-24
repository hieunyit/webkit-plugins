2026-12-25-rerun3-run1000-conc128: toplevel statement time over 893 s (counters since the window-start reset): 807 s = 0.90 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 242150 | 0 | 264 | 264 | 33 % | 0.30 | 110.9 |
| scope provider lookup (groups_public/runners) | 488166 | 0 | 137 | 137 | 17 % | 0.15 | 0.0 |
| claim query (CronHub) | 172780 | 5 | 94 | 98 | 12 % | 0.11 | 1.8 |
| audit queue drain poll + chain append | 350315 | 27 | 66 | 94 | 12 % | 0.10 | 42.9 |
| machine credential lookup (core) | 251388 | 1 | 51 | 52 | 6 % | 0.06 | 0.0 |
| ledger (start/result/renew/check statements) | 131257 | 7 | 33 | 39 | 5 % | 0.04 | 27.7 |
| other | 494280 | 5 | 33 | 38 | 5 % | 0.04 | 10.7 |
| runner/binding FOR UPDATE + heartbeat updates | 338185 | 0 | 29 | 29 | 4 % | 0.03 | 19.6 |
| machine proof insert (Webkit, own commit) | 242149 | 0 | 28 | 28 | 3 % | 0.03 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 242778 | 0 | 18 | 18 | 2 % | 0.02 | 0.0 |
| incident mirror + incident job | 1097 | 1 | 5 | 6 | 1 % | 0.01 | 0.6 |
| transaction control (BEGIN/COMMIT/SET) | 1313312 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 242150 | 0.00 | 1.09 | 264 | 0.295 | `SELECT core_api.machine_require($1)` |
| 488166 | 0.00 | 0.28 | 137 | 0.153 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 172780 | 0.03 | 0.54 | 98 | 0.110 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 251388 | 0.00 | 0.20 | 52 | 0.058 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 15369 | 0.00 | 1.83 | 28 | 0.032 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 242149 | 0.00 | 0.11 | 28 | 0.031 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 14586 | 1.83 | 0.05 | 27 | 0.031 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 275034 | 0.00 | 0.07 | 20 | 0.023 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
| 242763 | 0.00 | 0.08 | 19 | 0.022 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 242778 | 0.00 | 0.07 | 18 | 0.020 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
