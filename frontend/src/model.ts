export type Job = Readonly<{
  id: string;
  name: string;
  state: 'enabled' | 'disabled';
  calendar: string;
  timezone: string;
  nextAt: string | null;
  revision: Readonly<{ id: string; createdAt: string; author: string; catalog: string; note: string }>;
}>;

export type Runner = Readonly<{
  id: string;
  name: string;
  environment: string;
  lastContactAt: string | null;
  administration: 'registered' | 'disabled';
  connection: 'online' | 'offline' | 'unreported';
}>;

export type Preview = Readonly<{
  from: string;
  until: string;
  dialect: string;
  rulesVersion: number;
  tzdata: string;
  source: readonly string[];
  proposed: readonly string[];
}>;

export type Schedule = Readonly<{
  id: string;
  name: string;
  runner: string;
  source: 'user' | 'system';
  ref: string;
  owner: string;
  freshness: 'fresh' | 'stale';
  observedAt: string;
  calendar: string;
  timezone: string;
} & (
  | { compatibility: 'supported'; preview: Preview }
  | { compatibility: 'unverified'; preview: null }
)>;

export type Discovery = Readonly<{
  jobs: readonly Job[];
  runners: readonly Runner[];
  schedules: readonly Schedule[];
  operations?: OperationsDemo;
}>;

export interface DiscoveryReader {
  load(signal: AbortSignal): Promise<Discovery>;
}

export class DiscoveryDenied extends Error {}

export const previewLimit = 10;

export function parseDateTime(value: string | null | undefined): Date | undefined {
  const millis = value ? Date.parse(value) : NaN;
  return Number.isFinite(millis) ? new Date(millis) : undefined;
}

export function comparePreview(preview: Preview) {
  const from = Date.parse(preview.from);
  const until = Date.parse(preview.until);
  if (!Number.isFinite(from) || !Number.isFinite(until) || from >= until) return 'invalid';

  const source = preview.source.map(Date.parse);
  const proposed = preview.proposed.map(Date.parse);
  for (const instants of [source, proposed]) {
    if (instants.some((instant, index) =>
      !Number.isFinite(instant) || instant < from || instant >= until ||
        (index > 0 && instant <= instants[index - 1]!),
    )) return 'invalid';
  }
  if (source.length !== proposed.length || source.some((instant, index) => instant !== proposed[index])) {
    return 'differs';
  }
  return source.length < previewLimit ? 'insufficient' : 'matches';
}

export function sameTargetIDs(before: readonly string[], after: readonly string[]) {
  const expected = new Set(before);
  const actual = new Set(after);
  return expected.size === actual.size && [...expected].every(id => actual.has(id));
}

export type RevisionSpec = Readonly<{
  calendar: string;
  timezone: string;
  catalogId: string;
  targets: readonly string[];
}>;

type RevisionEvent = Readonly<{
  kind: 'draftCreated' | 'approvalRequested' | 'approved' | 'published' | 'changesRequested';
  actor: string;
  at: string;
}>;

export type HistoryRevision = Readonly<{
  id: string;
  state: 'draft' | 'published' | 'superseded';
  spec: RevisionSpec;
  timeline: readonly RevisionEvent[];
}>;

export type RevisionWorkspaceData = Readonly<{
  revisions: readonly HistoryRevision[];
  catalog: readonly { id: string; impact: 'summaryImpact' | 'snapshotImpact' }[];
}>;

export type AttemptStatus = 'succeeded' | 'failed' | 'unknown' | 'policyDenied';
export type Execution = Readonly<{
  id: string;
  jobId: string;
  revisionId: string;
  at: string;
  trigger: 'scheduled' | 'manual';
  status: AttemptStatus | 'partial';
  targets: readonly Readonly<{
    id: string;
    name: string;
    attempts: readonly Readonly<{
      number: number;
      status: AttemptStatus;
      observedAt: string;
      logStatus: 'pending' | 'archived' | 'unavailable' | 'restricted';
      evidence: 'completionRecorded' | 'ackMissing' | 'deniedBeforeStart' | 'failureRecorded';
    }>[];
  }>[];
}>;

export type OperationsDemo = Readonly<{
  jobs: Readonly<Partial<Record<string, RevisionWorkspaceData>>>;
  /** Most recent execution first. */
  executions: readonly Execution[];
}>;
