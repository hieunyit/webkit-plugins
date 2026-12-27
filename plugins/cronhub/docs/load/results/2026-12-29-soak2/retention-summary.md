| hour (UTC start) | runs | run ms p50 / max | not succeeded | old attempts left at end of hour | deleted attempts | per run | DELETE attempts calls | rows per call | ms per call | attempts per s of DELETE time | all retention statements, cores |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 0 (14:29) | 12 | 10251 / 10350 | 0 | 3252837 | 242130 | 20178 | 195 | 693 | 143 | 4842 | 0.017 |
| 1 (15:29) | 12 | 10107 / 10286 | 0 | 2972476 | 280361 | 23363 | 409 | 679 | 129 | 5255 | 0.027 |
| 2 (16:29) | 12 | 10162 / 10320 | 0 | 2722564 | 249912 | 20826 | 370 | 672 | 136 | 4932 | 0.028 |
| 3 (17:29) | 12 | 10183 / 10217 | 0 | 2458773 | 263791 | 21983 | 397 | 668 | 130 | 5151 | 0.027 |
| 4 (18:29) | 12 | 10140 / 10461 | 0 | 2237390 | 221383 | 18449 | 351 | 665 | 138 | 4816 | 0.028 |
| 5 (19:29) | 12 | 10105 / 10217 | 0 | 1987539 | 249851 | 20821 | 355 | 671 | 140 | 4773 | 0.028 |
| 6 (20:29) | 12 | 10234 / 10464 | 0 | 1770080 | 217459 | 18122 | 329 | 677 | 143 | 4732 | 0.029 |
| 7 (21:29) | 12 | 10214 / 10309 | 0 | 1540893 | 229187 | 19099 | 341 | 669 | 139 | 4814 | 0.028 |
| 8 (22:29) | 12 | 10170 / 10371 | 0 | 1314759 | 226134 | 18844 | 330 | 675 | 151 | 4461 | 0.028 |
| 9 (23:29) | 12 | 10154 / 10487 | 0 | 1089992 | 224767 | 18731 | 331 | 682 | 148 | 4597 | 0.029 |
| 10 (00:29) | 12 | 10220 / 10485 | 0 | 865778 | 224214 | 18684 | 334 | 668 | 140 | 4773 | 0.029 |
| 11 (01:29) | 12 | 10176 / 10437 | 0 | 632235 | 233543 | 19462 | 349 | 681 | 141 | 4817 | 0.028 |
| 12 (02:29) | 12 | 10234 / 10381 | 0 | 405715 | 226520 | 18877 | 335 | 676 | 140 | 4812 | 0.029 |
| 13 (03:29) | 12 | 10174 / 10310 | 0 | 201040 | 204675 | 17056 | 313 | 670 | 144 | 4664 | 0.029 |

runs in window 168, duration ms p50 10182, min 10014, max 10487, over 10 000 ms: 168, over 10 500 ms: 0, not succeeded: 0
old attempts 3494967 at the first minute of the window -> 201040 at the last: 3293927 deleted in 14.0 h = 235561 per hour
rate in the last hour 204675 per hour, in the first hour 242130 per hour

| minute (UTC) | old attempts | old executions | attempts total | collector count query ms |
|---|---|---|---|---|
| 14:29 | 3494967 | 1036749 | 3497637 | 1491 |
| 15:29 | 3252837 | 965949 | 3261807 | 1304 |
| 16:29 | 2972476 | 883149 | 2987746 | 1219 |
| 17:29 | 2722564 | 808349 | 2744134 | 1210 |
| 18:29 | 2458773 | 729749 | 2486643 | 1195 |
| 19:29 | 2237390 | 663349 | 2271560 | 996 |
| 20:29 | 1987539 | 588749 | 2028009 | 1044 |
| 21:29 | 1770080 | 524349 | 1816850 | 911 |
| 22:29 | 1540893 | 455949 | 1593963 | 922 |
| 23:29 | 1314759 | 388749 | 1374129 | 934 |
| 00:29 | 1089992 | 322949 | 1155662 | 1103 |
| 01:29 | 865778 | 255949 | 937748 | 866 |
| 02:29 | 632235 | 187149 | 710505 | 802 |
| 03:29 | 405715 | 120149 | 490285 | 735 |

collector count query: n 840, ms p50 990, p95 1404, max 1757

Tables (cronhub), pg_stat_user_tables via the collector, every 60 minutes: size = total relation bytes, live and dead tuples, autovacuum runs so far

| table | UTC | MiB | live | dead | autovacuum | autoanalyze |
|---|---|---|---|---|---|---|
| execution_attempts | 14:29 | 1068 | 3497973 | 30883 | 9 | 13 |
| execution_attempts | 15:29 | 1071 | 3262143 | 292013 | 9 | 13 |
| execution_attempts | 16:29 | 1075 | 2988058 | 589441 | 9 | 14 |
| execution_attempts | 17:29 | 1076 | 2737867 | 223523 | 10 | 15 |
| execution_attempts | 18:29 | 1076 | 2468808 | 511215 | 10 | 16 |
| execution_attempts | 19:29 | 1076 | 2279057 | 218254 | 11 | 17 |
| execution_attempts | 20:29 | 1076 | 2024344 | 24916 | 12 | 19 |
| execution_attempts | 21:29 | 1076 | 1814589 | 258431 | 12 | 20 |
| execution_attempts | 22:29 | 1076 | 1599269 | 122007 | 13 | 21 |
| execution_attempts | 23:29 | 1076 | 1361299 | 46019 | 14 | 23 |
| execution_attempts | 00:29 | 1076 | 1156933 | 23498 | 15 | 25 |
| execution_attempts | 01:29 | 1076 | 938758 | 46924 | 16 | 27 |
| execution_attempts | 02:29 | 1076 | 710715 | 123941 | 17 | 29 |
| execution_attempts | 03:29 | 1076 | 486768 | 91117 | 19 | 33 |
| execution_attempts | 04:28 | 1076 | 286694 | 48236 | 22 | 38 |
| execution_attempts max dead | | | | 634947 (18 % of live+dead) | | |
| execution_targets | 14:29 | 1069 | 3463235 | 0 | 9 | 13 |
| execution_targets | 15:29 | 1069 | 3227405 | 242130 | 9 | 13 |
| execution_targets | 16:29 | 1070 | 2988412 | 521640 | 9 | 14 |
| execution_targets | 17:29 | 1070 | 2751793 | 131753 | 10 | 15 |
| execution_targets | 18:29 | 1070 | 2479201 | 397602 | 10 | 16 |
| execution_targets | 19:29 | 1070 | 2266401 | 90817 | 11 | 17 |
| execution_targets | 20:29 | 1070 | 2032251 | 342478 | 11 | 18 |
| execution_targets | 21:29 | 1070 | 1828941 | 118682 | 12 | 19 |
| execution_targets | 22:29 | 1070 | 1602751 | 344940 | 12 | 20 |
| execution_targets | 23:29 | 1070 | 1376092 | 209189 | 13 | 22 |
| execution_targets | 00:29 | 1070 | 1146288 | 140432 | 14 | 24 |
| execution_targets | 01:29 | 1070 | 930904 | 127909 | 15 | 26 |
| execution_targets | 02:29 | 1070 | 835972 | 0 | 17 | 28 |
| execution_targets | 03:29 | 1070 | 487616 | 99523 | 18 | 31 |
| execution_targets | 04:28 | 1070 | 388098 | 27928 | 21 | 35 |
| execution_targets max dead | | | | 639799 (20 % of live+dead) | | |
| execution_events | 14:29 | 1448 | 6803188 | 0 | 9 | 13 |
| execution_events | 15:29 | 1448 | 6345840 | 475818 | 9 | 13 |
| execution_events | 16:29 | 1449 | 5894396 | 1017998 | 9 | 14 |
| execution_events | 17:29 | 1450 | 4422658 | 258949 | 10 | 15 |
| execution_events | 18:29 | 1450 | 4903380 | 783589 | 10 | 16 |
| execution_events | 19:29 | 1450 | 3806089 | 205458 | 11 | 17 |
| execution_events | 20:29 | 1450 | 4031531 | 689586 | 11 | 18 |
| execution_events | 21:29 | 1450 | 3154920 | 301686 | 12 | 19 |
| execution_events | 22:29 | 1450 | 2981215 | 37396 | 13 | 21 |
| execution_events | 23:29 | 1450 | 2760767 | 471329 | 13 | 22 |
| execution_events | 00:29 | 1450 | 2363163 | 307145 | 14 | 24 |
| execution_events | 01:29 | 1450 | 1901514 | 260689 | 15 | 26 |
| execution_events | 02:29 | 1450 | 1455793 | 298665 | 16 | 28 |
| execution_events | 03:29 | 1450 | 1016015 | 162516 | 18 | 31 |
| execution_events | 04:28 | 1450 | 883227 | 0 | 21 | 35 |
| execution_events max dead | | | | 1250237 (18 % of live+dead) | | |
| attempt_results | 14:29 | 677 | 3376085 | 26419 | 9 | 13 |
| attempt_results | 15:29 | 678 | 3148482 | 260107 | 9 | 13 |
| attempt_results | 16:29 | 679 | 2883878 | 530629 | 9 | 14 |
| attempt_results | 17:29 | 680 | 2640061 | 162859 | 10 | 15 |
| attempt_results | 18:29 | 680 | 2391780 | 416837 | 10 | 16 |
| attempt_results | 19:29 | 680 | 2190834 | 124512 | 11 | 17 |
| attempt_results | 20:29 | 680 | 1955867 | 366754 | 11 | 18 |
| attempt_results | 21:29 | 680 | 1749089 | 148377 | 12 | 19 |
| attempt_results | 22:29 | 680 | 1549016 | 18894 | 13 | 21 |
| attempt_results | 23:29 | 680 | 1329498 | 238040 | 13 | 22 |
| attempt_results | 00:29 | 680 | 1110522 | 173873 | 14 | 24 |
| attempt_results | 01:29 | 680 | 904878 | 168429 | 15 | 25 |
| attempt_results | 02:29 | 680 | 685661 | 37692 | 17 | 28 |
| attempt_results | 03:29 | 680 | 546990 | 0 | 19 | 31 |
| attempt_results | 04:28 | 680 | 284561 | 26573 | 21 | 35 |
| attempt_results max dead | | | | 591412 (18 % of live+dead) | | |
| job_executions | 14:29 | 774 | 1033046 | 0 | 9 | 13 |
| job_executions | 15:29 | 775 | 964112 | 70800 | 9 | 13 |
| job_executions | 16:29 | 777 | 887659 | 161800 | 9 | 14 |
| job_executions | 17:29 | 777 | 814726 | 45000 | 10 | 15 |
| job_executions | 18:29 | 777 | 737991 | 123600 | 10 | 16 |
| job_executions | 19:29 | 777 | 673457 | 31200 | 11 | 17 |
| job_executions | 20:29 | 778 | 600723 | 105800 | 11 | 18 |
| job_executions | 21:29 | 778 | 538192 | 39600 | 12 | 19 |
| job_executions | 22:29 | 778 | 471655 | 0 | 13 | 21 |
| job_executions | 23:29 | 778 | 406321 | 67200 | 13 | 22 |
| job_executions | 00:29 | 778 | 342387 | 46400 | 14 | 24 |
| job_executions | 01:29 | 778 | 277264 | 38600 | 15 | 26 |
| job_executions | 02:29 | 778 | 246339 | 5600 | 17 | 28 |
| job_executions | 03:29 | 779 | 145185 | 29800 | 18 | 31 |
| job_executions | 04:28 | 779 | 86044 | 4000 | 21 | 36 |
| job_executions max dead | | | | 185800 (20 % of live+dead) | | |

Bloat (pgstattuple_approx hourly): free space percent of the table

| table | h0 | h2 | h4 | h6 | h8 | h10 | h12 | h14 |
|---|---|---|---|---|---|---|---|---|
| cronhub.execution_attempts | 2 / 3 | 18 / 2 | 31 / 3 | 43 / 4 | 53 / 6 | 67 / 3 | 81 / 2 | 92 / 0 |
| cronhub.execution_targets | 2 / 3 | 19 / 0 | 34 / 0 | 46 / 1 | 56 / 3 | 70 / 1 | 83 / 0 | 91 / 1 |
| cronhub.execution_events | 2 / 3 | 19 / 0 | 33 / 1 | 44 / 2 | 54 / 4 | 69 / 1 | 79 / 3 | 90 / 0 |
| cronhub.attempt_results | 2 / 3 | 19 / 1 | 33 / 1 | 45 / 2 | 55 / 4 | 68 / 2 | 82 / 0 | 90 / 1 |
| cronhub.job_executions | 2 / 3 | 19 / 1 | 33 / 1 | 46 / 1 | 56 / 3 | 70 / 1 | 83 / 0 | 92 / 1 |
(free percent / dead tuple percent from pgstattuple_approx)
