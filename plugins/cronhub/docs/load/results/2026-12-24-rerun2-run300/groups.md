2026-12-24-rerun2-run300: toplevel statement time over 596 s (counters since the window-start reset): 142 s = 0.24 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| claim query (CronHub) | 16978 | 2 | 40 | 42 | 30 % | 0.07 | 0.3 |
| machine_require (Webkit, incl. its nested statements) | 30691 | 0 | 31 | 31 | 22 % | 0.05 | 13.8 |
| scope provider lookup (groups_public/runners) | 63217 | 0 | 17 | 17 | 12 % | 0.03 | 0.0 |
| audit queue drain poll + chain append | 53842 | 5 | 10 | 15 | 11 % | 0.03 | 8.7 |
| other | 68660 | 3 | 9 | 12 | 9 % | 0.02 | 2.3 |
| ledger (start/result/renew/check statements) | 26622 | 2 | 5 | 7 | 5 % | 0.01 | 5.3 |
| machine credential lookup (core) | 30718 | 0 | 6 | 6 | 4 % | 0.01 | 0.0 |
| runner/binding FOR UPDATE + heartbeat updates | 48254 | 0 | 4 | 4 | 3 % | 0.01 | 2.7 |
| machine proof insert (Webkit, own commit) | 30691 | 0 | 3 | 3 | 2 % | 0.01 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 30717 | 0 | 2 | 2 | 1 % | 0.00 | 0.0 |
| incident mirror + incident job | 722 | 0 | 1 | 1 | 1 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 176658 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 16978 | 0.11 | 2.38 | 42 | 0.071 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 30691 | 0.00 | 1.02 | 31 | 0.052 | `SELECT core_api.machine_require($1)` |
| 63217 | 0.00 | 0.27 | 17 | 0.029 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 30718 | 0.01 | 0.19 | 6 | 0.010 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 3114 | 0.00 | 1.68 | 5 | 0.009 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 3025 | 1.58 | 0.04 | 5 | 0.008 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 30691 | 0.00 | 0.11 | 3 | 0.005 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 594 | 0.20 | 3.93 | 2 | 0.004 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 30704 | 0.00 | 0.08 | 2 | 0.004 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 38448 | 0.00 | 0.05 | 2 | 0.004 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
