/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { act, flush, mount } from '../testing/harness';
import { useCronHubMutation } from './useCronHubMutation';
import { performAction, type CronHubAction } from './actions';

const requestRaw = vi.fn();
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111' }),
}));

const problem = (status: number) => new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code: 'x' } as never });
let current: ReturnType<typeof useCronHubMutation<CronHubAction, unknown>>;
function Probe() {
  current = useCronHubMutation<CronHubAction, unknown>({ mutationFn: (api, ctx, a) => performAction(api, ctx, a) });
  return null;
}
const pause: CronHubAction = { kind: 'pauseJob', id: 'j1', version: 3, reason: 'maintenance' };

beforeEach(() => { requestRaw.mockReset(); });

describe('useCronHubMutation', () => {
  it('sends scope, If-Match as the plain quoted version and an Idempotency-Key', async () => {
    requestRaw.mockResolvedValue({ data: { id: 'j1', version: 4 } });
    await mount(<Probe />);
    await act(async () => { await current.mutateAsync(pause); });
    const [path, init] = requestRaw.mock.calls[0]!;
    expect(path).toBe('/cronhub/jobs/j1/pause');
    expect(init).toMatchObject({ method: 'POST', ifMatch: '\"v3\"', query: { scope_id: '11111111-1111-4111-8111-111111111111' }, body: { reason: 'maintenance' } });
    expect(init.idempotencyKey).toMatch(/\S+/);
  });

  it('reuses the Idempotency-Key when the same submission is retried, then rotates it after success', async () => {
    requestRaw.mockRejectedValueOnce(problem(503)).mockResolvedValue({ data: {} });
    await mount(<Probe />);
    await act(async () => { await current.mutateAsync(pause).catch(() => undefined); });
    await act(async () => { await current.mutateAsync(pause); });
    await act(async () => { await current.mutateAsync(pause); });
    const keys = requestRaw.mock.calls.map((c) => c[1].idempotencyKey);
    expect(keys[1]).toBe(keys[0]);
    expect(keys[2]).not.toBe(keys[1]);
  });

  it('uses a fresh key when the payload changed after a failure', async () => {
    requestRaw.mockRejectedValueOnce(problem(503)).mockResolvedValue({ data: {} });
    await mount(<Probe />);
    await act(async () => { await current.mutateAsync(pause).catch(() => undefined); });
    await act(async () => { await current.mutateAsync({ ...pause, reason: 'other' }); });
    expect(requestRaw.mock.calls[1]![1].idempotencyKey).not.toBe(requestRaw.mock.calls[0]![1].idempotencyKey);
  });

  it.each([
    [403, 'cronhub:errors.forbidden'],
    [409, 'cronhub:errors.conflict'],
    [412, 'cronhub:errors.stale'],
    [415, 'cronhub:errors.unsupportedMedia'],
    [428, 'cronhub:errors.preconditionRequired'],
  ])('exposes a distinct message for %i', async (status, key) => {
    requestRaw.mockImplementation(async () => { throw problem(status); });
    await mount(<Probe />);
    await act(async () => { await current.mutateAsync(pause).catch(() => undefined); });
    await flush();
    expect(current.errorStatus).toBe(status);
    expect(current.errorMessage).toBe(key);
  });

  it('sends settings as a PATCH with If-Match', async () => {
    requestRaw.mockResolvedValue({ data: {} });
    await mount(<Probe />);
    await act(async () => {
      await current.mutateAsync({ kind: 'updateSettings', version: 7, body: { catalog_id: 'c', catalog_version: '1', policy_id: 'p', policy_version: '1', reason: 'r' } });
    });
    expect(requestRaw.mock.calls[0]![1]).toMatchObject({ method: 'PATCH', ifMatch: '\"v7\"' });
  });

  it('sends the first settings write with the initial version v0', async () => {
    requestRaw.mockResolvedValue({ data: {} });
    await mount(<Probe />);
    await act(async () => {
      await current.mutateAsync({ kind: 'updateSettings', version: 0, body: { catalog_id: 'c', catalog_version: '1', policy_id: 'p', policy_version: '1', reason: 'r' } });
    });
    expect(requestRaw.mock.calls[0]![1]).toMatchObject({ method: 'PATCH', ifMatch: '"v0"' });
  });

  it('sends no If-Match when the record has no version, so the server answers 428', async () => {
    requestRaw.mockRejectedValue(problem(428));
    await mount(<Probe />);
    await act(async () => { await current.mutateAsync({ ...pause, version: undefined }).catch(() => undefined); });
    await flush();
    expect(requestRaw.mock.calls[0]![1].ifMatch).toBeUndefined();
    expect(current.errorStatus).toBe(428);
    expect(current.errorMessage).toBe('cronhub:errors.preconditionRequired');
  });
});
