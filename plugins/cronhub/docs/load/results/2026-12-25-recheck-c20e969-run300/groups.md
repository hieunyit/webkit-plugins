2026-12-25-recheck-c20e969-run300: toplevel statement time over 590 s (counters since the window-start reset): 153 s = 0.26 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 51767 | 0 | 52 | 52 | 34 % | 0.09 | 2.9 |
| scope provider lookup (groups_public/runners) | 53561 | 0 | 17 | 17 | 11 % | 0.03 | 0.0 |
| claim query (CronHub) | 37149 | 2 | 14 | 16 | 11 % | 0.03 | 0.3 |
| other | 109903 | 3 | 12 | 15 | 10 % | 0.03 | 2.2 |
| audit queue drain poll + chain append | 19460 | 5 | 9 | 14 | 9 % | 0.02 | 8.5 |
| machine credential lookup (core) | 51797 | 0 | 10 | 11 | 7 % | 0.02 | 0.0 |
| ledger (start/result/renew/check statements) | 26442 | 2 | 6 | 8 | 5 % | 0.01 | 5.0 |
| runner/binding FOR UPDATE + heartbeat updates | 71362 | 0 | 6 | 6 | 4 % | 0.01 | 4.1 |
| machine proof insert (Webkit, own commit) | 51767 | 0 | 6 | 6 | 4 % | 0.01 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 51797 | 0 | 4 | 4 | 2 % | 0.01 | 0.0 |
| incident mirror + incident job | 716 | 0 | 1 | 2 | 1 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 171260 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 51767 | 0.00 | 1.01 | 52 | 0.089 | `SELECT core_api.machine_require($1)` |
| 53561 | 0.00 | 0.32 | 17 | 0.029 | `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id` |
| 37149 | 0.06 | 0.38 | 16 | 0.027 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 51797 | 0.01 | 0.20 | 11 | 0.018 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 51767 | 0.00 | 0.11 | 6 | 0.010 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 3103 | 0.00 | 1.78 | 6 | 0.009 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 2935 | 1.65 | 0.04 | 5 | 0.008 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 51782 | 0.00 | 0.08 | 4 | 0.007 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 51797 | 0.00 | 0.07 | 4 | 0.006 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
| 588 | 0.27 | 4.62 | 3 | 0.005 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
