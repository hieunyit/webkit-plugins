/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import type { Job } from '../api/client';
import { catalogJobFields } from '../testing/fixtures';
import { click, typeInto } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import JobsTab from './JobsTab';

const requestRaw = vi.fn();
const state = { granted: new Set<string>(), loading: false };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: state.loading }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/nav')>()), useCronHubNavigate: () => vi.fn() }));

const base: Job = {
  id: 'j', scope_id: 's', env: 'dev', slug: 'job-a', version: 1, active_revision_id: null, paused_at: null, latest_revision_id: 'r', latest_state: 'draft',
  catalog_id: 'c', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'manual', target_ids: ['x'], schedule: null, timezone: null, offline_ttl_seconds: null, max_run_seconds: 3600, concurrency_policy: 'skip', max_parallel: 1, ...catalogJobFields,
};
const jobs: Job[] = [
  { ...base, id: 'j1', slug: 'to-approve', latest_state: 'submitted' },
  { ...base, id: 'j2', slug: 'to-publish', latest_state: 'approved' },
  { ...base, id: 'j3', slug: 'to-run', latest_state: 'published', active_revision_id: 'r' },
  { ...base, id: 'j4', slug: 'central-one', latest_state: 'published', active_revision_id: 'r', mode: 'central', schedule: '0 * * * *', timezone: 'Asia/Tokyo' },
];

const buttons = () => [...document.body.querySelectorAll<HTMLButtonElement>('table button')].map((b) => b.textContent);
const has = (needle: string) => buttons().some((b) => b?.includes(needle));

async function render(granted: string[], loading = false, url = '/cronhub/jobs') {
  state.granted = new Set(granted);
  state.loading = loading;
  requestRaw.mockImplementation(async () => ({ data: { items: jobs } }));
  const m = await mountAt(<JobsTab />, url);
  await settle();
  return m;
}
beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); });

describe('JobsTab permission gating', () => {
  it('shows no write actions while permissions are loading', async () => {
    await render(['cronhub:write', 'cronhub:approve'], true);
    expect(buttons()).toEqual([]);
  });

  it('shows no write actions without permissions', async () => {
    await render([]);
    expect(document.body.textContent).toContain('to-approve');
    expect(buttons()).toEqual([]);
  });

  it('approve needs cronhub:approve and a submitted revision', async () => {
    await render(['cronhub:approve']);
    expect(has('actions.approve')).toBe(true);
    expect(has('actions.publish')).toBe(false);
    expect(has('actions.run')).toBe(false);
    expect(has('actions.revise')).toBe(false);
  });

  it('publish and run follow their own permissions; pause is only for central jobs under manage', async () => {
    await render(['cronhub:publish', 'cronhub:run', 'cronhub:manage']);
    expect(has('actions.publish')).toBe(true);
    expect(has('actions.run')).toBe(true);
    expect(has('actions.pause')).toBe(true);
    expect(has('actions.approve')).toBe(false);
    expect(buttons().filter((b) => b?.includes('actions.pause'))).toHaveLength(1);
  });

  it('run needs an active revision: a newer draft keeps it, a job never published has none', async () => {
    const draftOver = { ...base, id: 'j5', slug: 'newer-draft', active_revision_id: 'a', latest_revision_id: 'b', latest_state: 'draft' } as Job;
    const neverPublished = { ...base, id: 'j6', slug: 'never-published', latest_state: 'approved' } as Job;
    state.granted = new Set(['cronhub:run']);
    requestRaw.mockImplementation(async () => ({ data: { items: [draftOver, neverPublished] } }));
    await mountAt(<JobsTab />, '/cronhub/jobs');
    await settle();
    const rows = [...document.body.querySelectorAll('table tbody tr')];
    const runIn = (slug: string) => rows.find((r) => r.textContent?.includes(slug))!.textContent?.includes('actions.run');
    expect(runIn('newer-draft')).toBe(true);
    expect(runIn('never-published')).toBe(false);
  });

  it('a paused job offers resume (not pause) under manage, and nothing without it', async () => {
    const paused = { ...jobs[3]!, id: 'j9', slug: 'paused-one', paused_at: '2026-12-23T01:00:00Z', pause_reason: 'maintenance' } as Job;
    requestRaw.mockImplementation(async () => ({ data: { items: [paused, jobs[3]!] } }));
    state.granted = new Set(['cronhub:manage']);
    await mountAt(<JobsTab />, '/cronhub/jobs');
    await settle();
    const rows = [...document.body.querySelectorAll('table tbody tr')];
    const actionsOf = (slug: string) => rows.find((r) => r.textContent?.includes(slug))!.textContent ?? '';
    expect(actionsOf('paused-one')).toContain('actions.resume');
    expect(actionsOf('paused-one')).not.toContain('actions.pause');
    expect(actionsOf('central-one')).toContain('actions.pause');
    expect(actionsOf('central-one')).not.toContain('actions.resume');
    document.body.replaceChildren();
    state.granted = new Set(['cronhub:run']);
    await mountAt(<JobsTab />, '/cronhub/jobs');
    await settle();
    expect(document.body.textContent).not.toContain('actions.resume');
  });

  it('resume asks for a reason and confirmation, then posts with the job version as If-Match', async () => {
    const paused = { ...jobs[3]!, id: 'j9', slug: 'paused-one', version: 7, paused_at: '2026-12-23T01:00:00Z' } as Job;
    state.granted = new Set(['cronhub:manage']);
    requestRaw.mockImplementation(async (path: string) => (path.endsWith('/resume') ? { data: { id: 'j9', version: 8 } } : { data: { items: [paused] } }));
    await mountAt(<JobsTab />, '/cronhub/jobs');
    await settle();
    const resume = [...document.body.querySelectorAll<HTMLButtonElement>('table button')].find((b) => b.textContent?.includes('actions.resume'))!;
    await click(resume);
    expect(document.body.textContent).toContain('job.consequence.resume');
    await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] textarea, [role="dialog"] input')!, 'maintenance over');
    await click([...document.body.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find((b) => b.getAttribute('type') === 'submit')!);
    await click(document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!);
    const call = requestRaw.mock.calls.find(([p]) => String(p).endsWith('/resume'))!;
    expect(call[0]).toBe('/cronhub/jobs/j9/resume');
    expect(call[1]).toMatchObject({ method: 'POST', ifMatch: '"v7"', body: { reason: 'maintenance over' }, query: { scope_id: '11111111-1111-4111-8111-111111111111' } });
  });

  it('write allows proposing a revision on every row', async () => {
    await render(['cronhub:write']);
    expect(buttons().filter((b) => b?.includes('actions.revise'))).toHaveLength(jobs.length);
  });
});

const lastQuery = () => requestRaw.mock.calls.at(-1)![1].query as Record<string, unknown>;

describe('JobsTab filters', () => {
  it('sends the URL filters and search to the server, with the page token', async () => {
    await render([], false, '/cronhub/jobs?latest_state=approved&mode=central&env=prod&q=nightly&page_token=tok1');
    expect(lastQuery()).toMatchObject({ scope_id: '11111111-1111-4111-8111-111111111111', latest_state: 'approved', mode: 'central', env: 'prod', q: 'nightly', page_token: 'tok1' });
  });

  it('does not send a search shorter than the API minimum', async () => {
    await render([], false, '/cronhub/jobs?q=n');
    expect(lastQuery().q).toBeUndefined();
  });

  it('ignores a filter value outside the enum instead of sending it', async () => {
    await render([], false, '/cronhub/jobs?latest_state=bogus');
    expect(lastQuery().latest_state).toBeUndefined();
  });

  it('changing a filter resets paging: page_token leaves the URL and the next request starts at the first page', async () => {
    const m = await render([], false, '/cronhub/jobs?page_token=tok1&env=dev');
    expect(m.search()).toMatchObject({ page_token: 'tok1', env: 'dev' });
    const add = document.body.querySelector<HTMLSelectElement>('[data-testid="wk-add-filter-mode"]')!;
    await typeInto(add, 'central');
    await settle();
    expect(m.search()).toMatchObject({ mode: 'central', env: 'dev' });
    expect(m.search().page_token).toBeUndefined();
    expect(lastQuery()).toMatchObject({ mode: 'central', env: 'dev' });
    expect(lastQuery().page_token).toBeUndefined();
  });

  it('maps a 422 errors[].parameter answer to the filters instead of a retry error', async () => {
    state.granted = new Set();
    requestRaw.mockRejectedValue(new ApiError({
      status: 422,
      problem: { type: 'about:blank', title: 'v', status: 422, code: 'validation_failed', errors: [{ parameter: 'latest_state', code: 'not_in_enum', message: 'bad' }] } as never,
    }));
    await mountAt(<JobsTab />, '/cronhub/jobs');
    await settle();
    expect(document.body.textContent).toContain('filters.invalidTitle');
    expect(document.body.querySelector('#cronhub-jobs-filter-problems li')).not.toBeNull();
  });

  it('keeps the table error and retry for failures that are not filter validation', async () => {
    requestRaw.mockRejectedValue(new ApiError({ status: 503, problem: { type: 'about:blank', title: 'x', status: 503, code: 'unavailable' } as never }));
    await mountAt(<JobsTab />, '/cronhub/jobs');
    await settle();
    expect(document.body.textContent).not.toContain('filters.invalidTitle');
  });
});
