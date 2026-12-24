2026-12-24-dbprof-observeroff1000: toplevel statement time over -8 s (counters since the window-start reset): 2 s = -0.27 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| other | 777 | 0 | 2 | 2 | 88 % | -0.24 | 4.7 |
| audit queue drain poll + chain append | 41 | 0 | 0 | 0 | 6 % | -0.02 | 0.3 |
| ledger (start/result/renew/check statements) | 16 | 0 | 0 | 0 | 4 % | -0.01 | 0.2 |
| incident mirror + incident job | 15 | 0 | 0 | 0 | 2 % | -0.01 | 0.1 |
| machine_require (Webkit, incl. its nested statements) | 4 | 0 | 0 | 0 | 0 % | -0.00 | 0.0 |
| scope provider lookup (groups_public/runners) | 4 | 0 | 0 | 0 | 0 % | -0.00 | 0.0 |
| transaction control (BEGIN/COMMIT/SET) | 202 | 0 | 0 | 0 | 0 % | -0.00 | 0.0 |
| claim query (CronHub) | 0 | 0 | 0 | 0 | 0 % | -0.00 | 0.0 |
| machine proof insert (Webkit, own commit) | 0 | 0 | 0 | 0 | 0 % | -0.00 | 0.0 |
| machine credential lookup (core) | 0 | 0 | 0 | 0 | 0 % | -0.00 | 0.0 |
| scope permission check (SubjectHasPermInScopes) | 0 | 0 | 0 | 0 | 0 % | -0.00 | 0.0 |
| runner/binding FOR UPDATE + heartbeat updates | 0 | 0 | 0 | 0 | 0 % | -0.00 | 0.0 |
