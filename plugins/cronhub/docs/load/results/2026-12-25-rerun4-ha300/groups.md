2026-12-25-rerun4-ha300: toplevel statement time over 708 s (counters since the window-start reset): 174 s = 0.25 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 61363 | 0 | 65 | 65 | 38 % | 0.09 | 3.5 |
| scope provider lookup (groups_public/runners) | 63246 | 0 | 22 | 22 | 13 % | 0.03 | 0.0 |
| other | 132408 | 4 | 14 | 18 | 10 % | 0.03 | 3.8 |
| audit queue drain poll + chain append | 20055 | 6 | 10 | 16 | 9 % | 0.02 | 8.9 |
| machine credential lookup (core) | 61431 | 0 | 13 | 13 | 8 % | 0.02 | 0.0 |
| claim query (CronHub) | 44732 | 2 | 8 | 9 | 5 % | 0.01 | 0.3 |
| ledger (start/result/renew/check statements) | 27547 | 2 | 6 | 8 | 5 % | 0.01 | 5.5 |
| runner/binding FOR UPDATE + heartbeat updates | 84805 | 0 | 8 | 8 | 5 % | 0.01 | 4.7 |
| machine proof insert (Webkit, own commit) | 61363 | 0 | 7 | 7 | 4 % | 0.01 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 61402 | 0 | 4 | 4 | 2 % | 0.01 | 0.0 |
| incident mirror + incident job | 768 | 0 | 2 | 2 | 1 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 200769 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 61363 | 0.00 | 1.07 | 65 | 0.092 | `SELECT core_api.machine_require($1)` |
| 63244 | 0.00 | 0.34 | 22 | 0.031 | `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id` |
| 61431 | 0.00 | 0.21 | 13 | 0.019 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 44732 | 0.04 | 0.17 | 9 | 0.013 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 61363 | 0.00 | 0.11 | 7 | 0.010 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 3180 | 0.00 | 1.96 | 6 | 0.009 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 3051 | 1.80 | 0.05 | 6 | 0.008 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 61385 | 0.00 | 0.09 | 5 | 0.008 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 61402 | 0.00 | 0.07 | 4 | 0.006 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
| 614 | 0.21 | 4.06 | 3 | 0.004 | `SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id,j.env,j.slug,j.version,j.active_revision_id, j.pause_r` |
