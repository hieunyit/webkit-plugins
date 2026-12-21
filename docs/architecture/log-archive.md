# CronHub log archive

CH09 models the archive of a completed attempt independently from execution status. The caller authorizes the attempt and scope and supplies a redacted log. The log store gzips a bounded buffer and persists a digest, compressed and raw byte counts, truncation flag, and retention deadline. An archive error leaves the execution outcome intact. Live streaming and download authorization are separate interfaces.

## Persistence protocol

| State | Meaning |
|---|---|
| Pending | A shared metadata transaction reserves bytes and one object for the attempt. Another replica can resume the archive with the same payload. |
| Ready | The immutable object was durably stored and its metadata was committed. The caller can acknowledge the log. |
| Retiring | Retention or stale upload cleanup has started. The reservation remains charged until object removal is confirmed. |
| Removed | A metadata tombstone rejects old retries. Execution history remains in the ledger. |

Reserve before creating an object. Every object belongs to an attempt and scope, with one immutable key per pair. The adapter must return actual committed object size and SHA-256 from Stat. Reconciliation promotes a stale pending row when the object matches. Temporary storage errors leave the row intact for retry and a mismatched object produces an integrity error while cleanup proceeds. Reconciliation uses bounded batches and must be scheduled by the host. The adapter should order due work fairly so a row that repeatedly fails does not starve other rows.

If a replica stops after the storage write but before metadata commit, the retry or reconciliation can publish the same object. If it stops after object removal but before releasing quota, another replica repeats the removal safely. Removal must fence concurrent and delayed puts for the same key before freeing quota. A blind DELETE followed by quota release would allow a late PUT to leak data after retention, so an adapter must demonstrate fencing before deployment. Keep identity tombstones and object fences until the corresponding attempt can no longer be uploaded. Pending retries must generate the same gzip bytes. A future rolling upgrade that changes the encoder must drain existing pending writes or keep compatible encoding until they finish.

## Verification limits

The package has in-memory contract tests for retries, concurrency, quota, expiry and interrupted cleanup. Those fakes model persistence guarantees without providing them. The PostgreSQL metadata and Webkit Storage adapters, runner identity binding, redaction assurance, spill to disk, live log, and replica failover against real storage still require integration work. This package accepts one bounded archive in memory and does not establish a production throughput or memory budget.
