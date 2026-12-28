// Plan: cronhub-acceptance.md ("Local, Central, Manual" and the revision-approval E2E) and plugin-cronhub.md
// (a revision is approved and published by someone with the approve and publish permissions; self-approval by an approver is allowed since 0.6.0 and covered by the Go DB tests).
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { actAndConfirm, adminApi, approveAndPublish, fillJobDialog, openTab, row } from '../lib/cronhub';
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

test('an approver approves and publishes their own revision: labelled self-approved', async () => {
  await openTab(admin, 'jobs');
  const dialog = await fillJobDialog(admin, { slug: 'e2e-self', task: echoLabel, mode: 'Manual', runner: runnerOption(), reason: 'E2E: self-approval job' });
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  await expect(dialog).toBeHidden();
  const jobRow = row(admin, 'e2e-self');
  const approved = admin.waitForResponse((r) => /\/revisions\/[^/]+\/approve\?/.test(r.url()) && r.request().method() === 'POST');
  await admin.getByRole('button', { name: 'Approve: e2e-self' }).click();
  await actAndConfirm(admin, 'E2E: approve my own revision', { confirmLabel: 'Approve' });
  const res = await approved;
  expect(res.status()).toBe(200);
  expect((await res.json()).approval_kind).toBe('self');
  await expect(jobRow).toContainText('Approved');
  await admin.getByRole('button', { name: 'Publish: e2e-self' }).click();
  await actAndConfirm(admin, 'E2E: publish my own revision', { confirmLabel: 'Publish' });
  await expect(jobRow).toContainText('Published');
  const { group } = readFixtures();
  const job = (await adminApi().ok('GET', `/cronhub/jobs?scope_id=${group.id}&approval_kind=self`)).items.find((j: { slug: string }) => j.slug === 'e2e-self');
  expect(job.latest_approval_kind).toBe('self');
  const revisions = await adminApi().ok('GET', `/cronhub/jobs/${job.id}/revisions?scope_id=${group.id}&approval_kind=self`);
  expect(revisions.items).toHaveLength(1);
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

// Local (offline) mode, docs/architecture/local-mode.md and plan lines 31, 37-40: the runner owns the schedule, the
// center only grants it. Offline is off by default, so the workspace opts in first; the handover is two-phase and a
// pause is a request that the machine confirms.
test('mode selection: Local (runner schedule) is explained, needs the workspace opt-in, and hands over to one runner', async () => {
  test.setTimeout(240_000);
  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: 'Create job' }).first().click();
  await expect(admin.getByRole('dialog').getByLabel('Dispatch').getByRole('option', { name: 'Runner schedule' })).toHaveCount(1);
  await admin.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();

  // Off by default: the revision is refused until the workspace allows offline running.
  let dialog = await fillJobDialog(admin, { slug: 'e2e-local', task: echoLabel, mode: 'Runner schedule', runner: runnerOption(), schedule: '* * * * *', timezone: 'UTC', offlineMinutes: '60', reason: 'E2E: local job' });
  await expect(dialog.getByRole('note').filter({ hasText: 'The runner owns this schedule' })).toContainText('The runner owns this schedule');
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  await expect(dialog.getByText('The workspace does not allow this offline validity').first()).toBeVisible();
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await admin.getByRole('button', { name: 'Discard changes' }).click();

  await openTab(admin, 'settings');
  await expect(admin.getByText('Off: Local jobs cannot be published in this workspace.')).toBeVisible();
  await admin.getByLabel('Longest offline validity').selectOption({ label: '120 minutes' });
  await admin.getByRole('button', { name: 'Save Local mode limit' }).click();
  await actAndConfirm(admin, 'E2E: allow Local jobs', { confirmLabel: 'Save Local mode limit' });
  await expect(admin.getByText('Allowed: a Local job may run offline for up to 120 minutes.')).toBeVisible();

  await openTab(admin, 'jobs');
  dialog = await fillJobDialog(admin, { slug: 'e2e-local', task: echoLabel, mode: 'Runner schedule', runner: runnerOption(), schedule: '* * * * *', timezone: 'UTC', offlineMinutes: '180', reason: 'E2E: local job' });
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  // 180 minutes is within the product range but above this workspace's 120-minute limit.
  await expect(dialog.getByText('The workspace does not allow this offline validity').first()).toBeVisible();
  await dialog.getByLabel(/^Offline validity/).fill('60');
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  await expect(dialog).toBeHidden();
  await expect(row(admin, 'e2e-local')).toContainText('Runner schedule');

  await openTab(reviewer, 'jobs');
  await approveAndPublish(reviewer, 'e2e-local');

  // The runner is offered the snapshot, holds it, and only then owns the schedule (one owner).
  const job = (await adminApi().ok('GET', `/cronhub/jobs?scope_id=${readFixtures().group.id}`)).items.find((j: { slug: string }) => j.slug === 'e2e-local');
  const scope = encodeURIComponent(`cronhub.cronhub_group:${readFixtures().group.id}`);
  await admin.goto(`/cronhub/jobs/${job.id}?scope=${encodeURIComponent(`cronhub.cronhub_group:${scope}`)}`);
  const owner = admin.locator('tr[data-owner-state]');
  await expect(owner).toHaveCount(1);
  await expect(owner).toHaveAttribute('data-owner-state', 'active', { timeout: 150_000 });
  await expect(owner).toContainText('Owns the schedule');

  // Pause is a request; the machine confirms it on its next contact.
  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: 'Pause: e2e-local' }).click();
  // Wait for the answer before navigating: leaving the page right after the click aborts the request and the pause is
  // never recorded (the Local job then stays "active").
  const paused = admin.waitForResponse((r) => /\/jobs\/[^/]+\/pause\?/.test(r.url()) && r.request().method() === 'POST');
  await actAndConfirm(admin, 'E2E: pause the Local job', { confirmLabel: 'Pause' });
  expect((await paused).status()).toBeLessThan(300);
  await admin.goto(`/cronhub/jobs/${job.id}?scope=${encodeURIComponent(`cronhub.cronhub_group:${scope}`)}`);
  await expect(admin.locator('tr[data-owner-state]')).toHaveAttribute('data-owner-state', /^(paused_pending|paused)$/);
  await expect(admin.locator('tr[data-owner-state]')).toHaveAttribute('data-owner-state', 'paused', { timeout: 90_000 });
});
