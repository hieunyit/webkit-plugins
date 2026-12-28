/// <reference types="vitest/globals" />
import { click, typeInto } from '../testing/harness';
import { mountAt, settle } from '../testing/router';
import SettingsTab from './SettingsTab';

const requestRaw = vi.fn();
const state = { granted: new Set<string>() };
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api: { requestRaw }, scope: 'cronhub.cronhub_group:11111111-1111-4111-8111-111111111111', user: { id: 'me' } }),
  usePermission: (p: string) => ({ allowed: state.granted.has(p), isLoading: false }),
}));

const settings = { version: 7, offline_max_seconds: 3600, max_run_cap_seconds: 21600, catalog_id: 'backup', catalog_version: '1', policy_id: 'std', policy_version: '1' };
beforeEach(() => {
  document.body.replaceChildren();
  requestRaw.mockReset();
  requestRaw.mockImplementation(async (path: string) => (path === '/cronhub/settings' ? { data: settings } : { data: { items: [] } }));
});
const select = () => document.body.querySelector<HTMLSelectElement>('select[aria-label="settings.runCapChoice"]');

describe('SettingsTab run maximum limit', () => {
  it('shows the limit to everyone and the control only to managers', async () => {
    state.granted = new Set();
    await mountAt(<SettingsTab />, '/cronhub/settings');
    await settle();
    expect(document.body.textContent).toContain('settings.runCapCurrent');
    expect(select()).toBeNull();
  });

  it('a manager lowers it: the dialog warns that running attempts are not stopped, and the PATCH carries max_run_cap_seconds with the settings version', async () => {
    state.granted = new Set(['cronhub:manage']);
    await mountAt(<SettingsTab />, '/cronhub/settings');
    await settle();
    expect(select()!.value).toBe('21600');
    await typeInto(select()!, '7200');
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent === 'settings.applyRunCap')!);
    expect(document.body.querySelector('[role="dialog"]')?.textContent).toContain('settings.runCapLowered');
    requestRaw.mockImplementation(async () => ({ data: { id: 's', version: 8 } }));
    await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input')!, 'tighten');
    await click(document.body.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!);
    await click(document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!);
    const call = requestRaw.mock.calls.find((c) => c[1].method === 'PATCH')!;
    expect(call[0]).toBe('/cronhub/settings');
    expect(call[1]).toMatchObject({ ifMatch: '"v7"', body: { max_run_cap_seconds: 7200, reason: 'tighten', catalog_id: 'backup' } });
    expect(call[1].body.offline_max_seconds).toBeUndefined();
  });

  it('applying is disabled until the value changes', async () => {
    state.granted = new Set(['cronhub:manage']);
    await mountAt(<SettingsTab />, '/cronhub/settings');
    await settle();
    const apply = [...document.body.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === 'settings.applyRunCap')!;
    expect(apply.disabled || apply.getAttribute('aria-disabled') === 'true').toBe(true);
  });
});

const approvalSelect = () => document.body.querySelector<HTMLSelectElement>('select[aria-label="settings.approvalChoice"]');
const button = (label: string) => [...document.body.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === label)!;
async function renderWith(selfApproval: string, granted: string[]) {
  state.granted = new Set(granted);
  requestRaw.mockImplementation(async (path: string) => (path === '/cronhub/settings' ? { data: { ...settings, self_approval: selfApproval } } : { data: { items: [] } }));
  await mountAt(<SettingsTab />, '/cronhub/settings');
  await settle();
}
async function apply(value: string) {
  await typeInto(approvalSelect()!, value);
  await click(button('settings.applyApproval'));
  const dialog = document.body.querySelector('[role="dialog"]')!.textContent!;
  requestRaw.mockImplementation(async () => ({ data: { id: 's', version: 8 } }));
  await typeInto(document.body.querySelector<HTMLInputElement>('[role="dialog"] input')!, 'rule');
  await click(document.body.querySelector<HTMLButtonElement>('[role="dialog"] button[type="submit"]')!);
  const confirm = document.body.querySelector<HTMLButtonElement>('[data-testid="wk-confirm-submit"]')!;
  const danger = confirm.className.includes('wk-danger');
  await click(confirm);
  return { dialog, danger, call: requestRaw.mock.calls.find((c) => c[1].method === 'PATCH')! };
}

describe('SettingsTab second-person approval', () => {
  it('explains the three choices to everyone and gives the control only to managers', async () => {
    await renderWith('forbidden_privileged', []);
    for (const key of ['approvalHelp_allowed', 'approvalHelp_forbidden_privileged', 'approvalHelp_forbidden', 'approvalNote']) {
      expect(document.body.textContent).toContain(`settings.${key}`);
    }
    expect(approvalSelect()).toBeNull();
  });

  it('a manager tightens it: the PATCH carries self_approval with the settings version and no loosening warning', async () => {
    await renderWith('allowed', ['cronhub:manage']);
    expect(approvalSelect()!.value).toBe('allowed');
    const applyButton = button('settings.applyApproval');
    expect(applyButton.disabled || applyButton.getAttribute('aria-disabled') === 'true').toBe(true);
    const { dialog, danger, call } = await apply('forbidden');
    expect(dialog).not.toContain('settings.approvalLoosened');
    expect(danger).toBe(false);
    expect(call[1]).toMatchObject({ ifMatch: '"v7"', body: { self_approval: 'forbidden', reason: 'rule', catalog_id: 'backup' } });
    expect(call[1].body.max_run_cap_seconds).toBeUndefined();
  });

  it('warns when the rule is loosened, with a danger confirm button', async () => {
    await renderWith('forbidden', ['cronhub:manage']);
    const { dialog, danger, call } = await apply('forbidden_privileged');
    expect(dialog).toContain('settings.approvalLoosened');
    expect(danger).toBe(true);
    expect(call[1].body.self_approval).toBe('forbidden_privileged');
  });
});
