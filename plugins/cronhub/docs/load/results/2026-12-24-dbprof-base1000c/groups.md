2026-12-24-dbprof-base1000c: toplevel statement time over 466 s (counters since the window-start reset): 2176 s = 4.67 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| claim query (CronHub) | 26627 | 792 | 76 | 868 | 40 % | 1.86 | 0.8 |
| machine_require (Webkit, incl. its nested statements) | 128580 | 3 | 584 | 587 | 27 % | 1.26 | 42.1 |
| scope provider lookup (groups_public/runners) | 130286 | 73 | 164 | 237 | 11 % | 0.51 | 0.0 |
| machine credential lookup (core) | 67438 | 128 | 14 | 141 | 6 % | 0.30 | 0.0 |
| audit queue drain poll + chain append | 122982 | 66 | 46 | 112 | 5 % | 0.24 | 23.1 |
| scope permission check (SubjectHasPermInScopes) | 64465 | 71 | 5 | 75 | 3 % | 0.16 | 0.0 |
| ledger (start/result/renew/check statements) | 68238 | 45 | 17 | 62 | 3 % | 0.13 | 13.2 |
| runner/binding FOR UPDATE + heartbeat updates | 147894 | 30 | 11 | 41 | 2 % | 0.09 | 7.3 |
| other | 165732 | 10 | 14 | 24 | 1 % | 0.05 | 5.6 |
| machine proof insert (Webkit, own commit) | 128581 | 8 | 16 | 24 | 1 % | 0.05 | 44.2 |
| incident mirror + incident job | 582 | 1 | 2 | 3 | 0 % | 0.01 | 0.4 |
| transaction control (BEGIN/COMMIT/SET) | 311038 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
