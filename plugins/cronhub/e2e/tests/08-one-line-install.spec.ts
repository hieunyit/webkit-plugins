// One-line runner install (docs/architecture/runner-oneline-install.md section 11.1, PR 5). The command that the dialog
// shows is pasted, as root, into systemd containers (Ubuntu 24.04 and Rocky 9, docker-compose.install-e2e.yml) that reach
// the server over HTTPS with the pinned CA. Runs only under `E2E_INSTALL=1 scripts/e2e.sh`, which builds the packages into
// backend/runnerdist and starts the privileged containers; the plain suite skips it.
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { X509Certificate } from 'node:crypto';
import { buildInstallCommand } from '../../frontend/src/lib/installCommand';
import { actAndConfirm, adminApi, approveAndPublish, ensureAdminApiElevated, fillJobDialog, openTab, row } from '../lib/cronhub';
import { required, sql } from '../lib/env';
import { HOSTS, NOTHING_INSTALLED, expectNoToken, expectOnline, parseCommand, prepareHost, run, type Host } from '../lib/install';
import { readFixtures } from '../lib/state';
import { elevate, newContext, signIn } from '../lib/ui';

test.skip(!process.env.E2E_INSTALL, 'needs the privileged systemd containers: run E2E_INSTALL=1 scripts/e2e.sh');
test.describe.configure({ mode: 'serial' });

const ORIGIN = 'https://webkit:8080'; // the server as the containers see it (certificate SAN "webkit")
const SMOKE = 'report.health @1.0.0 · report-readonly @1.0.0';
const SMOKE_JOB = 'e2e-install-smoke';

let context: BrowserContext;
let page: Page;
let pin = '';

// An install runs apt or dnf and then waits for a heartbeat: each test that installs gets its own generous, bounded timeout.
const INSTALL_TIMEOUT = 15 * 60_000;

test.beforeAll(async ({ browser }) => {
  test.setTimeout(10 * 60_000); // three hosts, each polled for systemd for up to 90 s
  context = await newContext(browser);
  page = await context.newPage();
  await signIn(page, 'admin', 'recovery');
  await elevate(page, 'admin');

  // The two plugin-wide settings of the install, through the real settings API (an elevated admin session): the CA that
  // runners pin is the server CA, and the origin is the name the containers use for the server.
  const api = adminApi();
  await ensureAdminApiElevated(api);
  const pem = readFileSync(`${required('E2E_CERTS_DIR')}/server-ca.crt`, 'utf8');
  pin = new X509Certificate(pem).fingerprint256.replaceAll(':', '').toLowerCase();
  const current = await api.request('GET', '/plugins/cronhub/settings');
  expect(current.status, JSON.stringify(current.json)).toBe(200);
  const res = await api.request(
    'PATCH',
    '/plugins/cronhub/settings',
    { install_origin: ORIGIN, install_ca_pem: pem },
    { 'content-type': 'application/merge-patch+json', 'if-match': current.headers.get('etag') ?? '' },
  );
  expect(res.status, JSON.stringify(res.json)).toBe(200);

  for (const host of Object.values(HOSTS)) await prepareHost(host);
});
test.afterAll(async () => {
  await context.close();
});

/** Register runner in the UI; returns the command the dialog shows, exactly as an operator would copy it. */
async function register(name: string): Promise<{ command: string; runnerId: string; token: string }> {
  await openTab(page, 'runners');
  await page.getByRole('button', { name: 'Register runner' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Runner name').fill(name);
  await dialog.getByLabel('Reason').fill(`E2E: register ${name}`);
  await dialog.getByRole('button', { name: 'Register runner' }).click();
  return readDialogCommand(name);
}

async function readDialogCommand(name: string): Promise<{ command: string; runnerId: string; token: string }> {
  const tokenDialog = page.getByRole('dialog', { name: 'One-time enrollment token' });
  const shown = tokenDialog.getByTestId('install-command');
  await expect(shown).toContainText('install.sh');
  const command = (await shown.textContent()) ?? '';
  const parsed = parseCommand(command);
  expect(parsed.token).toMatch(/^wken_/);
  // The dialog is pinned to the CA of the setting: the fingerprint it shows is the server CA's.
  await expect(tokenDialog.getByTestId('install-fingerprint')).toHaveText(pin);
  expect(parsed.pin).toBe(pin);
  expect(command).toContain(`curl -fsSLk ${ORIGIN}/api/v1/cronhub/install/ca.pem`);
  // The same command, built from what `info` says and the minted token (the lib the dialog uses), is byte-identical.
  const info = await adminApi().ok('GET', `/cronhub/install/info?scope_id=${readFixtures().group.id}`);
  expect(info).toMatchObject({ available: true, public: true, origin: ORIGIN, ca_sha256: pin });
  const rebuilt = buildInstallCommand({
    downloader: 'curl', origin: info.origin, caSha256: info.ca_sha256, token: parsed.token,
    runnerId: parsed.runnerId, groupId: parsed.groupId, env: parsed.env, reenroll: /--reenroll\b/.test(command),
  });
  expect(rebuilt).toBe(command);
  // The ids in it are the ones of this runner: the row registered under that name, in the fixture workspace, env dev.
  const registered = (await adminApi().ok('GET', `/cronhub/runners?scope_id=${readFixtures().group.id}`)).items.find((r: { name: string }) => r.name === name);
  expect(registered, `no runner named ${name}`).toBeTruthy();
  expect(parsed.runnerId).toBe(registered.id);
  expect(parsed.groupId).toBe(readFixtures().group.id);
  expect(parsed.env).toBe('dev');
  await tokenDialog.getByRole('button', { name: 'I have stored the token' }).click();
  await expect(tokenDialog).toBeHidden();
  return { command, runnerId: parsed.runnerId, token: parsed.token };
}

/** The runner hosts after a successful install: Phase 3 (drop-in, process uid), service active. */
async function expectPhase3(host: Host): Promise<void> {
  const r = await run(
    host,
    'test -f /etc/systemd/system/webkit-runner.service.d/20-runner-user.conf && ' +
      'systemctl is-active webkit-runner.service && ' +
      'pid=$(systemctl show -p MainPID --value webkit-runner.service) && test "$pid" != 0 && ' +
      // All four Uid fields (real, effective, saved, filesystem) are the runner user's.
      'uid=$(id -u webkit-runner) && awk -v u="$uid" \'/^Uid:/ { f = 1; for (i = 2; i <= 5; i++) if ($i != u) bad = 1 } END { exit !(f && !bad) }\' "/proc/$pid/status"',
    60_000,
  );
  expect(r.status, r.out).toBe(0);
}

test.describe('Ubuntu 24.04 (apt)', () => {
  const name = 'e2e-install-ubuntu';
  let command = '';
  let runnerId = '';

  test('the dialog command installs the runner: Phase 3, Online, smoke task', async () => {
    test.setTimeout(INSTALL_TIMEOUT);
    await elevate(page, 'admin'); // the session of beforeAll may have lapsed (writes need 15 minutes of step-up at most)
    const reg = await register(name);
    command = `${reg.command} --smoke-task`;
    runnerId = reg.runnerId;
    const r = await run(HOSTS.ubuntu, command);
    expect(r.status, r.out).toBe(0);
    expect(r.out).toContain('privilege phase 3');
    expect(r.out).not.toContain(reg.token); // the token is never printed
    await expectNoToken(HOSTS.ubuntu, reg.token);
    await expectPhase3(HOSTS.ubuntu);
    await expectOnline(runnerId);
    // The UI shows the heartbeat too.
    await openTab(page, 'runners');
    await expect(row(page, name)).not.toContainText('—');
  });

  test('a smoke job runs on it (Central dispatch, run now)', async () => {
    test.setTimeout(10 * 60_000);
    await elevate(page, 'admin');
    // The installer wrote report.health into the catalog and restarted nothing after that: the heartbeat advertises it.
    await expect(async () => {
      await openTab(page, 'settings');
      await expect(page.getByLabel('Task and policy version').getByRole('option', { name: SMOKE })).toHaveCount(1, { timeout: 3_000 });
    }, 'the runner never advertised report.health').toPass({ timeout: 90_000, intervals: [3_000] });
    await page.getByLabel('Task and policy version').selectOption({ label: SMOKE });
    await page.getByRole('button', { name: 'Save selected catalog and policy' }).click();
    // Wait for the save to finish before navigating away: a page.goto aborts the request in flight, the server then
    // sees a cancelled request (500) and never stores the catalog, so that creating the job fails with a 409.
    const saved = page.waitForResponse((r) => /\/api\/v1\/cronhub\/settings\?/.test(r.url()) && r.request().method() === 'PATCH');
    await actAndConfirm(page, 'E2E: allow the smoke task', { confirmLabel: 'Save selected catalog and policy' });
    const res = await saved;
    expect(res.status(), await res.text()).toBe(200);
    await expect(page.getByText('Task report.health @1.0.0, policy report-readonly @1.0.0')).toBeVisible();

    await openTab(page, 'jobs');
    const dialog = await fillJobDialog(page, { slug: SMOKE_JOB, task: SMOKE, mode: 'Manual', runner: `${name} · Development`, reason: 'E2E: install smoke job' });
    await dialog.getByRole('button', { name: 'Create draft' }).click();
    await expect(dialog).toBeHidden();
    await approveAndPublish(page, SMOKE_JOB);
    await page.getByRole('button', { name: `Run now: ${SMOKE_JOB}` }).click();
    // As above: wait for the run request to finish; navigating away aborts it (500, no attempt is ever created).
    const requested = page.waitForResponse((r) => /\/jobs\/[^/]+\/runs\?/.test(r.url()) && r.request().method() === 'POST');
    await actAndConfirm(page, 'E2E: run the smoke job', { confirm: false, confirmLabel: 'Run now' });
    const run = await requested;
    expect(run.status(), await run.text()).toBeLessThan(300);
    await openTab(page, 'executions');
    await expect(async () => {
      await page.reload();
      await expect(row(page, SMOKE_JOB)).toContainText('Succeeded');
    }).toPass({ timeout: 90_000, intervals: [3_000] });
  });

  test('running the same command again exits 0 and changes nothing', async () => {
    test.setTimeout(INSTALL_TIMEOUT);
    const hashes = async () => (await run(HOSTS.ubuntu, 'sha256sum /etc/webkit-runner/runner.json /var/lib/webkit-runner/credentials.json')).out;
    const before = await hashes();
    const r = await run(HOSTS.ubuntu, command);
    expect(r.status, r.out).toBe(0);
    expect(r.out).toContain('already enrolled as this runner');
    expect(await hashes()).toBe(before);
    await expectPhase3(HOSTS.ubuntu);
  });

  test('Re-enroll gives a command with --reenroll that replaces the credential', async () => {
    test.setTimeout(INSTALL_TIMEOUT);
    await elevate(page, 'admin');
    const credential = async () => (await run(HOSTS.ubuntu, 'sha256sum /var/lib/webkit-runner/credentials.json')).out;
    const oldCredential = await credential();
    expect(oldCredential).toMatch(/^[0-9a-f]{64} /);
    await openTab(page, 'runners');
    await page.getByRole('button', { name: `Re-enroll: ${name}` }).click();
    await actAndConfirm(page, 'E2E: re-enroll the installed runner', { confirmLabel: 'Re-enroll' });
    const again = await readDialogCommand(name);
    expect(again.runnerId).toBe(runnerId);
    expect(again.command).toContain('--reenroll');
    const since = Date.now();
    const r = await run(HOSTS.ubuntu, again.command);
    expect(r.status, r.out).toBe(0);
    expect(r.out).not.toContain('already enrolled as this runner');
    // The host holds a new credential, and the server exactly one live credential for the runner.
    expect(await credential()).not.toBe(oldCredential);
    const live = sql(`SELECT count(*) FROM core.machine_credentials WHERE plugin_id='cronhub' AND runner_id='${runnerId}' AND revoked_at IS NULL`);
    expect(Number(live)).toBe(1);
    await expectPhase3(HOSTS.ubuntu);
    await expectOnline(runnerId, since);
  });
});

test.describe('Rocky Linux 9 (dnf)', () => {
  const name = 'e2e-install-rocky';

  test('a wrong pin stops the command before install.sh is fetched: nothing is installed', async () => {
    test.setTimeout(INSTALL_TIMEOUT);
    await elevate(page, 'admin');
    const reg = await register(name);
    // The same command with one digit of the fingerprint changed, in the inline check and in --ca-sha256.
    const flipped = `${pin[0] === '0' ? '1' : '0'}${pin.slice(1)}`;
    const bad = reg.command.split(pin).join(flipped);
    expect(bad).not.toBe(reg.command);
    const r = await run(HOSTS.rocky, bad);
    expect(r.status, r.out).toBe(1);
    expect(r.out).not.toContain('install.sh:'); // the script never ran, so it printed nothing
    const none = await run(HOSTS.rocky, NOTHING_INSTALLED, 60_000);
    expect(none.status, `something was installed: ${none.out}`).toBe(0);
    // The token was never sent anywhere: the right command, on the same host, still works with it.
    const ok = await run(HOSTS.rocky, reg.command);
    expect(ok.status, ok.out).toBe(0);
    expect(ok.out).toContain('privilege phase 3');
    await expectNoToken(HOSTS.rocky, reg.token);
    await expectPhase3(HOSTS.rocky);
    await expectOnline(reg.runnerId);
  });
});

test.describe('workspace deleted after the command was minted', () => {
  test('the enrollment fails with the listed causes and the host keeps the package, disabled', async () => {
    test.setTimeout(INSTALL_TIMEOUT);
    const api = adminApi();
    await ensureAdminApiElevated(api);
    const group = await api.ok('POST', '/groups', { name: `E2E install deleted ${Date.now()}` });
    const runner = await api.ok('POST', `/cronhub/runners?scope_id=${group.id}`, { env: 'dev', name: 'e2e-install-deleted', reason: 'E2E: a runner whose workspace is deleted next' });
    const info = await api.ok('GET', `/cronhub/install/info?scope_id=${group.id}`);
    const command = buildInstallCommand({
      downloader: 'curl', origin: info.origin, caSha256: info.ca_sha256, token: runner.enrollment_token,
      runnerId: runner.id, groupId: group.id, env: 'dev', reenroll: false,
    });
    expect(command).toBeTruthy();
    const current = await api.request('GET', `/groups/${group.id}`);
    expect(current.status).toBe(200);
    await api.ok('DELETE', `/groups/${group.id}`, undefined, { 'if-match': current.headers.get('etag') ?? '' });
    // No command for a deleted workspace: `info` answers 404.
    expect((await api.request('GET', `/cronhub/install/info?scope_id=${group.id}`)).status).toBe(404);

    const r = await run(HOSTS.deleted, command!);
    expect(r.status, r.out).not.toBe(0);
    expect(r.out).toContain('enrollment failed');
    expect(r.out).toContain('the token expired');
    expect(r.out).toMatch(/workspace was deleted/);
    // The cause is a refusal by the server, not a connect or TLS failure on the way.
    expect(r.out).toContain('unexpected HTTPS response status 401');
    expect(r.out).not.toContain(runner.enrollment_token);
    await expectNoToken(HOSTS.deleted, runner.enrollment_token);
    // §8: the package and runner.json stay, the service is not enabled, and no credential was issued.
    const host = await run(HOSTS.deleted, 'test -f /etc/webkit-runner/runner.json && dpkg -s webkit-runner >/dev/null && ! systemctl is-enabled --quiet webkit-runner.service && test ! -e /var/lib/webkit-runner/credentials.json', 60_000);
    expect(host.status, host.out).toBe(0);
    expect(Number(sql(`SELECT count(*) FROM core.machine_credentials WHERE plugin_id='cronhub' AND runner_id='${runner.id}' AND revoked_at IS NULL`))).toBe(0);
  });
});
