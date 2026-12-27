import { test, expect } from '@playwright/test';
import { LARGE, SMALL, call, complete, eventually, install, ok, type Json } from './install';

const { owner, member, key, organization } = install();
const LIMITS = `/v1/admin/active-org/usage-limits/policies`;
const scope = `?expected_organization_id=${organization}`;

async function newKey(token: string, body: Json): Promise<Json> {
  return ok('POST', '/api/auth/api-keys', token, { organization_id: organization, kind: 'inference', ...body });
}

test('a request is recorded with its price, person and tag', async () => {
  const r = await complete('chat/completions', LARGE, 'hello', {}, { 'x-tokevo-tag': 'project:atlas' });
  const id = r.headers.get('x-tokevo-execution-id')!;
  const row = await eventually('the request is recorded', async () =>
    ((await ok('GET', '/v1/admin/active-org/usage/analytics/requests', owner.token)).data as Json[]).find((one) => one.execution_id === id), Boolean);
  expect(Number(row!.estimated_cost_usd), '12 tokens in at $10 and 5 out at $30 per million').toBeCloseTo(0.00027, 9);
  expect(row!.model).toBe(LARGE);
  expect(JSON.stringify(row)).toContain('project:atlas');
  const byTag = await ok('GET', '/v1/admin/active-org/usage/analytics/breakdown?by=tag', owner.token);
  expect(JSON.stringify(byTag)).toContain('atlas');
});

test('spending stops at the limit, for that person only', async () => {
  const mine = await newKey(member.token, { name: 'limited' });
  expect((await complete('chat/completions', LARGE, 'hello', {}, {}, mine.key)).status).toBe(200);
  const policy = await ok('POST', LIMITS + scope, owner.token, {
    scope_kind: 'user', scope_id: Number(member.id), window_kind: 'calendar_month', time_zone: 'UTC',
    name: 'Mia', limit_usd: '0.0001', enforcement_mode: 'block', enabled: true,
  });
  const refused = await eventually('the limit stops the member', () => complete('chat/completions', LARGE, 'hello', {}, {}, mine.key), (r) => r.status !== 200);
  expect(refused.status).toBe(429);
  expect((await complete('chat/completions', SMALL, 'hello')).status, 'the owner still works').toBe(200);
  await ok('DELETE', `${LIMITS}/${policy.id ?? policy.policy.id}${scope}`, owner.token);
  await eventually('the member works again', () => complete('chat/completions', LARGE, 'hello', {}, {}, mine.key), (r) => r.status === 200);
});

test('a key is limited to its address, and ends when it is deleted', async () => {
  const here = await newKey(owner.token, { name: 'here', allowed_ips: ['127.0.0.1'] });
  const elsewhere = await newKey(owner.token, { name: 'elsewhere', allowed_ips: ['203.0.113.20'] });
  expect((await complete('chat/completions', SMALL, 'hello', {}, {}, here.key)).status).toBe(200);
  const refused = await complete('chat/completions', SMALL, 'hello', {}, {}, elsewhere.key);
  expect([refused.status, refused.body.code]).toEqual([403, 'ip_not_allowed']);
  await ok('DELETE', `/api/auth/api-keys/${here.id}`, owner.token);
  await eventually('the deleted key stops', () => complete('chat/completions', SMALL, 'hello', {}, {}, here.key), (r) => r.status === 401);
});

test('metrics are served to a management key, which cannot call models', async () => {
  const management = await newKey(owner.token, { name: 'prometheus', kind: 'management' });
  const metrics = await eventually('the last requests are in the metrics', () =>
    call('GET', '/v1/admin/active-org/usage/metrics?by=model', management.key), (r) => r.status !== 200 || /tokevo_usage_requests_total\{model="small"\} \d+/.test(r.text));
  expect(metrics.status).toBe(200);
  expect((await complete('chat/completions', SMALL, 'hello', {}, {}, management.key)).status).toBe(403);
  const mine = await newKey(member.token, { name: 'curious' });
  expect((await call('GET', '/v1/admin/active-org/usage/metrics', mine.key)).status, "a member's key reads no organization data").toBe(403);
});

test('a prompt has versions, a live one and a tag', async () => {
  const PROMPTS = '/v1/admin/active-org/prompts';
  await ok('POST', PROMPTS, owner.token, { name: 'support', text: 'You help {{company}}.' });
  expect(await ok('GET', '/v1/prompts/support', key)).toMatchObject({ version: 1, live: true, variables: ['company'], tag: 'prompt:support@1' });
  await ok('POST', `${PROMPTS}/support/versions`, owner.token, { text: 'Be brief.', live: true });
  expect((await ok('GET', '/v1/prompts/support', key)).version).toBe(2);
  await ok('PUT', `${PROMPTS}/support/live`, owner.token, { version: 1 });
  expect((await ok('GET', '/v1/prompts/support', key)).text).toBe('You help {{company}}.');
  expect((await call('POST', PROMPTS, member.token, { name: 'mine', text: 'no' })).status).toBe(403);
  await ok('DELETE', `${PROMPTS}/support`, owner.token);
});

test('spend worth a look names the request sent again and the answer cut short', async () => {
  const machine = await newKey(owner.token, { name: 'loops' });
  const send = async (text: string, session: string) =>
    expect((await complete('chat/completions', LARGE, text, {}, { 'x-session-id': session }, machine.key)).status).toBe(200);
  await send('Read the long file', 'loop-1');
  await send('Read the long file', 'loop-1');
  await send('Read the long file', 'other-1');
  await send('Write without end', 'other-1');
  const read = (base: string) => ok('GET', `${base}/waste?api_key_id=${machine.id}`, owner.token);
  const waste = await eventually('four requests are read', () => read('/v1/admin/active-org/usage/analytics'), (w) => w.requests === 4);
  const reasons = Object.fromEntries((waste.reasons as Json[]).map((r) => [r.key, r.requests]));
  expect(reasons).toEqual({ failed: 0, cancelled: 0, repeated: 1, cut_short: 1 });
  expect(Number(waste.waste_usd), 'one long request and one short one').toBeCloseTo(0.02015 + 0.00027, 9);
  expect(waste.sessions[0]).toMatchObject({ client_session_id: 'loop-1', main_reason: 'repeated', user_id: String(owner.id), waste_requests: 1 });
  expect(await ok('GET', `/v1/admin/analytics/waste?model=${LARGE}`, owner.token), 'the platform sees no sessions').toMatchObject({ sessions_available: false, sessions: [] });
});

test('cache savings use the price of that time', async () => {
  const machine = await newKey(owner.token, { name: 'cached' });
  const scripted = (await ok('GET', '/v1/admin/providers', owner.token) as Json[]).find((p) => p.name === 'scripted')!;
  const publish = (read: Json[]) => ok('POST', '/v1/admin/models/manage/publish', owner.token, {
    provider_id: scripted.internal_id, reason: 'a cached price',
    models: [{ model_id: LARGE, price: { lines: [
      { unit: 'per_1k_prompt_tokens', amount_micro_usd: 10_000, currency: 'USD' }, { unit: 'per_1k_completion_tokens', amount_micro_usd: 30_000, currency: 'USD' }, ...read,
    ] } }],
  });
  await publish([{ unit: 'per_1k_cache_read_tokens', amount_micro_usd: 1_000, currency: 'USD' }]);
  try {
    expect((await complete('chat/completions', LARGE, 'Read it from the cache', {}, {}, machine.key)).status).toBe(200);
  } finally {
    await publish([]);
  }
  const cache = await eventually('the request is read', () =>
    ok('GET', `/v1/admin/active-org/usage/analytics/cache?api_key_id=${machine.id}`, owner.token), (c) => c.requests === 1);
  expect(cache).toMatchObject({ input_tokens: 2000, cache_read_tokens: 1500, hit_rate: 0.75 });
  expect(Number(cache.spend_usd), '500 new, 1,500 cached and 5 out').toBeCloseTo(0.00665, 9);
  expect(Number(cache.priced_spend_usd)).toBeCloseTo(0.00665, 9);
  expect(Number(cache.net_savings_usd), '1,500 tokens at $1 and not $10 per million').toBeCloseTo(0.0135, 9);

  const file = await ok('GET', `/v1/admin/active-org/usage/analytics/export/focus?format=json&api_key_id=${machine.id}`, owner.token);
  const billing = (file.rows as Json[]).map((row) => [row.SkuMeter, row.ConsumedQuantity, row.ListUnitPrice, row.SkuPriceDetails.TokenCacheAction]);
  expect(billing, 'a row for each kind of token, at its price').toEqual([
    ['Input Tokens', '500', '10', 'Uncached'], ['Cache Read Input Tokens', '1500', '1', 'Read'], ['Output Tokens', '5', '30', undefined],
  ]);
  expect((file.rows as Json[]).reduce((sum, row) => sum + Number(row.BilledCost), 0)).toBeCloseTo(0.00665, 9);
});

test('the export for FinOps tools adds up to what Analytics shows', async () => {
  const path = '/v1/admin/active-org/usage/analytics';
  const file = await call('GET', `${path}/export/focus`, owner.token);
  expect([file.status, file.headers.get('x-focus-version'), file.headers.get('content-type')]).toEqual([200, '1.5', 'text/csv; charset=utf-8']);
  expect(file.text.split('\n')[0]).toContain('ServiceProviderName,HostProviderName,InvoiceIssuerName');
  const [{ rows }, summary] = [await ok('GET', `${path}/export/focus?format=json`, owner.token), await ok('GET', `${path}/summary`, owner.token)];
  const billed = (rows as Json[]).reduce((sum, row) => sum + Number(row.BilledCost), 0);
  expect(billed).toBeGreaterThan(0);
  expect(billed).toBeCloseTo(Number(summary.current.estimated_cost_usd), 6);
  expect(JSON.stringify(rows), 'tags leave with the cost').toContain('"project:atlas":true');
  expect(JSON.stringify(rows), 'no person is named').not.toContain(owner.email);
  expect((await call('GET', `${path}/export/focus`, member.token)).status).toBe(403);
});

test('the forecast needs a week, and the month so far is what the requests cost', async () => {
  const forecast = await ok('GET', '/v1/admin/active-org/usage/analytics/forecast', owner.token);
  expect(forecast).toMatchObject({ forecast_usd: null, low_usd: null, high_usd: null, unusual_days: [] });
  expect(new Date(forecast.month).getUTCDate()).toBe(1);
  expect(Number(forecast.spent_usd)).toBeGreaterThan(0);
  expect((await call('GET', '/v1/admin/active-org/usage/analytics/forecast', member.token)).status).toBe(403);
});
