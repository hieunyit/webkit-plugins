2026-12-24-dbprof-base1000b: toplevel statement time over 471 s (counters since the window-start reset): 2184 s = 4.63 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| claim query (CronHub) | 28264 | 780 | 96 | 876 | 40 % | 1.86 | 0.6 |
| machine_require (Webkit, incl. its nested statements) | 131407 | 3 | 600 | 603 | 28 % | 1.28 | 43.0 |
| scope provider lookup (groups_public/runners) | 132927 | 76 | 169 | 245 | 11 % | 0.52 | 0.0 |
| machine credential lookup (core) | 67339 | 130 | 14 | 144 | 7 % | 0.31 | 0.0 |
| audit queue drain poll + chain append | 110501 | 58 | 34 | 92 | 4 % | 0.20 | 17.7 |
| scope permission check (SubjectHasPermInScopes) | 65763 | 74 | 5 | 79 | 4 % | 0.17 | 0.0 |
| ledger (start/result/renew/check statements) | 52886 | 37 | 13 | 49 | 2 % | 0.10 | 11.1 |
| runner/binding FOR UPDATE + heartbeat updates | 153261 | 32 | 12 | 43 | 2 % | 0.09 | 7.7 |
| machine proof insert (Webkit, own commit) | 131408 | 8 | 17 | 25 | 1 % | 0.05 | 44.3 |
| other | 165936 | 10 | 13 | 23 | 1 % | 0.05 | 4.9 |
| incident mirror + incident job | 609 | 1 | 2 | 3 | 0 % | 0.01 | 0.5 |
| transaction control (BEGIN/COMMIT/SET) | 305144 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
