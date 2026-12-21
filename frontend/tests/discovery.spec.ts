import { expect, test } from '@playwright/test';

test('discovery, filtering, and preview send only static asset reads', async ({ page }) => {
  const writes: string[] = [];
  const dataRequests: string[] = [];
  page.on('request', request => {
    if (!['GET', 'HEAD'].includes(request.method())) writes.push(request.method());
    if (['xhr', 'fetch'].includes(request.resourceType())) dataRequests.push(request.url());
  });

  await page.goto('/cronhub/jobs');
  await expect(page.getByText('Loading records…')).toBeVisible();
  await page.getByText('Filters', { exact: true }).click();
  await page.getByLabel('Status', { exact: true }).selectOption('enabled');
  await page.getByLabel('Next run from (UTC)').fill('2026-10-21');
  await expect(page.getByRole('link', { name: 'Monthly index' })).toHaveCount(0);
  await page.getByRole('link', { name: 'Daily summary' }).click();
  await expect(page).toHaveURL(/jobs\/daily-summary\?jobs-status=enabled&jobs-from=2026-10-21/);
  await expect(page.getByRole('definition').filter({ hasText: 'summary@2' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Recent executions' })).toBeVisible();
  await page.getByRole('link', { name: 'Back to Jobs' }).click();
  await expect(page.getByLabel('Status', { exact: true })).toHaveValue('enabled');

  await page.getByRole('link', { name: 'Runners' }).click();
  await expect(page.getByRole('table').getByText('Offline', { exact: true })).toBeVisible();
  await expect(page.getByRole('table').getByText('No contact reported', { exact: true })).toBeVisible();

  await page.getByRole('link', { name: 'Discovered schedules' }).click();
  await expect(page.getByRole('status')).toHaveText('Page 1 of 2');
  await page.getByRole('button', { name: 'Next', exact: true }).click();
  await page.getByRole('link', { name: 'Legacy report' }).click();
  await expect(page.getByText('Prediction evidence is unavailable for this schedule.')).toBeVisible();
  await page.getByRole('link', { name: 'Back to discovered schedules' }).click();
  await expect(page.getByRole('status')).toHaveText('Page 2 of 2');
  await page.getByRole('button', { name: 'Previous' }).click();
  await page.getByText('Filters', { exact: true }).click();
  await page.getByLabel('Source', { exact: true }).selectOption('system');

  await page.getByRole('link', { name: 'Daily summary' }).click();
  await expect(page).toHaveURL(/schedules\/daily-summary-nyc/);
  await expect(page.getByText('Predictions differ')).toBeVisible();
  await expect(page.getByRole('row').nth(10)).toContainText('Different');
  await expect(page.getByRole('row')).toHaveCount(11);
  await expect(page.getByText('Observation only')).toBeVisible();
  await expect(page.getByText('Current revision')).toHaveCount(0);
  await expect(page.getByRole('button', { name: /publish|run|cancel|edit|delete/i })).toHaveCount(0);
  expect(writes).toEqual([]);
  expect(dataRequests).toEqual([]);
});

test('empty, error with retry, and denied load states', async ({ page }) => {
  await page.goto('/cronhub/jobs?demo=empty');
  await expect(page.getByRole('status')).toHaveText('No records are available.');
  await page.goto('/cronhub/runners?demo=error');
  await expect(page.getByRole('alert')).toHaveText('Records could not be loaded.');
  await page.getByRole('button', { name: 'Try again' }).click();
  await expect(page.getByRole('table').getByText('demo-hcm-01', { exact: true })).toBeVisible();
  await page.goto('/cronhub/jobs?demo=denied');
  await expect(page.getByRole('alert')).toHaveText('You do not have permission to view CronHub records.');
  await expect(page.getByRole('button', { name: 'Try again' })).toHaveCount(0);
});

test('Vietnamese, narrow viewport, and keyboard navigation', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 740 });
  await page.goto('/cronhub/jobs?lang=vi');
  await expect(page.locator('html')).toHaveAttribute('lang', 'vi');
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'Đến nội dung chính' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
  await expect(page.getByRole('table')).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Daily summary' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  await page.getByRole('link', { name: 'Lịch phát hiện' }).click();
  await page.getByRole('link', { name: 'Monthly index' }).click();
  await expect(page.getByText('Có ít hơn 10 mốc')).toBeVisible();
  await page.getByLabel('Ngôn ngữ').selectOption('en');
  await expect(page.getByText('Fewer than 10 occurrences')).toBeVisible();
  await expect(page).toHaveURL(/lang=en/);
});
