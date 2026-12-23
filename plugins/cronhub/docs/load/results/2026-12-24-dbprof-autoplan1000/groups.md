2026-12-24-dbprof-autoplan1000: toplevel statement time over 472 s (counters since the window-start reset): 783 s = 1.66 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| machine_require (Webkit, incl. its nested statements) | 145260 | 0 | 377 | 377 | 48 % | 0.80 | 44.6 |
| claim query (CronHub) | 29617 | 2 | 130 | 132 | 17 % | 0.28 | 0.8 |
| scope provider lookup (groups_public/runners) | 146724 | 0 | 129 | 129 | 16 % | 0.27 | 0.0 |
| audit queue drain poll + chain append | 137015 | 17 | 38 | 54 | 7 % | 0.12 | 25.0 |
| ledger (start/result/renew/check statements) | 75883 | 2 | 18 | 20 | 3 % | 0.04 | 14.1 |
| machine proof insert (Webkit, own commit) | 145259 | 0 | 18 | 18 | 2 % | 0.04 | 50.4 |
| other | 186457 | 3 | 13 | 16 | 2 % | 0.03 | 5.6 |
| machine credential lookup (core) | 73124 | 0 | 16 | 16 | 2 % | 0.03 | 0.0 |
| runner/binding FOR UPDATE + heartbeat updates | 163807 | 0 | 13 | 13 | 2 % | 0.03 | 7.9 |
| scope permission check (SubjectHasPermInScopes) | 72655 | 0 | 5 | 5 | 1 % | 0.01 | 0.0 |
| incident mirror + incident job | 608 | 0 | 2 | 2 | 0 % | 0.00 | 0.3 |
| transaction control (BEGIN/COMMIT/SET) | 348742 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
