import { defineConfig, devices } from '@playwright/test';
import { BASE_URL, isLocalTarget } from './tests/fixtures';

export default defineConfig({
  testDir: './tests',
  timeout: 120_000,
  expect: { timeout: 15_000 },
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['list'], ['github']] : [['list']],
  outputDir: '../todos/screenshots/qa',
  use: {
    ...devices['Desktop Chrome'],
    baseURL: BASE_URL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    launchOptions: { executablePath: process.env.QA_CHROMIUM || undefined },
    ignoreHTTPSErrors: isLocalTarget(BASE_URL),
  },
  projects: [
    { name: 'setup', testMatch: /seed\.spec\.ts/ },
    {
      name: 'chromium',
      testIgnore: /seed\.spec\.ts/,
      dependencies: ['setup'],
    },
  ],
});
