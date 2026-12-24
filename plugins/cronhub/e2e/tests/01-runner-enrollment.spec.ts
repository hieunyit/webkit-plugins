// Plan: cronhub-acceptance.md (E2E for the flows listed under "Gate và hồ sơ phát hành") and plugin-cronhub.md (runner
// enrollment: one-time token, mTLS, advertised local catalog). Serial: later specs reuse the enrolled runner.
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { adminApi, openTab, row } from '../lib/cronhub';
import { sql } from '../lib/env';
import { configureRunner, enrollRunner, runnerLog, startRunner, TASKS } from '../lib/runner';
import { patchRuntime, readFixtures, storagePath } from '../lib/state';
import { elevate, newContext, signIn } from '../lib/ui';

test.describe.configure({ mode: 'serial' });

let context: BrowserContext;
let page: Page;
const RUNNER = 'e2e-runner-1';

test.beforeAll(async ({ browser }) => {
  context = await newContext(browser, 'admin');
  page = await context.newPage();
});
test.afterAll(async () => {
  await context.close();
});

test('admin signs in with password and MFA, then elevates the session', async () => {
  await signIn(page, 'admin', 'totp');
  await context.storageState({ path: storagePath('admin') });
  await expect(page.getByRole('button', { name: 'CronHub', exact: true })).toBeVisible();
  await elevate(page, 'admin');
});

test('switching tabs keeps the selected workspace', async () => {
  await openTab(page, 'jobs');
  await page.getByRole('tab', { name: 'Runners' }).click();
  await expect(page.getByRole('tab', { name: 'Runners', selected: true })).toBeVisible();
  await expect(page.getByLabel('Workspace')).toHaveValue(readFixtures().group.id);
});

test('a user only sees their own service accounts when registering a runner', async () => {
  const { serviceAccounts } = readFixtures();
  await openTab(page, 'runners');
  await page.getByRole('button', { name: 'Register runner' }).click();
  const dialog = page.getByRole('dialog');
  const picker = dialog.getByLabel('Service account ID');
  await expect(picker.getByRole('option', { name: serviceAccounts.admin.name })).toHaveCount(1);
  // The reviewer's account exists and is active, but is owned by someone else: it must not be offered.
  await expect(picker.getByRole('option', { name: serviceAccounts.reviewer.name })).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toBeHidden();
});

test('registers a runner through the UI and shows the one-time enrollment token once', async () => {
  const { serviceAccounts } = readFixtures();
  await openTab(page, 'runners');
  await page.getByRole('button', { name: 'Register runner' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Runner name').fill(RUNNER);
  await dialog.getByLabel('Service account ID').selectOption({ label: serviceAccounts.admin.name });
  await dialog.getByLabel('Reason').fill('E2E: bind the test runner');
  const created = page.waitForResponse((r) => r.url().includes('/api/v1/cronhub/runners') && r.request().method() === 'POST');
  await dialog.getByRole('button', { name: 'Register runner' }).click();
  expect((await created).status()).toBe(200);

  const tokenDialog = page.getByRole('dialog', { name: 'One-time enrollment token' });
  const token = await tokenDialog.getByLabel('One-time enrollment token').inputValue();
  expect(token).toMatch(/^wken_/);

  const runner = (await adminApi().ok('GET', `/cronhub/runners?scope_id=${readFixtures().group.id}`)).items.find((r: { name: string }) => r.name === RUNNER);
  expect(runner).toBeTruthy();
  patchRuntime({ runnerId: runner.id, runnerName: RUNNER });

  // The runner generates its key locally, enrolls over mTLS with the one-use token and persists its credentials.
  configureRunner(runner.id, readFixtures().group.id, 'dev');
  enrollRunner(token);
  await tokenDialog.getByRole('button', { name: 'I have stored the token' }).click();
  await expect(tokenDialog).toBeHidden();

  // The token is not recoverable: not on the page, not after a reload.
  await page.reload();
  await expect(page.getByText(token)).toHaveCount(0);
  // Core issued a client certificate (signed by the throwaway machine CA) and a bearer for exactly this runner.
  const credential = sql(`SELECT count(*) FROM core.machine_credentials WHERE plugin_id='cronhub' AND runner_id='${runner.id}' AND revoked_at IS NULL AND certificate_hash IS NOT NULL`);
  expect(Number(credential)).toBe(1);
});

test('the enrolled runner heartbeats over mTLS and advertises its local catalog', async () => {
  startRunner();
  await openTab(page, 'runners');
  const runnerRow = row(page, RUNNER);
  // Heartbeat arrives within a poll or two; reload until the UI reflects it (a real condition, not a delay).
  await expect(async () => {
    await page.reload();
    await expect(runnerRow).toBeVisible();
    await expect(runnerRow.getByRole('cell').nth(3)).not.toHaveText('—');
  }, `runner log:\n${runnerLog()}`).toPass({ timeout: 60_000 });
  await expect(runnerRow).toContainText('Yes');

  // Advertised catalog: both local tasks are offered by Settings (it only lists what an enrolled runner advertises).
  // Settings loads the catalog once, so reload it until the heartbeat's catalog is there (a real condition, not a delay).
  await expect(async () => {
    await openTab(page, 'settings');
    const choice = page.getByLabel('Task and policy version');
    await expect(choice.getByRole('option', { name: `${TASKS.echo.id} @${TASKS.echo.version} · ${TASKS.echo.policyId} @${TASKS.echo.policyVersion}` })).toHaveCount(1, { timeout: 3_000 });
    await expect(choice.getByRole('option', { name: `${TASKS.hang.id} @${TASKS.hang.version} · ${TASKS.hang.policyId} @${TASKS.hang.policyVersion}` })).toHaveCount(1, { timeout: 3_000 });
  }, `runner log:\n${runnerLog()}`).toPass({ timeout: 30_000 });
});
