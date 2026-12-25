import { test, expect } from '@playwright/test';
import { APIS, BASE, FAILS, JUDGE, LARGE, SMALL, call, cli, complete, events, install, ok, seen, textOf } from './install';

const { key, owner } = install();

for (const api of APIS) {
  for (const stream of [false, true]) {
    test(`${api} answers${stream ? ' as a stream' : ''}`, async () => {
      const r = await complete(api, SMALL, 'hello', { stream });
      expect(r.status, r.text).toBe(200);
      expect(textOf(api, r)).toBe('hello from small');
      expect(r.headers.get('x-tokevo-execution-id')).toBeTruthy();
      expect((await seen()).at(-1)!.model, 'the provider gets its own model id').toBe('small');
    });

    test(`${api}${stream ? ' (stream)' : ''} falls back when a provider is down`, async () => {
      const r = await complete(api, FAILS, 'hello', { stream }, { 'x-tokevo-fallback-models': `${FAILS},${LARGE}` });
      expect(r.status, r.text).toBe(200);
      expect(textOf(api, r)).toBe('hello from large');
      expect(Number(r.headers.get('x-tokevo-fallback-attempts'))).toBeGreaterThan(0);
    });
  }
}

test('the key also works as x-api-key, and a wrong or missing one is refused', async () => {
  const body = { model: SMALL, max_tokens: 20, messages: [{ role: 'user', content: 'hello' }] };
  expect((await call('POST', '/v1/messages', null, body, { 'x-api-key': key })).status).toBe(200);
  expect((await call('POST', '/v1/messages', null, body)).status).toBe(401);
  expect((await call('POST', '/v1/chat/completions', 'sk_wrong', body)).status).toBe(401);
});

test('errors keep their meaning', async () => {
  expect((await complete('chat/completions', FAILS, 'hello')).status).toBe(503);
  expect((await complete('chat/completions', 'busy', 'hello')).status).toBe(429);
  expect((await complete('chat/completions', 'nothing', 'hello')).status).toBe(404);
});

test('the provider learns nothing about who asked', async () => {
  const r = await complete('chat/completions', SMALL, 'hello', {}, {
    origin: BASE, referer: 'http://localhost/chat', cookie: 'a=b', 'x-forwarded-for': '203.0.113.9', 'x-tokevo-tag': 'team:web',
  });
  expect(r.status, 'a provider that refuses browsers is not told about the browser').toBe(200);
  const sent = (await seen()).at(-1)!.headers;
  for (const name of ['origin', 'referer', 'cookie', 'x-forwarded-for', 'x-tokevo-tag', 'x-user-email', 'x-user-id']) {
    expect(sent[name], name).toBeUndefined();
  }
  expect(JSON.stringify(sent)).not.toContain(key);
  expect(JSON.stringify(sent)).not.toContain(owner.email);
});

test('a fused model answers with several models and a judge', async () => {
  await ok('POST', '/v1/admin/models/virtual', owner.token, {
    id: 'team/fused', display_name: 'Fused', enabled: true, candidates: [SMALL, LARGE], judge: JUDGE,
  });
  const before = (await seen()).length;
  const r = await complete('chat/completions', 'team/fused', 'hello');
  expect(r.status, r.text).toBe(200);
  expect(textOf('chat/completions', r)).toBe('judged 2 drafts');
  expect((await seen()).slice(before).map((s) => s.model).sort()).toEqual(['judge', 'large', 'small']);
});

test('models are listed for people and for tools', async () => {
  const ids = (await ok('GET', '/v1/models', key)).data.map((m: { id: string }) => m.id);
  expect(ids).toEqual(expect.arrayContaining([SMALL, LARGE]));
  expect((await ok('POST', '/v1/messages/count_tokens', key, { model: SMALL, messages: [{ role: 'user', content: 'hello' }] })).input_tokens).toBe(12);
});

test('a stream ends with its usage', async () => {
  const r = await complete('chat/completions', SMALL, 'hello', { stream: true, stream_options: { include_usage: true } });
  expect(events(r.text).at(-1)!.usage.total_tokens).toBe(17);
  expect(r.text.trimEnd().endsWith('data: [DONE]')).toBe(true);
});

test('the administrator can call any endpoint from the CLI', async () => {
  const r = cli(['admin', 'api', 'POST', '/v1/chat/completions', '--data', JSON.stringify({ model: SMALL, messages: [{ role: 'user', content: 'hello' }] })]);
  expect(r.code, r.out).toBe(0);
  expect(r.json.choices[0].message.content).toBe('hello from small');
});
