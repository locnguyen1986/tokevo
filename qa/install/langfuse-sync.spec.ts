import { test, expect } from '@playwright/test';
import { LARGE, PROVIDER, call, complete, eventually, install, ok, type Json } from './install';

const { owner, member, organization } = install();
const SYNC = '/v1/admin/active-org/captures/langfuse-sync';
const SETTINGS = '/v1/admin/active-org/capture-settings';
const target = { base_url: `${PROVIDER}/langfuse`, public_key: 'pk-lf-install', secret_key: 'sk-lf-install' };

test.describe.configure({ mode: 'serial' });

test.beforeAll(async () => {
  await ok('PATCH', `/v1/admin/organizations/${organization}/features`, owner.token, { features: { data_capture: true } });
  await eventually('capture is on', () => call('PUT', SETTINGS, owner.token, { mode: 'full', retention_days: 90, redact: true }), (r) => r.status === 200);
});

test.afterAll(async () => {
  await call('DELETE', SYNC, owner.token);
  await call('PUT', SETTINGS, owner.token, { mode: 'off' });
});

const attributes = (span: Json): Json =>
  Object.fromEntries(span.attributes.map((a: Json) => [a.key, a.value.stringValue ?? a.value.arrayValue.values.map((v: Json) => v.stringValue)]));
const synced = async (words: string): Promise<Json[]> => ((await (await fetch(`${PROVIDER}/langfuse/synced`)).json()) as Json[]).filter((s) => JSON.stringify(s).includes(words));

async function arrives(words: string): Promise<Json> {
  const spans = await eventually(`"${words}" is in Langfuse`, () => synced(words), (s) => s.length > 0, 90);
  expect(spans, 'each call is sent once').toHaveLength(1);
  return { ...spans[0], is: attributes(spans[0]) };
}

test('a wrong key and a forbidden address are refused, and only administrators may connect', async () => {
  expect((await call('GET', SYNC, owner.token)).body).toEqual({ data: null });
  expect((await call('PUT', SYNC, owner.token, { ...target, secret_key: 'wrong' })).body).toMatchObject({ code: 'bad_credentials' });
  expect((await call('PUT', SYNC, owner.token, { ...target, base_url: 'http://169.254.169.254' })).status).toBe(400);
  expect((await call('PUT', SYNC, member.token, target)).status).toBe(403);
  expect((await call('GET', SYNC, member.token)).status).toBe(403);
});

test('a call arrives with its text, person, tokens and the cost Tokevo metered', async () => {
  const connected = await ok('PUT', SYNC, owner.token, target);
  expect(connected.data).toMatchObject({ project_name: 'Research', content: 'full', people: 'names', state: 'on', scope: {} });
  expect(JSON.stringify(connected)).not.toContain('sk-lf-install');
  expect((await complete('messages', LARGE, 'Where is the harbour master?')).status).toBe(200);
  const call = await arrives('harbour master');
  expect(JSON.parse(call.is['langfuse.observation.input'])).toEqual([{ role: 'user', content: 'Where is the harbour master?' }]);
  expect(call.is['langfuse.observation.output']).toContain(`hello from ${LARGE}`);
  expect(call.is['langfuse.user.id']).toBe(owner.email);
  expect(JSON.parse(call.is['langfuse.observation.usage_details'])).toEqual({ input: 12, output: 5, total: 17 });
  expect(JSON.parse(call.is['langfuse.observation.cost_details']).total).toBeCloseTo(0.00027, 9);
  const status = (await ok('GET', SYNC, owner.token)).data;
  expect(status).toMatchObject({ sent: 1, failed: 0 });
});

test('a member sees where the calls go', async () => {
  const mine = await ok('GET', '/v1/me/captures/summary', member.token);
  expect((mine.data ?? mine).sent_to).toMatchObject({ address: target.base_url, content: 'full', people: 'names' });
});

test('figures only, people as codes and chosen tags', async () => {
  await ok('PUT', SYNC, owner.token, { ...target, secret_key: '', content: 'figures', people: 'codes', scope: { tags: ['research'] } });
  await complete('messages', LARGE, 'an untagged secret', {}, { 'x-tokevo-tag': 'other' });
  await complete('messages', LARGE, 'a tagged secret', {}, { 'x-tokevo-tag': 'research' });
  const call = await arrives('"stringValue":"research"');
  const text = JSON.stringify(call);
  for (const gone of ['secret', owner.email, `hello from ${LARGE}`]) expect(text).not.toContain(gone);
  expect(call.is['langfuse.trace.tags']).toContain('research');
  expect(call.is['langfuse.user.id']).toMatch(/^user-[0-9a-f]{12}$/);
  expect(await synced('untagged')).toEqual([]);
});

test('paused calls wait, and a disconnect removes the key', async () => {
  await ok('PUT', SYNC, owner.token, { ...target, scope: {} });
  await ok('POST', `${SYNC}/state`, owner.token, { state: 'paused' });
  await complete('messages', LARGE, 'asked while paused');
  await eventually('the call waits', () => ok('GET', SYNC, owner.token), (r) => r.data.waiting === 1, 60);
  expect(await synced('asked while paused')).toEqual([]);
  await ok('POST', `${SYNC}/state`, owner.token, { state: 'on' });
  await arrives('asked while paused');
  expect((await call('DELETE', SYNC, owner.token)).status).toBe(204);
  expect((await call('GET', SYNC, owner.token)).body).toEqual({ data: null });
  const audit = await call('GET', '/v1/admin/audit?limit=100', owner.token);
  expect(audit.text).toContain('capture.langfuse_sync.connect');
  expect(audit.text).not.toContain('sk-lf-install');
});
