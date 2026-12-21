# CronHub log archive

CH09 models the archive of a completed attempt independently from execution status. The caller authorizes the attempt and scope and supplies a redacted log. The log store gzips a bounded buffer and persists a digest, compressed and raw byte counts, truncation flag, and retention deadline. An archive error leaves the execution outcome intact. Live streaming and download authorization are separate interfaces.

## Persistence protocol

| State | Meaning |
|---|---|
| Pending | A shared metadata transaction reserves bytes and one object for the attempt. Another replica can resume the archive with the same payload until retention expires. |
| Ready | The immutable object was durably stored and its metadata was committed. The caller can acknowledge the log. |
| Retiring | Retention cleanup has started. The reservation remains charged until object removal is confirmed. |
| Removed | A metadata tombstone rejects old retries. Execution history remains in the ledger. |

Reserve before creating an object. Every object belongs to an attempt and scope, with one immutable key per pair. The adapter must return actual committed object size and SHA-256 from Stat. Once PendingTTL passes, reconciliation can promote a matching object. A missing object retains its reservation until RetainUntil because an upload can complete just after Stat. A mismatched object raises an integrity error and remains pending for investigation or retention cleanup. The host schedules bounded batches. The repository must prioritize expired rows and rotate recoverable rows. Pending reservations count against quota throughout retention, including during an outage.

If a replica stops after the storage write but before metadata commit, the retry or reconciliation can publish the same object. The digest and length of the redacted input and the truncation flag identify retries. The stored object checksum tracks compressed bytes separately. A replay of a ready row returns the recorded acknowledgement with its original retention deadline, including after a codec or quota change. Pending retries require the same compressed bytes if storage has yet to receive the object. During an encoder rollout, keep the prior encoder available until these writes complete or expire.

If a replica stops after object removal but before releasing quota, another replica repeats the removal safely. Removal must fence concurrent and delayed puts for the same key before freeing quota. A blind DELETE followed by quota release would allow a late PUT to restore the data after retention. The pinned Webkit Storage exposes replaceable Put and ordinary Delete. This archive contract requires an adapter that provides the fence; those two operations alone are insufficient. Keep tombstones and fences unless the host can prove every old retry is permanently ineligible and all in-flight writes are settled. Archive identities cannot be reused.

## Verification limits

The package has in-memory contract tests for retries, concurrency, quota, expiry and interrupted cleanup. Those fakes model persistence guarantees without providing them. The PostgreSQL metadata and Webkit Storage adapters, runner identity binding, redaction assurance, spill to disk, live log, and replica failover against real storage still require integration work. This package accepts one bounded archive in memory and does not establish a production throughput or memory budget.
