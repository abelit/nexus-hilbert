import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  workers: 1,
  timeout: 45_000,
  expect: { timeout: 10_000 },
  testMatch: /alert-cases-recovery\.spec\.ts/,
  outputDir: '../output/playwright/alert-cases-results',
  reporter: [['list']],
  use: {
    baseURL: process.env.ALERT_CASES_E2E_BASE_URL || 'http://127.0.0.1:4173',
    channel: process.env.E2E_BROWSER_CHANNEL || 'chrome',
    ignoreHTTPSErrors: true,
    screenshot: 'only-on-failure',
  },
  projects: [{ name: 'alert-cases', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: 'npm run preview -- --host 127.0.0.1 --port 4173',
    url: 'http://127.0.0.1:4173',
    reuseExistingServer: true,
    timeout: 30_000,
  },
});
