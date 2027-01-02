import { spawnSync } from 'node:child_process';
import { chmodSync, existsSync, mkdtempSync, readFileSync, symlinkSync, writeFileSync } from 'node:fs';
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

function factory(args: string[], command: string, credential = key): { code: number; out: string; log: string[]; report: Json } {
  const [log, report] = [path.join(dir, `log-${Math.random()}`), path.join(dir, `report-${Math.random()}.json`)];
  const run = cli(['run', ...args, '--report', report, '--', 'sh', '-c', command], { cwd: dir, env: { PATH: `${dir}:${process.env.PATH}`, FACTORY_LOG: log, TOKEVO_API_KEY: credential, TOKEVO_BASE_URL: BASE } });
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
  expect(run.out).toContain('no request was served by Tokevo');
  expect(factory(['--budget', '0'], 'echo never').out).toContain('is not a budget');
});

test('an agent stays in the run when the factory gives it none of the environment', () => {
  const clean = 'env -i PATH="$PATH" HOME="$HOME" FACTORY_LOG="$FACTORY_LOG"';
  const run = factory(['--model', LARGE], `${clean} claude --version && ${clean} claude -p "build it"`);
  expect(run.code, run.out).toBe(0);
  expect(run.out).toContain('2.1.198 (Claude Code)');
  expect(run.log.map((l) => l.slice(0, 3))).toEqual(['200']);
  expect(run.report).toMatchObject({ state: 'completed', requests: 1 });
});

test('a factory is told to name a model instead of being asked to pick one', () => {
  const run = factory([], 'claude -p --model=sonnet "build it"');
  expect(run.code).not.toBe(0);
  expect(run.out).toContain('tokevo run --model');
  expect(run.log).toEqual([]);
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

test('the GitHub Action needs only a key: it runs the factory, writes the cost and reports the merge', async () => {
  const home = mkdtempSync(path.join(tmpdir(), 'tokevo-qa-action-'));
  const file = (name: string, body = '') => {
    writeFileSync(path.join(home, name), body, { mode: 0o755 });
    return path.join(home, name);
  };
  symlinkSync(path.resolve(process.env.QA_CLI!), path.join(home, 'tokevo'));
  file('gh', `#!/usr/bin/env node
const { existsSync, readFileSync, writeFileSync } = require('node:fs');
const at = process.env.HOME + '/comment.json';
const args = process.argv.slice(2);
if (args[1] === 'user') process.exit(1);
if (args.includes('--input')) writeFileSync(at, JSON.stringify([{ id: 1, user: { login: 'github-actions[bot]' }, body: JSON.parse(readFileSync(0, 'utf8')).body }]));
else console.log(existsSync(at) ? readFileSync(at, 'utf8') : '[]');
`);
  const pull = { number: 12, merged: true, merge_commit_sha: 'c0ffee', title: 'Add search', html_url: 'https://github.com/acme/shop/pull/12', merged_at: new Date().toISOString(), additions: 20, deletions: 1, changed_files: 2 };
  const action = (event: Json, command: string) =>
    spawnSync('bash', [path.resolve(import.meta.dirname, '../../action/tokevo.sh')], {
      cwd: home, encoding: 'utf8', timeout: 60_000,
      env: {
        PATH: `${home}:${dir}:${process.env.PATH}`, HOME: home, FACTORY_LOG: path.join(home, 'log'), TOKEVO_API_KEY: key, TOKEVO_BASE_URL: BASE,
        GITHUB_REPOSITORY: 'acme/shop', GITHUB_RUN_ID: String(Date.now()), GITHUB_RUN_ATTEMPT: '1', GITHUB_JOB: 'build', GITHUB_ACTION: 'tokevo', GITHUB_SERVER_URL: 'https://github.com',
        GITHUB_ACTION_PATH: path.resolve(import.meta.dirname, '../../action'), GITHUB_EVENT_PATH: file('event.json', JSON.stringify(event)), GITHUB_OUTPUT: file('output'),
        INPUT_RUN: command, INPUT_BUDGET: '1', INPUT_MODEL: LARGE, INPUT_NAME: 'factory', INPUT_PULL_REQUEST: '', INPUT_COMMENT: 'true', INPUT_GITHUB_TOKEN: 'unused', INPUT_VERSION: 'latest',
      },
    });
  const ran = action({ pull_request: { number: 12 } }, 'claude -p "build it" && codex exec "review it"');
  expect(ran.status, ran.stdout + ran.stderr).toBe(0);
  const id = /run-id=(\S+)/.exec(readFileSync(path.join(home, 'output'), 'utf8'))![1];
  expect(readFileSync(path.join(home, 'comment.json'), 'utf8')).toContain('less than $0.01');
  const merged = action({ action: 'closed', pull_request: pull }, '');
  expect(merged.status, merged.stdout + merged.stderr).toBe(0);
  const run = ((await ok('GET', RUNS, owner.token)).runs as Json[]).find((r) => r.id === id)!;
  expect(run).toMatchObject({ requests: 2, budget_usd: '1', result: { kind: 'pr_merged', title: 'Add search' } });
});

test('the key of an agent runs a factory and reports its merge', async () => {
  const made = await ok('POST', '/auth/service-accounts', owner.token, { name: `factory-${Date.now()}`, first_key: { name: 'ci', expires_in_days: 30 } });
  const run = factory(['--budget', '1', '--model', LARGE], 'claude -p "build it"', made.secret);
  expect(run.code, run.out).toBe(0);
  expect(run.report).toMatchObject({ requests: 1, budget_usd: '1' });
  await ok('POST', '/v1/outcomes', made.secret, { kind: 'pr_merged', external_id: `github:acme/bot#${Date.now()}`, title: 'By an agent', run_ids: [run.report.run_id] });
  const listed = ((await ok('GET', RUNS, owner.token)).runs as Json[]).find((r) => r.id === run.report.run_id)!;
  expect(listed.result).toMatchObject({ title: 'By an agent' });
});
