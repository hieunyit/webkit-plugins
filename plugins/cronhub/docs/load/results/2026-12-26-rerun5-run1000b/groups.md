2026-12-26-rerun5-run1000b: toplevel statement time over 897 s (counters since the window-start reset): 490 s = 0.55 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 160799 | 5 | 192 | 196 | 40 % | 0.22 | 9.4 |
| machine credential lookup (core) | 227082 | 2 | 73 | 76 | 15 % | 0.08 | 0.0 |
| claim query (CronHub) | 115142 | 4 | 56 | 60 | 12 % | 0.07 | 1.2 |
| other | 173398 | 7 | 47 | 53 | 11 % | 0.06 | 6.8 |
| audit queue drain poll + chain append | 62971 | 16 | 32 | 48 | 10 % | 0.05 | 28.6 |
| ledger (start/result/renew/check statements) | 85612 | 4 | 23 | 27 | 6 % | 0.03 | 19.2 |
| runner/binding FOR UPDATE + heartbeat updates | 223440 | 0 | 21 | 21 | 4 % | 0.02 | 13.5 |
| incident mirror + incident job | 719 | 0 | 4 | 4 | 1 % | 0.00 | 0.3 |
| transaction control (BEGIN/COMMIT/SET) | 526653 | 0 | 3 | 3 | 1 % | 0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 1652 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 160799 | 0.03 | 1.19 | 196 | 0.219 | `SELECT core_api.machine_require($1)` |
| 216005 | 0.01 | 0.33 | 73 | 0.081 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 115142 | 0.03 | 0.49 | 60 | 0.067 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 4142 | 0.47 | 4.44 | 20 | 0.023 | `DELETE FROM core.machine_tx_proofs p USING ( SELECT id FROM core.machine_tx_proofs WHERE id = $1 FOR UPDATE SK` |
| 10060 | 0.00 | 1.84 | 19 | 0.021 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 161169 | 0.00 | 0.09 | 14 | 0.016 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 7720 | 1.76 | 0.05 | 14 | 0.016 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 14890 | 0.05 | 0.59 | 9 | 0.011 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 10161 | 0.00 | 0.66 | 7 | 0.008 | `-- name: InsertPII :exec INSERT INTO core.audit_pii (audit_event_id, occurred_at, ip, user_agent, actor_name, ` |
| 342 | 0.00 | 18.31 | 6 | 0.007 | `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plu` |
