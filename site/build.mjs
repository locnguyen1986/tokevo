// Builds the documentation as static files and puts it next to the front page:
// dist/ is the front page, dist/docs/ the documentation.
import { execSync } from "node:child_process";
import { cpSync, existsSync, readdirSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const site = dirname(fileURLToPath(import.meta.url));
const root = join(site, "..");
const docs = join(root, "tokevo-docs");
const dist = join(site, "dist");
const origin = "https://tokevo.dev";

if (!existsSync(join(docs, "node_modules"))) {
  execSync("pnpm install --frozen-lockfile --filter @tokevo/docs", { cwd: root, stdio: "inherit" });
}
execSync("pnpm --filter @tokevo/docs build", {
  cwd: root,
  stdio: "inherit",
  env: {
    ...process.env,
    BUILD_MODE: "export",
    NEXT_PUBLIC_MAIN_SITE_URL: origin,
    NEXT_PUBLIC_GITHUB_REPO: "locnguyen1986/tokevo",
  },
});

rmSync(dist, { recursive: true, force: true });
cpSync(join(site, "public"), dist, { recursive: true });
cpSync(join(docs, "out"), join(dist, "docs"), { recursive: true });

// On Windows, Next.js writes some navigation data as "__next.x/__PAGE__.txt",
// but the browser asks for "__next.x.__PAGE__.txt". Use the flat name everywhere.
function flatten(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue;
    const path = join(dir, entry.name);
    flatten(path);
    if (!entry.name.startsWith("__next.")) continue;
    for (const file of readdirSync(path)) renameSync(join(path, file), `${path}.${file}`);
    rmSync(path, { recursive: true });
  }
}
flatten(join(dist, "docs"));

const pages = readdirSync(join(docs, "content/docs"), { recursive: true })
  .map((file) => file.replaceAll("\\", "/"))
  .filter((file) => file.endsWith(".mdx") && file !== "index.mdx")
  .map((file) => `/docs/${file.replace(/(\/index)?\.mdx$/, "")}`)
  .sort();
const urls = ["/", ...pages].map((path) => `  <url><loc>${origin}${path}</loc></url>`).join("\n");
writeFileSync(
  join(dist, "sitemap.xml"),
  `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls}\n</urlset>\n`,
);
