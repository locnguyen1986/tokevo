import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { TanStackRouterVite } from "@tanstack/router-plugin/vite";
import path from "node:path";
import { isAuthPage } from "./tooling/auth-pages";
import { installerDefaults } from "./tooling/installer-defaults";

const trailingHashPattern = /-[A-Za-z0-9_-]{8,}$/;

function createStableFileNameFactory(defaultExt: string) {
  const seen = new Map<string, number>();

  return (baseName: string, ext = defaultExt) => {
    const normalizedBaseName = baseName.replace(trailingHashPattern, "");
    const key = `${normalizedBaseName}${ext}`;
    const nextIndex = (seen.get(key) ?? 0) + 1;

    seen.set(key, nextIndex);

    return nextIndex === 1
      ? `assets/${normalizedBaseName}${ext}`
      : `assets/${normalizedBaseName}-${nextIndex}${ext}`;
  };
}

// https://vite.dev/config/
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const isDevDeployment = env.ENVIRONMENT === "dev";

  // Dev proxy user ID for local development without auth gateway
  const devUserId = env.DEV_PROXY_USER_ID || "";
  const createDevJsFileName = createStableFileNameFactory(".js");
  const createDevAssetFileName = createStableFileNameFactory("");

  return {
    plugins: [
      installerDefaults(env.TOKEVO_INSTALLER_RELEASES_URL, {
        band: env.TOKEVO_INSTALLER_BAND,
        apiUrl: env.TOKEVO_INSTALLER_API_URL,
      }),
      // Route components load lazily. A route file must export only `Route`
      // and import types with `import type`: any other export, or an import
      // left holding only an inline `type` specifier once the component is
      // split out, pins that code in the entry chunk. Dev deployments still
      // inline every chunk (build options below).
      TanStackRouterVite({ target: "react", autoCodeSplitting: true }),
      react(),
      tailwindcss(),
    ],
    resolve: {
      alias: {
        "@": path.resolve(__dirname, "./src"),
        "@interfaces": path.resolve(__dirname, "./src/interfaces"),
      },
      dedupe: ["react", "react-dom"],
    },
    // Proxy API calls through Vite to avoid CORS in local dev
    server: {
      proxy: {
        // Auth-header injecting proxy for local dev (no auth gateway)
        ...(devUserId
          ? {
              "/api-dev": {
                target: "http://localhost:8080",
                changeOrigin: true,
                rewrite: (p: string) => p.replace(/^\/api-dev/, ""),
                configure: (proxy: any) => {
                  proxy.on("proxyReq", (proxyReq: any) => {
                    proxyReq.removeHeader("Authorization");
                    proxyReq.setHeader("X-User-ID", devUserId);
                    proxyReq.setHeader("X-User-Subject", devUserId);
                    proxyReq.setHeader("X-Auth-Method", "apikey");
                  });
                },
              },
            }
          : {}),
        // Transparent proxies so JWT-auth dev sessions avoid CORS
        "/v1/": { target: "http://localhost:8080", changeOrigin: true },
        "/auth/": {
          target: "http://localhost:8080",
          changeOrigin: true,
          // Some /auth/ paths are pages of this app, not backend endpoints.
          bypass: (req: { url?: string }) => {
            if (isAuthPage(req.url)) return req.url;
          },
        },
      },
    },
    build: isDevDeployment
      ? {
          // Stable asset paths avoid mixed-version 404s during rolling dev deploys.
          cssCodeSplit: false,
          rollupOptions: {
            output: {
              inlineDynamicImports: true,
              entryFileNames: (chunkInfo) => createDevJsFileName(chunkInfo.name),
              chunkFileNames: (chunkInfo) => createDevJsFileName(chunkInfo.name),
              assetFileNames: (assetInfo) => {
                const originalName = assetInfo.names?.[0] ?? assetInfo.name ?? "asset";
                const parsedName = path.parse(originalName);
                if (parsedName.ext === ".css") {
                  return "assets/style.css";
                }
                return createDevAssetFileName(parsedName.name, parsedName.ext);
              },
            },
          },
        }
      : undefined,
    define: {
      TOKEVO_API_BASE_URL: JSON.stringify(env.TOKEVO_API_BASE_URL),
      VITE_REPORT_ISSUE_URL: JSON.stringify(env.VITE_REPORT_ISSUE_URL || "/"),
      // The payment provider origins the billing screen may navigate to.
      // Comma-separated; empty falls back to the deployment's provider default
      // in billing-service.ts. It is configuration rather than a constant so a
      // provider or region change is an operator edit, not a code change that
      // tempts somebody to remove the check.
      TOKEVO_CHECKOUT_ORIGINS: JSON.stringify(env.TOKEVO_CHECKOUT_ORIGINS || ""),
      // Which card-entry adapter this build carries. "real" is
      // Stripe.js; "stub" is the dev/CI adapter that talks to the fake Stripe
      // server and is selected ONLY when the variable is literally "stub" — any
      // other value, including unset, is the real one. The comparison is a
      // constant after replacement, so a production bundle carries no stub code.
      TOKEVO_STRIPE_ADAPTER: JSON.stringify(
        env.TOKEVO_STRIPE_ADAPTER === "stub" ? "stub" : "real",
      ),
      // Where the stub adapter's fake provider lives. Meaningless to the real
      // adapter; empty by default.
      TOKEVO_FAKESTRIPE_URL: JSON.stringify(env.TOKEVO_FAKESTRIPE_URL || ""),
      // The second fake provider the stub adapter talks to for Airwallex rows.
      TOKEVO_FAKEAIRWALLEX_URL: JSON.stringify(env.TOKEVO_FAKEAIRWALLEX_URL || ""),
      // The currency and the purchase limits are not here: they come from
      // `GET /v1/billing/credits`. A build-time copy would go stale silently.
      //
      // TOKEVO_CHECKOUT_ORIGINS is here because it is not a display setting. It
      // is the allow-list that stops a checkout redirect from becoming an open
      // redirect out of an authenticated origin, and a value the backend could
      // change at will is exactly what it must not be.
    },
  };
});
