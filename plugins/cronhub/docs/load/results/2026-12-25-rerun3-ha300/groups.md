2026-12-25-rerun3-ha300: toplevel statement time over 714 s (counters since the window-start reset): 225 s = 0.32 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 61629 | 0 | 70 | 70 | 31 % | 0.10 | 27.6 |
| scope provider lookup (groups_public/runners) | 125206 | 0 | 37 | 37 | 17 % | 0.05 | 0.0 |
| claim query (CronHub) | 45037 | 2 | 31 | 33 | 15 % | 0.05 | 0.3 |
| audit queue drain poll + chain append | 84734 | 6 | 14 | 20 | 9 % | 0.03 | 9.4 |
| other | 130687 | 4 | 14 | 18 | 8 % | 0.03 | 4.3 |
| machine credential lookup (core) | 61721 | 0 | 13 | 13 | 6 % | 0.02 | 0.0 |
| ledger (start/result/renew/check statements) | 29305 | 2 | 9 | 11 | 5 % | 0.02 | 6.6 |
| runner/binding FOR UPDATE + heartbeat updates | 85234 | 0 | 8 | 8 | 4 % | 0.01 | 4.8 |
| machine proof insert (Webkit, own commit) | 61631 | 0 | 7 | 7 | 3 % | 0.01 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 61674 | 0 | 4 | 4 | 2 % | 0.01 | 0.0 |
| incident mirror + incident job | 778 | 0 | 2 | 2 | 1 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 330946 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 61629 | 0.00 | 1.13 | 70 | 0.097 | `SELECT core_api.machine_require($1)` |
| 125204 | 0.00 | 0.30 | 37 | 0.053 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 45037 | 0.04 | 0.69 | 33 | 0.047 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 61721 | 0.01 | 0.20 | 13 | 0.018 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 61631 | 0.00 | 0.11 | 7 | 0.010 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 3198 | 0.00 | 1.97 | 6 | 0.009 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 3066 | 1.89 | 0.05 | 6 | 0.008 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 61654 | 0.00 | 0.08 | 5 | 0.007 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 61674 | 0.00 | 0.07 | 4 | 0.006 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
| 69002 | 0.00 | 0.05 | 4 | 0.005 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
