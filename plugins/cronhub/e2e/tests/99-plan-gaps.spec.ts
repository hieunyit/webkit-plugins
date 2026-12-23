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

// Product bug found while building this suite: the UI asks core for `/me/permissions?scope=<group uuid>`, core answers
// 422 (`scope must be <module>.<type>:<id> or global`), so a user whose cronhub role is bound to the group (the model
// the plugin's own scope provider, `cronhub_group`, defines) never gets scoped permissions; the CronHub menu entry and
// route (`cronhub:read`, checked globally) are hidden and the page ends in an error. The suite therefore gives its
// non-admin users narrow system-wide roles. Re-enable when the UI uses `cronhub.cronhub_group:<id>` for permission
// checks (and the plain id for `scope_id`).
test.fixme('a user whose CronHub role is bound to the workspace can open CronHub and see its jobs', async ({ browser }) => {
  const { people, group } = readFixtures();
  const api = adminApi();
  const roles = await api.ok('GET', '/roles');
  const role = roles.items.find((r: { name: string }) => r.name.startsWith('E2E CronHub operator'));
  await api.ok('POST', '/role-bindings', {
    subject_type: 'user', subject_id: people.limited.userId, role_id: role.id, scope: { module: 'cronhub', type: 'cronhub_group', id: group.id },
  });
  const ctx = await newContext(browser);
  const page = await ctx.newPage();
  await signIn(page, 'limited', 'recovery');
  await openTab(page, 'jobs');
  await expect(page.getByRole('heading', { name: 'Jobs' })).toBeVisible();
});
