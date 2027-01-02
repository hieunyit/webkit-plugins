/// <reference types="vitest/globals" />
import { click } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import DashboardTab from './DashboardTab';

const requestRaw = vi.fn();
const api = { requestRaw, GET: async (path: string, init: object) => (await requestRaw(path, { method: 'GET', ...init })).data };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
}));

const OVERVIEW = {
  generated_at: '2026-12-23T03:00:00Z',
  incidents: { open_critical: 2, open_warning: 1, acknowledged: 3 },
  latest_incidents: [{
    id: 'i1', scope_id: 's', env: 'prod', kind: 'attempt_failed', severity: 'critical', status: 'open', subject_type: 'job', job_id: 'j1', runner_id: null,
    subject_label: 'nightly-backup', first_seen_at: '2026-12-23T01:00:00Z', last_seen_at: '2026-12-23T02:00:00Z', occurrences: 2, version: 1,
    acknowledged_at: null, resolved_at: null, resolution: null, detail: {},
  }],
  runners: { online: 4, offline: 2, unknown: 0, disabled: 1 },
  recent_failures: [{ execution_id: 'e1', attempt_id: 'a1', job_id: 'j1', slug: 'nightly-backup', runner_name: 'run-1', status: 'failed', finished_at: '2026-12-23T02:00:00Z' }],
};
const CALENDAR = { items: [{ job_id: 'j2', scheduled_for: '2026-12-23T04:00:00Z' }], jobs: [{ id: 'j2', slug: 'hourly-report', timezone: 'UTC' }], has_more: false };
const DASHBOARD = { runners: 7, jobs: 5, scheduler_checked_at: null, queued: 0, running: 1, failed: 2, succeeded: 9 };

function serve(overrides: Record<string, unknown> = {}) {
  requestRaw.mockImplementation(async (path: string) => {
    if (path in overrides) {
      const v = overrides[path];
      if (v instanceof Error) throw v;
      return { data: v };
    }
    if (path === '/cronhub/overview') return { data: OVERVIEW };
    if (path === '/cronhub/calendar') return { data: CALENDAR };
    if (path === '/cronhub/dashboard') return { data: DASHBOARD };
    return { data: {} };
  });
}
beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); });

describe('Home overview', () => {
  it('names an upcoming job the calendar does not list as unknown, never by its id', async () => {
    serve({ '/cronhub/calendar': { ...CALENDAR, items: [{ job_id: 'j-missing', scheduled_for: '2026-12-23T04:00:00Z' }] } });
    await mountAt(<DashboardTab />, '/cronhub');
    await settle();
    const text = document.body.textContent ?? '';
    expect(text).toContain('common.unknownJob');
    expect(text).not.toContain('j-missing');
  });

  it('shows the per-workspace health and reads only this workspace', async () => {
    serve();
    await mountAt(<DashboardTab />, '/cronhub/dashboard');
    await settle();
    const text = document.body.textContent ?? '';
    for (const part of ['nightly-backup', 'run-1', 'hourly-report', 'dashboard.open_critical', 'dashboard.offline']) expect(text).toContain(part);
    const scoped = requestRaw.mock.calls.filter(([path]) => ['/cronhub/overview', '/cronhub/calendar', '/cronhub/dashboard'].includes(path));
    expect(scoped).toHaveLength(3);
    for (const [, init] of scoped) expect(init.query.scope_id).toBe('11111111-1111-4111-8111-111111111111');
    const calendar = requestRaw.mock.calls.find(([path]) => path === '/cronhub/calendar')![1].query;
    expect(Date.parse(calendar.until) - Date.parse(calendar.from)).toBe(24 * 3600_000);
  });

  it('opens the list behind a counter with the matching filter and keeps the workspace', async () => {
    serve();
    const mounted = await mountAt(<DashboardTab />, '/cronhub/dashboard?scope=cronhub.cronhub_group%3A11111111-1111-4111-8111-111111111111');
    await settle();
    const critical = [...document.body.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === '2' && b.getAttribute('aria-label'))!;
    expect(critical.getAttribute('aria-label')).toBe('home.openList');
    await click(critical);
    await settle();
    expect(mounted.pathname()).toBe('/cronhub/incidents');
    expect(mounted.search()).toMatchObject({ status: 'open', severity: 'critical', scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111' });
  });

  it('says so when nothing is wrong or scheduled', async () => {
    serve({
      '/cronhub/overview': { ...OVERVIEW, incidents: { open_critical: 0, open_warning: 0, acknowledged: 0 }, latest_incidents: [], recent_failures: [] },
      '/cronhub/calendar': { items: [], jobs: [], has_more: false },
    });
    await mountAt(<DashboardTab />, '/cronhub/dashboard');
    await settle();
    const text = document.body.textContent ?? '';
    for (const part of ['home.noIncidents', 'home.noFailures', 'home.noUpcoming']) expect(text).toContain(part);
  });

  it('keeps the rest of the page when only the calendar fails', async () => {
    serve({ '/cronhub/calendar': new Error('boom') });
    await mountAt(<DashboardTab />, '/cronhub/dashboard');
    await settle();
    const text = document.body.textContent ?? '';
    expect(text).toContain('home.upcomingFailed');
    expect(text).toContain('nightly-backup');
  });
});
