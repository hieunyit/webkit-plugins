2026-12-29-soak2: toplevel statement time over 50031 s (counters since the window-start reset): 11432 s = 0.23 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 4450027 | 121 | 3898 | 4019 | 35 % | 0.08 | 251.7 |
| ledger retention (archive_reconcile: candidate select, child and parent DELETEs) | 53548 | 15 | 1464 | 1479 | 13 % | 0.03 | 5656.8 |
| machine credential lookup (core) | 4452726 | 29 | 1287 | 1316 | 12 % | 0.03 | 0.2 |
| audit queue drain poll + chain append | 1654241 | 340 | 641 | 981 | 9 % | 0.02 | 1303.9 |
| other | 5072522 | 115 | 700 | 815 | 7 % | 0.02 | 1821.2 |
| ledger (start/result/renew/check statements) | 2182417 | 59 | 567 | 627 | 5 % | 0.01 | 2296.0 |
| HARNESS retention counter (collector, once a minute) | 834 | 4 | 603 | 608 | 5 % | 0.01 | 59.1 |
| runner/binding FOR UPDATE + heartbeat updates | 6127356 | 8 | 464 | 473 | 4 % | 0.01 | 325.3 |
| HARNESS other collectors/samplers (row counts, sizes, bloat, db stats) | 8282 | 13 | 422 | 435 | 4 % | 0.01 | 132.0 |
| claim query (CronHub, read-only claim since #85) | 3206632 | 45 | 328 | 373 | 3 % | 0.01 | 20.0 |
| incident mirror + incident job | 61018 | 68 | 110 | 178 | 2 % | 0.00 | 35.0 |
| transaction control (BEGIN/COMMIT/SET) | 14691304 | 0 | 83 | 83 | 1 % | 0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 150096 | 3 | 44 | 47 | 0 % | 0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 300 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |

### top 10 statements (toplevel) by total time

| calls | plan mean ms | exec mean ms | total s | core-eq | statement |
|---|---|---|---|---|---|
| 4450027 | 0.03 | 0.88 | 4019 | 0.080 | `SELECT core_api.machine_require($1)` |
| 4295411 | 0.00 | 0.29 | 1259 | 0.025 | `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.pr` |
| 4868 | 0.13 | 139.42 | 679 | 0.014 | `DELETE FROM cronhub.execution_attempts WHERE id = ANY($1)` |
| 834 | 5.08 | 723.60 | 608 | 0.012 | `SELECT (SELECT count(*) FROM cronhub.job_executions WHERE created_at < now() - interval $1), (SELECT count(*) ` |
| 253377 | 0.00 | 1.50 | 379 | 0.008 | `SELECT core_api.audit_append($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18, $19,$20,$21,$22,$` |
| 3206632 | 0.01 | 0.10 | 373 | 0.007 | `WITH mine AS MATERIALIZED ( SELECT id,target_id,status,lease_until,not_after FROM cronhub.execution_attempts W` |
| 230286 | 1.34 | 0.04 | 317 | 0.006 | `SELECT e.id FROM core.audit_events e JOIN unnest($1::uuid[], $2::timestamptz[]) AS k(id, at) ON e.id = k.id AN` |
| 4451376 | 0.00 | 0.07 | 314 | 0.006 | `SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r JOIN cronhub.runner_bindings ` |
| 4868 | 1.69 | 39.45 | 200 | 0.004 | `SELECT c.id, c.created_at, (SELECT count(*) FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a` |
| 4868 | 0.12 | 40.80 | 199 | 0.004 | `DELETE FROM cronhub.execution_targets WHERE id = ANY($1)` |
