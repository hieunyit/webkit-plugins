/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { typeInto } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import ExecutionsTab from './ExecutionsTab';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'scope-1', user: { id: 'me' } }),
  usePermission: () => ({ allowed: false, isLoading: false }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/nav')>()), useCronHubNavigate: () => vi.fn() }));

const RUNNER = '11111111-1111-4111-8111-111111111111';
const lists = (path: string) => {
  if (path === '/cronhub/runners') return { data: { items: [{ id: RUNNER, name: 'run-1' }] } };
  if (path === '/cronhub/jobs') return { data: { items: [{ id: 'job-1', slug: 'nightly' }] } };
  return { data: { items: [] } };
};
const runCalls = () => requestRaw.mock.calls.filter((c) => c[0] === '/cronhub/runs');
const lastRunQuery = () => runCalls().at(-1)![1].query as Record<string, unknown>;

beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); requestRaw.mockImplementation(async (path: string) => lists(path)); });

describe('ExecutionsTab filters', () => {
  it('sends status, trigger, runner, job and the created-at window from the URL', async () => {
    await mountAt(<ExecutionsTab />, `/cronhub/executions?status=failed&trigger_kind=rerun&runner_id=${RUNNER}&job_id=job-1&after=2026-12-01T08:00&before=2026-12-02T08:00&page_token=tok`);
    await settle();
    expect(lastRunQuery()).toMatchObject({
      status: 'failed', trigger_kind: 'rerun', runner_id: RUNNER, job_id: 'job-1', page_token: 'tok',
      created_at_after: new Date('2026-12-01T08:00').toISOString(), created_at_before: new Date('2026-12-02T08:00').toISOString(),
    });
  });

  it('changing a filter drops page_token from the URL and from the next request', async () => {
    const m = await mountAt(<ExecutionsTab />, '/cronhub/executions?status=failed&page_token=tok');
    await settle();
    expect(lastRunQuery().page_token).toBe('tok');
    await typeInto(document.body.querySelector<HTMLSelectElement>('[data-testid="wk-add-filter-trigger_kind"]')!, 'manual');
    await settle();
    expect(m.search().page_token).toBeUndefined();
    expect(m.search()).toMatchObject({ status: 'failed', trigger_kind: 'manual' });
    expect(lastRunQuery()).toMatchObject({ status: 'failed', trigger_kind: 'manual' });
    expect(lastRunQuery().page_token).toBeUndefined();
  });

  it('marks the rejected time bound invalid on a 422 parameter error', async () => {
    requestRaw.mockImplementation(async (path: string) => {
      if (path === '/cronhub/runs') {
        throw new ApiError({ status: 422, problem: { type: 'about:blank', title: 'v', status: 422, code: 'validation_failed', errors: [{ parameter: 'created_at_after', code: 'invalid_format', message: 'bad time' }] } as never });
      }
      return lists(path);
    });
    await mountAt(<ExecutionsTab />, '/cronhub/executions?after=2026-12-01T08:00');
    await settle();
    expect(document.body.querySelector('#cronhub-runs-filter-problems li')).not.toBeNull();
    const [after, before] = [...document.body.querySelectorAll<HTMLInputElement>('input[type="datetime-local"]')];
    expect(after!.getAttribute('aria-invalid')).toBe('true');
    expect(after!.getAttribute('aria-describedby')).toBe('cronhub-runs-filter-problems');
    expect(before!.getAttribute('aria-invalid')).toBeNull();
  });
});
