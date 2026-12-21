import { defineConfig } from '@playwright/test';

const baseURL = 'http://127.0.0.1:4176';

export default defineConfig({
  testDir: './tests',
  timeout: 15_000,
  use: { baseURL, actionTimeout: 5_000 },
  webServer: {
    command: 'npm run dev -- --host 127.0.0.1 --port 4176 --strictPort',
    url: baseURL,
  },
});
