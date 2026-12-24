2026-12-25-rerun4-run1000b: toplevel statement time over 890 s (counters since the window-start reset): 716 s = 0.80 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 246503 | 0 | 260 | 260 | 36 % | 0.29 | 14.0 |
| claim query (CronHub) | 175493 | 6 | 78 | 84 | 12 % | 0.09 | 1.7 |
| scope provider lookup (groups_public/runners) | 249809 | 0 | 80 | 80 | 11 % | 0.09 | 0.0 |
| audit queue drain poll + chain append | 89122 | 27 | 48 | 74 | 10 % | 0.08 | 41.6 |
| machine credential lookup (core) | 255822 | 1 | 53 | 53 | 7 % | 0.06 | 0.0 |
| ledger (start/result/renew/check statements) | 130474 | 6 | 33 | 39 | 5 % | 0.04 | 26.6 |
| other | 512503 | 5 | 34 | 39 | 5 % | 0.04 | 11.3 |
| runner/binding FOR UPDATE + heartbeat updates | 343605 | 0 | 31 | 31 | 4 % | 0.03 | 20.4 |
| machine proof insert (Webkit, own commit) | 246502 | 0 | 28 | 28 | 4 % | 0.03 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 247190 | 0 | 17 | 18 | 2 % | 0.02 | 0.0 |
| incident mirror + incident job | 1050 | 1 | 5 | 6 | 1 % | 0.01 | 0.5 |
| transaction control (BEGIN/COMMIT/SET) | 807929 | 0 | 4 | 4 | 1 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 246503 | 0.00 | 1.06 | 260 | 0.292 | `SELECT core_api.machine_require($1)` |
| 175493 | 0.03 | 0.45 | 84 | 0.094 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 249809 | 0.00 | 0.32 | 80 | 0.090 | `WITH g AS MATERIALIZED (SELECT id,name FROM core_api.groups_public WHERE id=$1) SELECT id,name FROM (SELECT id` |
| 255822 | 0.00 | 0.21 | 53 | 0.060 | `SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation FROM` |
| 246502 | 0.00 | 0.11 | 28 | 0.032 | `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind` |
| 14882 | 0.00 | 1.88 | 28 | 0.031 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 13908 | 1.82 | 0.05 | 26 | 0.029 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 247177 | 0.00 | 0.08 | 21 | 0.023 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 247190 | 0.00 | 0.07 | 18 | 0.020 | `-- name: SubjectHasPermInScopes :one SELECT EXISTS ( SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON ` |
| 23469 | 0.03 | 0.52 | 13 | 0.014 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
