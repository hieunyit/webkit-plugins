2026-12-26-rerun5-run100: toplevel statement time over 595 s (counters since the window-start reset): 62 s = 0.11 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 17414 | 1 | 20 | 21 | 33 % | 0.03 | 1.0 |
| other | 24627 | 3 | 10 | 13 | 21 % | 0.02 | 0.9 |
| machine credential lookup (core) | 17474 | 1 | 7 | 7 | 12 % | 0.01 | 0.0 |
| audit queue drain poll + chain append | 7721 | 3 | 4 | 6 | 10 % | 0.01 | 3.0 |
| claim query (CronHub) | 12499 | 2 | 4 | 6 | 9 % | 0.01 | 0.1 |
| runner/binding FOR UPDATE + heartbeat updates | 24080 | 0 | 4 | 4 | 7 % | 0.01 | 1.3 |
| ledger (start/result/renew/check statements) | 8910 | 1 | 3 | 4 | 6 % | 0.01 | 1.8 |
| scope provider lookup (groups_public/runners) | 1781 | 0 | 1 | 1 | 1 % | 0.00 | 0.0 |
| transaction control (BEGIN/COMMIT/SET) | 59689 | 0 | 0 | 0 | 1 % | 0.00 | 0.0 |
| incident mirror + incident job | 112 | 0 | 0 | 0 | 0 % | 0.00 | 0.1 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 17414 | 0.04 | 1.16 | 21 | 0.035 | `SELECT core_api.machine_require($1)` |
| 16136 | 0.02 | 0.38 | 6 | 0.011 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 12499 | 0.12 | 0.32 | 6 | 0.009 | `WITH cand AS MATERIALIZED ( SELECT a.id AS attempt_id,t.id AS target_id,t.execution_id,t.revision_id,t.scope_i` |
| 594 | 0.20 | 6.02 | 4 | 0.006 | `SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id,j.slug,t.revision_id,t.runner_id,t.runner_name,a.id AS a` |
| 17444 | 0.00 | 0.18 | 3 | 0.005 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 1035 | 0.00 | 2.17 | 2 | 0.004 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 1006 | 2.01 | 0.05 | 2 | 0.003 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 238 | 0.00 | 6.64 | 2 | 0.003 | `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core FROM core.plu` |
| 1626 | 0.18 | 0.65 | 1 | 0.002 | `SELECT a.status,coalesce(a.lease_until,lease.lease_until),a.started_at IS NOT NULL,b.capabilities @> ARRAY[$10` |
| 592 | 0.27 | 1.67 | 1 | 0.002 | `SELECT jsonb_build_object( $5, $2::timestamptz, $6, (SELECT jsonb_build_object( $7, count(*) FILTER (WHERE sta` |
