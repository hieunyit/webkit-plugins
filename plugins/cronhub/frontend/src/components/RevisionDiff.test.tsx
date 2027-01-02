/// <reference types="vitest/globals" />
import type { JobRevision } from '../api/client';
import { catalogRevisionFields } from '../testing/fixtures';
import { flush, mount } from '../testing/harness';
import { RevisionDiff } from './RevisionDiff';

const requestRaw = vi.fn();
const api = { requestRaw, GET: async (path: string, init: object) => (await requestRaw(path, { method: 'GET', ...init })).data };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
}));
beforeEach(() => { requestRaw.mockReset(); requestRaw.mockResolvedValue({ data: { items: [] } }); });

const rev = (over: Partial<JobRevision>): JobRevision => ({
  id: 'r', job_id: 'j', revision_number: 1, state: 'published', active: false, rollback_of_id: null,
  catalog_id: 'backup', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'manual', target_mode: 'pinned',
  target_ids: ['a'], schedule: null, timezone: null, offline_ttl_seconds: null, max_run_seconds: 3600, created_by: 'u', created_at: '2026-01-01T00:00:00Z',
  submitted_at: null, decided_at: null, published_at: null, ...catalogRevisionFields, ...over,
});

describe('RevisionDiff, memory limit', () => {
  it('lists the memory limit row with both sizes, and "not set" for the machine default', async () => {
    const view = await mount(<RevisionDiff selected={rev({ revision_number: 2, memory_max: 2 * 1024 ** 3 })} active={rev({})} />);
    const rows = [...view.container.querySelectorAll('tbody tr')];
    expect(rows).toHaveLength(1);
    expect(rows[0]!.textContent).toContain('jobFields.memory_max');
    expect(rows[0]!.textContent).toContain('2 GiB');
    expect(rows[0]!.textContent).toContain('common.notSet');
    view.unmount();
  });
});

describe('RevisionDiff, target runners', () => {
  const RUNNER = '3f2c1d4e-8a7b-4c6d-9e0f-1a2b3c4d5e6f';
  it('names the runners and never shows their ids; a runner the list lacks reads unknown', async () => {
    requestRaw.mockResolvedValue({ data: { items: [{ id: RUNNER, name: 'db-1' }] } });
    const view = await mount(<RevisionDiff selected={rev({ revision_number: 2, target_ids: [RUNNER, 'gone'] })} active={rev({ target_ids: [RUNNER] })} />);
    await flush();
    const row = view.container.querySelector('tbody tr')!;
    expect(row.textContent).toContain('jobFields.target_ids');
    expect(row.textContent).toContain('db-1, common.unknownRunner');
    expect(row.textContent).not.toContain(RUNNER);
    view.unmount();
  });

  it('does not read the runner list when no target changed', async () => {
    const view = await mount(<RevisionDiff selected={rev({ revision_number: 2, schedule: '0 * * * *' })} active={rev({})} />);
    await flush();
    expect(requestRaw).not.toHaveBeenCalled();
    view.unmount();
  });
});
