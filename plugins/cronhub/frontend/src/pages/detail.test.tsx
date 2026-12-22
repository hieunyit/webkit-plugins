/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import ExecutionDetailPage from './ExecutionDetailPage';
import JobDetailPage from './JobDetailPage';

const requestRaw = vi.fn();
const state = { granted: new Set<string>() };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'scope-1', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: false }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/nav')>()),
  useRouteParam: (name: string) => (name === 'jobId' ? 'job-1' : 'exec-1'),
  useBackToList: () => vi.fn(),
  useCronHubNavigate: () => vi.fn(),
}));

const problem = (status: number, code = 'x') => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code } as never });
const job = {
  id: 'job-1', scope_id: 's', env: 'prod', slug: 'nightly', version: 2, active_revision_id: null, paused_at: '2026-12-22T00:00:00Z', latest_revision_id: 'r', latest_state: 'published',
  catalog_id: 'c', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'central', target_ids: ['x'], schedule: '0 * * * *', timezone: 'UTC',
  created_at: '2026-12-01T00:00:00Z', pause_reason: 'maintenance window',
};
const execution = {
  id: 'exec-1', scope_id: 's', env: 'prod', job_id: 'job-1', slug: 'nightly', revision_id: 'rev-1', trigger_kind: 'manual', scheduled_for_utc: null, parent_id: null, created_at: '2026-12-22T00:00:00Z',
  targets: [{ id: 't1', runner_id: 'r1', runner_name: 'run-1', revision_id: 'rev-1', attempts: [
    { id: 'att-1', attempt_no: 1, status: 'failed', version: 5, started_at: null, finished_at: null },
    { id: 'att-2', attempt_no: 2, status: 'running', version: 7, started_at: null, finished_at: null },
  ] }],
};
const retry = () => [...document.body.querySelectorAll('button')].find((b) => b.textContent === 'app.retry');

beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); state.granted = new Set(); });

describe('JobDetailPage', () => {
  it('reads the single job with scope_id and shows created_at and the pause reason', async () => {
    requestRaw.mockResolvedValue({ data: job });
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    const [path, init] = requestRaw.mock.calls[0]!;
    expect(path).toBe('/cronhub/jobs/job-1');
    expect(init).toMatchObject({ method: 'GET', query: { scope_id: 'scope-1' } });
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/jobs')).toBe(false);
    expect(document.body.textContent).toContain('maintenance window');
  });

  it('shows not-found without a retry on 404', async () => {
    requestRaw.mockRejectedValue(problem(404, 'not_found'));
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    expect(document.body.querySelector('[data-testid="wk-error-state"]')).not.toBeNull();
    expect(retry()).toBeUndefined();
  });

  it('offers a retry for a failure that can be retried', async () => {
    requestRaw.mockRejectedValue(problem(503, 'unavailable'));
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    expect(retry()).toBeDefined();
  });
});

describe('ExecutionDetailPage', () => {
  it('reads the single execution and lists every attempt', async () => {
    requestRaw.mockResolvedValue({ data: execution });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(requestRaw.mock.calls[0]![0]).toBe('/cronhub/executions/exec-1');
    expect(requestRaw.mock.calls[0]![1]).toMatchObject({ query: { scope_id: 'scope-1' } });
    expect(document.body.querySelectorAll('table tbody tr')).toHaveLength(2);
  });

  it('shows not-found without a retry on 404', async () => {
    requestRaw.mockRejectedValue(problem(404, 'not_found'));
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(document.body.querySelector('[data-testid="wk-error-state"]')).not.toBeNull();
    expect(retry()).toBeUndefined();
  });

  it('cancels an attempt with that attempt\'s own version as If-Match', async () => {
    state.granted = new Set(['cronhub:cancel']);
    requestRaw.mockImplementation(async (path: string, init: { method: string }) => (init.method === 'GET' ? { data: execution } : { data: { id: 'att-2', version: 8 } }));
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    // only the running attempt (att-2) can be cancelled
    const cancel = [...document.body.querySelectorAll<HTMLButtonElement>('table button')].filter((b) => b.textContent === 'actions.cancel');
    expect(cancel).toHaveLength(1);
    await click(cancel[0]!);
    const reason = document.body.querySelector<HTMLInputElement>('[role="dialog"] input')!;
    const { typeInto } = await import('../testing/harness');
    await typeInto(reason, 'stuck');
    await click(document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!);
    await click(document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!);
    const write = requestRaw.mock.calls.find((c) => c[1].method === 'POST')!;
    expect(write[0]).toBe('/cronhub/attempts/att-2/cancel');
    expect(write[1]).toMatchObject({ ifMatch: '"v7"', body: { reason: 'stuck' } });
  });
});
