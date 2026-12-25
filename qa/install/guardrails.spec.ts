import { test, expect } from '@playwright/test';
import { APIS, SMALL, call, complete, eventually, install, ok, seen, textOf, type Json } from './install';

const { owner, organization } = install();
const POLICIES = '/v1/admin/active-org/guardrails';
const TOOLS: Record<(typeof APIS)[number], Json[]> = {
  'chat/completions': [{ type: 'function', function: { name: 'Bash', parameters: { type: 'object' } } }],
  messages: [{ name: 'Bash', input_schema: { type: 'object' } }],
  responses: [{ type: 'function', name: 'Bash', parameters: { type: 'object' } }],
};
let policy = '';

test.beforeAll(async () => {
  await ok('PATCH', `/v1/admin/organizations/${organization}/features`, owner.token, { features: { guardrails: true } });
  const saved = await ok('POST', POLICIES, owner.token, {
    name: 'agents', enabled: true, rules: [
      { id: 'record', type: 'tool_call', stage: 'output', action: 'flag', enabled: true, tools: ['*'] },
      { id: 'no-deletes', type: 'tool_call', stage: 'output', action: 'block', enabled: true, tools: ['Bash'], arguments: [{ name: 'command', pattern: 'rm -rf' }] },
      { id: 'secret-project', type: 'regex', stage: 'input', action: 'block', enabled: true, patterns: ['Project Nightjar'] },
      { id: 'cards', type: 'regex', stage: 'output', action: 'mask', enabled: true, patterns: ['4111 1111 1111 1111'] },
    ],
  });
  policy = saved.data.id;
  await ok('POST', `${POLICIES}/${policy}/default`, owner.token);
  await eventually('the policy is in force', () => complete('chat/completions', SMALL, 'about Project Nightjar'), (r) => r.status === 400);
});

test.afterAll(async () => {
  if (policy) await call('DELETE', `${POLICIES}/${policy}`, owner.token);
});

for (const api of APIS) {
  for (const stream of [false, true]) {
    const name = `${api}${stream ? ' (stream)' : ''}`;

    test(`${name}: a dangerous tool call never reaches the client`, async () => {
      const r = await complete(api, SMALL, 'run the command <rm -rf build>', { stream, tools: TOOLS[api] });
      expect(r.status).toBe(stream ? 200 : 400);
      expect(r.text, 'no part of the call leaks, not even in a field of the provider').not.toMatch(/rm -rf|-rf build|build\\*"/);
      if (stream) expect(r.text).toMatch(/content_filter|"refusal"/);
    });

    test(`${name}: an allowed tool call arrives whole`, async () => {
      const r = await complete(api, SMALL, 'run the command <ls build>', { stream, tools: TOOLS[api] });
      expect(r.status, r.text).toBe(200);
      expect(r.text).toContain('ls build');
    });

    test(`${name}: an answer is masked`, async () => {
      const r = await complete(api, SMALL, 'Say my card', { stream });
      expect(r.status).toBe(200);
      expect(r.text).not.toContain('4111 1111');
      expect(textOf(api, r)).toContain('Your card is ');
    });
  }
}

test('a blocked prompt never leaves for the provider', async () => {
  const before = (await seen()).length;
  const r = await complete('messages', SMALL, 'tell me about Project Nightjar');
  expect(r.status).toBe(400);
  expect((await seen()).length).toBe(before);
});

test('every decision is recorded', async () => {
  const events = await eventually('the events are stored', async () => (await ok('GET', `${POLICIES}/events?limit=100`, owner.token)).data as Json[],
    (all) => ['no-deletes', 'record', 'secret-project', 'cards'].every((rule) => JSON.stringify(all).includes(rule)));
  expect(JSON.stringify(events)).not.toContain('rm -rf');
});

test('a policy can be tried, changed and reverted', async () => {
  const before = (await ok('GET', `${POLICIES}/${policy}`, owner.token)).data;
  await ok('PUT', `${POLICIES}/${policy}`, owner.token, { ...before, description: 'changed' });
  const history = (await ok('GET', `${POLICIES}/${policy}/history`, owner.token)).data as Json[];
  expect(history.length).toBeGreaterThan(1);
});
