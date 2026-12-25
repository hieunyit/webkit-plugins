/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import type { Runner } from '../api/client';
import { noScriptRunner } from '../testing/fixtures';
import { click, typeInto } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import RunnersTab from './RunnersTab';

const requestRaw = vi.fn();
const state = { granted: new Set<string>() };
const api = { requestRaw, GET: async (path: string, init: object) => (await requestRaw(path, { method: 'GET', ...init })).data };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: false }),
}));

const lastQuery = () => requestRaw.mock.calls.at(-1)![1].query as Record<string, unknown>;
beforeEach(() => { document.body.replaceChildren(); requestRaw.mockReset(); requestRaw.mockResolvedValue({ data: { items: [] } }); state.granted = new Set(); });

describe('RunnersTab filters', () => {
  it('sends enabled/revoked as booleans together with env, q and the page token', async () => {
    await mountAt(<RunnersTab />, '/cronhub/runners?enabled=true&revoked=false&env=staging&q=run&page_token=tok');
    await settle();
    expect(lastQuery()).toMatchObject({ enabled: true, revoked: false, env: 'staging', q: 'run', page_token: 'tok' });
  });

  it('sends nothing for an unset boolean filter', async () => {
    await mountAt(<RunnersTab />, '/cronhub/runners');
    await settle();
    expect(lastQuery().enabled).toBeUndefined();
    expect(lastQuery().revoked).toBeUndefined();
  });
});

const runner = (name: string, extra: Partial<Runner> = {}): Runner => ({
  id: `id-${name}`, scope_id: 's', env: 'dev', name, last_seen_at: null, version: 3, revoked_at: null, disabled_at: null, enabled: true, ...noScriptRunner, ...extra,
});
const RUNNERS = [
  runner('healthy'),
  runner('disabled', { disabled_at: '2026-12-22T00:00:00Z', enabled: false }),
  runner('revoked', { revoked_at: '2026-12-22T00:00:00Z', enabled: false }),
];
const actionsOf = (name: string) => [...[...document.body.querySelectorAll('table tbody tr')].find((r) => r.textContent?.includes(name))!.querySelectorAll('button')].map((b) => b.textContent);
const rowButton = (name: string, label: string) => [...[...document.body.querySelectorAll('table tbody tr')].find((r) => r.textContent?.includes(name))!.querySelectorAll('button')].find((b) => b.textContent === label)!;
const submit = () => document.body.querySelector<HTMLButtonElement>('button[type="submit"]')!;
const confirmBtn = () => document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!;
const tokenInput = () => document.body.querySelector<HTMLInputElement>('input[readonly]');

function serve(write: () => unknown) {
  requestRaw.mockImplementation(async (path: string, init: { method: string }) => {
    if (init.method === 'POST') return write();
    if (path === '/cronhub/runners') return { data: { items: RUNNERS } };
    if (path === '/service-accounts') return { data: { items: [{ id: 'sa-mine', name: 'mine', owner_user_id: 'me', status: 'active' }] } };
    return { data: { items: [] } };
  });
}
async function reenroll(name: string) {
  state.granted = new Set(['cronhub:manage']);
  await mountAt(<RunnersTab />, '/cronhub/runners');
  await settle();
  await click(rowButton(name, 'actions.reenroll'));
  await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input')!, 'lost the token');
  await click(submit());
  await click(confirmBtn());
}

describe('RunnersTab actions per runner state', () => {
  it('offers only the actions the runner state allows', async () => {
    state.granted = new Set(['cronhub:manage']);
    serve(() => ({ data: {} }));
    await mountAt(<RunnersTab />, '/cronhub/runners');
    await settle();
    expect(actionsOf('healthy')).toEqual(['actions.disable', 'actions.revoke']);
    expect(actionsOf('disabled')).toEqual(['actions.revoke', 'actions.reenroll']);
    expect(actionsOf('revoked')).toEqual(['actions.reenroll']);
  });

  it('shows no runner action without cronhub:manage', async () => {
    serve(() => ({ data: {} }));
    await mountAt(<RunnersTab />, '/cronhub/runners');
    await settle();
    expect(actionsOf('revoked')).toEqual([]);
  });

  it('explains a 403 on re-enroll as a service account owned by someone else', async () => {
    serve(() => { throw new ApiError({ status: 403, problem: { type: 'about:blank', title: 't', status: 403, code: 'permission_denied' } as never }); });
    await reenroll('revoked');
    expect(document.body.textContent).toContain('runner.reenrollForbidden');
    expect(document.body.textContent).not.toContain('cronhub:errors.forbidden');
  });

  it('keeps the re-authentication message for a 403 without step-up', async () => {
    serve(() => { throw new ApiError({ status: 403, problem: { type: 'about:blank', title: 't', status: 403, code: 'reauthentication_required' } as never }); });
    await reenroll('revoked');
    expect(document.body.textContent).toContain('cronhub:errors.reauthRequired');
  });

  it('shows the new token once after a re-enroll', async () => {
    serve(() => ({ data: { id: 'id-revoked', version: 4, enrollment_token: 'tok-new-1' } }));
    await reenroll('revoked');
    expect(tokenInput()?.value).toBe('tok-new-1');
  });

  it('does not open an empty token dialog when the server replays without a token', async () => {
    serve(() => ({ data: { id: 'id-revoked', version: 4 } }));
    await reenroll('revoked');
    expect(tokenInput()).toBeNull();
    expect(document.body.textContent).toContain('runner.tokenReplayed');
  });

  it('shows no token dialog after a disable or revoke', async () => {
    state.granted = new Set(['cronhub:manage']);
    serve(() => ({ data: { id: 'id-healthy', version: 4 } }));
    await mountAt(<RunnersTab />, '/cronhub/runners');
    await settle();
    await click(rowButton('healthy', 'actions.disable'));
    await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input')!, 'maintenance');
    await click(submit());
    await click(confirmBtn());
    expect(document.body.textContent).not.toContain('runner.tokenReplayed');
    expect(tokenInput()).toBeNull();
  });

  it('registering a runner replayed without a token explains it instead of opening an empty dialog', async () => {
    state.granted = new Set(['cronhub:manage']);
    serve(() => ({ data: { id: 'id-new', version: 1 } }));
    await mountAt(<RunnersTab />, '/cronhub/runners');
    await settle();
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent === 'runner.register')!);
    await settle();
    await typeInto(document.body.querySelector('[name="name"]')!, 'runner-9');
    await typeInto(document.body.querySelector('[name="service_account_id"]')!, 'sa-mine');
    await typeInto(document.body.querySelector('[name="reason"]')!, 'replay');
    await click(submit());
    await settle();
    expect(tokenInput()).toBeNull();
    expect(document.body.textContent).toContain('runner.tokenReplayed');
  });
});

describe('RunnersTab launcher warning', () => {
  it('warns only on a launcher-model runner whose launcher is unavailable, and opens the detail on row click', async () => {
    requestRaw.mockResolvedValue({ data: { items: [
      runner('ok', { capabilities: ['catalog_launcher/1', 'task_launcher/1'] }),
      runner('broken', { capabilities: ['catalog_launcher/1'] }),
      runner('old'),
    ] } });
    await mountAt(<RunnersTab />, '/cronhub/runners');
    await settle();
    const rows = [...document.body.querySelectorAll('table tbody tr')];
    expect(rows.map((r) => !!r.querySelector('[data-testid="launcher-unavailable-badge"]'))).toEqual([false, true, false]);
    click(rows[1] as HTMLElement);
    await settle();
    expect(document.body.querySelector('[data-testid="runner-catalog-model"]')?.textContent).toBe('runner.catalogModel.launcher_unavailable');
  });

  it('shows no warning on a disabled or revoked runner', async () => {
    const caps = ['catalog_launcher/1'];
    requestRaw.mockResolvedValue({ data: { items: [
      runner('off', { capabilities: caps, disabled_at: '2026-12-22T00:00:00Z', enabled: false }),
      runner('gone', { capabilities: caps, revoked_at: '2026-12-22T00:00:00Z', enabled: false }),
    ] } });
    await mountAt(<RunnersTab />, '/cronhub/runners');
    await settle();
    expect(document.body.querySelector('[data-testid="launcher-unavailable-badge"]')).toBeNull();
  });
});
