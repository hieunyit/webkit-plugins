2026-12-24-rerun2-run1000p5: toplevel statement time over 895 s (counters since the window-start reset): 687 s = 0.77 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 249438 | 0 | 242 | 242 | 35 % | 0.27 | 114.4 |
| scope provider lookup (groups_public/runners) | 502156 | 0 | 120 | 120 | 17 % | 0.13 | 0.0 |
| audit queue drain poll + chain append | 358358 | 22 | 54 | 76 | 11 % | 0.08 | 42.9 |
| claim query (CronHub) | 166668 | 3 | 68 | 71 | 10 % | 0.08 | 1.8 |
| machine credential lookup (core) | 252522 | 1 | 42 | 43 | 6 % | 0.05 | 0.0 |
| other | 499396 | 5 | 28 | 33 | 5 % | 0.04 | 10.4 |
| ledger (start/result/renew/check statements) | 135216 | 4 | 28 | 32 | 5 % | 0.04 | 26.6 |
| runner/binding FOR UPDATE + heartbeat updates | 365276 | 0 | 27 | 27 | 4 % | 0.03 | 21.8 |
| machine proof insert (Webkit, own commit) | 249438 | 0 | 23 | 23 | 3 % | 0.03 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 249750 | 0 | 15 | 15 | 2 % | 0.02 | 0.0 |
| transaction control (BEGIN/COMMIT/SET) | 1348447 | 0 | 4 | 4 | 1 % | 0.00 | 0.0 |
| incident mirror + incident job | 228 | 0 | 0 | 0 | 0 % | 0.00 | 0.4 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 249438 | 0.00 | 0.97 | 242 | 0.271 | `SELECT core_api.machine_require($1)` |
| 502156 | 0.00 | 0.24 | 120 | 0.134 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 166668 | 0.02 | 0.41 | 71 | 0.080 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 252522 | 0.00 | 0.17 | 43 | 0.048 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 249438 | 0.00 | 0.09 | 23 | 0.026 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 15656 | 0.00 | 1.48 | 23 | 0.026 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 14672 | 1.43 | 0.04 | 22 | 0.024 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 282046 | 0.00 | 0.06 | 18 | 0.020 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
| 249738 | 0.00 | 0.07 | 18 | 0.020 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 249750 | 0.00 | 0.06 | 15 | 0.016 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
