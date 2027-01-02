/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click, typeInto } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import CalendarTab from './CalendarTab';

const SCOPE = '11111111-1111-4111-8111-111111111111';
const requestRaw = vi.fn();
const api = { requestRaw, GET: async (path: string, init: object) => (await requestRaw(path, { method: 'GET', ...init })).data };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api, scope: `cronhub.cronhub_group:${SCOPE}`, user: { id: 'me' } }),
  browserTimeZone: () => 'Asia/Ho_Chi_Minh',
}));
vi.mock('../lib/nav', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/nav')>()), useCronHubNavigate: () => vi.fn() }));

const job = (id: string, slug: string, timezone: string, extra = {}) => ({ id, slug, mode: 'central', schedule: '30 2 * * *', timezone, paused: false, invalid: false, ...extra });
const page = (over: Record<string, unknown> = {}) => ({
  from: '2027-03-12T00:00:00Z', until: '2027-03-19T00:00:00Z', jobs_truncated: false, has_more: false,
  jobs: [job('j1', 'ny-backup', 'America/New_York'), job('j2', 'old-report', 'UTC', { paused: true }), job('j3', 'broken', 'UTC', { invalid: true })],
  items: [
    { job_id: 'j1', scheduled_for: '2027-03-13T07:30:00Z', local_time: '2027-03-13T02:30:00-05:00' },
    { job_id: 'j1', scheduled_for: '2027-03-15T06:30:00Z', local_time: '2027-03-15T02:30:00-04:00' },
  ],
  ...over,
});
const calls = (path: string) => requestRaw.mock.calls.filter((c) => c[0] === path);
const serve = (calendar: (query: Record<string, unknown>) => unknown) => requestRaw.mockImplementation(async (path: string, init: { query: Record<string, unknown> }) => {
  if (path === '/cronhub/calendar') {
    const out = calendar(init.query);
    if (out instanceof Error) throw out;
    return { data: out };
  }
  return { data: { items: [{ id: 'j1', slug: 'ny-backup', mode: 'central' }, { id: 'j9', slug: 'manual-one', mode: 'manual' }] } };
});
const text = () => document.body.textContent ?? '';

beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); });

describe('CalendarTab', () => {
  it('names a job the response does not list as unknown, never by its id', async () => {
    serve(() => page({ items: [{ job_id: 'j-missing', scheduled_for: '2027-03-13T07:30:00Z', local_time: '2027-03-13T02:30:00-05:00' }] }));
    await mountAt(<CalendarTab />, '/cronhub/calendar');
    await settle();
    expect(document.querySelector('ol li button')?.textContent).toBe('common.unknownJob');
    expect(text()).not.toContain('j-missing');
  });

  it('reads the calendar for the workspace id (not the scope reference) with a bounded window', async () => {
    serve(() => page());
    await mountAt(<CalendarTab />, '/cronhub/calendar');
    await settle();
    const [, init] = calls('/cronhub/calendar')[0]!;
    expect(init.query.scope_id).toBe(SCOPE);
    const from = Date.parse(init.query.from as string);
    expect(Date.parse(init.query.until as string) - from).toBe(7 * 24 * 3600 * 1000);
    expect(init.query.job_id).toBeUndefined();
  });

  it('groups runs by day in the browser zone and shows the job zone and UTC for each', async () => {
    serve(() => page());
    await mountAt(<CalendarTab />, '/cronhub/calendar');
    await settle();
    expect(document.querySelectorAll('ol li time')).toHaveLength(2);
    expect(document.querySelectorAll('section h3')).toHaveLength(2); // 13 Mar and 15 Mar in Ho Chi Minh
    expect(text()).toMatch(/2:30\s?(AM\s?)?EST/);
    expect(text()).toMatch(/2:30\s?(AM\s?)?EDT/);
    expect(text()).toContain('calendar.inZone');
    expect(text()).toContain('calendar.utc');
    expect(document.querySelector('time')?.getAttribute('datetime')).toBe('2027-03-13T07:30:00Z');
  });

  it('names paused jobs and unreadable schedules instead of silently dropping them', async () => {
    serve(() => page());
    await mountAt(<CalendarTab />, '/cronhub/calendar');
    await settle();
    expect(text()).toContain('calendar.quietTitle');
    expect(text()).toContain('calendar.pausedJob');
    expect(text()).toContain('calendar.invalidJob');
  });

  it('puts the start, the span and the job in the request and offers only scheduled jobs', async () => {
    serve(() => page());
    await mountAt(<CalendarTab />, '/cronhub/calendar?after=2027-03-12T09%3A00&span=31&job_id=j1');
    await settle();
    const q = calls('/cronhub/calendar')[0]![1].query;
    expect(Date.parse(q.until) - Date.parse(q.from)).toBe(31 * 24 * 3600 * 1000);
    expect(q.job_id).toBe('j1');
    const options = [...document.querySelectorAll('option')].map((o) => o.textContent);
    expect(options).toContain('ny-backup');
    expect(options).not.toContain('manual-one');
  });

  it('keeps the window while showing more: the next page starts at next_from', async () => {
    serve((query) => (query.from === '2027-03-14T00:00:00Z'
      ? page({ items: [{ job_id: 'j1', scheduled_for: '2027-03-15T06:30:00Z', local_time: '2027-03-15T02:30:00-04:00' }], has_more: false })
      : page({ items: [{ job_id: 'j1', scheduled_for: '2027-03-13T07:30:00Z', local_time: '2027-03-13T02:30:00-05:00' }], has_more: true, next_from: '2027-03-14T00:00:00Z' })));
    await mountAt(<CalendarTab />, '/cronhub/calendar');
    await settle();
    expect(document.querySelectorAll('ol li time')).toHaveLength(1);
    const more = [...document.querySelectorAll('button')].find((b) => b.textContent === 'calendar.more')!;
    await click(more);
    await settle();
    expect(document.querySelectorAll('ol li time')).toHaveLength(2);
    const [first, second] = calls('/cronhub/calendar').map((c) => c[1].query);
    expect(second.from).toBe('2027-03-14T00:00:00Z');
    expect(second.until).toBe(first.until);
    expect([...document.querySelectorAll('button')].some((b) => b.textContent === 'calendar.more')).toBe(false);
  });

  it('shows the empty state with guidance', async () => {
    serve(() => page({ items: [], jobs: [] }));
    await mountAt(<CalendarTab />, '/cronhub/calendar');
    await settle();
    expect(text()).toContain('calendar.empty');
    expect(document.querySelectorAll('ol li')).toHaveLength(0);
  });

  it('maps a 422 on a parameter to the filter problems rather than a retry error', async () => {
    serve(() => new ApiError({ status: 422, problem: { type: 'about:blank', title: 'v', status: 422, code: 'validation_failed', errors: [{ parameter: 'until', code: 'out_of_range', message: 'the window must not exceed 31 days' }] } as never }));
    await mountAt(<CalendarTab />, '/cronhub/calendar');
    await settle();
    expect(text()).toContain('filters.invalidTitle');
    expect(document.querySelector('#cronhub-calendar-filter-problems li')).not.toBeNull();
  });

  it('offers a retry for other failures', async () => {
    serve(() => new ApiError({ status: 503, problem: { type: 'about:blank', title: 'x', status: 503, code: 'unavailable' } as never }));
    await mountAt(<CalendarTab />, '/cronhub/calendar');
    await settle();
    expect([...document.querySelectorAll('button')].some((b) => b.textContent === 'app.retry')).toBe(true);
  });

  it('changing the job reruns the query with job_id', async () => {
    serve(() => page());
    const m = await mountAt(<CalendarTab />, '/cronhub/calendar');
    await settle();
    const selects = document.querySelectorAll('select');
    await typeInto(selects[1] as HTMLSelectElement, 'j1');
    await settle();
    expect(m.search()).toMatchObject({ job_id: 'j1' });
    expect(calls('/cronhub/calendar').at(-1)![1].query.job_id).toBe('j1');
  });
});
