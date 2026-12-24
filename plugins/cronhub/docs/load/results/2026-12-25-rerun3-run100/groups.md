2026-12-25-rerun3-run100: toplevel statement time over 893 s (counters since the window-start reset): 101 s = 0.11 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 26191 | 0 | 28 | 28 | 28 % | 0.03 | 11.6 |
| other | 63655 | 3 | 13 | 17 | 17 % | 0.02 | 1.4 |
| scope provider lookup (groups_public/runners) | 55228 | 0 | 16 | 16 | 16 % | 0.02 | 0.0 |
| audit queue drain poll + chain append | 38848 | 3 | 6 | 9 | 9 % | 0.01 | 4.5 |
| claim query (CronHub) | 18834 | 2 | 5 | 7 | 7 % | 0.01 | 0.1 |
| machine credential lookup (core) | 26279 | 0 | 5 | 6 | 6 % | 0.01 | 0.0 |
| runner/binding FOR UPDATE + heartbeat updates | 36131 | 0 | 5 | 5 | 5 % | 0.01 | 2.2 |
| ledger (start/result/renew/check statements) | 13256 | 1 | 3 | 5 | 5 % | 0.01 | 2.8 |
| machine proof insert (Webkit, own commit) | 26191 | 0 | 3 | 3 | 3 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 26279 | 0 | 2 | 2 | 2 % | 0.00 | 0.0 |
| incident mirror + incident job | 1030 | 0 | 1 | 2 | 2 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 145583 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 26191 | 0.00 | 1.08 | 28 | 0.032 | `SELECT core_api.machine_require($1)` |
| 55228 | 0.00 | 0.29 | 16 | 0.018 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 18834 | 0.10 | 0.27 | 7 | 0.008 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 26279 | 0.01 | 0.20 | 6 | 0.006 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 890 | 0.15 | 5.79 | 5 | 0.006 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 26235 | 0.00 | 0.16 | 4 | 0.005 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 1528 | 0.00 | 2.04 | 3 | 0.003 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 26191 | 0.00 | 0.11 | 3 | 0.003 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 1502 | 1.92 | 0.05 | 3 | 0.003 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 356 | 0.00 | 6.31 | 2 | 0.003 | `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plu` |
