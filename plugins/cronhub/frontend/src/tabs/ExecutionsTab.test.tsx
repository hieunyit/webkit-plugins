/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click, typeInto } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import ExecutionsTab from './ExecutionsTab';

const requestRaw = vi.fn();
const state = { granted: new Set<string>() };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: false }),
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

beforeEach(() => { state.granted = new Set(); document.body.replaceChildren(); requestRaw.mockReset(); requestRaw.mockImplementation(async (path: string) => lists(path)); });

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

const run = (attempt_id: string, status: string, started_at: string | null = null) => ({
  id: `exec-${attempt_id}`, job_id: 'job-1', slug: 'nightly', revision_id: 'rev', runner_id: RUNNER, runner_name: 'run-1', attempt_id, version: 4, status,
  trigger_kind: 'manual', created_at: '2026-12-22T00:00:00Z', started_at, finished_at: null,
});
const rowButtons = (label: string) => [...document.body.querySelectorAll<HTMLButtonElement>('table button')].filter((b) => b.textContent === label);
const serveRuns = (items: unknown[]) => requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
  if (init.method === 'POST') return { data: { id: 'x', version: 5 } };
  return path === '/cronhub/runs' ? { data: { items } } : lists(path);
});

describe('ExecutionsTab row actions', () => {
  it('cancels queued, claimed and running attempts only', async () => {
    state.granted = new Set(['cronhub:cancel']);
    serveRuns(['queued', 'claimed', 'running', 'cancel_requested', 'unknown', 'failed'].map((s, i) => run(`a${i}`, s)));
    await mountAt(<ExecutionsTab />, '/cronhub/executions');
    await settle();
    expect(rowButtons('actions.cancel')).toHaveLength(3);
    expect(rowButtons('actions.reconcile')).toHaveLength(0);
  });

  it('offers reconcile on unknown attempts with cronhub:manage and sends the attempt version', async () => {
    state.granted = new Set(['cronhub:manage']);
    serveRuns([run('u1', 'unknown'), run('r1', 'running')]);
    await mountAt(<ExecutionsTab />, '/cronhub/executions');
    await settle();
    expect(rowButtons('actions.reconcile')).toHaveLength(1);
    await click(rowButtons('actions.reconcile')[0]!);
    const dialog = document.body.querySelector('[role="dialog"]')!;
    await typeInto(dialog.querySelector<HTMLInputElement>('input')!, 'no proof the process ran');
    await click(document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!);
    await click(document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!);
    const write = requestRaw.mock.calls.find((c) => c[1].method === 'POST')!;
    expect(write[0]).toBe('/cronhub/attempts/u1/reconcile');
    expect(write[1]).toMatchObject({ ifMatch: '"v4"', body: { outcome: 'cancelled' } });
  });
});
