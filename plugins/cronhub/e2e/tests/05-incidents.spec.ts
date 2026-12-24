// Plan: plugin-cronhub.md line 82 and 135 (CH12): a failed run becomes an incident that the Home tab counts, that a person
// acknowledges and then resolves with a reason. Spec 04 leaves a reconciled-as-failed attempt of the job e2e-hang; the
// `cronhub.incidents` job derives the incident from it on its own (every minute), nothing here writes one.
import { expect, test, type BrowserContext, type Page } from '@playwright/test';
import { actAndConfirm, adminApi, openTab, row } from '../lib/cronhub';
import { readFixtures } from '../lib/state';
import { elevate, newContext } from '../lib/ui';

test.describe.configure({ mode: 'serial' });

const SLUG = 'e2e-hang';
let adminCtx: BrowserContext;
let admin: Page;
let incidentId = '';

test.beforeAll(async ({ browser }) => {
  adminCtx = await newContext(browser, 'admin');
  admin = await adminCtx.newPage();
  await openTab(admin, 'incidents');
  await elevate(admin, 'admin');
});
test.afterAll(async () => {
  await adminCtx.close();
});

test('a failed run opens a critical incident on its own', async () => {
  const scope = readFixtures().group.id;
  await expect(async () => {
    const list = await adminApi().ok('GET', `/cronhub/incidents?scope_id=${scope}&status=open&kind=attempt_failed`);
    const found = list.items.find((i: { subject_label: string }) => i.subject_label === SLUG);
    expect(found, JSON.stringify(list).slice(0, 400)).toBeTruthy();
    expect(found.severity).toBe('critical');
    incidentId = found.id;
  }).toPass({ timeout: 150_000 });
});

test('the Home tab counts it and links to the list', async () => {
  await openTab(admin, 'dashboard');
  await expect(admin.getByRole('heading', { name: 'Latest incidents' })).toBeVisible();
  await expect(admin.getByRole('button', { name: SLUG, exact: true }).first()).toBeVisible();
  await admin.getByRole('button', { name: /^Open critical incidents: [1-9]/ }).click();
  await expect(admin).toHaveURL(/\/cronhub\/incidents\?.*severity=critical/);
  await expect(row(admin, SLUG)).toContainText('Open');
});

test('acknowledging needs the reason, sends the incident version and keeps it listed', async () => {
  const scope = readFixtures().group.id;
  const before = await adminApi().ok('GET', `/cronhub/incidents/${incidentId}?scope_id=${scope}`);
  await openTab(admin, 'incidents');
  await admin.getByRole('button', { name: `Acknowledge: ${SLUG}` }).click();
  // Wait for the answer, not just the request: navigating away right after the click aborts the in-flight request and
  // the server rolls the acknowledgement back (the cause of an intermittently empty "acknowledged" list).
  const done = admin.waitForResponse((r) => /\/incidents\/[^/]+\/acknowledge\?/.test(r.url()) && r.request().method() === 'POST');
  await actAndConfirm(admin, 'E2E: looking into the failed run', { confirmLabel: 'Acknowledge' });
  const response = await done;
  expect(response.request().headers()['if-match']).toBe(`"v${before.version}"`);
  expect(response.status()).toBe(200);
  // The default list shows open incidents only; the acknowledged one is under its own filter.
  await admin.goto(`/cronhub/incidents?scope=${encodeURIComponent(`cronhub.cronhub_group:${scope}`)}&status=acknowledged`);
  await expect(row(admin, SLUG)).toContainText('Acknowledged');
  const events = await adminApi().ok('GET', '/audit-events?action=cronhub.acknowledge_incident&page_size=50');
  expect(JSON.stringify(events)).toContain(incidentId);
});

test('resolving closes it by a person and the Home counters drop it', async () => {
  const scope = readFixtures().group.id;
  await admin.getByRole('button', { name: `Resolve: ${SLUG}` }).click();
  const done = admin.waitForResponse((r) => /\/incidents\/[^/]+\/resolve\?/.test(r.url()) && r.request().method() === 'POST');
  await actAndConfirm(admin, 'E2E: handled, the run was reconciled', { confirmLabel: 'Resolve' });
  expect((await done).status()).toBe(200);
  const one = await adminApi().ok('GET', `/cronhub/incidents/${incidentId}?scope_id=${scope}`);
  expect(one.status).toBe('resolved');
  expect(one.resolution).toBe('manual');
  await openTab(admin, 'incidents');
  await expect(row(admin, SLUG)).toHaveCount(0);
});
