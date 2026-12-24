2026-12-24-rerun2-run100: toplevel statement time over 899 s (counters since the window-start reset): 95 s = 0.11 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 25573 | 0 | 27 | 27 | 28 % | 0.03 | 11.4 |
| scope provider lookup (groups_public/runners) | 54002 | 0 | 15 | 16 | 16 % | 0.02 | 0.0 |
| other | 59836 | 3 | 12 | 15 | 16 % | 0.02 | 1.4 |
| audit queue drain poll + chain append | 38416 | 3 | 6 | 9 | 9 % | 0.01 | 4.5 |
| claim query (CronHub) | 17170 | 2 | 6 | 8 | 8 % | 0.01 | 0.1 |
| machine credential lookup (core) | 25657 | 0 | 5 | 5 | 6 % | 0.01 | 0.0 |
| ledger (start/result/renew/check statements) | 13456 | 1 | 3 | 5 | 5 % | 0.01 | 2.6 |
| runner/binding FOR UPDATE + heartbeat updates | 37448 | 0 | 5 | 5 | 5 % | 0.01 | 2.2 |
| machine proof insert (Webkit, own commit) | 25573 | 0 | 3 | 3 | 3 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 25657 | 0 | 2 | 2 | 2 % | 0.00 | 0.0 |
| incident mirror + incident job | 1044 | 0 | 1 | 2 | 2 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 142678 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 25573 | 0.00 | 1.04 | 27 | 0.030 | `SELECT core_api.machine_require($1)` |
| 54002 | 0.00 | 0.28 | 16 | 0.017 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 17170 | 0.09 | 0.35 | 8 | 0.008 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 25657 | 0.01 | 0.20 | 5 | 0.006 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 896 | 0.16 | 4.39 | 4 | 0.005 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 25615 | 0.00 | 0.12 | 3 | 0.004 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 1549 | 0.00 | 1.91 | 3 | 0.003 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 25573 | 0.00 | 0.11 | 3 | 0.003 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 1531 | 1.72 | 0.04 | 3 | 0.003 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 360 | 0.00 | 5.45 | 2 | 0.002 | `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plu` |
