// Plan: cronhub-acceptance.md "Log và audit" (logs filtered of secrets, readable only with the right permission) and
// the execution-view E2E. The run goes through the real runner container: claim -> start -> dash -> report.
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { actAndConfirm, adminApi, openTab, row } from '../lib/cronhub';
import { TASKS } from '../lib/runner';
import { readFixtures, readRuntime, storagePath } from '../lib/state';
import { elevate, newContext, signIn } from '../lib/ui';

test.describe.configure({ mode: 'serial' });

const SLUG = 'e2e-echo';
let adminCtx: BrowserContext;
let admin: Page;
let executionId = '';
let attemptId = '';

test.beforeAll(async ({ browser }) => {
  adminCtx = await newContext(browser, 'admin');
  admin = await adminCtx.newPage();
  await openTab(admin, 'jobs');
  await elevate(admin, 'admin');
});
test.afterAll(async () => {
  await adminCtx.close();
});

test('running the published job shows an execution that succeeds on the runner', async () => {
  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: `Run now: ${SLUG}` }).click();
  const requested = admin.waitForResponse((r) => /\/jobs\/[^/]+\/runs\?/.test(r.url()) && r.request().method() === 'POST');
  await actAndConfirm(admin, 'E2E: run the echo job', { confirm: false, confirmLabel: 'Run now' });
  const res = await requested;
  expect(res.status(), await res.text()).toBeLessThan(300);

  await openTab(admin, 'executions');
  const execRow = row(admin, SLUG);
  // The runner claims within a poll or two and reports a result; reload until the UI shows the final status.
  await expect(async () => {
    await admin.reload();
    await expect(execRow).toContainText('Succeeded');
  }).toPass({ timeout: 60_000 });
  await expect(execRow).toContainText('e2e-runner-1');
  await expect(execRow).toContainText('Manual');

  const jobId = readRuntime().jobs!.echo!.id;
  const runs = await adminApi().ok('GET', `/cronhub/runs?scope_id=${readFixtures().group.id}&job_id=${jobId}`);
  executionId = runs.items[0].id;
  attemptId = runs.items[0].attempt_id;
});

test('the execution page shows its attempt and the captured, redacted output', async () => {
  await admin.goto(`/cronhub/executions/${executionId}?scope=${readFixtures().group.id}`);
  await expect(admin.getByRole('heading', { name: SLUG })).toBeVisible();
  const attempts = admin.getByRole('table');
  await expect(attempts).toContainText('Succeeded');
  await expect(attempts).toContainText('e2e-runner-1');
  const log = admin.getByRole('region', { name: /Execution log/ });
  await expect(log).toContainText(TASKS.echo.output);
  await expect(log).toContainText('Exit code: 0');
  // The runner masks credential-looking lines before anything is stored or shown.
  await expect(log).toContainText('[REDACTED]');
  await expect(log).not.toContainText('hunter2');
});

test('a user without cronhub:logs sees the execution but neither the log nor the API', async ({ browser }) => {
  const limitedCtx = await newContext(browser);
  const limited = await limitedCtx.newPage();
  await signIn(limited, 'limited', 'recovery');
  await limitedCtx.storageState({ path: storagePath('limited') });
  const scope = readFixtures().group.id;

  await limited.goto(`/cronhub/executions/${executionId}?scope=${scope}`);
  await expect(limited.getByRole('heading', { name: SLUG })).toBeVisible();
  await expect(limited.getByRole('table')).toContainText('Succeeded');
  await expect(limited.getByText('Execution log')).toHaveCount(0);
  await expect(limited.getByRole('button', { name: /View log/ })).toHaveCount(0);

  // The UI hiding is only a convenience: the API refuses the same user.
  const denied = await limitedCtx.request.get(`/api/v1/cronhub/attempts/${attemptId}/logs?scope_id=${scope}`);
  expect(denied.status()).toBe(403);
  expect((await denied.json()).code).toBe('permission_denied');

  // The same call succeeds for the admin who holds cronhub:logs.
  const allowed = await adminApi().request('GET', `/cronhub/attempts/${attemptId}/logs?scope_id=${scope}`);
  expect(allowed.status).toBe(200);
  expect(allowed.json.output).toContain(TASKS.echo.output);
  await limitedCtx.close();
});

// The plan lists a separate download permission and log download (cronhub-ui.md, plugin-cronhub.md); the product has
// neither `cronhub:download` nor a download action yet (plugin README "Deviations from the plan": logs are only read in
// the page, with cronhub:logs). Re-enable when the permission and action exist.
test.fixme('log download requires cronhub:download, separate from cronhub:logs', async () => {
  await admin.goto(`/cronhub/executions/${executionId}?scope=${readFixtures().group.id}`);
  await expect(admin.getByRole('button', { name: /Download log/ })).toBeVisible();
});
