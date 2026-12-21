import { expect, test } from '@playwright/test';

test('draft comparison stays local and revision history stays immutable', async ({ page }) => {
  const dataRequests: string[] = [];
  page.on('request', req => {
    if (!['GET', 'HEAD'].includes(req.method()) || ['xhr', 'fetch'].includes(req.resourceType())) {
      dataRequests.push(req.url());
    }
  });
  await page.goto('/cronhub/jobs/daily-summary?jobs-status=enabled');
  await expect(page.getByText('Changes requested')).toBeVisible();
  await page.getByLabel('Choose a revision').selectOption('r3');
  await expect(page.getByText('Approved', { exact: true })).toBeVisible();
  await expect(page.getByText('demo-reviewer', { exact: false })).toBeVisible();

  const summary = page.getByText('Draft preview (demo)', { exact: true });
  await summary.focus();
  await page.keyboard.press('Enter');
  const editor = page.locator('form');
  await editor.getByLabel('Schedule', { exact: true }).fill('30 6 * * *');
  await editor.getByLabel('Approved catalog item').selectOption('snapshot@1');
  await editor.getByRole('checkbox', { name: /demo-nyc-01/ }).uncheck();
  await editor.getByRole('button', { name: 'Compare draft preview' }).press('Enter');
  const preview = page.getByRole('status').filter({ hasText: 'Preview compared with published revision' });
  await expect(preview).toContainText('30 6 * * *');
  await expect(preview).toContainText('snapshot@1');
  await expect(preview).toContainText('Published demo-nyc-01, demo-hcm-01');
  await expect(page.getByLabel('Choose a revision')).toHaveValue('r3');
  await expect(page.getByRole('button', { name: /^publish$|^run now$|^approve$/i })).toHaveCount(0);

  await page.reload();
  await expect(page.locator('form').getByLabel('Schedule', { exact: true })).toHaveValue('0 6 * * *');
  await expect(page.getByRole('link', { name: 'Back to Jobs' })).toHaveAttribute('href', '/cronhub/jobs?jobs-status=enabled');
  expect(dataRequests).toEqual([]);
});

test('execution target, attempts, and log status remain distinct on mobile in Vietnamese', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 740 });
  await page.goto('/cronhub/executions/demo-042?lang=vi');
  await expect(page.getByRole('heading', { name: 'Lượt thực thi demo-042' })).toBeVisible();
  const nyc = page.locator('summary').filter({ hasText: 'demo-nyc-01' });
  await nyc.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByText('Máy có thể đã bắt đầu.', { exact: false })).toBeVisible();
  await expect(page.getByText('Đang chờ', { exact: true })).toBeVisible();
  await page.locator('summary').filter({ hasText: 'demo-hcm-01' }).click();
  await expect(page.getByRole('heading', { name: 'Lần thử 2' })).toBeVisible();
  await expect(page.getByText('Hạn chế truy cập', { exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  await page.getByLabel('Ngôn ngữ').selectOption('en');
  await expect(page.getByText('Restricted', { exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Back to Executions' }).click();
  await page.getByText('Filters', { exact: true }).click();
  await page.getByLabel('Status', { exact: true }).selectOption('partial');
  await page.getByRole('link', { name: 'Daily summary' }).click();
  await page.locator('summary').filter({ hasText: 'demo-nyc-01' }).click();
  await expect(page.getByText('The runner rejected the task before starting.')).toBeVisible();
  await expect(page).toHaveURL(/demo-041.*executions-status=partial/);
});
