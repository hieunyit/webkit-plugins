import { DiscoveryDenied, type Discovery, type DiscoveryReader, type Preview, type RevisionSpec } from './model';

const primaryId = 'c4890ff2-7f7c-4bbc-8e0a-03c7ef24ca63';
const secondaryId = 'a37685bd-54f6-49bf-a934-7db3ad9e009d';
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
const publishedSpec: RevisionSpec = {
  calendar: '0 6 * * *', timezone: 'Asia/Ho_Chi_Minh', catalogId: 'summary@2',
  targets: [primaryId, secondaryId],
};

const discovery: Discovery = {
  operations: {
    jobs: {
      'daily-summary': {
        catalog: [{ id: 'summary@2', impact: 'summaryImpact' }, { id: 'snapshot@1', impact: 'snapshotImpact' }],
        revisions: [
          { id: 'r4', state: 'draft', spec: { ...publishedSpec, calendar: '30 6 * * *', targets: [primaryId] },
            timeline: [
              { kind: 'draftCreated', actor: 'demo-operator', at: '2026-10-21T08:00:00Z' },
              { kind: 'approvalRequested', actor: 'demo-operator', at: '2026-10-21T08:10:00Z' },
              { kind: 'changesRequested', actor: 'demo-reviewer', at: '2026-10-21T08:16:00Z' },
            ] },
          { id: 'r3', state: 'published', spec: publishedSpec, timeline: [
            { kind: 'draftCreated', actor: 'demo-operator', at: '2026-10-15T09:00:00Z' },
            { kind: 'approvalRequested', actor: 'demo-operator', at: '2026-10-15T09:05:00Z' },
            { kind: 'approved', actor: 'demo-reviewer', at: '2026-10-15T09:30:00Z' },
            { kind: 'published', actor: 'demo-publisher', at: '2026-10-15T10:00:00Z' },
          ] },
          { id: 'r2', state: 'superseded', spec: { ...publishedSpec, targets: [primaryId] }, timeline: [
            { kind: 'draftCreated', actor: 'demo-operator', at: '2026-10-14T09:00:00Z' },
            { kind: 'approved', actor: 'demo-reviewer', at: '2026-10-14T09:30:00Z' },
            { kind: 'published', actor: 'demo-publisher', at: '2026-10-14T10:00:00Z' },
          ] },
        ],
      },
    },
    executions: [
      { id: 'demo-042', jobId: 'daily-summary', revisionId: 'r3', at: '2026-10-20T23:00:00Z',
        trigger: 'scheduled', status: 'unknown', targets: [
          { id: primaryId, name: runner, attempts: [
            { number: 1, status: 'failed', logStatus: 'unavailable', observedAt: '2026-10-20T23:01:00Z', evidence: 'failureRecorded' },
            { number: 2, status: 'succeeded', logStatus: 'restricted', observedAt: '2026-10-20T23:05:00Z', evidence: 'completionRecorded' },
          ] },
          { id: secondaryId, name: secondRunner, attempts: [
            { number: 1, status: 'unknown', logStatus: 'pending', observedAt: '2026-10-20T23:10:00Z', evidence: 'ackMissing' },
          ] },
        ] },
      { id: 'demo-041', jobId: 'daily-summary', revisionId: 'r3', at: '2026-10-19T23:00:00Z',
        trigger: 'scheduled', status: 'partial', targets: [
          { id: primaryId, name: runner, attempts: [
            { number: 1, status: 'succeeded', logStatus: 'archived', observedAt: '2026-10-19T23:01:00Z', evidence: 'completionRecorded' },
          ] },
          { id: secondaryId, name: secondRunner, attempts: [
            { number: 1, status: 'policyDenied', logStatus: 'unavailable', observedAt: '2026-10-19T23:02:00Z', evidence: 'deniedBeforeStart' },
          ] },
        ] },
    ],
  },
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
    { id: primaryId, name: runner, environment: 'demo', lastContactAt: observedAt, administration: 'registered', connection: 'online' },
    { id: secondaryId, name: secondRunner, environment: 'demo', lastContactAt: '2026-10-19T17:40:00Z', administration: 'registered', connection: 'offline' },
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
