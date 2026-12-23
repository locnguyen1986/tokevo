#!/usr/bin/env node

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { config, launchBrowser, openPage, shot, writeRecord } from "./lib.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const ALL = ["billing-nav", "topup", "cards", "auto-topup", "parked-deposit"];
const requested = process.argv.slice(2).filter((a) => !a.startsWith("-"));
const specs = requested.length ? requested : ALL;

for (const spec of specs) {
  if (!ALL.includes(spec)) {
    console.error(`unknown spec "${spec}". Known: ${ALL.join(", ")}`);
    process.exit(2);
  }
}

fs.mkdirSync(config.outDir, { recursive: true });
console.log(`e2e: web=${config.webUrl} gateway=${config.gatewayUrl} browser=${config.browser}`);
console.log(`e2e: output → ${config.outDir}`);

const browser = await launchBrowser();
const summary = [];
let failed = 0;

for (const spec of specs) {
  const started = Date.now();
  const { page, record } = await openPage(browser);
  let status = "passed";
  let error = null;
  try {
    const mod = await import(pathToFileURL(path.join(here, "specs", `${spec}.mjs`)).href);
    await mod.default({ page, record, spec });
  } catch (err) {
    status = "failed";
    failed++;
    error = err instanceof Error ? (err.stack ?? err.message) : String(err);
    try {
      await shot(page, spec, "zz-failure");
    } catch {
    }
  } finally {
    writeRecord(spec, record, { status, error, url: page.url(), durationMs: Date.now() - started });
    await page.close().catch(() => {});
  }
  const line = `${status === "passed" ? "PASS" : "FAIL"}  ${spec}  (${Date.now() - started}ms)`;
  console.log(line);
  if (error) console.log(error.split("\n").map((l) => `      ${l}`).join("\n"));
  summary.push({ spec, status, error, durationMs: Date.now() - started });
}

fs.writeFileSync(path.join(config.outDir, "summary.json"), JSON.stringify(summary, null, 2));

if (config.browser === "cdp") await browser.disconnect();
else await browser.close();

process.exit(failed ? 1 : 0);
