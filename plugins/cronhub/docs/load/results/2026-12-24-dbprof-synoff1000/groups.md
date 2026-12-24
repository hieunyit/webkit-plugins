2026-12-24-dbprof-synoff1000: toplevel statement time over 470 s (counters since the window-start reset): 2184 s = 4.64 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| claim query (CronHub) | 26153 | 761 | 27 | 788 | 36 % | 1.67 | 0.9 |
| machine_require (Webkit, incl. its nested statements) | 130932 | 3 | 624 | 627 | 29 % | 1.33 | 43.1 |
| scope provider lookup (groups_public/runners) | 132583 | 78 | 174 | 252 | 12 % | 0.54 | 0.0 |
| machine credential lookup (core) | 68936 | 137 | 15 | 152 | 7 % | 0.32 | 0.0 |
| audit queue drain poll + chain append | 125925 | 67 | 49 | 116 | 5 % | 0.25 | 23.6 |
| scope permission check (SubjectHasPermInScopes) | 65608 | 76 | 5 | 81 | 4 % | 0.17 | 0.0 |
| ledger (start/result/renew/check statements) | 73668 | 52 | 19 | 70 | 3 % | 0.15 | 14.1 |
| runner/binding FOR UPDATE + heartbeat updates | 148717 | 31 | 12 | 43 | 2 % | 0.09 | 7.6 |
| machine proof insert (Webkit, own commit) | 130932 | 8 | 17 | 25 | 1 % | 0.05 | 44.7 |
| other | 170266 | 10 | 14 | 24 | 1 % | 0.05 | 5.5 |
| incident mirror + incident job | 585 | 1 | 2 | 4 | 0 % | 0.01 | 0.4 |
| transaction control (BEGIN/COMMIT/SET) | 317240 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
