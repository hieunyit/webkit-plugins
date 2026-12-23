// Plan items and product gaps that the E2E flows need but the product does not provide yet. Each is a `test.fixme`
// with the plan reference, so the gap is visible in every report and the test is ready to switch on. Nothing here is
// implemented in the test harness: the product is the unit under test.
import { expect, test } from '@playwright/test';
import { adminApi, openTab } from '../lib/cronhub';
import { readFixtures } from '../lib/state';
import { newContext, signIn } from '../lib/ui';

// cronhub-acceptance.md, row "Khám phá chỉ đọc": inventory of user/system crontabs with source, owner and status, and
// unverifiable entries shown plainly. The plugin README records that the Discovery (observations) tab and draft preview
// UI were removed and are deferred; only backend observations remain.
test.fixme('discovery: read-only crontab inventory shows source, owner and status of each entry', async ({ page }) => {
  await page.goto(`/cronhub/discovery?scope=${readFixtures().group.id}`);
  await expect(page.getByRole('tab', { name: 'Discovery' })).toBeVisible();
});

// Regression for a product bug: the UI used to ask core for `/me/permissions?scope=<group uuid>` (core answers 422, it
// wants `cronhub.cronhub_group:<id>`) and checked `cronhub:read` system-wide, so a user whose CronHub role is bound only
// to the workspace had no menu entry and a failing page. The suite's non-admin users hold their roles on the workspace
// only (global-setup), so the other specs exercise this too; this case asserts the user-visible behaviour and that core
// is never asked a malformed scope.
test('a user whose CronHub role is bound only to the workspace can open CronHub and see its jobs', async ({ browser }) => {
  const { people, group } = readFixtures();
  const api = adminApi();
  const bindings = await api.ok('GET', `/role-bindings?subject_type=user&subject_id=${people.limited.userId}`);
  expect(bindings.items.length, 'the limited user must hold exactly one, workspace-bound binding').toBe(1);
  expect(JSON.stringify(bindings.items[0].scope)).toContain(group.id);

  const ctx = await newContext(browser);
  const page = await ctx.newPage();
  const permissionCalls: Array<{ url: string; status: number }> = [];
  page.on('response', (r) => { if (r.url().includes('/me/permissions')) permissionCalls.push({ url: r.url(), status: r.status() }); });
  await signIn(page, 'limited', 'recovery');

  // The menu entry is there although nothing is granted system-wide, and with no workspace the page asks for one.
  await expect(page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'CronHub' })).toBeVisible();
  await page.goto('/cronhub/jobs');
  await expect(page.getByText('Select a workspace to continue').last()).toBeVisible();
  // The workspace is offered by the plugin's own list (core's group listing is not allowed for this user).
  await page.getByLabel('Workspace').selectOption(group.id);
  await expect(page.getByRole('heading', { name: 'Jobs' })).toBeVisible();
  await expect.poll(() => decodeURIComponent(page.url())).toContain(`scope=cronhub.cronhub_group:${group.id}`);

  // A link made before scope references were used (bare uuid) is converted instead of failing.
  await page.goto(`/cronhub/jobs?scope=${group.id}`);
  await expect(page.getByRole('heading', { name: 'Jobs' })).toBeVisible();
  await expect(page.getByLabel('Workspace')).toHaveValue(group.id);

  const scoped = permissionCalls.filter((c) => c.url.includes('scope='));
  expect(scoped.length).toBeGreaterThan(0);
  expect(scoped.filter((c) => c.status >= 400 && decodeURIComponent(c.url).includes(`scope=cronhub.cronhub_group:`)), 'core rejected a well-formed scope').toEqual([]);
  await ctx.close();
});

test('calendar: the tab is reachable, bounded by the API and offers no manual job', async ({ browser }) => {
  const { group } = readFixtures();
  const ctx = await newContext(browser, 'admin');
  const page = await ctx.newPage();
  await openTab(page, 'calendar');
  await expect(page.getByLabel('Window')).toHaveValue('7');
  // The suite's published job is manual, which has no schedule: it is not offered, and the agenda has nothing to show.
  await expect(page.getByLabel('Job', { exact: true }).locator('option', { hasText: 'e2e-echo' })).toHaveCount(0);
  await expect(page.getByText('No scheduled runs in this window')).toBeVisible();
  // The server refuses a window over 31 days with a per-parameter 422.
  const tooWide = await adminApi().request('GET', `/cronhub/calendar?scope_id=${group.id}&until=2999-01-01T00:00:00Z`);
  expect(tooWide.status).toBe(422);
  expect(JSON.stringify(tooWide.json.errors)).toContain('until');
  await ctx.close();
});
