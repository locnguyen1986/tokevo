import { copyFileSync, mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { spawn, spawnSync } from 'node:child_process';
import path from 'node:path';
import { test, expect } from '@playwright/test';
import { BASE, LARGE, PROVIDER, SMALL, STATE, call, cli, eventually, install, ok, textOf, complete, type Json } from './install';

const { owner, member, organization, key } = install();

test('every command explains itself', () => {
  const list = cli(['--help']).out;
  const commands = [...list.split('Commands:')[1].split('Options:')[0].matchAll(/^ {2}([a-z-]+)\s/gm)].map((m) => m[1]).filter((c) => c !== 'help');
  expect(commands.length).toBeGreaterThan(20);
  for (const command of commands) {
    const help = cli([command, '--help']);
    expect(help.code, command).toBe(0);
    expect(help.out, command).toContain('Usage:');
  }
});

test('up answers again at once with a working key', () => {
  const again = cli(['up', '--json']);
  expect(again.code, again.out).toBe(0);
  expect(again.json).toMatchObject({ ok: true, base_url: BASE });
});

test('doctor finds nothing wrong', () => {
  const r = cli(['doctor', '--json']);
  expect(r.code, r.out).toBe(0);
  expect(r.json.ok).toBe(true);
});

test('admin lists, creates and explains', () => {
  expect(JSON.stringify(cli(['admin', 'provider', 'list']).json)).toContain('scripted');
  expect(JSON.stringify(cli(['admin', 'model', 'list']).json)).toContain(SMALL);
  expect(cli(['admin', 'key', 'create', 'from-cli']).out).toMatch(/sk_/);
  expect(cli(['admin', 'key', 'list']).out).not.toMatch(/sk_[A-Za-z0-9]{20}/);
  const wrong = cli(['admin', 'api', 'GET', '/v1/nothing']);
  expect(wrong.code).not.toBe(0);
  expect(wrong.json.error).toBeTruthy();
});

test('an agent can run many commands in a row', () => {
  const start = Date.now();
  for (let n = 0; n < 15; n++) expect(cli(['admin', 'key', 'list']).code).toBe(0);
  expect(Date.now() - start, 'one sign-in serves them all').toBeLessThan(15_000);
});

test('a file with limits is applied once', () => {
  const file = path.join(path.dirname(STATE), 'limits.yaml');
  writeFileSync(file, 'limits:\n  each_person: 500\n');
  const first = cli(['admin', 'apply', file]);
  expect(first.json, `${first.code} ${first.out}`).toMatchObject({ ok: true, changed: true });
  expect(cli(['admin', 'apply', file]).json).toMatchObject({ ok: true, changed: false });
});

test('a person signs in with a token, sees usage and switches organization', () => {
  const env = { TOKEVO_API_URL: BASE };
  const signed = cli(['auth-token', '--stdin', '--api-url', BASE, '--org', 'Tokevo'], { env, input: owner.token });
  expect(signed.code, signed.out).toBe(0);
  expect(cli(['status'], { env }).out).toContain(owner.email);
  const usage = cli(['usage'], { env });
  expect(usage.code, usage.out).toBe(0);
  expect(cli(['org', 'list'], { env }).code).toBe(0);
});

test('an agent is started with the address and the key', () => {
  const bin = path.join(path.dirname(STATE), 'home', '.local', 'bin');
  const fake = path.join(bin, 'claude');
  spawnFake(fake);
  const r = cli(['launch', 'claude', '--model', SMALL, '--', '-p', 'hi'], { env: { PATH: `${bin}:${process.env.PATH}`, TOKEVO_API_URL: BASE, TOKEVO_CLAUDE_VERSION: '2.1.263' } });
  expect(r.out).toContain(`base=${BASE}`);
  expect(r.out).toContain('token=set');
});

function spawnFake(file: string): void {
  mkdirSync(path.dirname(file), { recursive: true });
  writeFileSync(file, '#!/bin/sh\nif [ "$1" = "--version" ]; then echo "2.1.263 (Claude Code)"; exit 0; fi\necho "base=$ANTHROPIC_BASE_URL"\n[ -n "$ANTHROPIC_AUTH_TOKEN$ANTHROPIC_API_KEY$(printf %s "$*" | grep -o settings)" ] && echo token=set\n', { mode: 0o755 });
}

test('a model on this computer is shared without a port', async () => {
  const child = spawn(process.env.QA_CLI!, ['connect', '--target', `${PROVIDER}/v1`, '--model', 'on-a-laptop', '--name', 'laptop', '--approve', '--json'], {
    stdio: ['ignore', 'pipe', 'pipe'], env: { ...process.env, HOME: process.env.QA_CLI_HOME },
  });
  let out = '';
  child.stdout.on('data', (d) => { out += d; });
  child.stderr.on('data', (d) => { out += d; });
  try {
    const line = await eventually('the computer is connected', async () => out, (text) => /"ok":\s*true/.test(text));
    expect(JSON.parse(line.split('\n').find((l) => l.startsWith('{'))!).models).toEqual(['on-a-laptop']);
    const r = await eventually('the shared model answers', () => complete('chat/completions', 'on-a-laptop', 'hello'), (one) => one.status === 200);
    expect(textOf('chat/completions', r)).toBe('hello from on-a-laptop');
  } finally {
    child.kill('SIGTERM');
  }
});

test('work and its outcome are reported', async () => {
  const run = await ok('POST', '/v1/workload-runs', owner.token, { external_id: 'nightly-1', workload: 'nightly', acceptance: 'the report is sent' });
  expect((await ok('GET', `/v1/workload-runs/${run.id ?? run.data.id}`, owner.token))).toBeTruthy();
  const report = { kind: 'pr_merged', external_id: 'github:acme/web#1', occurred_at: new Date().toISOString() };
  await ok('POST', '/v1/outcomes', owner.token, report);
  expect(JSON.stringify(await ok('GET', '/v1/outcomes', owner.token))).toContain('github:acme/web#1');
});

test('a result costs its own work and the work that failed', async () => {
  const VALUE = '/v1/admin/active-org/usage/analytics/value';
  const machine = await ok('POST', '/api/auth/api-keys', owner.token, { organization_id: organization, kind: 'inference', name: 'results' });
  const value = async (path = VALUE): Promise<Json> => ok('GET', `${path}?api_key_id=${machine.id}`, owner.token);
  const work = async (id: string): Promise<Json> => {
    const execution = (await complete('chat/completions', LARGE, 'hello', {}, {}, machine.key)).headers.get('x-tokevo-execution-id')!;
    const sent = await eventually('the outcome is linked', () =>
      call('POST', '/v1/outcomes', machine.key, { kind: 'pr_merged', external_id: id, occurred_at: new Date().toISOString(), execution_ids: [execution] }), (r) => r.status === 201);
    return sent.body.data;
  };
  const decide = (o: Json, status: string, token: string, revision = o.revision) =>
    call('POST', `/v1/outcomes/${o.id}/verify`, token, { expected_revision: revision, status, rubric_version: 'manual-v1', reason: 'checked' });

  const good = await work('github:acme/shop#1');
  const bad = await work('github:acme/shop#2');
  const unchecked = (await value()).outcomes.results;
  expect(unchecked).toMatchObject({ reported: 2, accepted: 0, cost_per_accepted: null });
  expect(Number(unchecked.cost_per_result)).toBeCloseTo(0.00027, 9);

  expect((await decide(good, 'accepted', member.token)).status, 'a member may not decide').toBe(403);
  expect((await decide(good, 'accepted', owner.token)).status).toBeLessThan(300);
  expect((await decide(bad, 'rejected', owner.token)).status).toBeLessThan(300);
  const checked = await value();
  expect(checked.outcomes.results).toMatchObject({ accepted: 1, rejected: 1, reported: 0 });
  expect(Number(checked.outcomes.results.cost_per_accepted), 'the rejected one is paid by the accepted one').toBeCloseTo(0.00054, 9);
  expect(Number(checked.outcomes.results.failed_cost_usd)).toBeCloseTo(0.00027, 9);
  expect(checked.by_team).toHaveLength(1);
  expect((await ok('GET', '/v1/usage/me/analytics/value', owner.token)).by_team).toEqual([]);
});

test('the command gets a name of its own', async () => {
  const SETTING = '/v1/admin/config/CLI_COMMAND';
  const name = async () => (await ok('GET', '/v1/auth-config', '')).cli_command;
  expect(await name()).toBe('tokevo');
  expect((await call('PATCH', SETTING, owner.token, { value: 'git' })).status).toBe(400);
  expect((await call('PATCH', SETTING, owner.token, { value: 'a; rm' })).status).toBe(400);
  expect((await call('PATCH', SETTING, member.token, { value: 'acme' })).status, 'a member may not').toBe(403);
  await ok('PATCH', SETTING, owner.token, { value: 'acme' });
  expect(await name()).toBe('acme');
  await ok('DELETE', `${SETTING}/override`, owner.token);
  expect(await name()).toBe('tokevo');

  const home = path.join(path.dirname(STATE), 'named');
  const bin = path.join(home, '.local', 'bin');
  mkdirSync(bin, { recursive: true });
  copyFileSync(process.env.QA_CLI!, path.join(bin, 'tokevo'));
  spawnFake(path.join(bin, 'claude'));
  const run = (command: string, args: string[]) => {
    const r = spawnSync(path.join(bin, command), args, { encoding: 'utf8', env: { ...process.env, HOME: home, PATH: `${bin}:${process.env.PATH}`, TOKEVO_API_URL: BASE, TOKEVO_API_KEY: key, TOKEVO_BASE_URL: BASE, TOKEVO_CLAUDE_VERSION: '2.1.263' } });
    return { code: r.status, out: `${r.stdout}${r.stderr}` };
  };
  expect(run('tokevo', ['alias', 'claude']).code, 'never hides another program').toBe(1);
  expect(run('tokevo', ['alias', 'xyx']).out).toContain('xyx launch claude');
  expect(run('xyx', ['--help']).out).toContain('xyx launch claude');
  const launched = run('xyx', ['launch', 'claude', '--model', SMALL, '--', '-p', 'hi']);
  expect(launched.out).toContain(`base=${BASE}`);
  expect(run('tokevo', ['alias', 'xyx', '--remove']).code).toBe(0);
  expect(run('tokevo', ['--version']).code).toBe(0);
  rmSync(home, { recursive: true, force: true });
});
