/// <reference types="vitest/config" />
import { defineConfig } from "vitest/config";
import path from "node:path";

export default defineConfig({
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
      "@interfaces": path.resolve(__dirname, "./src/interfaces"),
    },
  },
  define: {
    TOKEVO_API_BASE_URL: JSON.stringify("/"),
    VITE_REPORT_ISSUE_URL: JSON.stringify("/"),
    TOKEVO_CHECKOUT_ORIGINS: JSON.stringify(""),
    TOKEVO_STRIPE_ADAPTER: JSON.stringify("real"),
    TOKEVO_FAKESTRIPE_URL: JSON.stringify(""),
  },
  test: {
    include: ["src/**/*.test.{ts,tsx}", "tooling/**/*.test.ts"],
    exclude: ["src/routes/**", "node_modules/**", "dist/**"],
  },
});
