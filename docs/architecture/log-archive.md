# CronHub log archive

CH09 models the archive of a completed attempt independently from execution status. The caller authorizes the attempt and scope and supplies a redacted log. The log store gzips a bounded buffer and persists a digest, compressed and raw byte counts, truncation flag, and retention deadline. An archive error leaves the execution outcome intact. Live streaming and download authorization are separate interfaces.

## Persistence protocol

| State | Meaning |
|---|---|
| Pending | A shared metadata transaction reserves bytes and one object for the attempt. Another replica can resume the archive with the same payload until retention expires. |
| Ready | The immutable object was durably stored and its metadata was committed. The caller can acknowledge the log. |
| Retiring | Retention cleanup has started. The reservation remains charged until object removal is confirmed. |
| Removed | A metadata tombstone rejects old retries. Execution history remains in the ledger. |

Migration `00009_log_archives.sql` creates the PostgreSQL repository. It serializes reservations and quota releases against one shared usage row for the CronHub namespace. All replicas must share the database and use the same limits. Sweep selection persists its ordering across replicas and skips rows locked by concurrent sweeps. On confirmed removal, the repository drops the checksums, lengths and deadlines and keeps the archive identity as a tombstone.

Reserve before creating an object. Every object belongs to an attempt and scope, with one immutable key per pair. The adapter must return actual committed object size and SHA-256 from Stat. Once PendingTTL passes, reconciliation can promote a matching object. A missing object retains its reservation until RetainUntil because an upload can complete just after Stat. A mismatched object raises an integrity error and remains pending for investigation or retention cleanup. The host schedules bounded batches. The repository must prioritize expired rows and rotate recoverable rows. Pending reservations count against quota throughout retention, including during an outage.

If a replica stops after the storage write but before metadata commit, the retry or reconciliation can publish the same object. The digest and length of the redacted input and the truncation flag identify retries. The stored object checksum tracks compressed bytes separately. A replay of a ready row returns the recorded acknowledgement with its original retention deadline, including after a codec or quota change. Pending retries require the same compressed bytes if storage has yet to receive the object. During an encoder rollout, keep the prior encoder available until these writes complete or expire.

If a replica stops after object removal but before releasing quota, another replica can retry removal. Removal must fence concurrent and delayed puts for the same key before freeing quota. The pinned Webkit Storage exposes replaceable Put and ordinary Delete. A Put can commit after Delete succeeds. A CronHub PostgreSQL lock can disappear when its session ends while an independent storage call is still running. Production archive stays disabled until Webkit provides a per-key seal that fences in-flight and future writes, or a PostgreSQL-backed object store with the same guarantee is accepted. Keep tombstones and fences unless the host can prove every old retry is permanently ineligible and all in-flight writes are settled. Archive identities cannot be reused.

## Verification limits

The in-memory contract tests cover retries, concurrency, quota, expiry and interrupted cleanup. With `WEBKIT_TEST_DB` set to a disposable migrated database, integration tests exercise two independent connection pools, a quota race, sweep rotation, and interrupted upload and removal using a fake fenced object store. Production still requires a durable fenced object store, runner identity binding, redaction assurance, and a scheduler for reconciliation. Spill to disk, live logging, and failover against real object storage remain unverified. The archive service buffers one bounded archive in memory.
