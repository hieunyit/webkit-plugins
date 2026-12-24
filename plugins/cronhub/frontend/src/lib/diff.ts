import type { JobRevision } from '../api/client';
import { formatMemory } from './memory';

export const REVISION_DIFF_FIELDS = [
  'catalog_id', 'catalog_version', 'policy_id', 'policy_version', 'mode', 'target_mode', 'target_ids', 'schedule', 'timezone', 'offline_ttl_seconds',
  'max_run_seconds', 'memory_max', 'concurrency_policy', 'max_parallel', 'task_kind', 'script_version_id', 'script_digest', 'run_as', 'arguments',
] as const;
export type RevisionDiffField = (typeof REVISION_DIFF_FIELDS)[number];

export interface RevisionChange {
  field: RevisionDiffField;
  from: string;
  to: string;
}

const show = (v: unknown): string => {
  if (Array.isArray(v)) return v.join(', ');
  if (v === null || v === undefined) return '';
  // Argument values: name=value in name order (the object itself is compared as JSON above).
  if (typeof v === 'object') return Object.entries(v).sort(([a], [b]) => a.localeCompare(b)).map(([k, x]) => `${k}=${String(x)}`).join(', ');
  return String(v);
};

/** Fields that differ between two revisions, in a stable order, as display strings. */
export function diffRevisions(from: JobRevision, to: JobRevision): RevisionChange[] {
  // A missing member (a server before memory_max) is the same as null: no limit.
  return REVISION_DIFF_FIELDS.filter((f) => JSON.stringify(from[f] ?? null) !== JSON.stringify(to[f] ?? null)).map((field) => ({
    field,
    from: showField(field, from[field]),
    to: showField(field, to[field]),
  }));
}

// The limit reads as a size ("4 GiB"); null stays empty so the screens say "not configured" (the machine default).
const showField = (field: RevisionDiffField, v: unknown): string => (field === 'memory_max' && typeof v === 'number' ? formatMemory(v) : show(v));
