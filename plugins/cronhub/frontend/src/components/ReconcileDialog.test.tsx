/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click, flush, mount, typeInto } from '../testing/harness';
import { ReconcileDialog, type ReconcileTarget } from './ReconcileDialog';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111' }),
}));

const started: ReconcileTarget = { executionId: 'exec-1', attemptId: 'att-1', version: 7, slug: 'nightly', runnerName: 'run-1', attemptNo: 2, status: 'unknown', startedAt: '2026-12-22T00:00:00Z' };
const neverStarted: ReconcileTarget = { ...started, startedAt: null };
const problem = (status: number, code: string, errors?: unknown[]) => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code, errors } as never });
const select = () => document.body.querySelector<HTMLSelectElement>('select')!;
const reason = () => document.body.querySelector<HTMLInputElement>('input:not([type="hidden"])')!;
const submit = () => document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!;
const confirm = () => document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!;
const posts = () => requestRaw.mock.calls.filter((c) => c[1]?.method === 'POST');
const optionValues = () => [...select().options].map((o) => o.value);

async function fill(outcome: string, why = 'host log shows the process stopped') {
  if (select().value !== outcome) await typeInto(select(), outcome);
  await typeInto(reason(), why);
  await click(submit());
}

beforeEach(() => { requestRaw.mockReset(); document.body.replaceChildren(); });

describe('ReconcileDialog outcomes', () => {
  it('offers only cancelled (preselected) when the attempt never started', async () => {
    await mount(<ReconcileDialog target={neverStarted} onClose={() => undefined} />);
    expect(optionValues()).toEqual(['cancelled']);
    expect(select().value).toBe('cancelled');
    expect(document.body.textContent).toContain('run.reconcile.neverStarted');
  });

  it('offers every outcome, with no default, when the attempt started', async () => {
    await mount(<ReconcileDialog target={started} onClose={() => undefined} />);
    expect(optionValues()).toEqual(['', 'succeeded', 'failed', 'timed_out', 'cancelled']);
    expect(select().value).toBe('');
    await typeInto(reason(), 'checked the host');
    await click(submit());
    expect(document.body.textContent).toContain('cronhub:validation.outcomeRequired');
    expect(requestRaw).not.toHaveBeenCalled();
  });

  it('requires a reason', async () => {
    await mount(<ReconcileDialog target={neverStarted} onClose={() => undefined} />);
    await click(submit());
    expect(document.body.textContent).toContain('cronhub:validation.reasonRequired');
    expect(requestRaw).not.toHaveBeenCalled();
  });
});

describe('ReconcileDialog write', () => {
  it('confirms the decision, then sends the attempt version as If-Match with outcome and reason', async () => {
    requestRaw.mockResolvedValue({ data: { id: 'att-1', version: 8, outcome: 'failed' } });
    const onClose = vi.fn();
    await mount(<ReconcileDialog target={started} onClose={onClose} />);
    await fill('failed');
    expect(posts()).toHaveLength(0);
    expect(document.body.textContent).toContain('run.reconcile.confirmWarning');
    await click(confirm());
    const [path, init] = posts()[0]!;
    expect(path).toBe('/cronhub/attempts/att-1/reconcile');
    expect(init).toMatchObject({ query: { scope_id: '11111111-1111-4111-8111-111111111111' }, ifMatch: '"v7"', body: { outcome: 'failed', reason: 'host log shows the process stopped' } });
    expect(init.idempotencyKey).toBeTruthy();
    expect(onClose).toHaveBeenCalled();
  });

  it('maps a 422 pointer to its field and returns to the form', async () => {
    requestRaw.mockImplementation(async () => { throw problem(422, 'validation_failed', [{ pointer: '/reason', code: 'required', message: 'x' }]); });
    const onClose = vi.fn();
    await mount(<ReconcileDialog target={neverStarted} onClose={onClose} />);
    await fill('cancelled');
    await click(confirm());
    expect(document.body.querySelector('[data-testid="wk-confirm-submit"]')).toBeNull();
    expect(document.body.querySelector('[aria-invalid="true"]')).not.toBeNull();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('answers 409 invalid_state_transition with its own message and keeps the dialog open', async () => {
    requestRaw.mockImplementation(async () => { throw problem(409, 'invalid_state_transition'); });
    const onClose = vi.fn();
    await mount(<ReconcileDialog target={neverStarted} onClose={onClose} />);
    await fill('cancelled');
    await click(confirm());
    await flush();
    expect(document.body.textContent).toContain('cronhub:errors.invalidTransition');
    expect(onClose).not.toHaveBeenCalled();
  });

  it('on 412 reloads the attempt and opens the comparison; the retry uses the latest version', async () => {
    let first = true;
    requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
      if (init.method === 'GET') {
        return { data: { id: 'exec-1', targets: [{ attempts: [{ id: 'att-1', status: 'unknown', version: 9 }] }] } };
      }
      if (first) { first = false; throw problem(412, 'precondition_failed'); }
      return { data: { id: 'att-1', version: 10 } };
    });
    await mount(<ReconcileDialog target={started} onClose={() => undefined} />);
    await fill('succeeded');
    await click(confirm());
    await flush();
    expect(document.body.textContent).not.toContain('cronhub:errors.stale');
    expect(requestRaw.mock.calls.some((c) => c[0] === '/cronhub/executions/exec-1')).toBe(true);
    const reload = [...document.body.querySelectorAll('button')].find((b) => /reload|latest/i.test(b.textContent ?? ''));
    expect(reload).toBeDefined();
    await click(reload!);
    await click(submit());
    await click(confirm());
    expect(posts()[1]![1]).toMatchObject({ ifMatch: '"v9"' });
  });

  it('on 412 with an attempt that is no longer unknown shows the stale message', async () => {
    requestRaw.mockImplementation(async (_p: string, init: { method: string }) => {
      if (init.method === 'GET') return { data: { id: 'exec-1', targets: [{ attempts: [{ id: 'att-1', status: 'failed', version: 9 }] }] } };
      throw problem(412, 'precondition_failed');
    });
    await mount(<ReconcileDialog target={neverStarted} onClose={() => undefined} />);
    await fill('cancelled');
    await click(confirm());
    await flush();
    expect(document.body.textContent).toContain('cronhub:errors.stale');
  });

  it('asks to re-authenticate when the session is not elevated', async () => {
    requestRaw.mockImplementation(async () => { throw problem(403, 'reauthentication_required'); });
    await mount(<ReconcileDialog target={neverStarted} onClose={() => undefined} />);
    await fill('cancelled');
    await click(confirm());
    await flush();
    expect(document.body.textContent).toContain('cronhub:errors.reauthRequired');
  });
});
