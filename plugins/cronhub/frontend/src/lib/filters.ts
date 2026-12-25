import { isApiError, describeFieldError } from '@hieunyit/webkit-core';

/** Smallest search text the API accepts for `q` (jobs: slug, runners: name); shorter text is not sent. */
export const MIN_SEARCH_LENGTH = 2;

export const JOB_STATES = ['submitted', 'approved', 'rejected', 'published'] as const;
export const APPROVAL_KINDS = ['independent', 'self'] as const;
export const TASK_KINDS = ['catalog', 'script'] as const;
export const JOB_MODES = ['local', 'central', 'manual'] as const;
export const ENVIRONMENTS = ['dev', 'staging', 'prod'] as const;
export const RUN_STATUSES = [
  'queued', 'claimed', 'running', 'cancel_requested', 'unknown', 'succeeded', 'failed', 'timed_out', 'cancelled',
  'policy_denied', 'missed', 'skipped_overlap', 'skipped_maintenance',
] as const;
export const INCIDENT_STATUSES = ['open', 'acknowledged', 'resolved'] as const;
export const INCIDENT_SEVERITIES = ['critical', 'warning'] as const;
export const INCIDENT_KINDS = [
  'attempt_failed', 'attempt_unknown', 'tick_missed', 'runner_offline', 'runner_reenroll_required', 'local_offline_expired',
  'pause_unacknowledged', 'root_new_digest', 'runner_launcher_unavailable', 'runner_root_withheld',
] as const;
export const TRIGGER_KINDS = ['schedule', 'manual', 'rerun'] as const;
export const SCRIPT_INTERPRETERS = ['bash', 'sh', 'python3'] as const;
export const BOOLEANS = ['true', 'false'] as const;

/** URL value of a text filter that is long enough to send, otherwise undefined (the query then has no `q`). */
export function searchParam(q: string): string | undefined {
  const text = q.trim();
  return text.length >= MIN_SEARCH_LENGTH ? text : undefined;
}

/** `datetime-local` text (browser zone) to an RFC 3339 instant for created_at_after/_before; undefined when invalid. */
export function toInstant(local: string): string | undefined {
  if (!local) return undefined;
  const date = new Date(local);
  return Number.isNaN(date.getTime()) ? undefined : date.toISOString();
}

export function toBoolean(value: string): boolean | undefined {
  return value === 'true' ? true : value === 'false' ? false : undefined;
}

export interface FilterProblem {
  /** Query parameter the server rejected (errors[].parameter). */
  parameter: string;
  message: string;
}

/**
 * Per-parameter problems of a 422 validation_failed response from a list. Only 422 answers with
 * `errors[].parameter` map to filters; every other failure stays a table error with its retry.
 */
export function filterProblems(error: unknown): FilterProblem[] {
  if (!isApiError(error) || error.status !== 422) return [];
  return (error.problem.errors ?? [])
    .filter((e) => typeof e.parameter === 'string' && e.parameter !== '')
    .map((e) => ({ parameter: e.parameter as string, message: describeFieldError(e) }));
}
