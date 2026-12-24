2026-12-24-rerun2-ha: toplevel statement time over 594 s (counters since the window-start reset): 65 s = 0.11 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 16696 | 0 | 18 | 18 | 28 % | 0.03 | 7.5 |
| other | 38816 | 3 | 8 | 11 | 17 % | 0.02 | 2.1 |
| scope provider lookup (groups_public/runners) | 35022 | 0 | 10 | 10 | 16 % | 0.02 | 0.0 |
| audit queue drain poll + chain append | 24965 | 2 | 4 | 6 | 9 % | 0.01 | 3.1 |
| claim query (CronHub) | 11198 | 1 | 4 | 5 | 8 % | 0.01 | 0.1 |
| runner/binding FOR UPDATE + heartbeat updates | 24399 | 0 | 4 | 4 | 6 % | 0.01 | 1.4 |
| machine credential lookup (core) | 16757 | 0 | 3 | 4 | 6 % | 0.01 | 0.0 |
| ledger (start/result/renew/check statements) | 9046 | 1 | 2 | 3 | 4 % | 0.00 | 1.8 |
| machine proof insert (Webkit, own commit) | 16697 | 0 | 2 | 2 | 3 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 16757 | 0 | 1 | 1 | 2 % | 0.00 | 0.0 |
| incident mirror + incident job | 606 | 0 | 1 | 1 | 2 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 92713 | 0 | 0 | 0 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 16696 | 0.00 | 1.10 | 18 | 0.031 | `SELECT core_api.machine_require($1)` |
| 35020 | 0.00 | 0.29 | 10 | 0.017 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 11198 | 0.09 | 0.37 | 5 | 0.009 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 16757 | 0.01 | 0.20 | 4 | 0.006 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 16727 | 0.00 | 0.17 | 3 | 0.005 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 502 | 0.18 | 4.79 | 2 | 0.004 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 1043 | 0.00 | 1.95 | 2 | 0.003 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 16697 | 0.00 | 0.11 | 2 | 0.003 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 1033 | 1.75 | 0.04 | 2 | 0.003 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 202 | 0.01 | 6.54 | 1 | 0.002 | `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plu` |
