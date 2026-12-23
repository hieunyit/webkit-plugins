import type { ExecutionDetail } from '../api/client';

export type TimelineKind = 'scheduled' | 'created' | 'attempt_started' | 'attempt_finished';

export interface TimelineEvent {
  kind: TimelineKind;
  /** RFC 3339 instant the event is placed at. */
  at: string;
  runnerName?: string;
  attemptNo?: number;
  /** Attempt status for the attempt events (the status the ledger holds now). */
  status?: string;
  attemptId?: string;
}

const KIND_ORDER: Record<TimelineKind, number> = { scheduled: 0, created: 1, attempt_started: 2, attempt_finished: 3 };

/**
 * Chronology of one execution from what the API serves: the planned instant, creation, and each attempt's start and
 * finish. It is read-only evidence, not a transition log: an attempt that never started has no start event, and
 * `finished` carries the attempt's current status. Equal instants keep a stable order (kind, runner, attempt).
 */
export function buildTimeline(detail: ExecutionDetail): TimelineEvent[] {
  const events: TimelineEvent[] = [];
  if (detail.scheduled_for_utc) events.push({ kind: 'scheduled', at: detail.scheduled_for_utc });
  events.push({ kind: 'created', at: detail.created_at });
  for (const target of detail.targets) {
    for (const a of target.attempts) {
      const base = { runnerName: target.runner_name, attemptNo: a.attempt_no, status: a.status, attemptId: a.id };
      if (a.started_at) events.push({ kind: 'attempt_started', at: a.started_at, ...base });
      if (a.finished_at) events.push({ kind: 'attempt_finished', at: a.finished_at, ...base });
    }
  }
  return events.sort((x, y) =>
    Date.parse(x.at) - Date.parse(y.at)
    || KIND_ORDER[x.kind] - KIND_ORDER[y.kind]
    || (x.runnerName ?? '').localeCompare(y.runnerName ?? '')
    || (x.attemptNo ?? 0) - (y.attemptNo ?? 0),
  );
}
