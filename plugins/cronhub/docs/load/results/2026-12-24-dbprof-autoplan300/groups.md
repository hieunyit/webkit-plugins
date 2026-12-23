2026-12-24-dbprof-autoplan300: toplevel statement time over 474 s (counters since the window-start reset): 221 s = 0.47 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 47213 | 0 | 116 | 116 | 52 % | 0.24 | 13.8 |
| scope provider lookup (groups_public/runners) | 48650 | 0 | 42 | 42 | 19 % | 0.09 | 0.0 |
| claim query (CronHub) | 13708 | 2 | 19 | 21 | 10 % | 0.04 | 0.2 |
| audit queue drain poll + chain append | 38540 | 4 | 8 | 11 | 5 % | 0.02 | 5.6 |
| other | 61149 | 2 | 7 | 10 | 4 % | 0.02 | 1.9 |
| machine proof insert (Webkit, own commit) | 47213 | 0 | 6 | 6 | 2 % | 0.01 | 16.5 |
| machine credential lookup (core) | 23612 | 0 | 5 | 5 | 2 % | 0.01 | 0.0 |
| ledger (start/result/renew/check statements) | 18712 | 1 | 4 | 5 | 2 % | 0.01 | 3.9 |
| runner/binding FOR UPDATE + heartbeat updates | 44456 | 0 | 3 | 3 | 2 % | 0.01 | 2.1 |
| scope permission check (SubjectHasPermInScopes) | 23614 | 0 | 2 | 2 | 1 % | 0.00 | 0.0 |
| incident mirror + incident job | 554 | 0 | 1 | 1 | 1 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 109522 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
