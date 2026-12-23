import { defineConfig } from "vitest/config";
import path from "node:path";

// Standalone Vitest config, mirroring tokevo-web's, and kept separate from
// vite.config.ts so the build pipeline is untouched. The default environment is
// `node`; a suite that renders components starts with
// `// @vitest-environment jsdom`.
export default defineConfig({
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
      "@interfaces": path.resolve(__dirname, "./src/interfaces"),
    },
  },
  // Build-time globals injected by vite's `define` in vite.config.ts. Mirror
  // the ones modules read at import time so importing them under Vitest does
  // not throw ReferenceError.
  define: {
    TOKEVO_API_BASE_URL: JSON.stringify("/"),
  },
  test: {
    include: ["src/**/*.test.{ts,tsx}"],
    exclude: ["node_modules/**", "dist/**"],
  },
});
