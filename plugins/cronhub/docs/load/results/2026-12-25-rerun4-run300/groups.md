2026-12-25-rerun4-run300: toplevel statement time over 596 s (counters since the window-start reset): 148 s = 0.25 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 50056 | 0 | 56 | 56 | 38 % | 0.09 | 2.8 |
| scope provider lookup (groups_public/runners) | 51859 | 0 | 18 | 19 | 12 % | 0.03 | 0.0 |
| other | 112082 | 3 | 12 | 15 | 10 % | 0.02 | 2.4 |
| claim query (CronHub) | 38936 | 2 | 11 | 13 | 9 % | 0.02 | 0.1 |
| runner/binding FOR UPDATE + heartbeat updates | 69837 | 0 | 11 | 12 | 8 % | 0.02 | 4.0 |
| machine credential lookup (core) | 50077 | 0 | 11 | 11 | 8 % | 0.02 | 0.0 |
| audit queue drain poll + chain append | 7601 | 2 | 4 | 6 | 4 % | 0.01 | 3.3 |
| machine proof insert (Webkit, own commit) | 50056 | 0 | 6 | 6 | 4 % | 0.01 | 0.0 |
| ledger (start/result/renew/check statements) | 13275 | 2 | 3 | 5 | 3 % | 0.01 | 3.2 |
| scope permission check (SubjectHasPermInScopes) | 50077 | 0 | 4 | 4 | 3 % | 0.01 | 0.0 |
| incident mirror + incident job | 698 | 0 | 2 | 2 | 1 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 158134 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 50056 | 0.00 | 1.12 | 56 | 0.094 | `SELECT core_api.machine_require($1)` |
| 51859 | 0.00 | 0.36 | 19 | 0.031 | `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id` |
| 38936 | 0.05 | 0.28 | 13 | 0.021 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 50077 | 0.01 | 0.22 | 11 | 0.019 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 9885 | 0.00 | 0.66 | 7 | 0.011 | `UPDATE cronhub.runners SET last_seen_at=clock_timestamp() WHERE id=$1` |
| 50056 | 0.00 | 0.12 | 6 | 0.010 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 50067 | 0.00 | 0.09 | 5 | 0.008 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 50077 | 0.00 | 0.07 | 4 | 0.006 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
| 594 | 0.14 | 4.15 | 3 | 0.004 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
| 1074 | 0.00 | 2.17 | 2 | 0.004 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
