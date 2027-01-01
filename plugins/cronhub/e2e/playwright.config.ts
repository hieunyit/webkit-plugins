import { defineConfig } from '@playwright/test';

// E2E against the real Compose stack started by scripts/e2e.sh. The stack uses
// throwaway TLS certificates, so the browser ignores certificate errors; the
// runner verifies the server chain for real.
export default defineConfig({
  testDir: './tests',
  globalSetup: './global-setup.ts',
  testMatch: /.*\.spec\.ts/,
  outputDir: './test-results',
  timeout: 60_000,
  // The install E2E (E2E_INSTALL=1) runs apt and dnf in containers: bound the whole run below the CI job's timeout.
  globalTimeout: process.env.E2E_INSTALL ? 50 * 60_000 : 0,
  expect: { timeout: 15_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]] : [['list']],
  use: {
    baseURL: process.env.E2E_BASE_URL ?? 'https://localhost:29443',
    locale: 'en-US',
    ignoreHTTPSErrors: true,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
});
