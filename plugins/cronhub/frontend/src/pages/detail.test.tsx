/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import ExecutionDetailPage from './ExecutionDetailPage';
import JobDetailPage from './JobDetailPage';

const requestRaw = vi.fn();
const downloadBlobApi = vi.fn();
const saveFile = vi.fn();
const state = { granted: new Set<string>() };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw, downloadBlob: downloadBlobApi }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: false }),
}));
vi.mock('@hieunyit/webkit-ui', async (importOriginal) => ({ ...(await importOriginal<typeof import('@hieunyit/webkit-ui')>()), downloadBlob: (...args: unknown[]) => saveFile(...args) }));
vi.mock('../lib/nav', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/nav')>()),
  useRouteParam: (name: string) => (name === 'jobId' ? 'job-1' : 'exec-1'),
  useBackToList: () => vi.fn(),
  useCronHubNavigate: () => vi.fn(),
}));

const problem = (status: number, code = 'x') => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code } as never });
const job = {
  id: 'job-1', scope_id: 's', env: 'prod', slug: 'nightly', version: 2, active_revision_id: null, paused_at: '2026-12-22T00:00:00Z', latest_revision_id: 'r', latest_state: 'published',
  catalog_id: 'c', catalog_version: '1', policy_id: 'p', policy_version: '1', mode: 'central', target_ids: ['x'], schedule: '0 * * * *', timezone: 'UTC', offline_ttl_seconds: null, max_run_seconds: 3600, concurrency_policy: 'skip', max_parallel: 1,
  created_at: '2026-12-01T00:00:00Z', pause_reason: 'maintenance window',
};
const execution = {
  id: 'exec-1', scope_id: 's', env: 'prod', job_id: 'job-1', slug: 'nightly', revision_id: 'rev-1', revision_number: 4, trigger_kind: 'manual', scheduled_for_utc: null, parent_id: null, created_at: '2026-12-22T00:00:00Z',
  targets: [{ id: 't1', runner_id: 'r1', runner_name: 'run-1', revision_id: 'rev-1', attempts: [
    { id: 'att-1', attempt_no: 1, status: 'failed', version: 5, started_at: null, finished_at: null, reason: null },
    { id: 'att-2', attempt_no: 2, status: 'running', version: 7, started_at: null, finished_at: null, reason: null },
  ] }],
};
const withAttempts = (attempts: Array<Record<string, unknown>>) => ({ ...execution, targets: [{ ...execution.targets[0]!, attempts }] });
const attempt = (id: string, status: string, started_at: string | null = null) => ({ id, attempt_no: 1, status, version: 3, started_at, finished_at: null, reason: null });
const rowButtons = (label: string) => [...document.body.querySelectorAll<HTMLButtonElement>('table button')].filter((b) => b.textContent === label);
const retry = () => [...document.body.querySelectorAll('button')].find((b) => b.textContent === 'app.retry');

beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); downloadBlobApi.mockReset(); saveFile.mockReset(); state.granted = new Set(); });

describe('JobDetailPage', () => {
  it('reads the single job with scope_id and shows created_at and the pause reason', async () => {
    requestRaw.mockResolvedValue({ data: job });
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    const [path, init] = requestRaw.mock.calls[0]!;
    expect(path).toBe('/cronhub/jobs/job-1');
    expect(init).toMatchObject({ method: 'GET', query: { scope_id: '11111111-1111-4111-8111-111111111111' } });
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/jobs')).toBe(false);
    expect(document.body.textContent).toContain('maintenance window');
  });

  it('badges a self-approved revision in the history and not an independent one', async () => {
    const rev = (id: string, n: number, approval_kind: 'self' | 'independent') => ({ id, job_id: 'job-1', revision_number: n, state: 'approved', active: false, approval_kind, created_at: '2026-12-01T00:00:00Z' });
    requestRaw.mockImplementation(async (path: string) => (path.endsWith('/revisions') ? { data: { items: [rev('r2', 2, 'self'), rev('r1', 1, 'independent')], total_size: 2 } } : { data: job }));
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    const rows = [...document.body.querySelectorAll('table tbody tr')];
    expect(rows).toHaveLength(2);
    expect(rows[0]!.textContent).toContain('job.selfApproved');
    expect(rows[1]!.textContent).not.toContain('job.selfApproved');
  });

  it('reads the runner names before a rollback dialog lists a target change', async () => {
    state.granted = new Set(['cronhub:publish']);
    const rev = (id: string, n: number, active: boolean, target_ids: string[]) => ({ id, job_id: 'job-1', revision_number: n, state: 'published', active, task_kind: 'catalog', target_ids, created_at: '2026-12-01T00:00:00Z' });
    requestRaw.mockImplementation(async (path: string) => {
      if (path === '/cronhub/jobs/job-1/revisions/ra') return { data: rev('ra', 2, true, ['x']) };
      if (path === '/cronhub/runners') return { data: { items: [{ id: 'x', name: 'db-1' }, { id: 'y', name: 'db-2' }] } };
      if (path.endsWith('/revisions')) return { data: { items: [rev('ra', 2, true, ['x']), rev('rb', 1, false, ['x', 'y'])], total_size: 2 } };
      return { data: { ...job, active_revision_id: 'ra' } };
    });
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/runners')).toBe(false); // nothing is read until a rollback needs names
    await click([...document.body.querySelectorAll('table button')].find((b) => b.textContent === 'actions.rollback')!);
    await settle();
    expect(requestRaw.mock.calls.filter((c) => c[0] === '/cronhub/runners')).toHaveLength(1);
    expect(document.body.querySelector('[role="dialog"]')?.textContent).toContain('job.diffChange');
  });

  it('disables Rollback while the runner names load, so a second click opens no second dialog', async () => {
    state.granted = new Set(['cronhub:publish']);
    const rev = (id: string, n: number, active: boolean, target_ids: string[]) => ({ id, job_id: 'job-1', revision_number: n, state: 'published', active, task_kind: 'catalog', target_ids, created_at: '2026-12-01T00:00:00Z' });
    let release: (v: unknown) => void = () => {};
    const runnersReply = new Promise((r) => { release = r; });
    requestRaw.mockImplementation(async (path: string) => {
      if (path === '/cronhub/jobs/job-1/revisions/ra') return { data: rev('ra', 2, true, ['x']) };
      if (path === '/cronhub/runners') return runnersReply;
      if (path.endsWith('/revisions')) return { data: { items: [rev('ra', 2, true, ['x']), rev('rb', 1, false, ['x', 'y'])], total_size: 2 } };
      return { data: { ...job, active_revision_id: 'ra' } };
    });
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    const button = () => [...document.body.querySelectorAll<HTMLButtonElement>('table button')].find((b) => b.textContent === 'actions.rollback')!;
    await click(button());
    expect(button().disabled).toBe(true);
    await click(button());
    expect(requestRaw.mock.calls.filter((c) => c[0] === '/cronhub/runners')).toHaveLength(1);
    release({ data: { items: [{ id: 'x', name: 'db-1' }, { id: 'y', name: 'db-2' }] } });
    await settle();
    expect(document.body.querySelectorAll('[role="dialog"]')).toHaveLength(1);
    expect(button().disabled).toBe(false);
  });

  it('badges a revision that introduced a script version its approver wrote', async () => {
    const rev = (id: string, n: number, script_author_approved: boolean) => ({ id, job_id: 'job-1', revision_number: n, state: 'approved', active: false, approval_kind: 'self', script_author_approved, created_at: '2026-12-01T00:00:00Z' });
    requestRaw.mockImplementation(async (path: string) => (path.endsWith('/revisions') ? { data: { items: [rev('r2', 2, true), rev('r1', 1, false)], total_size: 2 } } : { data: job }));
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    const rows = [...document.body.querySelectorAll('table tbody tr')];
    expect(rows[0]!.textContent).toContain('job.scriptAuthorApproved');
    expect(rows[1]!.textContent).not.toContain('job.scriptAuthorApproved');
  });

  it('shows which targets run the latest catalog revision as root, with their binding state (ADR 4.3)', async () => {
    requestRaw.mockImplementation(async (path: string) => {
      if (path === '/cronhub/jobs/job-1/revisions/r') return { data: { id: 'r', root_target_ids: ['x', 'z'] } };
      if (path === '/cronhub/runners') return { data: { items: [{ id: 'x', name: 'db-1', revoked_at: null, disabled_at: null }, { id: 'z', name: 'db-2', revoked_at: null, disabled_at: '2026-12-20T00:00:00Z' }] } };
      if (path.endsWith('/revisions')) return { data: { items: [], total_size: 0 } };
      return { data: job };
    });
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    const notice = document.body.querySelector('[data-testid="catalog-root-targets"]');
    expect(notice?.querySelector('[data-testid="root-badge"]')).not.toBeNull();
    expect(notice?.textContent).toContain('job.catalogRoot.targets');
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/runners')).toBe(true);
  });

  it('shows no root notice for a catalog revision without root targets, nor for a script job', async () => {
    requestRaw.mockImplementation(async (path: string) => {
      if (path === '/cronhub/jobs/job-1/revisions/r') return { data: { id: 'r', root_target_ids: [] } };
      if (path.endsWith('/revisions')) return { data: { items: [], total_size: 0 } };
      return { data: job };
    });
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    expect(document.body.querySelector('[data-testid="catalog-root-targets"]')).toBeNull();
    requestRaw.mockReset();
    document.body.replaceChildren();
    requestRaw.mockImplementation(async (path: string) => (path.endsWith('/revisions') ? { data: { items: [], total_size: 0 } } : { data: { ...job, task_kind: 'script', run_as: 'backup' } }));
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/jobs/job-1/revisions/r')).toBe(false);
  });

  it('badges a revision in the history that has root targets and not one without', async () => {
    const rev = (id: string, n: number, root_target_ids: string[]) => ({ id, job_id: 'job-1', revision_number: n, state: 'approved', active: false, task_kind: 'catalog', root_target_ids, created_at: '2026-12-01T00:00:00Z' });
    requestRaw.mockImplementation(async (path: string) => (path.endsWith('/revisions') ? { data: { items: [rev('r2', 2, ['x']), rev('r1', 1, [])], total_size: 2 } } : { data: job }));
    await mountAt(<JobDetailPage />, '/cronhub/jobs/job-1');
    await settle();
    const rows = [...document.body.querySelectorAll('table tbody tr')];
    expect(rows[0]!.querySelector('[data-testid="root-badge"]')).not.toBeNull();
    expect(rows[1]!.querySelector('[data-testid="root-badge"]')).toBeNull();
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
  it('names the revision by its number and keeps the ids behind Copy ID buttons', async () => {
    requestRaw.mockResolvedValue({ data: execution });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    // The number comes from the execution itself: one GET, no revision read.
    expect(requestRaw.mock.calls.map((c) => c[0])).not.toContain('/cronhub/jobs/job-1/revisions/rev-1');
    expect(document.body.textContent).toContain('run.revisionNumber');
    expect(document.body.textContent).not.toContain('rev-1');
    expect(document.body.textContent).not.toContain('exec-1');
    const labels = [...document.body.querySelectorAll('button')].map((b) => b.getAttribute('aria-label'));
    expect(labels).toContain('common.copyId rev-1');
    expect(labels).toContain('app.copyId exec-1'); // the page's own Copy ID (DetailPage copyableId)
  });

  it('reads the single execution and lists every attempt', async () => {
    requestRaw.mockResolvedValue({ data: execution });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(requestRaw.mock.calls[0]![0]).toBe('/cronhub/executions/exec-1');
    expect(requestRaw.mock.calls[0]![1]).toMatchObject({ query: { scope_id: '11111111-1111-4111-8111-111111111111' } });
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

  it('offers cancel for queued, claimed and running attempts and not for the others', async () => {
    state.granted = new Set(['cronhub:cancel']);
    requestRaw.mockResolvedValue({ data: withAttempts(['queued', 'claimed', 'running', 'cancel_requested', 'unknown', 'succeeded'].map((s, i) => attempt(`a${i}`, s))) });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(rowButtons('actions.cancel')).toHaveLength(3);
  });

  it('explains an unknown attempt and offers reconcile only with cronhub:manage', async () => {
    requestRaw.mockResolvedValue({ data: withAttempts([attempt('u1', 'unknown', '2026-12-22T00:00:00Z'), attempt('r1', 'running')]) });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(document.body.textContent).toContain('run.unknownBanner');
    expect(document.body.textContent).toContain('run.unknownBannerNoAccess');
    expect(rowButtons('actions.reconcile')).toHaveLength(0);
  });

  it('does not show the banner when no attempt is unknown', async () => {
    requestRaw.mockResolvedValue({ data: execution });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(document.body.textContent).not.toContain('run.unknownBanner');
  });

  it('reconciles an unknown attempt that never started: only cancelled, with the attempt version', async () => {
    state.granted = new Set(['cronhub:manage']);
    requestRaw.mockImplementation(async (_p: string, init: { method: string }) => (init.method === 'GET' ? { data: withAttempts([attempt('u1', 'unknown')]) } : { data: { id: 'u1', version: 4, outcome: 'cancelled' } }));
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(document.body.textContent).not.toContain('run.unknownBannerNoAccess');
    await click(rowButtons('actions.reconcile')[0]!);
    const { typeInto } = await import('../testing/harness');
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect([...dialog.querySelectorAll('select option')].map((o) => (o as HTMLOptionElement).value)).toEqual(['cancelled']);
    await typeInto(dialog.querySelector<HTMLInputElement>('input')!, 'host never confirmed the claim');
    await click(document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!);
    await click(document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!);
    const write = requestRaw.mock.calls.find((c) => c[1].method === 'POST')!;
    expect(write[0]).toBe('/cronhub/attempts/u1/reconcile');
    expect(write[1]).toMatchObject({ ifMatch: '"v3"', body: { outcome: 'cancelled', reason: 'host never confirmed the claim' } });
  });
});

describe('ExecutionDetailPage log download', () => {
  const logPayload = { attempt_id: 'att-2', output: 'hello\n', truncated: false, exit_code: 0, chunks: [] };
  const serve = (log: unknown) => requestRaw.mockImplementation(async (path: string) => ({ data: path.endsWith('/logs') ? log : execution }));
  const downloadButton = () => [...document.body.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === 'run.download');

  it('is hidden without cronhub:download, even when the log can be read', async () => {
    state.granted = new Set(['cronhub:logs']);
    serve(logPayload);
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(document.body.textContent).toContain('hello');
    expect(downloadButton()).toBeUndefined();
  });

  it('is hidden without cronhub:logs: download alone shows no log section', async () => {
    state.granted = new Set(['cronhub:download']);
    serve(logPayload);
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(downloadButton()).toBeUndefined();
  });

  it('is disabled with a reason while there is no output to download', async () => {
    state.granted = new Set(['cronhub:logs', 'cronhub:download']);
    serve({ ...logPayload, output: '' });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(downloadButton()?.disabled).toBe(true);
    expect(downloadButton()?.title).toBe('run.downloadUnavailable');
  });

  it('fetches the selected attempt as a blob with the workspace id and saves it under the server file name', async () => {
    state.granted = new Set(['cronhub:logs', 'cronhub:download']);
    serve(logPayload);
    const blob = new Blob(['hello\n'], { type: 'text/plain' });
    downloadBlobApi.mockResolvedValue({ blob, filename: 'attempt-att-2.log' });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    await click(downloadButton()!);
    expect(downloadBlobApi).toHaveBeenCalledWith('/cronhub/attempts/att-2/logs/download?scope_id=11111111-1111-4111-8111-111111111111', 'text/plain');
    expect(saveFile).toHaveBeenCalledWith(blob, 'attempt-att-2.log');
  });

  it('reports a refused download (403) instead of saving a file', async () => {
    state.granted = new Set(['cronhub:logs', 'cronhub:download']);
    serve(logPayload);
    downloadBlobApi.mockRejectedValue(problem(403, 'permission_denied'));
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    await click(downloadButton()!);
    expect(saveFile).not.toHaveBeenCalled();
    expect(downloadButton()?.disabled).toBe(false);
  });
});

describe('ExecutionDetailPage timeline', () => {
  it('lists the planned instant, creation and the attempt start and finish in order', async () => {
    requestRaw.mockResolvedValue({ data: {
      ...execution, scheduled_for_utc: '2026-12-22T00:00:00Z', created_at: '2026-12-22T00:00:05Z',
      targets: [{ ...execution.targets[0]!, attempts: [{ id: 'att-1', attempt_no: 1, status: 'failed', version: 5, started_at: '2026-12-22T00:00:10Z', finished_at: '2026-12-22T00:01:00Z', reason: null }] }],
    } });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    const section = document.body.querySelector('section[aria-labelledby="cronhub-run-timeline"]')!;
    expect(section.querySelector('ol')).not.toBeNull();
    const entries = [...section.querySelectorAll('ol > li')].map((li) => li.textContent ?? '');
    expect(entries).toHaveLength(4);
    expect(entries[0]).toContain('run.timelineKind.scheduled');
    expect(entries[1]).toContain('run.timelineKind.created');
    expect(entries[2]).toContain('run.timelineKind.attempt_started');
    expect(entries[3]).toContain('run.timelineKind.attempt_finished');
    expect([...section.querySelectorAll('time')].map((t) => t.getAttribute('dateTime'))).toEqual([
      '2026-12-22T00:00:00Z', '2026-12-22T00:00:05Z', '2026-12-22T00:00:10Z', '2026-12-22T00:01:00Z',
    ]);
  });
});

describe('ExecutionDetailPage attempt reason', () => {
  const reasonCells = () => [...document.body.querySelectorAll('table tbody tr')].map((tr) => tr.querySelector('td:nth-child(4)')?.textContent ?? '');
  it('shows why each attempt ended as it did, config_refused included, and nothing when the runner gave none', async () => {
    requestRaw.mockResolvedValue({ data: withAttempts([
      { ...attempt('att-1', 'policy_denied'), reason: 'config_refused' },
      { ...attempt('att-2', 'policy_denied'), attempt_no: 2, reason: 'launcher_unavailable' },
      { ...attempt('att-3', 'failed'), attempt_no: 3 },
    ]) });
    await mountAt(<ExecutionDetailPage />, '/cronhub/executions/exec-1');
    await settle();
    expect(document.body.textContent).toContain('columns.reason');
    expect(reasonCells()).toEqual(['reason.config_refused', 'reason.launcher_unavailable', '']);
  });
});

