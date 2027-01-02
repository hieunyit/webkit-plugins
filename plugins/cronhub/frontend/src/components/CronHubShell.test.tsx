/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { click } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import { CronHubShell } from './CronHubShell';

const ID = '3f2c1d4e-8a7b-4c6d-9e0f-1a2b3c4d5e6f';
const requestRaw = vi.fn();
const setScope = vi.fn();
const refreshPermissions = vi.fn();
const auth = { scope: null as string | null };
const perms = { granted: new Set<string>(), loading: false, failed: false };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: auth.scope, setScope, user: { id: 'me' } }),
  usePermissions: () => ({ isError: perms.failed, refreshPermissions }),
  usePermission: (p: string) => ({ allowed: perms.granted.has(p), isLoading: perms.loading }),
}));
vi.mock('../lib/nav', async (importOriginal) => ({ ...(await importOriginal<typeof import('../lib/nav')>()), useCronHubNavigate: () => vi.fn() }));

async function render() {
  const m = await mountAt(<CronHubShell tab="jobs"><p>tab content</p></CronHubShell>, '/cronhub/jobs');
  await settle();
  return m;
}
// The unit tests run without the i18n bundles, so text is the translation key.
const text = () => document.body.textContent ?? '';
const prompts = () => text().split('common.selectScope').length - 1; // the picker's placeholder option + the prompt card
beforeEach(() => {
  document.body.replaceChildren();
  requestRaw.mockReset();
  setScope.mockReset();
  refreshPermissions.mockReset();
  auth.scope = null;
  perms.granted = new Set();
  perms.loading = false;
  perms.failed = false;
  requestRaw.mockResolvedValue({ data: { items: [{ id: ID, name: 'Team A' }], has_more: false } });
});

describe('CronHubShell access gate (workspace-bound roles)', () => {
  it('asks to pick a workspace and lists only the workspaces the API returns', async () => {
    await render();
    expect(prompts()).toBe(2);
    expect(text()).not.toContain('tab content');
    expect(requestRaw.mock.calls[0]![0]).toBe('/cronhub/scopes');
    const options = [...document.querySelectorAll('option')].map((o) => o.textContent);
    expect(options).toContain('Team A');
  });

  it('calls a held workspace the API does not list "current workspace", not its id', async () => {
    auth.scope = `cronhub.cronhub_group:${ID}`;
    requestRaw.mockResolvedValue({ data: { items: [{ id: '11111111-1111-4111-8111-111111111111', name: 'Team B' }], has_more: false } });
    await render();
    const options = [...document.querySelectorAll('option')].map((o) => o.textContent);
    expect(options).toContain('common.currentWorkspace');
    expect(options).not.toContain(ID);
  });

  it('stores the selection as the core scope reference, not the bare id', async () => {
    await render();
    const select = document.querySelector('select')!;
    await (await import('../testing/harness')).typeInto(select, ID);
    expect(setScope).toHaveBeenCalledWith(`cronhub.cronhub_group:${ID}`);
  });

  it('shows the tab once the workspace grants cronhub:read', async () => {
    auth.scope = `cronhub.cronhub_group:${ID}`;
    perms.granted = new Set(['cronhub:read']);
    await render();
    expect(text()).toContain('tab content');
  });

  it('shows a 403 state, not a crash, when the workspace grants no cronhub:read', async () => {
    auth.scope = `cronhub.cronhub_group:${ID}`;
    await render();
    expect(document.querySelector('[data-testid="wk-forbidden-state"]')).not.toBeNull();
    expect(text()).toContain('errors.missingPermission');
    expect(text()).not.toContain('tab content');
  });

  it('waits for permissions instead of reporting a denial', async () => {
    auth.scope = `cronhub.cronhub_group:${ID}`;
    perms.loading = true;
    await render();
    expect(document.querySelector('[data-testid="wk-forbidden-state"]')).toBeNull();
    expect(text()).not.toContain('tab content');
  });

  it('offers a retry when permissions could not be loaded, and retries the same scope', async () => {
    auth.scope = `cronhub.cronhub_group:${ID}`;
    perms.failed = true;
    await render();
    expect(document.querySelector('[data-testid="wk-forbidden-state"]')).toBeNull();
    const retry = [...document.querySelectorAll('button')].find((b) => /retry/i.test(b.textContent ?? ''));
    expect(retry).toBeTruthy();
    await click(retry!);
    expect(refreshPermissions).toHaveBeenCalledWith(`cronhub.cronhub_group:${ID}`);
  });

  it('ignores another plugin scope held by the shell', async () => {
    auth.scope = 'inventory.customer:acme';
    perms.granted = new Set(['cronhub:read']);
    await render();
    expect(prompts()).toBe(2);
    expect(setScope).not.toHaveBeenCalled();
  });

  it('says so when the user has no workspace at all (the list is 403)', async () => {
    requestRaw.mockRejectedValue(new ApiError({ status: 403, problem: { type: 'about:blank', title: 'forbidden', status: 403, code: 'permission_denied' } }));
    await render();
    expect(text()).toContain('common.noScopes');
  });
});
