2026-12-24-dbprof-base300: toplevel statement time over 474 s (counters since the window-start reset): 868 s = 1.83 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| claim query (CronHub) | 13562 | 385 | 15 | 399 | 46 % | 0.84 | 0.2 |
| machine_require (Webkit, incl. its nested statements) | 47993 | 1 | 216 | 217 | 25 % | 0.46 | 14.8 |
| scope provider lookup (groups_public/runners) | 49453 | 28 | 63 | 90 | 10 % | 0.19 | 0.0 |
| machine credential lookup (core) | 24013 | 43 | 5 | 47 | 5 % | 0.10 | 0.0 |
| audit queue drain poll + chain append | 38889 | 22 | 11 | 33 | 4 % | 0.07 | 5.7 |
| scope permission check (SubjectHasPermInScopes) | 24014 | 24 | 2 | 26 | 3 % | 0.05 | 0.0 |
| ledger (start/result/renew/check statements) | 17337 | 13 | 5 | 18 | 2 % | 0.04 | 3.6 |
| other | 61837 | 6 | 7 | 13 | 2 % | 0.03 | 1.6 |
| runner/binding FOR UPDATE + heartbeat updates | 45281 | 10 | 3 | 13 | 2 % | 0.03 | 2.3 |
| machine proof insert (Webkit, own commit) | 47992 | 3 | 6 | 8 | 1 % | 0.02 | 16.7 |
| incident mirror + incident job | 587 | 1 | 1 | 2 | 0 % | 0.00 | 0.1 |
| transaction control (BEGIN/COMMIT/SET) | 111049 | 0 | 0 | 0 | 0 % | 0.00 | 0.0 |
