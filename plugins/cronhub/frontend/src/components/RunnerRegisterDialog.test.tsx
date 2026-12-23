/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click, flush, mount, typeInto } from '../testing/harness';
import { RunnerRegisterDialog } from './RunnerRegisterDialog';

const requestRaw = vi.fn();
// The shell client also exposes GET for core endpoints; the fake routes it through the same recorder.
const api = { requestRaw, GET: async (path: string, init: object) => (await requestRaw(path, { method: 'GET', ...init })).data };
const me = { id: 'me' };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: me }),
}));

const accounts = [
  { id: 'sa-mine', name: 'mine', owner_user_id: 'me', status: 'active' },
  { id: 'sa-other', name: 'theirs', owner_user_id: 'other', status: 'active' },
  { id: 'sa-off', name: 'disabled', owner_user_id: 'me', status: 'disabled' },
];
let list: unknown[];
let register: () => unknown;
beforeEach(() => {
  document.body.replaceChildren();
  list = accounts;
  register = () => ({ data: { id: 'r1', version: 1, enrollment_token: 'tok' } });
  requestRaw.mockReset();
  requestRaw.mockImplementation(async (path: string, init: { method: string; query?: Record<string, unknown> }) => {
    if (path === '/service-accounts') return { data: { items: list } };
    return register();
  });
});
const options = () => [...document.body.querySelectorAll('select[name="service_account_id"] option')].map((o) => o.textContent).filter(Boolean);
const submit = () => document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!;

describe('RunnerRegisterDialog service account picker', () => {
  it('asks the server for own active accounts and lists only those', async () => {
    await mount(<RunnerRegisterDialog open onClose={() => undefined} onRegistered={() => undefined} />);
    await flush();
    await flush();
    const call = requestRaw.mock.calls.find((c) => c[0] === '/service-accounts')!;
    expect(call[1].query).toMatchObject({ owner_user_id: 'me', status: 'active' });
    expect(options()).toContain('mine');
    expect(options()).not.toContain('theirs');
    expect(options()).not.toContain('disabled');
  });

  it('explains what is needed when the user owns no service account', async () => {
    list = [accounts[1]];
    await mount(<RunnerRegisterDialog open onClose={() => undefined} onRegistered={() => undefined} />);
    await flush();
    await flush();
    expect(document.body.textContent).toContain('runner.noOwnServiceAccount');
    expect(submit().disabled).toBe(true);
  });

  it('explains a 403 from registration', async () => {
    register = () => { throw new ApiError({ status: 403, problem: { type: 'about:blank', title: 't', status: 403, code: 'permission_denied' } as never }); };
    await mount(<RunnerRegisterDialog open onClose={() => undefined} onRegistered={() => undefined} />);
    await flush();
    await flush();
    await typeInto(document.body.querySelector('[name="name"]')!, 'runner-1');
    await typeInto(document.body.querySelector('[name="service_account_id"]')!, 'sa-mine');
    await typeInto(document.body.querySelector('[name="reason"]')!, 'new runner');
    await click(submit());
    await flush();
    expect(document.body.textContent).toContain('runner.registerForbidden');
  });
});
