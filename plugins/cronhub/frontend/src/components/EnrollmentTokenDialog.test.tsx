/// <reference types="vitest/globals" />
import type { EnrollmentContext } from '../hooks/useEnrollmentToken';
import { useEnrollmentToken } from '../hooks/useEnrollmentToken';
import { act, click, flush, mount } from '../testing/harness';
import { EnrollmentTokenDialog } from './EnrollmentTokenDialog';

const requestRaw = vi.fn();
const api = { requestRaw, GET: async (path: string, init: object) => (await requestRaw(path, { method: 'GET', ...init })).data };
const GROUP = '11111111-1111-4111-8111-111111111111';
vi.mock('@hieunyit/webkit-core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@hieunyit/webkit-core')>()),
  useAuth: () => ({ api, scope: `cronhub.cronhub_group:${GROUP}`, user: { id: 'me' } }),
}));

const TOKEN = `wken_${'B'.repeat(43)}`;
const PIN = 'ab12'.repeat(16);
const RUNNER = '22222222-2222-4222-8222-222222222222';
const T0 = Date.parse('2027-01-01T10:00:00Z');
const ctx = (over: Partial<EnrollmentContext> = {}): EnrollmentContext => ({ runnerId: RUNNER, env: 'prod', expiresAt: new Date(T0 + 10 * 60_000).toISOString(), reenroll: false, ...over });
const INFO = { available: true, public: true, runner_version: '1.2.3', origin: 'https://hub.example.com' };

let info: unknown;
let handle: ReturnType<typeof useEnrollmentToken>;
function Probe() {
  handle = useEnrollmentToken();
  return <EnrollmentTokenDialog token={handle.token} replayed={handle.replayed} context={handle.context} onClose={handle.clear} />;
}
const $ = (id: string) => document.body.querySelector<HTMLElement>(`[data-testid="${id}"]`);
const command = () => $('install-command')?.textContent ?? null;
const show = async (token: string, c?: EnrollmentContext) => { await act(async () => handle.show(token, c)); await flush(); await flush(); };

beforeEach(() => {
  document.body.replaceChildren();
  requestRaw.mockReset();
  info = INFO;
  requestRaw.mockImplementation(async () => ({ data: info }));
  vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'], now: T0 });
});
afterEach(() => vi.useRealTimers());

describe('install command in the enrollment dialog', () => {
  it('asks info for this workspace only once a token is shown', async () => {
    await mount(<Probe />);
    expect(requestRaw).not.toHaveBeenCalled();
    await show(TOKEN, ctx());
    expect(requestRaw).toHaveBeenCalledWith('/cronhub/install/info', expect.objectContaining({ query: { scope_id: GROUP } }));
  });

  it('shows the curl command by default and switches to wget', async () => {
    await mount(<Probe />);
    await show(TOKEN, ctx());
    expect(command()).toBe(`s=$(mktemp) && curl -fsSL https://hub.example.com/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --url https://hub.example.com --token ${TOKEN} --runner ${RUNNER} --group ${GROUP} --env prod`);
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent === 'wget')!);
    expect(command()).toBe(`s=$(mktemp) && wget -q -O "$s" https://hub.example.com/api/v1/cronhub/install.sh && sudo sh "$s" --url https://hub.example.com --token ${TOKEN} --runner ${RUNNER} --group ${GROUP} --env prod`);
  });

  it('uses the pinned form with the lower-case pin exactly as info returns it', async () => {
    info = { ...INFO, ca_sha256: PIN };
    await mount(<Probe />);
    await show(TOKEN, ctx());
    const c = command()!;
    expect(c).toContain(`= ${PIN} ]`);
    expect(c).toContain(`--ca-sha256 ${PIN}`);
    expect(c).toContain('curl -fsSLk https://hub.example.com/api/v1/cronhub/install/ca.pem');
    expect(c).not.toMatch(/;|\brm\b/);
    expect($('install-fingerprint')?.textContent).toBe(PIN);
    expect($('install-wrong-pin')).not.toBeNull();
  });

  it('falls back to the page origin only when it is https', async () => {
    info = { available: true, public: true };
    await mount(<Probe />);
    vi.stubGlobal('location', { origin: 'https://page.example' });
    await show(TOKEN, ctx());
    expect(command()).toContain('curl -fsSL https://page.example/api/v1/cronhub/install.sh -o');
    vi.stubGlobal('location', { origin: 'http://page.example' });
    await act(async () => handle.clear());
    await show(TOKEN, ctx());
    expect(command()).toBeNull();
    expect($('install-no-origin')).not.toBeNull();
    vi.unstubAllGlobals();
  });

  it('adds --reenroll only when the dialog comes from Re-enroll', async () => {
    await mount(<Probe />);
    await show(TOKEN, ctx({ reenroll: true }));
    expect(command()).toMatch(/ --env prod --reenroll$/);
    await act(async () => handle.clear());
    await show(TOKEN, ctx({ reenroll: false }));
    expect(command()).not.toContain('--reenroll');
  });

  it('shows no command on a replay, only the replay notice', async () => {
    await mount(<Probe />);
    await show('', ctx());
    expect(command()).toBeNull();
    expect(document.body.textContent).toContain('runner.tokenReplayed');
    expect(requestRaw).not.toHaveBeenCalled();
  });

  it('shows no command when the runner is unknown, or a value fails validation', async () => {
    await mount(<Probe />);
    await show(TOKEN);
    expect(command()).toBeNull();
    await act(async () => handle.clear());
    await show(TOKEN, ctx({ env: 'prod; id' }));
    expect(command()).toBeNull();
    expect($('install-invalid')).not.toBeNull();
    expect(document.body.querySelector<HTMLInputElement>('input[readonly]')?.value).toBe(TOKEN);
  });

  it('counts down to the 10-minute expiry and then says to re-enroll, without the command', async () => {
    await mount(<Probe />);
    await show(TOKEN, ctx());
    expect($('install-countdown')?.textContent).toContain('10:00');
    await act(async () => { vi.advanceTimersByTime(61_000); });
    expect($('install-countdown')?.textContent).toContain('08:59');
    await act(async () => { vi.advanceTimersByTime(9 * 60_000); });
    expect($('install-countdown')).toBeNull();
    expect($('install-expired')).not.toBeNull();
    expect(command()).toBeNull();
    expect(document.body.querySelector<HTMLInputElement>('input[readonly]')?.value).toBe(TOKEN);
  });

  it('counts from the arrival of the reply, whatever the browser clock says about expires_at', async () => {
    await mount(<Probe />);
    // expires_at is an hour behind this (skewed) browser clock; the countdown still starts from the 10-minute TTL.
    await show(TOKEN, ctx({ expiresAt: new Date(T0 - 3_600_000).toISOString() }));
    expect($('install-countdown')?.textContent).toContain('10:00');
    expect($('install-expired')).toBeNull();
    expect(command()).not.toBeNull();
    await act(async () => { vi.advanceTimersByTime(60_000); });
    expect($('install-countdown')?.textContent).toContain('09:00');
  });

  it('stops ticking once expired', async () => {
    await mount(<Probe />);
    await show(TOKEN, ctx());
    await act(async () => { vi.advanceTimersByTime(10 * 60_000 + 1000); });
    expect($('install-expired')).not.toBeNull();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('builds no command from a cached info whose refetch failed', async () => {
    await mount(<Probe />);
    await show(TOKEN, ctx());
    expect(command()).not.toBeNull();
    await act(async () => handle.clear());
    requestRaw.mockRejectedValue(new Error('boom'));
    await act(async () => { vi.setSystemTime(T0 + 60_000); });
    await show(TOKEN, ctx());
    expect(command()).toBeNull();
    expect(document.body.querySelector<HTMLInputElement>('input[readonly]')?.value).toBe(TOKEN);
  });

  it('says so when the runner of the token is unknown', async () => {
    await mount(<Probe />);
    await show(TOKEN);
    expect($('install-no-context')).not.toBeNull();
    expect(command()).toBeNull();
  });

  it('is disabled-aware: public=false keeps the command with a notice about the setting', async () => {
    info = { ...INFO, public: false };
    await mount(<Probe />);
    await show(TOKEN, ctx());
    expect($('install-disabled')).not.toBeNull();
    expect(command()).not.toBeNull();
  });

  it('available=false gives the token-only dialog and a notice', async () => {
    info = { available: false, public: true };
    await mount(<Probe />);
    await show(TOKEN, ctx());
    expect($('install-unavailable')).not.toBeNull();
    expect(command()).toBeNull();
    expect(document.body.querySelector<HTMLInputElement>('input[readonly]')?.value).toBe(TOKEN);
  });

  it('a failing info request leaves the token-only dialog', async () => {
    requestRaw.mockRejectedValue(new Error('boom'));
    await mount(<Probe />);
    await show(TOKEN, ctx());
    expect(command()).toBeNull();
    expect(document.body.querySelector<HTMLInputElement>('input[readonly]')?.value).toBe(TOKEN);
  });

  it('ca_invalid and origin_invalid show an admin hint, and the command falls back unpinned on the page origin', async () => {
    info = { available: true, public: true, ca_invalid: true, origin_invalid: true };
    await mount(<Probe />);
    vi.stubGlobal('location', { origin: 'https://page.example' });
    await show(TOKEN, ctx());
    expect($('install-ca-invalid')).not.toBeNull();
    expect($('install-origin-invalid')).not.toBeNull();
    expect(command()).toContain('https://page.example');
    expect(command()).not.toContain('--ca-sha256');
    vi.unstubAllGlobals();
  });

  it('copies the command through the clipboard', async () => {
    const writeText = vi.fn(async () => undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    await mount(<Probe />);
    await show(TOKEN, ctx());
    await click([...document.body.querySelectorAll('button')].find((b) => b.textContent === 'runner.copyCommand')!);
    expect(writeText).toHaveBeenCalledWith(command());
    vi.unstubAllGlobals();
  });

  it('removes the token and the command from the DOM on close', async () => {
    await mount(<Probe />);
    await show(TOKEN, ctx());
    expect(document.body.textContent).toContain(TOKEN);
    await act(async () => handle.clear());
    expect(command()).toBeNull();
    expect(document.body.textContent).not.toContain(TOKEN);
    expect(document.body.querySelector('input[readonly]')).toBeNull();
  });
});
