import { mkdirSync, writeFileSync } from 'node:fs';
import { spawn } from 'node:child_process';
import path from 'node:path';
import { test, expect } from '@playwright/test';
import { BASE, PROVIDER, SMALL, STATE, cli, eventually, install, ok, textOf, complete } from './install';

const { owner } = install();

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
