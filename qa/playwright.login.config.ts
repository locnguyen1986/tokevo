import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./login",
  timeout: 30_000,
  workers: 1,
  reporter: "list",
  outputDir: "../todos/screenshots/login-results",
  use: { baseURL: "http://127.0.0.1:3147", launchOptions: { executablePath: process.env.QA_CHROMIUM || undefined }, viewport: { width: 1440, height: 1000 } },
  webServer: {
    command: "pnpm --dir ../tokevo-web exec vite --host 127.0.0.1 --port 3147 --strictPort",
    url: "http://127.0.0.1:3147",
    reuseExistingServer: false,
    env: { TOKEVO_API_BASE_URL: "/" },
  },
});
