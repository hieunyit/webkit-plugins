# Incident pass bench, CH14 F7 (local measurement)

Measured on a throwaway `postgres:16` (shared_buffers 512 MB default otherwise) with migrations 00001-00017 applied by hand, 1000 runners and 100 jobs inserted by SQL
(3 or 4 target runners per job), then `cronhub-loadgen incident-bench` seeded about 500 000 attempts over 24 h (about 90 % succeeded, 4 % failed, 2 % missed, 1.5 % timed out).
Not the `scripts/load.sh incidents` stack (no Webkit host, no concurrent load, one database host); it has not been re-run there.

* `before-full-derivation.txt`: the full derivation of CH12 (`incidentFullReconcileSQL`, byte-identical to the previous statement), `-runs` default 10, 502 658 attempts in the window.
* `after-incremental.txt`: the incremental pass (prune, then `incidentReconcileSQL`), `-runs 30`, 497 683 attempts in the window (the window slid 20 minutes between the runs); it also
  measures the state reconciliation and, for comparison, the full derivation again (p50 2.30 s, p95 3.55 s, n=30).

The runners' `last_seen_at` was moved into the future before the second run so no `runner_offline` incidents inflate the pass.
