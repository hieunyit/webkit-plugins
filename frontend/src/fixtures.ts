import { DiscoveryDenied, type Discovery, type DiscoveryReader, type Preview } from './model';

const runner = 'demo-hcm-01';
const secondRunner = 'demo-nyc-01';
const daily = Array.from({ length: 10 }, (_, day) => `2026-10-${22 + day}T23:00:00Z`);
const nyc = [
  '2026-10-22T05:30:00Z', '2026-10-23T05:30:00Z', '2026-10-24T05:30:00Z',
  '2026-10-25T05:30:00Z', '2026-10-26T05:30:00Z', '2026-10-27T05:30:00Z',
  '2026-10-28T05:30:00Z', '2026-10-29T05:30:00Z', '2026-10-30T05:30:00Z',
  '2026-10-31T05:30:00Z', '2026-11-01T05:30:00Z', '2026-11-01T06:30:00Z',
];
const previewRules = { dialect: 'cronhub-5-field', rulesVersion: 1, tzdata: '2026c' };
const comparisonWindow = { from: '2026-10-24T00:00:00Z', until: '2026-11-04T00:00:00Z' };
const newYork: Preview = {
  ...previewRules,
  ...comparisonWindow,
  source: nyc.slice(2),
  proposed: [...nyc.slice(2, -1), '2026-11-02T06:30:00Z'],
};
const observedAt = '2026-10-21T08:18:00Z';

// Synthetic demo data. A future host adapter supplies scoped read models and
// independently computed preview evidence. The demo has no transport.
const discovery: Discovery = {
  jobs: [
    {
      id: 'daily-summary', name: 'Daily summary', state: 'enabled', calendar: '0 6 * * *',
      timezone: 'Asia/Ho_Chi_Minh', nextAt: '2026-10-21T23:00:00Z',
      revision: { id: 'r3', createdAt: '2026-10-15T09:00:00Z', author: 'demo-operator', catalog: 'summary@2', note: 'Daily activity summary for operations.' },
    },
    {
      id: 'monthly-index', name: 'Monthly index', state: 'disabled', calendar: '0 3 1 * *',
      timezone: 'UTC', nextAt: null,
      revision: { id: 'r1', createdAt: '2026-10-09T08:00:00Z', author: 'demo-operator', catalog: 'index@1', note: 'Monthly catalog index refresh.' },
    },
  ],
  runners: [
    { id: 'c4890ff2-7f7c-4bbc-8e0a-03c7ef24ca63', name: runner, environment: 'demo', lastContactAt: observedAt, administration: 'registered', connection: 'online' },
    { id: 'a37685bd-54f6-49bf-a934-7db3ad9e009d', name: secondRunner, environment: 'demo', lastContactAt: '2026-10-19T17:40:00Z', administration: 'registered', connection: 'offline' },
    { id: 'f955352c-899e-4418-b9f9-d3a5dbfcfe08', name: 'demo-hcm-02', environment: 'demo', lastContactAt: null, administration: 'disabled', connection: 'unreported' },
  ],
  schedules: [
    {
      id: 'daily-summary-hcm', name: 'Daily summary', runner, source: 'user', ref: 'ref-demo-01',
      owner: 'ops-demo', freshness: 'fresh', observedAt, calendar: '0 6 * * *', timezone: 'Asia/Ho_Chi_Minh',
      compatibility: 'supported',
      preview: { ...previewRules, from: '2026-10-22T00:00:00Z', until: '2026-11-02T00:00:00Z', source: daily, proposed: daily },
    },
    {
      id: 'daily-summary-nyc', name: 'Daily summary', runner: secondRunner, source: 'system', ref: 'ref-demo-01',
      owner: 'platform-demo', freshness: 'stale', observedAt: '2026-10-19T17:37:00Z', calendar: '30 1 * * *', timezone: 'America/New_York',
      compatibility: 'supported', preview: newYork,
    },
    {
      id: 'monthly-index-hcm', name: 'Monthly index', runner, source: 'system', ref: 'ref-demo-02',
      owner: 'platform-demo', freshness: 'fresh', observedAt, calendar: '0 3 1 * *', timezone: 'UTC',
      compatibility: 'supported',
      preview: { ...previewRules, from: '2026-10-22T00:00:00Z', until: '2027-01-01T00:00:00Z',
        source: ['2026-11-01T03:00:00Z', '2026-12-01T03:00:00Z'], proposed: ['2026-11-01T03:00:00Z', '2026-12-01T03:00:00Z'] },
    },
    {
      id: 'legacy-nyc', name: 'Legacy report', runner: secondRunner, source: 'user', ref: 'ref-demo-03',
      owner: 'ops-demo', freshness: 'stale', observedAt: '2026-10-19T17:37:00Z', calendar: '30 2 * * *', timezone: 'America/New_York',
      compatibility: 'unverified', preview: null,
    },
  ],
};

export function fixtureReader(scenario: string | null = null): DiscoveryReader {
  let reads = 0;
  return {
    async load(signal) {
      reads += 1;
      await new Promise<void>((resolve, reject) => {
        const signalAborted = () => {
          window.clearTimeout(timer);
          reject(signal.reason);
        };
        const timer = window.setTimeout(() => {
          signal.removeEventListener('abort', signalAborted);
          resolve();
        }, 250);
        signal.addEventListener('abort', signalAborted, { once: true });
      });
      signal.throwIfAborted();
      if (scenario === 'denied') throw new DiscoveryDenied();
      if (scenario === 'error' && reads === 1) throw new Error();
      return scenario === 'empty' ? { jobs: [], runners: [], schedules: [] } : discovery;
    },
  };
}
