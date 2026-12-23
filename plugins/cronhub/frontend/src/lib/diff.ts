import type { JobRevision } from '../api/client';

export const REVISION_DIFF_FIELDS = [
  'catalog_id', 'catalog_version', 'policy_id', 'policy_version', 'mode', 'target_mode', 'target_ids', 'schedule', 'timezone', 'offline_ttl_seconds',
  'max_run_seconds', 'concurrency_policy', 'max_parallel',
] as const;
export type RevisionDiffField = (typeof REVISION_DIFF_FIELDS)[number];

export interface RevisionChange {
  field: RevisionDiffField;
  from: string;
  to: string;
}

const show = (v: unknown): string => (Array.isArray(v) ? v.join(', ') : v === null || v === undefined ? '' : String(v));

/** Fields that differ between two revisions, in a stable order, as display strings. */
export function diffRevisions(from: JobRevision, to: JobRevision): RevisionChange[] {
  return REVISION_DIFF_FIELDS.filter((f) => JSON.stringify(from[f]) !== JSON.stringify(to[f])).map((field) => ({
    field,
    from: show(from[field]),
    to: show(to[field]),
  }));
}
