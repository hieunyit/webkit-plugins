import { expect, type Page } from '@playwright/test';
import { ApiSession } from './api';
import { readFixtures, takeRecoveryCode } from './state';

export const TAB = { dashboard: 'Home', incidents: 'Incidents', jobs: 'Jobs', scripts: 'Scripts', executions: 'Executions', calendar: 'Calendar', runners: 'Runners', settings: 'Settings' } as const;

/** The admin's fixture API session (elevated during setup), for reads that are not the subject of a test. */
export function adminApi(): ApiSession {
  const { cookie, csrf } = readFixtures().adminSession;
  return new ApiSession(cookie, csrf);
}

/** Elevates the admin API session again if its 15 minutes are nearly up (writes through the API need it). */
export async function ensureAdminApiElevated(api: ApiSession): Promise<void> {
  const session = await api.ok('GET', '/auth/sessions/current');
  if (session.elevated_until && Date.parse(session.elevated_until) - Date.now() > 4 * 60_000) return;
  await api.ok('POST', '/auth/sessions/current:reauthenticate', { recovery_code: takeRecoveryCode('admin') });
}

/**
 * Webkit's Tabs renders the tab row while it fits and a Select labelled "Select section" when it overflows (the row is then
 * hidden from the accessibility tree). `sectionSelect` is that fallback, `tabOf` the regular tab.
 */
const sectionSelect = (page: Page) => page.getByLabel('Select section');
const tabOf = (page: Page, tab: keyof typeof TAB) => page.getByRole('tab', { name: TAB[tab] });

/** Asserts that a tab is the selected one, in whichever form the navigation is currently rendered. */
export async function expectTabSelected(page: Page, tab: keyof typeof TAB): Promise<void> {
  await expect(tabOf(page, tab).or(sectionSelect(page)).first()).toBeVisible();
  if (await sectionSelect(page).isVisible()) {
    await expect(sectionSelect(page).locator('option:checked')).toHaveText(new RegExp(`^${TAB[tab]}`));
  } else {
    await expect(page.getByRole('tab', { name: TAB[tab], selected: true })).toBeVisible();
  }
}

/** Switches to a CronHub tab by clicking it, or by picking it in the section Select when the row overflows. */
export async function switchTab(page: Page, tab: keyof typeof TAB): Promise<void> {
  await expect(tabOf(page, tab).or(sectionSelect(page)).first()).toBeVisible();
  if (await sectionSelect(page).isVisible()) await sectionSelect(page).selectOption({ label: TAB[tab] });
  else await tabOf(page, tab).click();
}

/** Opens a CronHub tab in the e2e workspace; the workspace travels in the URL (`?scope=`) as the shell does. */
export async function openTab(page: Page, tab: keyof typeof TAB): Promise<void> {
  const { group } = readFixtures();
  await page.goto(`/cronhub/${tab}?scope=${encodeURIComponent(`cronhub.cronhub_group:${group.id}`)}`);
  await expectTabSelected(page, tab);
  await expect(page.getByLabel('Workspace')).toHaveValue(group.id);
}

/** Row of a ListPage table by a cell text. */
export const row = (page: Page, text: string | RegExp) => page.getByRole('row').filter({ hasText: text });

/**
 * Drives ActionDialog: reason, then (for confirmed actions) the final confirmation. `confirmLabel` is the label of the
 * final button, which is also the submit label of the first step when the action needs no second confirmation.
 */
export async function actAndConfirm(page: Page, reason: string, opts: { confirm?: boolean; confirmLabel: string }): Promise<void> {
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Reason').fill(reason);
  if (opts.confirm === false) {
    await dialog.getByRole('button', { name: opts.confirmLabel, exact: true }).click();
  } else {
    await dialog.getByRole('button', { name: 'Continue', exact: true }).click();
    await page.getByTestId('wk-confirm-submit').click();
  }
}

export interface JobInput {
  slug: string;
  task: string; // option label, "<task> @<v> · <policy> @<v>"
  mode: 'Manual' | 'Central schedule' | 'Runner schedule';
  runner: string; // option label "<name> · <Environment>"
  schedule?: string;
  timezone?: string;
  offlineMinutes?: string; // Local only
  reason: string;
}

/** Opens "Create job", fills the dialog and returns it (not yet submitted). */
export async function fillJobDialog(page: Page, job: JobInput) {
  await page.getByRole('button', { name: 'Create job' }).first().click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Job name').fill(job.slug);
  await dialog.getByLabel('Approved task and policy').selectOption({ label: job.task });
  await dialog.getByLabel('Dispatch').selectOption({ label: job.mode });
  await dialog.getByLabel('Target runners').selectOption({ label: job.runner });
  if (job.schedule !== undefined) await dialog.getByLabel('Cron schedule (optional)').fill(job.schedule);
  if (job.timezone !== undefined) await dialog.getByLabel(/^Time zone/).fill(job.timezone);
  if (job.offlineMinutes !== undefined) await dialog.getByLabel(/^Offline validity/).fill(job.offlineMinutes);
  await dialog.getByLabel('Reason').fill(job.reason);
  return dialog;
}

/** Approve then publish the latest revision of a job as the signed-in reviewer. */
export async function approveAndPublish(page: Page, slug: string): Promise<void> {
  await page.getByRole('button', { name: `Approve: ${slug}` }).click();
  await actAndConfirm(page, `E2E: review ${slug}`, { confirmLabel: 'Approve' });
  await expect(row(page, slug)).toContainText('Approved');
  await page.getByRole('button', { name: `Publish: ${slug}` }).click();
  await actAndConfirm(page, `E2E: publish ${slug}`, { confirmLabel: 'Publish' });
  await expect(row(page, slug)).toContainText('Published');
}
