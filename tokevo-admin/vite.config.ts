import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { TanStackRouterVite } from "@tanstack/router-plugin/vite";
import path from "node:path";

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");

  return {
    plugins: [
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
    define: {
      TOKEVO_API_BASE_URL: JSON.stringify(
        env.TOKEVO_API_BASE_URL || "http://localhost:8080/",
      ),
    },
    server: { port: 3003 },
    preview: { port: 3003 },
    build: {
      outDir: "dist",
      sourcemap: false,
    },
  };
});
