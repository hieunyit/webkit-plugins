/// <reference types="vitest/globals" />
import type { Job } from '../api/client';
import { flush, mount } from '../testing/harness';
import JobsTab from './JobsTab';

const requestRaw = vi.fn();
const state = { granted: new Set<string>(), loading: false };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'scope-1', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: state.loading }),
}));
vi.mock('@hieunyit/webkit-app', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-app')>()),
  useUrlState: () => [{ page_token: '', page_size: '50' }, vi.fn()],
  useUrlPagination: () => ({ pageToken: undefined, hasPrevPage: false, hasNextPage: false, onNextPage: vi.fn(), onPrevPage: vi.fn() }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/nav')>()), useCronHubNavigate: () => vi.fn() }));

const base: Job = {
  id: 'j', scope_id: 's', env: 'dev', slug: 'job-a', version: 1, active_revision_id: null, paused_at: null, latest_revision_id: 'r', latest_state: 'draft',
  catalog_id: 'c', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'manual', target_ids: ['x'], schedule: null, timezone: null,
};
const jobs: Job[] = [
  { ...base, id: 'j1', slug: 'to-approve', latest_state: 'submitted' },
  { ...base, id: 'j2', slug: 'to-publish', latest_state: 'approved' },
  { ...base, id: 'j3', slug: 'to-run', latest_state: 'published' },
  { ...base, id: 'j4', slug: 'central-one', latest_state: 'published', mode: 'central', schedule: '0 * * * *', timezone: 'Asia/Tokyo' },
];

const buttons = () => [...document.body.querySelectorAll<HTMLButtonElement>('table button')].map((b) => b.textContent);
const has = (needle: string) => buttons().some((b) => b?.includes(needle));

async function render(granted: string[], loading = false) {
  state.granted = new Set(granted);
  state.loading = loading;
  requestRaw.mockImplementation(async () => ({ data: { items: jobs } }));
  await mount(<JobsTab />);
  for (let i = 0; i < 6; i += 1) await flush();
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

  it('write allows proposing a revision on every row', async () => {
    await render(['cronhub:write']);
    expect(buttons().filter((b) => b?.includes('actions.revise'))).toHaveLength(jobs.length);
  });
});
