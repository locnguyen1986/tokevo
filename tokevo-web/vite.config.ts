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

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const isDevDeployment = env.ENVIRONMENT === "dev";

  const devUserId = env.DEV_PROXY_USER_ID || "";
  const createDevJsFileName = createStableFileNameFactory(".js");
  const createDevAssetFileName = createStableFileNameFactory("");

  return {
    plugins: [
      installerDefaults(env.TOKEVO_INSTALLER_RELEASES_URL, {
        band: env.TOKEVO_INSTALLER_BAND,
        apiUrl: env.TOKEVO_INSTALLER_API_URL,
      }),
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
    server: {
      proxy: {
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
        "/v1/": { target: "http://localhost:8080", changeOrigin: true },
        "/auth/": {
          target: "http://localhost:8080",
          changeOrigin: true,
          bypass: (req: { url?: string }) => {
            if (isAuthPage(req.url)) return req.url;
          },
        },
      },
    },
    build: isDevDeployment
      ? {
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
      TOKEVO_CHECKOUT_ORIGINS: JSON.stringify(env.TOKEVO_CHECKOUT_ORIGINS || ""),
      TOKEVO_STRIPE_ADAPTER: JSON.stringify(
        env.TOKEVO_STRIPE_ADAPTER === "stub" ? "stub" : "real",
      ),
      TOKEVO_FAKESTRIPE_URL: JSON.stringify(env.TOKEVO_FAKESTRIPE_URL || ""),
      TOKEVO_FAKEAIRWALLEX_URL: JSON.stringify(env.TOKEVO_FAKEAIRWALLEX_URL || ""),
    },
  };
});
