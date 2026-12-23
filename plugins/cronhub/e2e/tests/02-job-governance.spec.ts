// Plan: cronhub-acceptance.md ("Local, Central, Manual" and the revision-approval E2E) and plugin-cronhub.md
// (a revision is approved and published by someone other than its author; the author's own approval is refused).
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { actAndConfirm, adminApi, fillJobDialog, openTab, row } from '../lib/cronhub';
import { TASKS } from '../lib/runner';
import { patchRuntime, readFixtures, readRuntime, storagePath } from '../lib/state';
import { elevate, newContext, signIn } from '../lib/ui';

test.describe.configure({ mode: 'serial' });

const echoLabel = `${TASKS.echo.id} @${TASKS.echo.version} · ${TASKS.echo.policyId} @${TASKS.echo.policyVersion}`;
const SLUG = 'e2e-echo';
let adminCtx: BrowserContext;
let admin: Page;
let reviewerCtx: BrowserContext;
let reviewer: Page;

const runnerOption = () => `${readRuntime().runnerName} · Development`;

test.beforeAll(async ({ browser }) => {
  adminCtx = await newContext(browser, 'admin');
  admin = await adminCtx.newPage();
  reviewerCtx = await newContext(browser);
  reviewer = await reviewerCtx.newPage();
  await signIn(reviewer, 'reviewer', 'recovery');
  await reviewerCtx.storageState({ path: storagePath('reviewer') });
  await openTab(admin, 'settings');
  await elevate(admin, 'admin');
  await elevate(reviewer, 'reviewer');
});
test.afterAll(async () => {
  await adminCtx.close();
  await reviewerCtx.close();
});

test('admin selects the advertised task and policy as the workspace catalog entry', async () => {
  await openTab(admin, 'settings');
  await admin.getByLabel('Task and policy version').selectOption({ label: echoLabel });
  await admin.getByRole('button', { name: 'Save selected catalog and policy' }).click();
  await actAndConfirm(admin, 'E2E: allow the echo task', { confirmLabel: 'Save selected catalog and policy' });
  await expect(admin.getByText(`Task ${TASKS.echo.id} @${TASKS.echo.version}, policy ${TASKS.echo.policyId} @${TASKS.echo.policyVersion}`)).toBeVisible();
});

test('admin creates a manual job; its first revision awaits approval', async () => {
  await openTab(admin, 'jobs');
  const dialog = await fillJobDialog(admin, { slug: SLUG, task: echoLabel, mode: 'Manual', runner: runnerOption(), reason: 'E2E: create the echo job' });
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  await expect(dialog).toBeHidden();
  const jobRow = row(admin, SLUG);
  await expect(jobRow).toContainText('Awaiting approval');
  await expect(jobRow).toContainText('Manual');
  const job = (await adminApi().ok('GET', `/cronhub/jobs?scope_id=${readFixtures().group.id}`)).items.find((j: { slug: string }) => j.slug === SLUG);
  patchRuntime({ jobs: { ...readRuntime().jobs, echo: { id: job.id, slug: SLUG } } });
});

test('the author cannot approve their own revision: 409 self_action_forbidden is shown', async () => {
  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: `Approve: ${SLUG}` }).click();
  const refused = admin.waitForResponse((r) => /\/revisions\/[^/]+\/approve\?/.test(r.url()) && r.request().method() === 'POST');
  await actAndConfirm(admin, 'E2E: self approval must fail', { confirmLabel: 'Approve' });
  const res = await refused;
  expect(res.status()).toBe(409);
  expect((await res.json()).code).toBe('self_action_forbidden');
  await expect(admin.getByRole('dialog').getByText('You cannot approve or publish your own change. Ask another authorized person.')).toBeVisible();
  // Back out of the confirmation, then discard the reason form; the revision is untouched.
  await admin.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
  await admin.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
  await admin.getByRole('button', { name: 'Discard changes' }).click();
  await expect(admin.getByRole('dialog')).toBeHidden();
  await expect(row(admin, SLUG)).toContainText('Awaiting approval');
});

test('a second user approves and publishes the revision', async () => {
  await openTab(reviewer, 'jobs');
  const jobRow = row(reviewer, SLUG);
  // The reviewer role has approve and publish only: no create/revise, no run.
  await expect(reviewer.getByRole('button', { name: `Edit (new revision): ${SLUG}` })).toHaveCount(0);
  await expect(reviewer.getByRole('button', { name: `Run now: ${SLUG}` })).toHaveCount(0);
  await reviewer.getByRole('button', { name: `Approve: ${SLUG}` }).click();
  await expect(reviewer.getByRole('dialog').getByText(`${TASKS.echo.id} @${TASKS.echo.version}`)).toBeVisible(); // names the exact revision
  await actAndConfirm(reviewer, 'E2E: reviewed the echo job', { confirmLabel: 'Approve' });
  await expect(jobRow).toContainText('Approved');
  await reviewer.getByRole('button', { name: `Publish: ${SLUG}` }).click();
  await actAndConfirm(reviewer, 'E2E: publish the echo job', { confirmLabel: 'Publish' });
  await expect(jobRow).toContainText('Published');
});

test('mode selection: a central job needs a schedule and time zone; manual jobs send neither', async () => {
  await openTab(admin, 'jobs');
  const dialog = await fillJobDialog(admin, { slug: 'e2e-central', task: echoLabel, mode: 'Central schedule', runner: runnerOption(), reason: 'E2E: central job' });
  // Without a cron schedule the form refuses before anything is sent.
  await dialog.getByLabel(/^Time zone/).fill('Asia/Ho_Chi_Minh');
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  await expect(dialog.getByText('A central job needs a cron schedule.')).toBeVisible();
  await dialog.getByLabel('Cron schedule (optional)').fill('30 2 * * *');
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  await expect(dialog).toBeHidden();
  const central = row(admin, 'e2e-central');
  await expect(central).toContainText('Central schedule');
  await expect(central).toContainText('30 2 * * * (Asia/Ho_Chi_Minh)');
  await expect(row(admin, SLUG)).toContainText('Manual');
});

// Local mode is a plan item that the product does not implement yet (README "Current limitations": Manual and Central
// only; cronhub-acceptance.md "Local, Central, Manual": Local is triggered by the host scheduler). The Create dialog
// offers Manual and Central only, so there is nothing to drive. Re-enable when Local mode ships.
test.fixme('mode selection: Local (runner schedule) mode runs on the host scheduler, one owner per schedule', async () => {
  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: 'Create job' }).first().click();
  await expect(admin.getByRole('dialog').getByLabel('Dispatch').getByRole('option', { name: 'Runner schedule' })).toHaveCount(1);
});
