import { execFile } from "node:child_process";
import { promisify } from "node:util";

import {
  api,
  assert,
  bootstrapSession,
  config,
  pageText,
  shot,
  waitFor,
  waitForText,
} from "../lib.mjs";

const run = promisify(execFile);

const DB_CONTAINER = process.env.E2E_DB_CONTAINER || "tokevo-api-db-1";
const DB_USER = process.env.E2E_DB_USER || "tokevo";
const DB_NAME = process.env.E2E_DB_NAME || "tokevo";
const DB_SCHEMA = process.env.TOKEVO_BILLING_DB_SCHEMA || "tokevo_billing";

async function psql(sql) {
  const { stdout } = await run(
    "docker",
    ["exec", DB_CONTAINER, "psql", "-U", DB_USER, "-d", DB_NAME, "-v", "ON_ERROR_STOP=1", "-tAc", sql],
    { env: { ...process.env, MSYS_NO_PATHCONV: "1" } },
  );
  return stdout.trim();
}

export default async function parkedDeposit({ page, spec, record }) {
  const token = await bootstrapSession(page);

  const key = `e2e-parked-${Date.now()}`;
  const created = await api(token, "POST", "/v1/billing/deposits", {
    client_operation_key: key,
    amount: "10.00",
    currency: "USD",
    mode: "checkout",
  });
  assert(created.ok, `could not create the deposit to park: ${created.status} ${created.text}`);
  const depositId = created.body?.deposit_id;
  assert(depositId, "the create answered without a deposit_id");

  let out;
  try {
    out = await psql(
      `update ${DB_SCHEMA}.deposits set parked_at = now() - interval '3 days 2 hours', ` +
        `park_reason = 'e2e: sweep retries exhausted' where deposit_id = '${depositId}' ` +
        `returning deposit_id`,
    );
  } catch (err) {
    throw new Error(
      `could not park a deposit through the compose database (container ` +
        `"${DB_CONTAINER}", schema "${DB_SCHEMA}"): ${err.message}\n` +
        "Set E2E_DB_CONTAINER / TOKEVO_BILLING_DB_SCHEMA if this stack names them differently.",
    );
  }
  assert(
    out.includes(depositId),
    `the park UPDATE matched no row for ${depositId} — it returned ${JSON.stringify(out)}`,
  );

  const dto = await api(token, "GET", `/v1/billing/deposits/${depositId}`);
  assert(dto.ok, `could not re-read the parked deposit: ${dto.status}`);
  assert(
    dto.body?.needs_attention === true,
    `the service did not report the park: needs_attention=${JSON.stringify(dto.body?.needs_attention)}`,
  );
  assert(
    typeof dto.body?.needs_attention_since === "string",
    "the service reported a park with no timestamp, so the page can state no age",
  );

  await page.goto(`${config.webUrl}/settings/billing`, { waitUntil: "domcontentloaded" });
  await waitForText(page, "Billing");

  const badge = await waitFor(
    page,
    (p) => p.$(`[data-deposit-id="${depositId}"] [data-testid="deposit-needs-attention"]`),
    20_000,
  );
  assert(
    badge,
    "the parked purchase rendered with no 'needs attention' badge — it is indistinguishable " +
      "from a pending one, which is the defect this spec exists for",
  );
  await page.$eval(`[data-deposit-id="${depositId}"]`, (el) =>
    el.scrollIntoView({ block: "center" }),
  );
  await shot(page, spec, "01-history-row");

  const rowText = await page.$eval(
    `[data-deposit-id="${depositId}"]`,
    (el) => el.textContent ?? "",
  );
  assert(
    /not progressing automatically/i.test(rowText),
    `the row carried no explanation of the park: ${JSON.stringify(rowText.slice(0, 300))}`,
  );
  assert(
    /3 days/.test(rowText),
    `the row did not say how long it has been waiting: ${JSON.stringify(rowText.slice(0, 300))}`,
  );

  await page.goto(`${config.webUrl}/settings/billing?deposit=${depositId}`, {
    waitUntil: "domcontentloaded",
  });
  const banner = await waitFor(
    page,
    async (p) => {
      const t = await pageText(p);
      return /needs attention/i.test(t) ? t : false;
    },
    20_000,
  );
  assert(
    banner,
    "the return leg did not tell the customer this purchase needs attention",
  );
  assert(
    !/within a minute|in a moment/i.test(banner),
    "the return leg still promises the balance updates by itself, over a purchase " +
      "nothing is retrying",
  );
  await shot(page, spec, "02-return-leg");

  record.parkedDepositId = depositId;
}
