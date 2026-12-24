2026-12-25-rerun4-run100: toplevel statement time over 896 s (counters since the window-start reset): 97 s = 0.11 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 26268 | 0 | 29 | 29 | 30 % | 0.03 | 1.5 |
| other | 76026 | 4 | 16 | 20 | 20 % | 0.02 | 1.6 |
| scope provider lookup (groups_public/runners) | 29036 | 0 | 11 | 11 | 11 % | 0.01 | 0.0 |
| audit queue drain poll + chain append | 11165 | 3 | 5 | 9 | 9 % | 0.01 | 4.6 |
| claim query (CronHub) | 18904 | 2 | 5 | 7 | 7 % | 0.01 | 0.1 |
| machine credential lookup (core) | 26357 | 0 | 6 | 6 | 6 % | 0.01 | 0.0 |
| runner/binding FOR UPDATE + heartbeat updates | 36218 | 0 | 6 | 6 | 6 % | 0.01 | 1.9 |
| ledger (start/result/renew/check statements) | 13504 | 1 | 4 | 5 | 5 % | 0.01 | 2.8 |
| machine proof insert (Webkit, own commit) | 26268 | 0 | 3 | 3 | 3 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 26357 | 0 | 2 | 2 | 2 % | 0.00 | 0.0 |
| transaction control (BEGIN/COMMIT/SET) | 89963 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |
| incident mirror + incident job | 136 | 0 | 0 | 0 | 0 % | 0.00 | 0.1 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 26268 | 0.00 | 1.10 | 29 | 0.032 | `SELECT core_api.machine_require($1)` |
| 29036 | 0.00 | 0.36 | 11 | 0.012 | `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id` |
| 18904 | 0.11 | 0.25 | 7 | 0.008 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 26357 | 0.01 | 0.22 | 6 | 0.007 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 893 | 0.19 | 5.45 | 5 | 0.006 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 26312 | 0.00 | 0.17 | 4 | 0.005 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 1568 | 0.00 | 2.09 | 3 | 0.004 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 26268 | 0.00 | 0.12 | 3 | 0.004 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 1552 | 1.89 | 0.05 | 3 | 0.003 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 358 | 0.00 | 6.03 | 2 | 0.002 | `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plu` |
