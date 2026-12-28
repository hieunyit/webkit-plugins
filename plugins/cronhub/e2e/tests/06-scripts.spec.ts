// Plan: managed-scripts ADR section 8 (UI) and section 6 (authoring API). The scripts tab main flow: create a script,
// add a version through the secret-guard acknowledgement, compare the versions (a no-break space must be visible), and
// check that a user who can only read sees metadata and never source. Serial: the later tests use the script of the first.
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { adminApi, openTab, row } from '../lib/cronhub';
import { readFixtures, storagePath } from '../lib/state';
import { elevate, newContext, signIn } from '../lib/ui';

test.describe.configure({ mode: 'serial' });

const SLUG = 'e2e-hello';
let adminCtx: BrowserContext;
let admin: Page;
let scriptId = '';

test.beforeAll(async ({ browser }) => {
  adminCtx = await newContext(browser, 'admin');
  admin = await adminCtx.newPage();
  await openTab(admin, 'scripts');
  await elevate(admin, 'admin');
});
test.afterAll(async () => {
  await adminCtx.close();
});

test('admin creates a script; its version 1 shows the source with line numbers and the digest', async () => {
  await openTab(admin, 'scripts');
  await admin.getByRole('button', { name: 'Create script' }).first().click();
  const dialog = admin.getByRole('dialog');
  await dialog.getByLabel('Slug').fill(SLUG);
  await dialog.getByLabel(/^Name\b/).fill('E2E hello');
  await dialog.getByLabel('Interpreter').selectOption('bash');
  await dialog.getByLabel('Source').fill('#!/bin/bash\necho hello\n');
  await dialog.getByLabel('Reason').fill('E2E: first version');
  await dialog.getByRole('button', { name: 'Create script' }).click();
  // Creating opens the new script.
  await expect(admin.getByRole('heading', { name: SLUG, exact: true })).toBeVisible();
  const source = admin.getByRole('region', { name: /^Source of / });
  await expect(source).toContainText('echo hello');
  await expect(admin.getByText(/^[0-9a-f]{64}$/).first()).toBeVisible();
  scriptId = new URL(admin.url()).pathname.split('/').pop() ?? '';
  expect(scriptId).toMatch(/^[0-9a-f-]{36}$/);
});

test('a password-style line needs an explicit acknowledgement before version 2 is saved', async () => {
  await admin.getByRole('button', { name: 'Add version' }).first().click();
  const dialog = admin.getByRole('dialog');
  // Starts from the latest version.
  await expect(dialog.getByLabel('Source')).toHaveValue('#!/bin/bash\necho hello\n');
  // A no-break space (U+00A0) after "echo" and a password-style assignment.
  await dialog.getByLabel('Source').fill('#!/bin/bash\necho hello world\nPASSWORD=$(cat /etc/e2e-pw)\n');
  await dialog.getByLabel('Reason').fill('E2E: second version');
  await dialog.getByRole('button', { name: 'Add version' }).click();
  await expect(dialog).toContainText('password-style');
  const submit = dialog.getByRole('button', { name: 'Add version' });
  await expect(submit).toBeDisabled();
  await dialog.getByLabel(/I checked these lines/).check();
  await expect(submit).toBeEnabled();
  const saved = admin.waitForResponse((r) => /\/scripts\/[^/]+\/versions\?/.test(r.url()) && r.request().method() === 'POST');
  await submit.click();
  const res = await saved;
  expect(res.status()).toBe(200);
  expect(res.request().postDataJSON().acknowledge_secret_warning).toBe(true);
  await expect(dialog).toBeHidden();
  await expect(row(admin, 'v2')).toBeVisible();
});

test('the diff between version 1 and 2 shows the no-break space as a marker', async () => {
  await admin.getByLabel('Compare version 2 with').selectOption({ label: 'Version 1' });
  const diff = admin.getByRole('region', { name: 'Differences between version 1 and version 2' });
  await expect(diff).toBeVisible();
  await expect(diff.locator('[data-space-marker="U+00A0"]')).toHaveCount(1);
  await expect(diff).toContainText('PASSWORD=$(cat /etc/e2e-pw)');
});

test('a read-only user sees the script and its digest but never the source or the diff', async ({ browser }) => {
  const { group } = readFixtures();
  const ctx = await newContext(browser);
  const viewer = await ctx.newPage();
  await signIn(viewer, 'limited', 'recovery');
  await ctx.storageState({ path: storagePath('limited') });
  const scope = encodeURIComponent(`cronhub.cronhub_group:${group.id}`);
  await viewer.goto(`/cronhub/scripts?scope=${encodeURIComponent(`cronhub.cronhub_group:${scope}`)}`);
  await expect(row(viewer, SLUG)).toBeVisible();
  await expect(viewer.getByRole('button', { name: 'Create script' })).toBeDisabled();
  await row(viewer, SLUG).click();
  await expect(viewer.getByRole('heading', { name: SLUG, exact: true })).toBeVisible();
  await expect(viewer.getByText('The source is shown only to people with the write or approve permission.')).toBeVisible();
  await expect(viewer.getByRole('region', { name: /^Source of / })).toHaveCount(0);
  await expect(viewer.getByRole('button', { name: 'Add version' })).toHaveCount(0);
  await expect(viewer.getByText('Compare versions')).toHaveCount(0);

  // The UI hiding is a convenience: the API serves the same user metadata only and refuses the diff.
  const version = await ctx.request.get(`/api/v1/cronhub/scripts/${scriptId}/versions/2?scope_id=${group.id}`);
  expect(version.status()).toBe(200);
  expect((await version.json()).content).toBeUndefined();
  const diff = await ctx.request.get(`/api/v1/cronhub/scripts/${scriptId}/versions/2/diff?scope_id=${group.id}&against=1`);
  expect(diff.status()).toBe(403);
  // The admin sees the source of the same version.
  const own = await adminApi().ok('GET', `/cronhub/scripts/${scriptId}/versions/2?scope_id=${group.id}`);
  expect(own.content).toContain('echo');
  await ctx.close();
});
