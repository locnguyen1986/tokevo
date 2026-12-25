import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './install',
  testIgnore: /billing\//,
  timeout: 90_000,
  expect: { timeout: 15_000 },
  workers: 1,
  retries: 0,
  globalSetup: './install/setup.ts',
  reporter: process.env.CI ? [['list'], ['github']] : [['list']],
  outputDir: '../todos/screenshots/install',
  use: {
    ...devices['Desktop Chrome'],
    baseURL: process.env.QA_BASE_URL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    launchOptions: { executablePath: process.env.QA_CHROMIUM || undefined },
  },
});
