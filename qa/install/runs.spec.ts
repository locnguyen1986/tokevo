import { chmodSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { test, expect } from '@playwright/test';
import { BASE, LARGE, call, cli, complete, eventually, install, ok, type Json } from './install';

const { owner, member, key, organization } = install();
const RUNS = '/v1/admin/active-org/workload-runs';
const PRICE = 0.00027;

const dir = mkdtempSync(path.join(tmpdir(), 'tokevo-qa-factory-'));
const script = (name: string, body: string) => {
  writeFileSync(path.join(dir, name), body);
  chmodSync(path.join(dir, name), 0o755);
};

const SEND = `
const { appendFileSync, readFileSync } = require('node:fs');
async function send(url, headers, body) {
  const r = await fetch(url, { method: 'POST', headers: { 'content-type': 'application/json', ...headers }, body: JSON.stringify(body) });
  appendFileSync(process.env.FACTORY_LOG, r.status + ' ' + (await r.text()).slice(0, 300).replace(/\\n/g, ' ') + '\\n');
  if (!r.ok) process.exitCode = 1;
}
const linesOf = (text) => Object.fromEntries((text ?? '').split('\\n').filter(Boolean).map((l) => { const i = l.indexOf(':'); return [l.slice(0, i).trim(), l.slice(i + 1).trim()]; }));
const messages = [{ role: 'user', content: 'hello' }];
`;

test.beforeAll(() => {
  script('claude', `#!/usr/bin/env node${SEND}
const args = process.argv.slice(2);
if (args[0] === '--version') { console.log('2.1.198 (Claude Code)'); process.exit(0); }
const env = JSON.parse(readFileSync(args[args.indexOf('--settings') + 1], 'utf8')).env;
console.log(JSON.stringify({ result: 'done', prompt: args.at(-1) }));
send(env.ANTHROPIC_BASE_URL + '/v1/messages', { authorization: 'Bearer ' + env.ANTHROPIC_AUTH_TOKEN, ...linesOf(env.ANTHROPIC_CUSTOM_HEADERS) }, { model: '${LARGE}', max_tokens: 50, messages });
`);
  script('codex', `#!/usr/bin/env node${SEND}
const args = process.argv.slice(2);
if (args[0] === '--version') { console.log('codex-cli 0.98.0'); process.exit(0); }
const provider = args.find((a) => a.startsWith('model_providers.tokevo='));
const header = (name) => new RegExp('"' + name + '" = "([^"]+)"').exec(provider)?.[1];
send(/base_url = "([^"]+)"/.exec(provider)[1] + '/responses', { authorization: 'Bearer ' + process.env.TOKEVO_API_KEY, 'x-tokevo-run-id': header('X-Tokevo-Run-Id') }, { model: '${LARGE}', input: messages });
`);
  script('sdk', `#!/usr/bin/env node${SEND}
send(process.env.ANTHROPIC_BASE_URL + '/v1/messages', { 'x-api-key': process.env.ANTHROPIC_API_KEY, ...linesOf(process.env.ANTHROPIC_CUSTOM_HEADERS) }, { model: '${LARGE}', max_tokens: 50, messages });
`);
});

function factory(args: string[], command: string): { code: number; out: string; log: string[]; report: Json } {
  const [log, report] = [path.join(dir, `log-${Math.random()}`), path.join(dir, `report-${Math.random()}.json`)];
  const run = cli(['run', ...args, '--report', report, '--', 'sh', '-c', command], { cwd: dir, env: { PATH: `${dir}:${process.env.PATH}`, FACTORY_LOG: log, TOKEVO_API_KEY: key, TOKEVO_BASE_URL: BASE } });
  return {
    ...run,
    log: existsSync(log) ? readFileSync(log, 'utf8').trim().split('\n') : [],
    report: existsSync(report) ? (JSON.parse(readFileSync(report, 'utf8')) as Json) : {},
  };
}

test('every agent a factory starts is in one run, with one cost', async () => {
  const run = factory(['--tag', 'exp-factory', '--model', LARGE], `claude -p --model opus "build it" && codex exec "review it" && sdk`);
  expect(run.log.map((l) => l.slice(0, 3)), run.out).toEqual(['200', '200', '200']);
  expect(run.code).toBe(0);
  expect(run.out).toContain('{"result":"done","prompt":"build it"}');
  expect(run.report).toMatchObject({ state: 'completed', requests: 3, budget_usd: null, budget_reached: false });
  expect(Number(run.report.cost_usd)).toBeCloseTo(3 * PRICE, 9);
  const listed = ((await ok('GET', RUNS, owner.token)).runs as Json[]).find((r) => r.id === run.report.run_id)!;
  expect(listed).toMatchObject({ workload: 'factory', state: 'completed', requests: 3, models: [LARGE], result: null });
});

test('at its budget a run is refused, and other work is not', async () => {
  const run = factory(['--budget', '0.0005', '--model', LARGE], 'for i in 1 2 3 4 5 6; do claude -p "again" || exit 9; sleep 1.5; done');
  const statuses = run.log.map((l) => Number(l.slice(0, 3)));
  expect(statuses[0], run.out).toBe(200);
  expect(statuses.at(-1)).toBe(400);
  expect(statuses.indexOf(400), 'it stops soon after the budget').toBeLessThanOrEqual(4);
  expect(run.log.at(-1)).toContain('run_budget_reached');
  expect(run.code, 'the command’s own exit code').toBe(9);
  expect(run.report).toMatchObject({ state: 'failed', budget_reached: true, budget_usd: '0.0005' });
  expect(run.out).toContain('refused further requests');
  expect((await complete('messages', LARGE, 'hello')).status, 'the same key outside the run').toBe(200);
});

test('a command that uses no Tokevo says so, and its exit code comes through', () => {
  const run = factory([], 'echo built; exit 7');
  expect(run.code).toBe(7);
  expect(run.out).toContain('built');
  expect(run.out).toContain('no request came through Tokevo');
  expect(factory(['--budget', '0'], 'echo never').out).toContain('is not a budget');
});

test('a merged pull request takes the cost of its runs', async () => {
  const run = factory(['--model', LARGE], 'claude -p "build it"');
  const report = { kind: 'pr_merged', external_id: 'github:acme/factory#7', title: 'Add checkout', url: 'https://github.com/acme/factory/pull/7', run_ids: [run.report.run_id] };
  await ok('POST', '/v1/outcomes', key, report);
  const listed = await eventually('the run has its result', async () => ((await ok('GET', RUNS, owner.token)).runs as Json[]).find((r) => r.id === run.report.run_id), (r) => Boolean(r?.result));
  expect(listed!.result).toEqual({ kind: 'pr_merged', status: 'reported', title: 'Add checkout', url: 'https://github.com/acme/factory/pull/7' });
});

test('runs of an organization are for its administrators, and a budget cannot be raised', async () => {
  expect((await call('GET', RUNS, member.token)).status).toBe(403);
  expect((await call('GET', RUNS, key)).status).toBe(403);
  expect((await call('GET', `${RUNS}?limit=1000`, owner.token)).status).toBe(400);
  const run = (budget: string) => call('POST', '/v1/workload-runs', owner.token, { external_id: `fixed-${organization}`, workload: 'factory-budget', acceptance: 'exit 0', budget_usd: budget });
  expect((await run('1')).body.budget_usd).toBe('1');
  expect((await run('1')).status).toBe(201);
  expect((await run('2')).status).toBe(409);
  expect((await run('-1')).status).toBe(400);
});
