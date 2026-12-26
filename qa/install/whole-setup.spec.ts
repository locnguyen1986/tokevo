import { test, expect, type Page } from '@playwright/test';
import { BASE, PROVIDER, call, cli, complete, eventually, install, ok, textOf, type Json } from './install';

const { owner, member, organization } = install();
const SHOP = `${PROVIDER}/shop/v1`;
const env = { SHOP_KEY: 'shop-key-never-shown' };
const ROUTING = '/v1/admin/models/routing-setup';
const INSIGHTS = `/v1/admin/organizations/${organization}/insights-setup`;

test.describe.configure({ mode: 'serial' });

async function openSetup(page: Page) {
  await page.goto(`${BASE}/`);
  await page.getByLabel(/email/i).first().fill(owner.email);
  await page.locator('input[type=password]').first().fill(owner.password);
  await page.locator('input[type=password]').first().press('Enter');
  await expect(page.locator('input[type=password]')).toHaveCount(0, { timeout: 30_000 });
  await page.goto(`${BASE}/setup`);
  return page.getByTestId('setup-models');
}

const providers = async () => (await ok('GET', '/v1/admin/providers', owner.token)) as Json[];

test('a dry run tests the models and prints the prices without saving', async () => {
  const run = cli(['admin', 'provider', 'add', '--base-url', SHOP, '--name', 'shop', '--api-key-env', 'SHOP_KEY', '--auto', '--dry-run'], { env });
  expect(run.code, run.out).toBe(0);
  expect(run.json.models.map((m: Json) => [m.upstream_id, m.price_in_per_million, m.price_source])).toEqual([
    ['shop-large', '3', 'provider'], ['shop-mini', '0.2', 'provider'], ['shop-nano', '0.05', 'provider'],
  ]);
  expect(run.json.refused).toEqual([{ model: 'shop-closed', message: expect.stringContaining('your plan does not include') }]);
  expect(run.json.left_out).toEqual({ no_price: 1, not_chat: 1, variant: 1 });
  expect(run.out).not.toContain(env.SHOP_KEY);
  expect((await providers()).map((p) => p.name)).not.toContain('shop');
  expect((await call('GET', '/v1/models', install().key)).text).not.toContain('tokevo/best');
});

test('one click on the setup page sets up the whole system', async ({ page }) => {
  await ok('PATCH', `/v1/admin/organizations/${organization}/features`, owner.token, { features: { insights: false } });
  const models = await openSetup(page);
  await models.getByRole('button', { name: 'Add another provider' }).click();
  await models.getByRole('switch', { name: /Advanced/ }).click();
  await models.getByLabel('Provider', { exact: true }).selectOption('custom');
  await models.getByLabel('Name', { exact: true }).fill('shop');
  await models.getByLabel('API address').fill(SHOP);
  await models.getByLabel('API key').fill(env.SHOP_KEY);
  await models.getByRole('button', { name: 'Find models' }).click();
  await expect(models.getByText('shop works. 7 models checked.')).toBeVisible();
  await expect(models.getByText('Left out: 1 is not for chat or coding, 1 has no known price, 1 is a preview or a dated copy.')).toBeVisible();
  await expect(models.getByRole('checkbox', { name: 'Fallback models' })).toBeChecked();
  await expect(models.getByRole('checkbox', { name: 'Insights' })).toBeChecked();
  await expect(models.getByRole('checkbox', { name: 'Prompt summaries' }), 'a team decides this itself').not.toBeChecked();
  await models.getByRole('button', { name: 'Set up 4 models' }).click();

  const outcome = page.getByTestId('setup-outcome');
  await expect(outcome).toBeVisible({ timeout: 60_000 });
  await expect(outcome).toContainText('3 models saved with a price');
  await expect(outcome).toContainText('shop-closed: ');
  await expect(outcome).toContainText('your plan does not include');
  await expect(outcome).toContainText('tokevo/best');
  await expect(outcome).toContainText('shop-mini');

  const written = await ok('POST', INSIGHTS, owner.token, { dry_run: true });
  expect(written, 'the cheapest model could not write, so the next one does').toMatchObject({ writer_change: 'kept', insights: true, writer: expect.stringContaining('shop-mini') });
  expect(written.summaries ?? false).toBe(false);
  for (const id of ['tokevo/best', 'tokevo/fast']) {
    const r = await eventually(`${id} serves`, () => complete('chat/completions', id, 'hello'), (answer) => answer.status === 200);
    expect(textOf('chat/completions', r)).toContain('hello from ');
  }
});

test('running it again changes nothing, and a new list price is shown but not used', async ({ page }) => {
  cli(['admin', 'auto']);
  const again = cli(['admin', 'auto']);
  expect(again.code, again.out).toBe(0);
  expect(again.json).toMatchObject({ ok: true, changed: false });
  await fetch(`${PROVIDER}/shop/raise`);
  const moved = cli(['admin', 'auto']);
  expect(moved.json.changed).toBe(false);
  const mini = moved.json.providers.find((p: Json) => p.provider.name === 'shop').models.find((m: Json) => m.upstream_id === 'shop-mini');
  expect(mini).toMatchObject({ price_in_per_million: '0.2', listed_in_per_million: '0.4', change: 'none' });

  const models = await openSetup(page);
  await models.getByRole('button', { name: 'Check for more models' }).click();
  await models.getByRole('button', { name: /Use the listed price for shop-mini/ }).click();
  await models.getByRole('checkbox', { name: /shop-closed/ }).click();
  await models.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByTestId('setup-outcome')).toBeVisible({ timeout: 60_000 });
  const listed = cli(['admin', 'model', 'list']).json.data.find((m: Json) => m.provider_original_model_id === 'shop-mini');
  expect(JSON.stringify(listed.pricing)).toContain('400');
});

test('a wrong key is named and nothing is saved', async () => {
  const before = await providers();
  const r = await ok('POST', '/v1/admin/providers/check-models', owner.token, {
    provider: { name: 'x', vendor: 'custom', base_url: SHOP, api_key: env.SHOP_KEY }, model_ids: ['shop-closed', 'shop-large'],
  });
  expect(r.data).toEqual([
    { model_id: 'shop-closed', result: 'refused', status: 403, message: expect.stringContaining('shop-closed') },
    { model_id: 'shop-large', result: 'ready', status: 200 },
  ]);
  expect(await providers()).toHaveLength(before.length);
});

test('only a platform administrator can do this', async () => {
  const shop = (await providers()).find((p) => p.name === 'shop')!;
  for (const [path, body] of [
    ['/v1/admin/providers/check-models', { provider: { name: 'x', vendor: 'custom', base_url: SHOP }, model_ids: ['shop-large'] }],
    [`/v1/admin/providers/${shop.id}/models/check`, { model_ids: ['shop-large'] }],
    ['/v1/admin/models/manage/publish', { provider_id: shop.internal_id, models: [{ model_id: 'shop-large', price: { lines: [{ unit: 'per_1k_prompt_tokens', amount_micro_usd: 1 }] } }], reason: 'x' }],
    [ROUTING, {}],
    [INSIGHTS, {}],
  ] as [string, Json][]) {
    expect((await call('POST', path, member.token, body)).status, path).toBe(403);
    expect((await call('POST', path, install().key, body)).status, path).toBeGreaterThanOrEqual(401);
  }
});
