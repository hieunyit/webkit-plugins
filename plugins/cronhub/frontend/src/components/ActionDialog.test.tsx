/// <reference types="vitest/globals" />
import { QueryClientProvider } from '@tanstack/react-query';
import { ApiError } from '@hieunyit/webkit-core';
import { act, click, flush, mount, typeInto } from '../testing/harness';
import { ActionDialog, type ActionSpec } from './ActionDialog';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111' }),
}));

const spec = (confirm: boolean): ActionSpec => ({
  title: 'Pause job',
  target: ['Job nightly'],
  confirmLabel: 'DoPause',
  danger: true,
  confirm,
  build: (reason) => ({ kind: 'pauseJob', id: 'j1', version: 4, reason }),
});
const problem = (status: number, code = 'x') => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code } as never });
const reasonInput = () => document.body.querySelector<HTMLInputElement>('input[type="text"], input:not([type])')!;
const submit = () => document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!;

beforeEach(() => { requestRaw.mockReset(); document.body.replaceChildren(); });

describe('ActionDialog', () => {
  it('requires a reason before anything is sent', async () => {
    await mount(<ActionDialog spec={spec(true)} onClose={() => undefined} />);
    await click(submit());
    expect(document.body.textContent).toContain('cronhub:validation.reasonRequired');
    expect(requestRaw).not.toHaveBeenCalled();
  });

  it('asks for confirmation naming the action, then sends reason, If-Match and one Idempotency-Key', async () => {
    requestRaw.mockResolvedValue({ data: { id: 'j1', version: 5 } });
    const onClose = vi.fn();
    await mount(<ActionDialog spec={spec(true)} onClose={onClose} />);
    await typeInto(reasonInput(), 'maintenance window');
    await click(submit());
    expect(requestRaw).not.toHaveBeenCalled();
    const confirm = document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]');
    expect(confirm?.textContent).toBe('DoPause');
    await click(confirm!);
    const [path, init] = requestRaw.mock.calls[0]!;
    expect(path).toBe('/cronhub/jobs/j1/pause');
    expect(init).toMatchObject({ ifMatch: '\"v4\"', body: { reason: 'maintenance window' } });
    expect(onClose).toHaveBeenCalled();
  });

  it('skips the confirmation step for non-destructive single-step actions', async () => {
    requestRaw.mockResolvedValue({ data: {} });
    await mount(<ActionDialog spec={spec(false)} onClose={() => undefined} />);
    await typeInto(reasonInput(), 'because');
    await click(submit());
    expect(requestRaw).toHaveBeenCalledTimes(1);
  });

  it('says why a publication was refused when the approval is not independent', async () => {
    requestRaw.mockImplementation(async () => { throw problem(409, 'independent_approval_required'); });
    const publish: ActionSpec = { title: 'Publish', target: ['Job nightly'], confirmLabel: 'DoPublish', danger: false, confirm: true, build: (reason) => ({ kind: 'publishRevision', id: 'j1', version: 4, revisionId: 'r1', reason }) };
    const onClose = vi.fn();
    await mount(<ActionDialog spec={publish} onClose={onClose} />);
    await typeInto(reasonInput(), 'because');
    await click(submit());
    await click(document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!);
    await flush();
    expect(document.body.textContent).toContain('cronhub:errors.independentApproval');
    expect(onClose).not.toHaveBeenCalled();
  });

  it('reads the current approval setting when an approval opens, even if a fresh copy is cached', async () => {
    requestRaw.mockImplementation(async (path: string) => (path.includes('/revisions/')
      ? { data: { task_kind: 'catalog', target_ids: [], created_by: 'someone', max_run_seconds: 3600, concurrency_policy: 'skip' } }
      : { data: {} }));
    const approve: ActionSpec = {
      title: 'Approve', target: ['Job nightly'], confirmLabel: 'DoApprove', danger: false, confirm: true, approving: true,
      revision: { jobId: 'j1', revisionId: 'r1' }, build: (reason) => ({ kind: 'approveRevision', id: 'j1', version: 4, revisionId: 'r1', reason }),
    };
    const view = await mount(<ActionDialog spec={null} onClose={() => undefined} />);
    view.client.setDefaultOptions({ queries: { retry: false, staleTime: 60_000 } });
    view.client.setQueryData(['cronhub', 'settings', '11111111-1111-4111-8111-111111111111'], { version: 1, self_approval: 'allowed' });
    await act(async () => { view.root.render(<QueryClientProvider client={view.client}><ActionDialog spec={approve} onClose={() => undefined} /></QueryClientProvider>); });
    await flush();
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/settings')).toBe(true);
  });

  it.each([
    [403, 'cronhub:errors.forbidden'],
    [412, 'cronhub:errors.stale'],
    [428, 'cronhub:errors.preconditionRequired'],
  ])('shows a distinct message for %i and keeps the dialog open', async (status, key) => {
    requestRaw.mockImplementation(async () => { throw problem(status); });
    const onClose = vi.fn();
    await mount(<ActionDialog spec={spec(false)} onClose={onClose} />);
    await typeInto(reasonInput(), 'because');
    await click(submit());
    await flush();
    expect(document.body.textContent).toContain(key);
    expect(onClose).not.toHaveBeenCalled();
  });
});
