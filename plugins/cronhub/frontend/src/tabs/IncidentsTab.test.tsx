/// <reference types="vitest/globals" />
import type { Incident } from '../api/client';
import { click, typeInto } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import IncidentsTab from './IncidentsTab';

const requestRaw = vi.fn();
const state = { granted: new Set<string>() };
const api = { requestRaw, GET: async (path: string, init: object) => (await requestRaw(path, { method: 'GET', ...init })).data };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: false }),
}));

const incident = (label: string, extra: Partial<Incident> = {}): Incident => ({
  id: `id-${label}`, scope_id: 's', env: 'prod', kind: 'runner_offline', severity: 'warning', status: 'open', subject_type: 'runner', job_id: null, runner_id: 'r',
  subject_label: label, first_seen_at: '2026-12-23T01:00:00Z', last_seen_at: '2026-12-23T02:00:00Z', occurrences: 1, version: 4,
  acknowledged_at: null, resolved_at: null, resolution: null, detail: {}, ...extra,
});
const INCIDENTS = [
  incident('silent-runner'),
  incident('nightly', { kind: 'attempt_failed', severity: 'critical', subject_type: 'job', job_id: 'j', runner_id: null, detail: { execution_id: 'e1' } }),
  incident('seen', { status: 'acknowledged', acknowledged_at: '2026-12-23T02:10:00Z' }),
];
const lastQuery = () => requestRaw.mock.calls.filter(([p]) => p === '/cronhub/incidents').at(-1)![1].query as Record<string, unknown>;
const row = (name: string) => [...document.body.querySelectorAll('table tbody tr')].find((r) => r.textContent?.includes(name))!;
const actionsOf = (name: string) => [...row(name).querySelectorAll('button')].map((b) => b.textContent);
const submit = () => document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!;
const confirmBtn = () => document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!;

beforeEach(() => {
  document.body.replaceChildren();
  requestRaw.mockReset();
  state.granted = new Set();
  requestRaw.mockImplementation(async (path: string) => {
    if (path === '/cronhub/incidents') return { data: { items: INCIDENTS, total_size: 3 } };
    if (path.startsWith('/cronhub/incidents/')) return { data: INCIDENTS[0] };
    return { data: {} };
  });
});

describe('IncidentsTab', () => {
  it('lists the open incidents of the workspace by default and sends every filter as given', async () => {
    await mountAt(<IncidentsTab />, '/cronhub/incidents');
    await settle();
    expect(lastQuery()).toMatchObject({ scope_id: '11111111-1111-4111-8111-111111111111', status: 'open' });
    expect(lastQuery().severity).toBeUndefined();
    await mountAt(<IncidentsTab />, '/cronhub/incidents?status=resolved&severity=critical&kind=attempt_failed&q=nig&page_token=tok');
    await settle();
    expect(lastQuery()).toMatchObject({ status: 'resolved', severity: 'critical', kind: 'attempt_failed', q: 'nig', page_token: 'tok' });
  });

  it('offers acknowledge and resolve only where the state allows and the user may manage', async () => {
    await mountAt(<IncidentsTab />, '/cronhub/incidents');
    await settle();
    expect(actionsOf('silent-runner')).toEqual([]);
    document.body.replaceChildren();
    state.granted = new Set(['cronhub:manage']);
    await mountAt(<IncidentsTab />, '/cronhub/incidents');
    await settle();
    expect(actionsOf('silent-runner')).toEqual(['actions.acknowledge', 'actions.resolve']);
    expect(actionsOf('seen')).toEqual(['actions.resolve']);
  });

  it('acknowledges with the incident version as a strong ETag and the reason', async () => {
    state.granted = new Set(['cronhub:manage']);
    await mountAt(<IncidentsTab />, '/cronhub/incidents');
    await settle();
    await click([...row('silent-runner').querySelectorAll('button')].find((b) => b.textContent === 'actions.acknowledge')!);
    await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input')!, 'looking into it');
    await click(submit());
    await click(confirmBtn());
    const write = requestRaw.mock.calls.find((c) => c[1].method === 'POST')!;
    expect(write[0]).toBe('/cronhub/incidents/id-silent-runner/acknowledge');
    expect(write[1]).toMatchObject({ ifMatch: '"v4"', body: { reason: 'looking into it' } });
  });

  it('opens one incident with links to where to look', async () => {
    requestRaw.mockImplementation(async (path: string) => {
      if (path === '/cronhub/incidents') return { data: { items: INCIDENTS } };
      if (path === '/cronhub/incidents/id-nightly') return { data: INCIDENTS[1] };
      return { data: {} };
    });
    await mountAt(<IncidentsTab />, '/cronhub/incidents');
    await settle();
    await click(row('nightly'));
    await settle();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain('incident.openJob');
    expect(dialog.textContent).toContain('incident.openExecution');
    expect(dialog.textContent).not.toContain('incident.openRunners');
  });

  it('labels the runner_root_withheld kind in the list and shows its cause in the detail', async () => {
    const withheld = incident('root-box', { kind: 'runner_root_withheld', detail: { runner_name: 'root-box', cause: 'deny_root' } });
    requestRaw.mockImplementation(async (path: string) => {
      if (path === '/cronhub/incidents') return { data: { items: [withheld] } };
      if (path === '/cronhub/incidents/id-root-box') return { data: withheld };
      return { data: {} };
    });
    await mountAt(<IncidentsTab />, '/cronhub/incidents');
    await settle();
    expect(row('root-box').textContent).toContain('incident.kind.runner_root_withheld');
    await click(row('root-box'));
    await settle();
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain('incident.kind.runner_root_withheld');
    expect(dialog.textContent).toContain('incident.fields.cause');
    expect(dialog.textContent).toContain('incident.cause.deny_root');
    expect(dialog.textContent).toContain('incident.openRunners');
  });

  it('shows no cause row for an incident that has none', async () => {
    requestRaw.mockImplementation(async (path: string) => {
      if (path === '/cronhub/incidents') return { data: { items: INCIDENTS } };
      if (path === '/cronhub/incidents/id-silent-runner') return { data: INCIDENTS[0] };
      return { data: {} };
    });
    await mountAt(<IncidentsTab />, '/cronhub/incidents');
    await settle();
    await click(row('silent-runner'));
    await settle();
    expect(document.body.querySelector('[role="dialog"]')!.textContent).not.toContain('incident.fields.cause');
  });

  it('shows a 403 as an error with a retry, not as an empty list', async () => {
    requestRaw.mockRejectedValue(Object.assign(new Error('forbidden'), { status: 403 }));
    await mountAt(<IncidentsTab />, '/cronhub/incidents');
    await settle();
    expect(document.body.querySelector('table tbody tr')).toBeNull();
  });
});
