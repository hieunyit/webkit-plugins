2026-12-24-dbprof-base1000: toplevel statement time over 468 s (counters since the window-start reset): 1956 s = 4.18 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| claim query (CronHub) | 24113 | 711 | 28 | 739 | 38 % | 1.58 | 1.1 |
| machine_require (Webkit, incl. its nested statements) | 123247 | 3 | 552 | 555 | 28 % | 1.19 | 40.8 |
| scope provider lookup (groups_public/runners) | 124739 | 67 | 153 | 220 | 11 % | 0.47 | 0.0 |
| machine credential lookup (core) | 66433 | 118 | 14 | 132 | 7 % | 0.28 | 0.0 |
| audit queue drain poll + chain append | 123034 | 56 | 42 | 98 | 5 % | 0.21 | 24.1 |
| scope permission check (SubjectHasPermInScopes) | 61719 | 62 | 4 | 66 | 3 % | 0.14 | 0.0 |
| ledger (start/result/renew/check statements) | 74400 | 46 | 17 | 63 | 3 % | 0.13 | 14.9 |
| runner/binding FOR UPDATE + heartbeat updates | 139385 | 27 | 10 | 37 | 2 % | 0.08 | 7.1 |
| other | 164002 | 9 | 13 | 22 | 1 % | 0.05 | 5.7 |
| machine proof insert (Webkit, own commit) | 123249 | 7 | 14 | 21 | 1 % | 0.05 | 42.2 |
| incident mirror + incident job | 587 | 1 | 2 | 3 | 0 % | 0.01 | 0.5 |
| transaction control (BEGIN/COMMIT/SET) | 302692 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
