2026-12-24-rerun2-run1000: toplevel statement time over 890 s (counters since the window-start reset): 440 s = 0.49 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 138576 | 0 | 136 | 136 | 31 % | 0.15 | 63.4 |
| audit queue drain poll + chain append | 246096 | 22 | 50 | 72 | 16 % | 0.08 | 42.1 |
| scope provider lookup (groups_public/runners) | 279850 | 0 | 70 | 70 | 16 % | 0.08 | 0.0 |
| ledger (start/result/renew/check statements) | 130761 | 5 | 28 | 33 | 7 % | 0.04 | 26.0 |
| claim query (CronHub) | 56556 | 3 | 26 | 30 | 7 % | 0.03 | 1.5 |
| other | 275364 | 4 | 22 | 26 | 6 % | 0.03 | 10.8 |
| machine credential lookup (core) | 138593 | 0 | 24 | 25 | 6 % | 0.03 | 0.0 |
| runner/binding FOR UPDATE + heartbeat updates | 254310 | 0 | 21 | 21 | 5 % | 0.02 | 15.4 |
| machine proof insert (Webkit, own commit) | 138575 | 0 | 13 | 13 | 3 % | 0.02 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 138593 | 0 | 8 | 8 | 2 % | 0.01 | 0.0 |
| incident mirror + incident job | 1124 | 0 | 3 | 4 | 1 % | 0.00 | 0.6 |
| transaction control (BEGIN/COMMIT/SET) | 792696 | 0 | 3 | 3 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 138576 | 0.00 | 0.98 | 136 | 0.153 | `SELECT core_api.machine_require($1)` |
| 279850 | 0.00 | 0.25 | 70 | 0.079 | `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL SELECT scope_id AS id,sc` |
| 56556 | 0.06 | 0.47 | 30 | 0.033 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 138593 | 0.00 | 0.17 | 25 | 0.028 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 15346 | 0.00 | 1.58 | 24 | 0.027 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 14481 | 1.49 | 0.04 | 22 | 0.025 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 138575 | 0.00 | 0.10 | 13 | 0.015 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 171094 | 0.00 | 0.07 | 12 | 0.014 | `SELECT id, plugin_id, occurred_at, actor_type, actor_id, session_id_hash, action, target_type, target_id, scop` |
| 24165 | 0.03 | 0.45 | 12 | 0.013 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 138584 | 0.00 | 0.08 | 11 | 0.012 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
