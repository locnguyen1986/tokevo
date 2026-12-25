import { writeFileSync } from 'node:fs';
import path from 'node:path';
import { test, expect } from '@playwright/test';
import { AUTO, LARGE, SMALL, STATE, call, cli, complete, eventually, install, ok, type Json } from './install';

const { owner } = install();
const folder = path.dirname(STATE);
const write = (name: string, content: Json) => {
  const file = path.join(folder, name);
  writeFileSync(file, JSON.stringify(content));
  return file;
};
const routing = (over: Json = {}) => ({
  routing: {
    classifier: 'jev/jev-latest',
    escalate_on_tool_failures: { failures: 3, max_turns: 5, max_spend_share: 0 },
    tiers: { fast: [SMALL], frontier: [LARGE] },
    rules: [{ name: 'nightly', when: { tag: ['job:nightly'] }, use: { tier: 'fast' }, mode: 'on' }],
    ...over,
  },
});
const routed = (r: { headers: Headers }) => r.headers.get('x-tokevo-routed-model');

test('a routing policy is checked before it is saved, and saved once', async () => {
  const wrong = cli(['admin', 'apply', write('wrong.yaml', routing({ classifier: 'jev/none' })), '--dry-run']);
  expect(wrong.code).not.toBe(0);
  expect(wrong.json.error).toContain('jev/none');
  const file = write('routing.yaml', routing());
  expect(cli(['admin', 'apply', file, '--dry-run']).json).toMatchObject({ ok: true, changed: true });
  expect((await ok('GET', '/v1/admin/models/router', owner.token)).platform).toBeNull();
  expect(cli(['admin', 'apply', file]).json).toMatchObject({ ok: true, changed: true });
  expect(cli(['admin', 'apply', file]).json).toMatchObject({ ok: true, changed: false });
  await eventually('tokevo/auto serves', () => complete('chat/completions', AUTO, 'hello'), (r) => r.status === 200);
});

test('easy work goes to the fast tier and hard work to the strong one', async () => {
  expect(routed(await complete('chat/completions', AUTO, 'say hello again'))).toBe(SMALL);
  expect(routed(await complete('messages', AUTO, 'give me a hard proof'))).toBe(LARGE);
});

test('a rule decides without the classifier', async () => {
  const r = await complete('chat/completions', AUTO, 'another hard proof', {}, { 'x-tokevo-tag': 'job:nightly' });
  expect(routed(r)).toBe(SMALL);
});

test('an agent whose tools keep failing moves up a tier', async () => {
  const conversation = (failures: number, task: string) => {
    const messages: Json[] = [{ role: 'user', content: task }];
    for (let n = 0; n < failures; n++) {
      messages.push({ role: 'assistant', content: null, tool_calls: [{ id: `c${n}`, type: 'function', function: { name: 'Bash', arguments: `{"command":"make ${n}"}` } }] },
        { role: 'tool', tool_call_id: `c${n}`, content: 'Error: Exit code 2' });
    }
    return call('POST', '/v1/chat/completions', install().key, {
      model: AUTO, messages, tools: [{ type: 'function', function: { name: 'Bash', parameters: { type: 'object' } } }],
    });
  };
  expect(routed(await conversation(2, 'build the first thing'))).toBe(SMALL);
  expect(routed(await conversation(3, 'build the second thing'))).toBe(LARGE);
});

test('a prompt can be tried, and the report and the suggestions answer', async () => {
  const tried = await ok('POST', '/v1/admin/models/router/preview', owner.token, { prompt: 'a hard proof' });
  expect(tried.decision.model).toBe(LARGE);
  await ok('GET', '/v1/admin/models/router/suggestions', owner.token);
  await eventually('the report counts the routed requests', () => ok('GET', '/v1/admin/active-org/usage/analytics/routing', owner.token),
    (r) => JSON.stringify(r).includes('nightly'));
});

test('an eval scores models beside what they cost', async () => {
  const set = write('evals.yaml', { name: 'sums', cases: [{ id: 'sum', prompt: 'What is 1+1? Number only.', expect: { exact: '2' } }] });
  const both = cli(['admin', 'eval', set, '--model', SMALL, '--model', LARGE, '--save']);
  expect(both.code, both.out).toBe(0);
  const scores = Object.fromEntries(both.json.candidates.map((c: Json) => [c.model, c]));
  expect(scores[SMALL]).toMatchObject({ passed: 0, failed: 1, errors: 0 });
  expect(scores[LARGE]).toMatchObject({ passed: 1, failed: 0, errors: 0 });
  expect(Number(scores[LARGE].cost_usd)).toBeGreaterThan(Number(scores[SMALL].cost_usd));
  expect(JSON.stringify(await ok('GET', '/v1/admin/models/evals', owner.token))).toContain(both.json.id);
  const down = cli(['admin', 'eval', set, '--model', 'fails']);
  expect(down.code, 'a model that never answers is a failure').not.toBe(0);
});
