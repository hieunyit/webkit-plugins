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
}>;

export interface DiscoveryReader {
  load(signal: AbortSignal): Promise<Discovery>;
}

export class DiscoveryDenied extends Error {}

export const previewLimit = 10;

export function comparePreview(preview: Preview) {
  const source = preview.source.map(Date.parse);
  const proposed = preview.proposed.map(Date.parse);
  for (const instants of [source, proposed]) {
    if (instants.some((instant, index) =>
      !Number.isFinite(instant) || (index > 0 && instant <= instants[index - 1]!),
    )) return 'invalid';
  }
  if (source.length !== proposed.length || source.some((instant, index) => instant !== proposed[index])) {
    return 'differs';
  }
  return source.length < previewLimit ? 'insufficient' : 'matches';
}
