2026-12-25-recheck-c20e969-ha300: toplevel statement time over 706 s (counters since the window-start reset): 193 s = 0.27 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 62234 | 0 | 68 | 68 | 35 % | 0.10 | 3.6 |
| scope provider lookup (groups_public/runners) | 64119 | 0 | 22 | 22 | 11 % | 0.03 | 0.0 |
| audit queue drain poll + chain append | 25738 | 7 | 13 | 20 | 10 % | 0.03 | 11.8 |
| claim query (CronHub) | 43925 | 2 | 17 | 19 | 10 % | 0.03 | 0.4 |
| other | 132419 | 4 | 14 | 18 | 10 % | 0.03 | 4.6 |
| machine credential lookup (core) | 62327 | 0 | 13 | 13 | 7 % | 0.02 | 0.0 |
| ledger (start/result/renew/check statements) | 35785 | 2 | 8 | 10 | 5 % | 0.01 | 7.8 |
| runner/binding FOR UPDATE + heartbeat updates | 85548 | 0 | 8 | 8 | 4 % | 0.01 | 4.8 |
| machine proof insert (Webkit, own commit) | 62234 | 0 | 7 | 7 | 4 % | 0.01 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 62282 | 0 | 4 | 5 | 2 % | 0.01 | 0.0 |
| incident mirror + incident job | 780 | 0 | 1 | 2 | 1 % | 0.00 | 0.2 |
| transaction control (BEGIN/COMMIT/SET) | 207189 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 62234 | 0.00 | 1.08 | 68 | 0.096 | `SELECT core_api.machine_require($1)` |
| 64117 | 0.00 | 0.34 | 22 | 0.031 | `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id` |
| 43925 | 0.04 | 0.39 | 19 | 0.027 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 62327 | 0.01 | 0.21 | 13 | 0.019 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 4151 | 0.00 | 1.83 | 8 | 0.011 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 62234 | 0.00 | 0.12 | 7 | 0.010 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 3952 | 1.69 | 0.05 | 7 | 0.010 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 62260 | 0.00 | 0.09 | 5 | 0.008 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 62282 | 0.00 | 0.07 | 5 | 0.006 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
| 6691 | 0.05 | 0.46 | 3 | 0.005 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
