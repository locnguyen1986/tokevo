import { test, expect } from '@playwright/test';
import { LARGE, SMALL, call, complete, eventually, install, ok, type Json } from './install';

const { owner, member, organization } = install();
const SETTINGS = '/v1/admin/active-org/capture-settings';
const CAPTURES = '/v1/admin/active-org/captures';
const none = { items: [], sample_percent: 100 };

test.describe.configure({ mode: 'serial' });

test.beforeAll(async () => {
  await ok('PATCH', `/v1/admin/organizations/${organization}/features`, owner.token, { features: { data_capture: true } });
  await eventually('capture is on', () => call('PUT', SETTINGS, owner.token, { mode: 'full', retention_days: 90, rules: none, storage_limit_bytes: 0 }), (r) => r.status === 200);
});

test.afterAll(async () => {
  await call('PUT', SETTINGS, owner.token, { mode: 'off', rules: none, storage_limit_bytes: 0 });
});

const rules = (items: Json[], rest = 'full', sample = 100) => ok('PUT', SETTINGS, owner.token, { rules: { items, rest, sample_percent: sample } });
const recorded = async (tag: string): Promise<Json[]> => (await ok('GET', `${CAPTURES}?tags=${tag}&limit=50`, owner.token)).data;
const ask = (model: string, text: string, tag: string, key?: string) => complete('messages', model, text, {}, { 'x-tokevo-tag': tag }, key);

test('rules by model, tag and key decide what is recorded, and the strictest one applies', async () => {
  test.setTimeout(240_000);
  const created = await ok('POST', '/api/auth/api-keys', owner.token, { name: 'capture rules key', organization_id: organization });
  const other = (created.data ?? created).key as string;
  const id = ((created.data ?? created).id ?? (created.data ?? created).api_key?.id) as string;
  expect(id).toBeTruthy();
  await rules(
    [
      { record: 'full', tags: ['rules-full'] },
      { record: 'off', models: ['SMALL*'] },
      { record: 'metadata_only', api_key_ids: [id] },
    ],
    'off',
  );
  for (const [model, tag, key] of [[LARGE, 'rules-full'], [SMALL, 'rules-full'], [LARGE, 'rules-full', other], [LARGE, 'rules-rest']] as const) {
    expect((await ask(model, `a rule question ${tag}`, tag, key)).status, 'a rule never refuses a request').toBe(200);
  }
  const rows = await eventually('two calls are recorded', () => recorded('rules-full'), (r) => r.length >= 2, 60);
  expect(rows.map((r) => [r.model_requested, r.capture_mode]).sort()).toEqual([[LARGE, 'full'], [LARGE, 'metadata_only']]);
  expect(rows.find((r) => r.capture_mode === 'metadata_only')!.preview).toBe('');
  expect(await recorded('rules-rest')).toEqual([]);

  const scope = { from: new Date(Date.now() - 3600_000).toISOString(), to: new Date(Date.now() + 3600_000).toISOString(), tags: 'rules-full' };
  const steps = async (extra: Json) => (await ok('GET', `${CAPTURES}/exports/preview?${new URLSearchParams({ ...scope, ...extra })}`, owner.token)).data.steps;
  await eventually('the sessions are listed', () => steps({}), (n) => n === 2, 180, 3);
  expect(await steps({ api_key_ids: id })).toBe(1);
  expect(await steps({ models: 'small*' })).toBe(0);
});

test('the preview counts what rules would record, and saves nothing', async () => {
  const before = (await ok('GET', SETTINGS, owner.token)).data.settings.rules;
  const preview = async (r: Json) => (await ok('POST', `${SETTINGS}/rules-preview`, owner.token, { rules: r })).data;
  const all = await eventually('the calls are metered', () => preview(none), (p) => p.calls > 0);
  expect(all).toMatchObject({ days: 7, full: all.calls, not_recorded: 0 });
  expect(all.models).toContain(LARGE);
  const less = await preview({ items: [{ record: 'metadata_only', models: [LARGE] }], rest: 'off', sample_percent: 100 });
  expect(less.figures).toBeGreaterThan(0);
  expect(less.full).toBe(0);
  expect(less.figures + less.not_recorded).toBe(less.calls);
  expect((await ok('GET', SETTINGS, owner.token)).data.settings.rules).toEqual(before);
});

test('a rule needs a condition, and only administrators see or change rules', async () => {
  const wrong = await call('PUT', SETTINGS, owner.token, { rules: { items: [{ record: 'off' }] } });
  expect(wrong.status).toBe(400);
  expect(wrong.text).toContain('rule 1 needs');
  expect((await call('POST', `${SETTINGS}/rules-preview`, member.token, { rules: none })).status).toBe(403);
  expect((await call('PUT', SETTINGS, member.token, { rules: none })).status).toBe(403);
});

test('a full storage keeps the figures, leaves out the text and refuses nobody', async () => {
  test.setTimeout(240_000);
  await ok('PUT', SETTINGS, owner.token, { rules: none, storage_limit_bytes: 1 });
  await eventually('the storage is full', () => ok('GET', SETTINGS, owner.token), (r) => r.data.storage.state === 'full', 150, 2);
  expect((await ask(LARGE, 'asked when full', 'rules-storage')).status).toBe(200);
  const [row] = await eventually('the call is recorded', () => recorded('rules-storage'), (r) => r.length > 0, 60);
  expect(row).toMatchObject({ capture_mode: 'metadata_only', content_omitted: true, prompt_tokens: 12 });
  await ok('PUT', SETTINGS, owner.token, { storage_limit_bytes: 0 });
  await ask(LARGE, 'asked with room', 'rules-room');
  const [again] = await eventually('the text is back', () => recorded('rules-room'), (r) => r.length > 0, 60);
  expect(again.capture_mode).toBe('full');
});
