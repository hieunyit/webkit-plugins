2026-12-25-rerun4-run1000: toplevel statement time over 897 s (counters since the window-start reset): 699 s = 0.78 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 249547 | 0 | 284 | 284 | 41 % | 0.32 | 14.2 |
| scope provider lookup (groups_public/runners) | 252421 | 0 | 84 | 85 | 12 % | 0.09 | 0.0 |
| claim query (CronHub) | 189102 | 4 | 54 | 58 | 8 % | 0.06 | 0.9 |
| machine credential lookup (core) | 252690 | 1 | 55 | 55 | 8 % | 0.06 | 0.0 |
| runner/binding FOR UPDATE + heartbeat updates | 347959 | 0 | 49 | 49 | 7 % | 0.06 | 20.8 |
| audit queue drain poll + chain append | 49000 | 15 | 27 | 42 | 6 % | 0.05 | 22.6 |
| other | 504108 | 5 | 33 | 38 | 5 % | 0.04 | 10.2 |
| machine proof insert (Webkit, own commit) | 249547 | 0 | 30 | 30 | 4 % | 0.03 | 0.0 |
| ledger (start/result/renew/check statements) | 82877 | 4 | 21 | 25 | 4 % | 0.03 | 18.9 |
| scope permission check (SubjectHasPermInScopes) | 249750 | 0 | 19 | 19 | 3 % | 0.02 | 0.0 |
| incident mirror + incident job | 1057 | 1 | 8 | 9 | 1 % | 0.01 | 0.6 |
| transaction control (BEGIN/COMMIT/SET) | 788241 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 249547 | 0.00 | 1.14 | 284 | 0.316 | `SELECT core_api.machine_require($1)` |
| 252421 | 0.00 | 0.33 | 85 | 0.094 | `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id` |
| 189102 | 0.02 | 0.29 | 58 | 0.065 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 252690 | 0.00 | 0.22 | 55 | 0.061 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 249547 | 0.00 | 0.12 | 30 | 0.033 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 49108 | 0.00 | 0.52 | 26 | 0.029 | `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1` |
| 249743 | 0.00 | 0.09 | 22 | 0.024 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 249750 | 0.00 | 0.08 | 19 | 0.021 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
| 8030 | 0.00 | 1.96 | 16 | 0.018 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 7544 | 1.90 | 0.05 | 15 | 0.016 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
