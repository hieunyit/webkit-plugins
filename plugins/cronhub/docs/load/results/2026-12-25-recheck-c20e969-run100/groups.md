2026-12-25-recheck-c20e969-run100: toplevel statement time over 900 s (counters since the window-start reset): 89 s = 0.10 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 26317 | 0 | 26 | 26 | 29 % | 0.03 | 1.5 |
| other | 62596 | 4 | 13 | 17 | 19 % | 0.02 | 1.6 |
| scope provider lookup (groups_public/runners) | 29096 | 0 | 10 | 10 | 11 % | 0.01 | 0.0 |
| audit queue drain poll + chain append | 11039 | 3 | 5 | 8 | 9 % | 0.01 | 4.6 |
| claim query (CronHub) | 18918 | 2 | 4 | 6 | 7 % | 0.01 | 0.1 |
| machine credential lookup (core) | 26405 | 0 | 5 | 6 | 6 % | 0.01 | 0.0 |
| runner/binding FOR UPDATE + heartbeat updates | 36257 | 0 | 5 | 5 | 6 % | 0.01 | 2.2 |
| ledger (start/result/renew/check statements) | 13389 | 1 | 3 | 5 | 5 % | 0.01 | 2.8 |
| machine proof insert (Webkit, own commit) | 26317 | 0 | 3 | 3 | 3 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 26405 | 0 | 2 | 2 | 2 % | 0.00 | 0.0 |
| incident mirror + incident job | 1045 | 0 | 1 | 2 | 2 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 90022 | 0 | 0 | 0 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 26317 | 0.00 | 0.97 | 26 | 0.028 | `SELECT core_api.machine_require($1)` |
| 29096 | 0.00 | 0.33 | 10 | 0.011 | `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id` |
| 18918 | 0.10 | 0.23 | 6 | 0.007 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 26405 | 0.02 | 0.20 | 6 | 0.006 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 897 | 0.13 | 4.90 | 5 | 0.005 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 26361 | 0.00 | 0.15 | 4 | 0.004 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 26317 | 0.00 | 0.11 | 3 | 0.003 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 1546 | 0.00 | 1.92 | 3 | 0.003 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 1529 | 1.72 | 0.04 | 3 | 0.003 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 360 | 0.00 | 6.16 | 2 | 0.002 | `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plu` |
