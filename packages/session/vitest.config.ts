import { defineConfig } from "vitest/config";

export default defineConfig({
  define: { TOKEVO_API_BASE_URL: JSON.stringify("/") },
  test: { include: ["src/**/*.test.ts"] },
});
