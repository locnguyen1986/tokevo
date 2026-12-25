import { test, expect } from '@playwright/test';
import { PROVIDER, call, eventually, install, ok, type Json } from './install';

const { owner, member, organization } = install();
const CAPTURES = '/v1/admin/active-org/captures';
const IMPORTS = `${CAPTURES}/imports`;
const SETTINGS = '/v1/admin/active-org/capture-settings';
const DAY = 86_400_000;
const from = new Date(Date.now() - 3000 * DAY).toISOString();
const to = new Date().toISOString();
const recent = new Date(Date.now() - 20 * DAY).toISOString();
const source = { base_url: `${PROVIDER}/langfuse`, public_key: 'pk-lf-install', secret_key: 'sk-lf-install', from, to };

test.describe.configure({ mode: 'serial' });

test.beforeAll(async () => {
  await ok('PATCH', `/v1/admin/organizations/${organization}/features`, owner.token, { features: { data_capture: true } });
  await eventually('capture is on', () => call('PUT', SETTINGS, owner.token, { mode: 'full', retention_days: 90, redact: true }), (r) => r.status === 200);
});

test.afterAll(async () => {
  await call('PUT', SETTINGS, owner.token, { mode: 'off' });
});

async function imported(): Promise<Json> {
  const started = await ok('POST', IMPORTS, owner.token, source);
  const done = await eventually('the import ends', () => ok('GET', `${IMPORTS}/${started.data.id}`, owner.token), (r) => r.data.state !== 'running');
  expect(done.data.state, done.data.error).toBe('done');
  return done.data;
}

const list = (query: string) => ok('GET', `${CAPTURES}?from=${recent}&to=${new Date().toISOString()}&client=langfuse${query}`, owner.token);

test('a preview counts what will come and what retention leaves out', async () => {
  const r = await ok('POST', `${IMPORTS}/preview`, owner.token, source);
  expect(r.data).toMatchObject({ count: 2, count_complete: true, expired: 1, expired_complete: true, retention_days: 90, mode: 'full' });
});

test('calls arrive once, through a rate limit and an empty page', async () => {
  expect(await imported()).toMatchObject({ imported: 2, already_stored: 0 });
  await eventually('both calls are listed', () => list(''), (r) => r.data.length === 2);
  expect(await imported()).toMatchObject({ imported: 0, already_stored: 2 });
});

test('an imported call reads like any other, and says where it is from', async () => {
  const found = await list('&q=lighthouse');
  expect(found.data).toHaveLength(1);
  const row = found.data[0];
  expect(row).toMatchObject({ source: 'langfuse', user_id: '', cost_usd: null, tags: ['imported'], prompt_tokens: 11 });
  const record = await ok('GET', `${CAPTURES}/records/${row.execution_id}`, owner.token);
  const envelope = (record.data ?? record).envelope;
  expect(envelope.imported).toMatchObject({ observation_id: 'obs-chat', user_label: 'visitor-9', reported_cost_usd: '0.00125' });
  const session = await eventually('the session is listed', () => call('GET', `${CAPTURES}/sessions/${encodeURIComponent(row.session_key)}`, owner.token), (r) => r.status === 200, 90);
  expect((session.body.data ?? session.body).records).toHaveLength(2);
});

test('the key is not in an answer or in the audit log', async () => {
  const answers = [await call('GET', IMPORTS, owner.token), await call('GET', '/v1/admin/audit?limit=100', owner.token)];
  for (const r of answers) {
    expect(r.status).toBe(200);
    expect(r.text).not.toContain('sk-lf-install');
    expect(r.text).not.toContain('pk-lf-install');
  }
  expect(answers[0].text).toContain('/langfuse');
});

test('a wrong key, a redirect and a forbidden address are refused with a reason', async () => {
  const refused = async (change: Json) => call('POST', IMPORTS, owner.token, { ...source, ...change });
  expect((await refused({ secret_key: 'wrong' })).body).toMatchObject({ code: 'bad_credentials' });
  expect((await refused({ base_url: `${PROVIDER}/langfuse-moved` })).body).toMatchObject({ code: 'redirected' });
  expect((await refused({ base_url: `${PROVIDER}/elsewhere/langfuse` })).body).toMatchObject({ code: 'bad_answer' });
  expect((await refused({ base_url: 'http://169.254.169.254' })).status).toBe(400);
  expect((await call('POST', IMPORTS, member.token, source)).status).toBe(403);
});

test('purging removes the imported calls', async () => {
  const r = await ok('POST', `${CAPTURES}/purge`, owner.token, { from: recent, to: new Date(Date.now() - DAY).toISOString() });
  expect((r.data ?? r).deleted).toBe(2);
  expect((await list('')).data).toEqual([]);
});
