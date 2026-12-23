import { defineConfig, devices } from '@playwright/test';
import { BASE_URL, isLocalTarget } from './tests/fixtures';

export default defineConfig({
  testDir: './customer-ux',
  timeout: 120_000,
  expect: { timeout: 15_000 },
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: [['list']],
  outputDir: '../todos/screenshots/customer-ux',
  use: {
    ...devices['Desktop Chrome'],
    baseURL: BASE_URL,
    trace: 'off',
    screenshot: 'only-on-failure',
    ignoreHTTPSErrors: isLocalTarget(BASE_URL),
  },
});
