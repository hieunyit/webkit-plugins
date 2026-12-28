// Plan: managed-scripts ADR sections 6.4 and 8 (UI): a job whose task is a managed script. The revision editor pins a
// script version, the account (root labelled in red) and typed values; the approver reads the script and, for a later
// version, the diff against the active revision; then the revision is published.
// The webkit-runner container cannot advertise managed_script/1 yet, so a second runner is bound and never started, and
// its binding gets the capability and profile through SQL (a fixture, as the clock fast-forwards elsewhere in the suite).
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { actAndConfirm, adminApi, ensureAdminApiElevated, openTab, row } from '../lib/cronhub';
import { sql } from '../lib/env';
import { SCRIPT_PROFILE } from '../lib/runner';
import { readFixtures, storagePath } from '../lib/state';
import { elevate, newContext, signIn } from '../lib/ui';

test.describe.configure({ mode: 'serial' });

const JOB = 'e2e-script-job';
const SCRIPT = 'e2e-job-script';
const RUNNER = 'e2e-script-runner';
let adminCtx: BrowserContext;
let admin: Page;
let reviewerCtx: BrowserContext;
let reviewer: Page;
let scriptId = '';

test.beforeAll(async ({ browser }) => {
  adminCtx = await newContext(browser, 'admin');
  admin = await adminCtx.newPage();
  reviewerCtx = await newContext(browser);
  reviewer = await reviewerCtx.newPage();
  await signIn(reviewer, 'reviewer', 'recovery');
  await reviewerCtx.storageState({ path: storagePath('reviewer') });
  await openTab(admin, 'jobs');
  await elevate(admin, 'admin');
  await elevate(reviewer, 'reviewer');
});
test.afterAll(async () => {
  await adminCtx.close();
  await reviewerCtx.close();
});

test('fixtures: a script with a parameters contract and a bound runner that advertises managed scripts and root', async () => {
  const api = adminApi();
  await ensureAdminApiElevated(api);
  const { group, people } = readFixtures();
  const scope = `scope_id=${group.id}`;
  // The script revision uses the workspace policy: it was selected in the governance spec.
  const settings = await api.ok('GET', `/cronhub/settings?${scope}`);
  expect(settings.policy_id, 'run 02-job-governance first: it selects the workspace catalog and policy').toBeTruthy();

  const created = await api.ok('POST', `/cronhub/scripts?${scope}`, {
    slug: SCRIPT, name: 'E2E job script', interpreter: 'bash', content: '#!/bin/bash\necho "level=$CRONHUB_PARAM_LEVEL"\n',
    parameters: [
      { name: 'level', type: 'enum', values: ['low', 'high'], default: 'low' },
      { name: 'count', type: 'integer', min: 1, max: 5, manual: true },
    ],
    reason: 'E2E: script for a script job',
  });
  scriptId = created.id;

  const sa = await api.ok('POST', '/service-accounts', { name: `e2e-script-runner-sa-${Date.now()}`, owner_user_id: people.admin.userId });
  const roles = await api.ok('GET', '/roles');
  const runnerRole = (roles.items ?? roles).find((r: { name: string }) => r.name.startsWith('E2E CronHub runner identity'));
  expect(runnerRole).toBeTruthy();
  await api.ok('POST', '/role-bindings', { subject_type: 'service_account', subject_id: sa.id, role_id: runnerRole.id, scope: { module: 'cronhub', type: 'cronhub_group', id: group.id } });
  const runner = await api.ok('POST', `/cronhub/runners?${scope}`, { env: 'dev', name: RUNNER, service_account_id: sa.id, reason: 'E2E: runner that advertises managed scripts' });
  const runnerId = runner.id ?? (await api.ok('GET', `/cronhub/runners?${scope}`)).items.find((r: { name: string }) => r.name === RUNNER).id;
  sql(`UPDATE cronhub.runner_bindings SET capabilities = '{managed_script/1,long_run/1,slots/1}', profile = '${JSON.stringify(SCRIPT_PROFILE)}'::jsonb WHERE runner_id = '${runnerId}'`);
  const listed = (await api.ok('GET', `/cronhub/runners?${scope}`)).items.find((r: { name: string }) => r.name === RUNNER);
  expect(listed.capabilities).toContain('managed_script/1');
  expect(listed.profile.root).toBe(true);
});

test('admin creates a script job in the revision editor: script, version, root account, typed value', async () => {
  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: 'Create job' }).first().click();
  const dialog = admin.getByRole('dialog');
  await dialog.getByLabel('Job name').fill(JOB);
  await dialog.getByLabel('Task type').selectOption('script');
  // Catalog fields are gone for a script.
  await expect(dialog.getByLabel('Approved task and policy')).toHaveCount(0);
  await dialog.getByRole('combobox', { name: /^Script( \*)?$/ }).selectOption({ label: `E2E job script (${SCRIPT})` });
  await expect(dialog.getByLabel('Script version')).toHaveValue(/.+/);
  // The runner without managed scripts (the enrolled catalog runner) is listed but cannot be picked.
  const targets = dialog.getByLabel('Target runners');
  await expect(targets.getByRole('option', { name: /no managed scripts or interpreter/ })).toBeDisabled();
  await targets.selectOption({ label: `${RUNNER} · Development` });
  const runAs = dialog.getByLabel('Run as');
  await expect(runAs.locator('option')).toHaveText(['Pick an account', 'backup', 'root (full system privileges)']);
  await runAs.selectOption('root');
  await expect(dialog.getByTestId('root-warning')).toBeVisible();
  await expect(dialog.getByTestId('quoting-reminder')).toContainText('CRONHUB_PARAM_');
  await dialog.getByLabel('level').selectOption('high');
  await dialog.getByLabel('Reason').fill('E2E: create the script job');
  const created = admin.waitForResponse((r) => /\/api\/v1\/cronhub\/jobs\?/.test(r.url()) && r.request().method() === 'POST');
  await dialog.getByRole('button', { name: 'Create draft' }).click();
  const res = await created;
  expect(res.status()).toBe(200);
  const body = res.request().postDataJSON();
  expect(body).toMatchObject({ task_kind: 'script', run_as: 'root', arguments: { level: 'high' } });
  expect(body.catalog_id).toBeUndefined();
  await expect(dialog).toBeHidden();
  const jobRow = row(admin, JOB);
  await expect(jobRow).toContainText('Awaiting approval');
  await expect(jobRow.getByTestId('root-badge')).toBeVisible();
});

test('the approver reads the script and sees the root badge, then approves and publishes', async () => {
  await openTab(reviewer, 'jobs');
  await reviewer.getByRole('button', { name: `Approve: ${JOB}` }).click();
  const dialog = reviewer.getByRole('dialog');
  await expect(dialog.getByTestId('root-badge')).toBeVisible();
  await expect(dialog).toContainText('runs the script as root');
  await expect(dialog.getByRole('region', { name: /^Source of / })).toContainText('CRONHUB_PARAM_LEVEL');
  await actAndConfirm(reviewer, 'E2E: reviewed the script job', { confirmLabel: 'Approve' });
  await expect(row(reviewer, JOB)).toContainText('Approved');
  await reviewer.getByRole('button', { name: `Publish: ${JOB}` }).click();
  await expect(reviewer.getByRole('dialog').getByTestId('root-badge')).toBeVisible();
  await actAndConfirm(reviewer, 'E2E: publish the script job', { confirmLabel: 'Publish' });
  await expect(row(reviewer, JOB)).toContainText('Published');
});

test('a new script version and a new revision: the approver sees the diff against the active revision', async () => {
  const api = adminApi();
  await ensureAdminApiElevated(api);
  const { group } = readFixtures();
  const script = await api.ok('GET', `/cronhub/scripts/${scriptId}?scope_id=${group.id}`);
  await api.ok('POST', `/cronhub/scripts/${scriptId}/versions?scope_id=${group.id}`, {
    interpreter: 'bash', content: '#!/bin/bash\necho "level=$CRONHUB_PARAM_LEVEL"\necho second-version-line\n',
    parameters: [{ name: 'level', type: 'enum', values: ['low', 'high'], default: 'low' }, { name: 'count', type: 'integer', min: 1, max: 9, manual: true }],
    reason: 'E2E: second version',
  }, { 'if-match': `"v${script.version}"` });

  await openTab(admin, 'jobs');
  await admin.getByRole('button', { name: `Edit (new revision): ${JOB}` }).click();
  const dialog = admin.getByRole('dialog');
  // Prefilled from the job: the pinned script, the account and the value; the newest version is offered by default only for a new pick.
  await expect(dialog.getByLabel('Run as')).toHaveValue('root');
  await expect(dialog.getByLabel('level')).toHaveValue('high');
  const version = dialog.getByLabel('Script version');
  await version.selectOption(await version.locator('option', { hasText: 'Version 2' }).getAttribute('value') ?? '');
  await dialog.getByLabel('Reason').fill('E2E: move to version 2');
  await dialog.getByRole('button', { name: 'Submit new revision' }).click();
  await expect(dialog).toBeHidden();
  await expect(row(admin, JOB)).toContainText('Awaiting approval');

  await openTab(reviewer, 'jobs');
  await reviewer.getByRole('button', { name: `Approve: ${JOB}` }).click();
  const review = reviewer.getByRole('dialog');
  await expect(review.getByRole('region', { name: 'Differences between version 1 and version 2' })).toContainText('second-version-line');
  await expect(review).toContainText('Changed count');
  await expect(review.getByTestId('root-badge')).toBeVisible();
  await actAndConfirm(reviewer, 'E2E: reviewed version 2', { confirmLabel: 'Approve' });
  await expect(row(reviewer, JOB)).toContainText('Approved');
  await reviewer.getByRole('button', { name: `Publish: ${JOB}` }).click();
  await actAndConfirm(reviewer, 'E2E: publish version 2', { confirmLabel: 'Publish' });
  await expect(row(reviewer, JOB)).toContainText('Published');
});

test('the jobs list filters by task type and by root', async () => {
  const { group } = readFixtures();
  const scope = encodeURIComponent(`cronhub.cronhub_group:${group.id}`);
  await admin.goto(`/cronhub/jobs?scope=${encodeURIComponent(`cronhub.cronhub_group:${scope}`)}&task_kind=script&run_as=root`);
  await expect(row(admin, JOB)).toBeVisible();
  await expect(row(admin, 'e2e-echo')).toHaveCount(0);
});
