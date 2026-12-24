// Shared fixtures of the script-aware API shapes. Tests only.
import type { Job, JobRevision, Runner } from '../api/client';

/** The fields every catalog job and revision carries since managed scripts (B6) and the overlap policy (B3). */
export const catalogJobFields = { task_kind: 'catalog', script_version_id: null, script_digest: null, run_as: 'catalog', arguments: {}, memory_max: null, concurrency_policy: 'skip', max_parallel: 1 } as const satisfies Partial<Job>;
export const catalogRevisionFields = { ...catalogJobFields, script: null } as const satisfies Partial<JobRevision>;
export const noScriptRunner = { capabilities: [], profile: {} } as const satisfies Partial<Runner>;
