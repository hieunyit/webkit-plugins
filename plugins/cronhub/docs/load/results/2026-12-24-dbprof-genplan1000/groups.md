2026-12-24-dbprof-genplan1000: toplevel statement time over 478 s (counters since the window-start reset): 2175 s = 4.55 core-equivalents
| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |
|---|---|---|---|---|---|---|---|
| claim query (CronHub) | 26437 | 764 | 88 | 851 | 39 % | 1.78 | 0.8 |
| machine_require (Webkit, incl. its nested statements) | 128973 | 3 | 594 | 597 | 27 % | 1.25 | 42.5 |
| scope provider lookup (groups_public/runners) | 130584 | 73 | 165 | 238 | 11 % | 0.50 | 0.0 |
| machine credential lookup (core) | 68175 | 131 | 14 | 145 | 7 % | 0.30 | 0.0 |
| audit queue drain poll + chain append | 124572 | 64 | 47 | 110 | 5 % | 0.23 | 23.2 |
| scope permission check (SubjectHasPermInScopes) | 64602 | 71 | 5 | 76 | 3 % | 0.16 | 0.0 |
| ledger (start/result/renew/check statements) | 70081 | 46 | 18 | 63 | 3 % | 0.13 | 13.0 |
| runner/binding FOR UPDATE + heartbeat updates | 148111 | 30 | 11 | 41 | 2 % | 0.09 | 7.4 |
| other | 166887 | 11 | 15 | 25 | 1 % | 0.05 | 5.6 |
| machine proof insert (Webkit, own commit) | 128975 | 8 | 16 | 24 | 1 % | 0.05 | 44.0 |
| incident mirror + incident job | 589 | 1 | 2 | 3 | 0 % | 0.01 | 0.5 |
| transaction control (BEGIN/COMMIT/SET) | 313064 | 0 | 1 | 1 | 0 % | 0.00 | 0.0 |
