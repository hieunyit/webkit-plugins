2026-12-25-rerun3-run1000nj: toplevel statement time over 895 s (counters since the window-start reset): 836 s = 0.94 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 242685 | 0 | 288 | 288 | 34 % | 0.32 | 111.8 |
| scope provider lookup (groups_public/runners) | 488914 | 0 | 147 | 147 | 18 % | 0.16 | 0.0 |
| audit queue drain poll + chain append | 351230 | 28 | 66 | 94 | 11 % | 0.11 | 43.6 |
| claim query (CronHub) | 162118 | 5 | 79 | 84 | 10 % | 0.09 | 1.8 |
| machine credential lookup (core) | 248763 | 1 | 53 | 53 | 6 % | 0.06 | 0.0 |
| ledger (start/result/renew/check statements) | 134431 | 6 | 35 | 41 | 5 % | 0.05 | 28.1 |
| other | 486485 | 6 | 33 | 38 | 5 % | 0.04 | 11.2 |
| runner/binding FOR UPDATE + heartbeat updates | 356385 | 0 | 33 | 33 | 4 % | 0.04 | 20.8 |
| machine proof insert (Webkit, own commit) | 242686 | 0 | 29 | 29 | 3 % | 0.03 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 243146 | 0 | 18 | 19 | 2 % | 0.02 | 0.0 |
| transaction control (BEGIN/COMMIT/SET) | 1314929 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |
| incident mirror + incident job | 1099 | 1 | 4 | 5 | 1 % | 0.01 | 0.6 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 242685 | 0.00 | 1.19 | 288 | 0.322 | `SELECT core_api.machine_require($1)` |
| 488914 | 0.00 | 0.30 | 147 | 0.165 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 162118 | 0.03 | 0.48 | 84 | 0.094 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 248763 | 0.00 | 0.21 | 53 | 0.060 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 15573 | 0.00 | 1.87 | 29 | 0.033 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 242686 | 0.00 | 0.12 | 29 | 0.032 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 14641 | 1.86 | 0.05 | 28 | 0.031 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 243137 | 0.00 | 0.09 | 21 | 0.023 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 275227 | 0.00 | 0.07 | 19 | 0.022 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
| 243146 | 0.00 | 0.08 | 19 | 0.021 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
