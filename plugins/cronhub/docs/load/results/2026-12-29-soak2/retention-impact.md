### 1. DB container CPU % (docker stats 5 s samples)

this run: n 10079, mean 60.2, p50 45, p95 170, p99 289, max 1120; samples above 400 %: 24
reference: n 10078, mean 91.4, p50 80, p95 169, p99 280, max 486; samples above 400 %: 5

Mean CPU % by hour. b0 = first 10 s of the 5 minute mark (deletion starts and the burst tick; in the reference run only the burst), mk = the other minute marks (+/- 5 s), rest = the remaining time.

| hour | this: all | b0 | mk | rest | ref: all | b0 | mk | rest |
|---|---|---|---|---|---|---|---|---|
| 0 | 58 | 215 | 76 | 46 | 62 | 153 | 85 | 51 |
| 1 | 61 | 186 | 95 | 46 | 65 | 134 | 100 | 52 |
| 2 | 57 | 157 | 83 | 45 | 64 | 127 | 89 | 54 |
| 3 | 60 | 158 | 102 | 44 | 79 | 182 | 93 | 71 |
| 4 | 72 | 320 | 118 | 47 | 99 | 244 | 104 | 91 |
| 5 | 70 | 351 | 115 | 45 | 123 | 245 | 128 | 116 |
| 6 | 59 | 245 | 80 | 45 | 132 | 275 | 137 | 124 |
| 7 | 57 | 232 | 66 | 46 | 110 | 279 | 120 | 100 |
| 8 | 56 | 229 | 63 | 46 | 106 | 268 | 115 | 97 |
| 9 | 58 | 229 | 65 | 48 | 100 | 235 | 107 | 92 |
| 10 | 56 | 223 | 63 | 47 | 73 | 216 | 85 | 63 |
| 11 | 59 | 206 | 76 | 48 | 72 | 236 | 80 | 63 |
| 12 | 60 | 173 | 88 | 46 | 67 | 236 | 72 | 58 |
| 13 | 60 | 145 | 84 | 49 | 127 | 271 | 133 | 119 |

### 2. Client latency by minute of the 5 minute cycle (request-weighted mean of the per-minute percentiles, ms)

this run (minute%5 = 0 holds the deletion and the burst tick)

| op | minute%5 | p95 | p99 | mean of per-minute max | worst max | minutes with max >= 300 ms |
|---|---|---|---|---|---|---|
| claim | 0 | 17 | 26 | 104 | 883 | 6 of 168 |
| claim | 1 | 11 | 16 | 42 | 395 | 1 of 168 |
| claim | 2 | 11 | 16 | 40 | 253 | 0 of 168 |
| claim | 3 | 11 | 15 | 39 | 190 | 0 of 168 |
| claim | 4 | 11 | 15 | 38 | 667 | 1 of 168 |
| heartbeat | 0 | 11 | 19 | 90 | 736 | 5 of 168 |
| heartbeat | 1 | 11 | 14 | 24 | 155 | 0 of 168 |
| heartbeat | 2 | 11 | 13 | 25 | 180 | 0 of 168 |
| heartbeat | 3 | 10 | 13 | 24 | 234 | 0 of 168 |
| heartbeat | 4 | 10 | 13 | 22 | 97 | 0 of 168 |
| result | 0 | 26 | 37 | 65 | 289 | 0 of 168 |
| result | 1 | 22 | 25 | 28 | 102 | 0 of 168 |
| result | 2 | 23 | 27 | 29 | 91 | 0 of 168 |
| result | 3 | 22 | 25 | 29 | 117 | 0 of 168 |
| result | 4 | 21 | 24 | 26 | 68 | 0 of 168 |
| start | 0 | 26 | 37 | 65 | 567 | 3 of 168 |
| start | 1 | 21 | 24 | 26 | 137 | 0 of 168 |
| start | 2 | 21 | 25 | 26 | 71 | 0 of 168 |
| start | 3 | 20 | 23 | 25 | 116 | 0 of 168 |
| start | 4 | 20 | 23 | 25 | 54 | 0 of 168 |

reference run, all hours (no deletion)

| op | minute%5 | p95 | p99 | mean of per-minute max | worst max | minutes with max >= 300 ms |
|---|---|---|---|---|---|---|
| claim | 0 | 33 | 44 | 105 | 267 | 0 of 168 |
| claim | 1 | 25 | 35 | 79 | 1303 | 2 of 168 |
| claim | 2 | 24 | 31 | 62 | 280 | 0 of 168 |
| claim | 3 | 35 | 56 | 101 | 7200 | 1 of 168 |
| claim | 4 | 23 | 30 | 59 | 214 | 0 of 168 |
| heartbeat | 0 | 15 | 20 | 54 | 131 | 0 of 168 |
| heartbeat | 1 | 15 | 23 | 44 | 1248 | 2 of 168 |
| heartbeat | 2 | 15 | 19 | 32 | 103 | 0 of 168 |
| heartbeat | 3 | 29 | 46 | 61 | 5392 | 1 of 168 |
| heartbeat | 4 | 15 | 18 | 30 | 106 | 0 of 168 |
| result | 0 | 35 | 44 | 72 | 173 | 0 of 168 |
| result | 1 | 31 | 36 | 40 | 247 | 0 of 168 |
| result | 2 | 31 | 37 | 40 | 274 | 0 of 168 |
| result | 3 | 32 | 37 | 39 | 132 | 0 of 168 |
| result | 4 | 29 | 34 | 36 | 74 | 0 of 168 |
| start | 0 | 34 | 45 | 67 | 200 | 0 of 168 |
| start | 1 | 30 | 35 | 38 | 390 | 1 of 168 |
| start | 2 | 29 | 34 | 37 | 126 | 0 of 168 |
| start | 3 | 30 | 34 | 37 | 80 | 0 of 168 |
| start | 4 | 28 | 33 | 36 | 150 | 0 of 168 |

### 3. R5 and statement time, from the last pg_stat_statements snapshot inside the window (toplevel; the gate in summary.md reads the end of the run, 720.3 ms for the harness counter instead of the 723.6 ms of this snapshot)

- top 8 by total time, all statements: worst mean 723.6 ms execution (SELECT (SELECT count(*) FROM cronhub.job_executions WHERE created_at <...); the 8: 0.88 ms x 4450027; 0.29 ms x 4295411; 139.42 ms x 4868; 723.60 ms x 834; 1.50 ms x 253377; 0.10 ms x 3206632; 0.04 ms x 230286; 0.07 ms x 4451376
- top 8 by total time, without the harness' own statements: worst mean 139.4 ms execution (DELETE FROM cronhub.execution_attempts WHERE id = ANY($1)...); the 8: 0.88 ms x 4450027; 0.29 ms x 4295411; 139.42 ms x 4868; 1.50 ms x 253377; 0.10 ms x 3206632; 0.04 ms x 230286; 0.07 ms x 4451376; 39.45 ms x 4868

statement time over 50031 s: all toplevel 11432 s = 0.228 cores (the container used about 0.59-0.60); retention (candidate select, DELETEs, child id reads) 0.030 cores; harness counter 0.012; all harness statements 0.021.
Statement time is wall time inside the executor: it contains I/O waits and lock waits, and it leaves out parallel workers, so it is neither a lower nor an upper bound of CPU time.
