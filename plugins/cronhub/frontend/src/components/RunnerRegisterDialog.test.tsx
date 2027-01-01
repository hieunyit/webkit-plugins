/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click, flush, mount, typeInto } from '../testing/harness';
import { RunnerRegisterDialog } from './RunnerRegisterDialog';

const requestRaw = vi.fn();
const api = { requestRaw, GET: async (path: string, init: object) => (await requestRaw(path, { method: 'GET', ...init })).data };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
}));

let register: () => unknown;
beforeEach(() => {
  document.body.replaceChildren();
  register = () => ({ data: { id: 'r1', version: 1, enrollment_token: 'tok' } });
  requestRaw.mockReset();
  requestRaw.mockImplementation(async () => register());
});
const submit = () => document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!;
const fill = async () => {
  await typeInto(document.body.querySelector('[name="name"]')!, 'runner-1');
  await typeInto(document.body.querySelector('[name="reason"]')!, 'new runner');
};

describe('RunnerRegisterDialog', () => {
  it('asks for a name and an environment only: no service account picker and no core service-accounts query', async () => {
    await mount(<RunnerRegisterDialog open onClose={() => undefined} onRegistered={() => undefined} />);
    await flush();
    await flush();
    expect(document.body.querySelector('[name="service_account_id"]')).toBeNull();
    expect(document.body.textContent).not.toContain('serviceAccount');
    expect(requestRaw.mock.calls.some((c) => c[0] === '/service-accounts')).toBe(false);
    expect(submit().disabled).toBe(false);
  });

  it('registers with name, env and reason and hands over the one-time token', async () => {
    const onRegistered = vi.fn();
    await mount(<RunnerRegisterDialog open onClose={() => undefined} onRegistered={onRegistered} />);
    await flush();
    await fill();
    await click(submit());
    await flush();
    const post = requestRaw.mock.calls.find((c) => c[1]?.method === 'POST')!;
    expect(JSON.stringify(post[1].body)).not.toContain('service_account_id');
    expect(post[1].body).toMatchObject({ name: 'runner-1', env: 'dev', reason: 'new runner' });
    expect(onRegistered).toHaveBeenCalledWith('tok', { runnerId: 'r1', env: 'dev', expiresAt: undefined, reenroll: false });
  });

  it('explains a 403 from registration', async () => {
    register = () => { throw new ApiError({ status: 403, problem: { type: 'about:blank', title: 't', status: 403, code: 'permission_denied' } as never }); };
    await mount(<RunnerRegisterDialog open onClose={() => undefined} onRegistered={() => undefined} />);
    await flush();
    await fill();
    await click(submit());
    await flush();
    expect(document.body.textContent).toContain('runner.registerForbidden');
  });
});
