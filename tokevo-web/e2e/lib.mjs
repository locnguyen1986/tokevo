import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const config = {
  webUrl: (process.env.E2E_WEB_URL || "http://localhost:3001").replace(/\/+$/, ""),
  gatewayUrl: (process.env.E2E_GATEWAY_URL || "http://localhost:8080").replace(/\/+$/, ""),
  fakeStripeUrl: (process.env.E2E_FAKESTRIPE_URL || "http://localhost:12111").replace(/\/+$/, ""),
  browser: process.env.E2E_BROWSER || "headless",
  cdpUrl: process.env.E2E_CDP_URL || "http://127.0.0.1:9222",
  chromePath: process.env.E2E_CHROME_PATH || undefined,
  outDir:
    process.env.E2E_OUT ||
    path.join(
      path.dirname(fileURLToPath(import.meta.url)),
      "out",
      new Date().toISOString().replace(/[:.]/g, "-"),
    ),
  timeoutMs: Number(process.env.E2E_TIMEOUT_MS || 30_000),
};

export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

export class SpecError extends Error {}

export function assert(condition, message) {
  if (!condition) throw new SpecError(message);
}

export async function launchBrowser() {
  const puppeteer = (await import("puppeteer")).default;
  if (config.browser === "cdp") {
    return puppeteer.connect({
      browserURL: config.cdpUrl,
      defaultViewport: { width: 1280, height: 900 },
    });
  }
  try {
    return await puppeteer.launch({
      headless: true,
      executablePath: config.chromePath,
      defaultViewport: { width: 1280, height: 900 },
      args: ["--no-sandbox", "--disable-dev-shm-usage"],
    });
  } catch (err) {
    if (/Could not find Chrome|executablePath/i.test(String(err?.message))) {
      throw new Error(
        "Puppeteer's Chromium is not installed (pnpm blocks the download script by " +
          "default). Run `pnpm -C tokevo-web exec puppeteer browsers install chrome`, " +
          "or set E2E_CHROME_PATH to a Chrome binary, or use E2E_BROWSER=cdp.\n" +
          err.message,
      );
    }
    throw err;
  }
}

export async function openPage(browser) {
  const page = await browser.newPage();
  const record = { consoleErrors: [], pageErrors: [], requestFailures: [], httpErrors: [] };
  page.on("console", (msg) => {
    if (msg.type() === "error") record.consoleErrors.push(msg.text());
  });
  page.on("pageerror", (err) => record.pageErrors.push(String(err?.message ?? err)));
  page.on("requestfailed", (req) =>
    record.requestFailures.push(`${req.method()} ${req.url()} — ${req.failure()?.errorText ?? "failed"}`),
  );
  page.on("response", (res) => {
    if (res.status() >= 400) {
      record.httpErrors.push(`${res.status()} ${res.request().method()} ${res.url()}`);
    }
  });
  return { page, record };
}

export function outPath(spec, name) {
  const dir = path.join(config.outDir, spec);
  fs.mkdirSync(dir, { recursive: true });
  return path.join(dir, name);
}

export async function shot(page, spec, name) {
  const file = outPath(spec, `${name}.png`);
  await page.screenshot({ path: file, fullPage: true });
  return file;
}

export function writeRecord(spec, record, extra = {}) {
  fs.writeFileSync(outPath(spec, "record.json"), JSON.stringify({ ...record, ...extra }, null, 2));
}

export function decodeJwt(token) {
  const [, payload] = token.split(".");
  return JSON.parse(Buffer.from(payload.replace(/-/g, "+").replace(/_/g, "/"), "base64").toString("utf8"));
}

export async function previewLogin() {
  const res = await fetch(`${config.gatewayUrl}/auth/preview-login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
  });
  if (!res.ok) throw new Error(`preview-login failed: ${res.status} ${await res.text()}`);
  return res.json();
}

export async function bootstrapSession(page) {
  await page.goto(`${config.webUrl}/account`, { waitUntil: "domcontentloaded" });
  const authed = await waitFor(page, () => isAuthenticated(page), 8_000).catch(() => false);
  if (authed) return readToken(page);

  const tokens = await previewLogin();
  const claims = decodeJwt(tokens.access_token);
  const state = {
    state: {
      user: {
        id: String(claims.sub ?? claims.user_id ?? ""),
        name: claims.name ?? claims.preferred_username ?? "Preview user",
        email: claims.email ?? "",
        avatar: claims.picture,
        pro: false,
      },
      isAuthenticated: true,
      accessToken: tokens.access_token,
      refreshToken: tokens.refresh_token,
      isImpersonating: false,
      originalAdmin: null,
    },
    version: 0,
  };
  await page.evaluate((value) => {
    window.localStorage.setItem("auth-storage", JSON.stringify(value));
  }, state);
  await page.goto(`${config.webUrl}/account`, { waitUntil: "domcontentloaded" });
  assert(await waitFor(page, () => isAuthenticated(page), 10_000), "the seeded session was not accepted");
  return readToken(page);
}

async function isAuthenticated(page) {
  return page.evaluate(() => {
    try {
      const raw = window.localStorage.getItem("auth-storage");
      if (!raw) return false;
      const parsed = JSON.parse(raw);
      return Boolean(parsed?.state?.isAuthenticated && parsed?.state?.accessToken);
    } catch {
      return false;
    }
  });
}

export async function readToken(page) {
  return page.evaluate(() => {
    const parsed = JSON.parse(window.localStorage.getItem("auth-storage") || "{}");
    return parsed?.state?.accessToken ?? null;
  });
}

export async function waitFor(page, predicate, timeoutMs = config.timeoutMs, everyMs = 250) {
  const deadline = Date.now() + timeoutMs;
  let last;
  while (Date.now() < deadline) {
    last = await predicate(page);
    if (last) return last;
    await sleep(everyMs);
  }
  return false;
}

export async function waitForText(page, needle, timeoutMs = config.timeoutMs) {
  const found = await waitFor(
    page,
    async (p) => (await p.evaluate(() => document.body?.innerText ?? "")).includes(needle),
    timeoutMs,
  );
  assert(found, `expected to see "${needle}" on ${page.url()}`);
}

export async function pageText(page) {
  return page.evaluate(() => document.body?.innerText ?? "");
}

export async function clickTestId(page, id) {
  const sel = `[data-testid="${id}"]`;
  await page.waitForSelector(sel, { timeout: config.timeoutMs, visible: true });
  await page.click(sel);
}

export async function typeTestId(page, id, value) {
  const sel = `[data-testid="${id}"]`;
  await page.waitForSelector(sel, { timeout: config.timeoutMs, visible: true });
  await page.focus(sel);
  await page.$eval(sel, (el) => el.select?.());
  await page.keyboard.press("Backspace");
  await page.type(sel, value);
  const got = await page.$eval(sel, (el) => el.value);
  if (got !== value) {
    throw new Error(`typing into ${id} produced ${JSON.stringify(got)}, expected ${JSON.stringify(value)}`);
  }
}

export async function api(token, method, pathname, body) {
  const res = await fetch(`${config.gatewayUrl}${pathname}`, {
    method,
    headers: {
      Authorization: `Bearer ${token}`,
      "Content-Type": "application/json",
      ...(body?.client_operation_key ? { "Idempotency-Key": body.client_operation_key } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  let json = null;
  try {
    json = text ? JSON.parse(text) : null;
  } catch {
    json = null;
  }
  return { status: res.status, ok: res.ok, body: json, text };
}

export async function resetWallet(token) {
  const rule = await api(token, "GET", "/v1/billing/auto-topup");
  if (rule.ok && rule.body?.enabled) {
    await api(token, "PUT", "/v1/billing/auto-topup", {
      enabled: false,
      threshold: "0",
      amount: "0",
    });
  }
  const cards = await api(token, "GET", "/v1/billing/payment-methods");
  for (const card of cards.body?.payment_methods ?? []) {
    await api(token, "DELETE", `/v1/billing/payment-methods/${card.payment_method_id}`);
  }
  const after = await api(token, "GET", "/v1/billing/payment-methods");
  const left = after.body?.payment_methods ?? [];
  if (left.length) {
    throw new Error(`resetWallet left ${left.length} saved card(s) behind`);
  }
}

export function addDecimal(a, b) {
  const scale = Math.max(fracLen(a), fracLen(b));
  const toMinor = (v) => {
    const [i, f = ""] = v.split(".");
    return BigInt(i + f.padEnd(scale, "0"));
  };
  const sum = toMinor(a) + toMinor(b);
  const digits = sum.toString().padStart(scale + 1, "0");
  return scale === 0 ? digits : `${digits.slice(0, -scale)}.${digits.slice(-scale)}`;
}

export function compareDecimal(a, b) {
  const scale = Math.max(fracLen(a), fracLen(b));
  const toMinor = (v) => {
    const [i, f = ""] = v.split(".");
    return BigInt(i + f.padEnd(scale, "0"));
  };
  const x = toMinor(a);
  const y = toMinor(b);
  return x === y ? 0 : x < y ? -1 : 1;
}

function fracLen(v) {
  const i = v.indexOf(".");
  return i < 0 ? 0 : v.length - i - 1;
}

export async function fillStubCard(page) {
  await typeTestId(page, "stub-card-number", "4242424242424242");
  await typeTestId(page, "stub-card-exp-month", "12");
  await typeTestId(page, "stub-card-exp-year", "2032");
  await typeTestId(page, "stub-card-cvc", "123");
}
