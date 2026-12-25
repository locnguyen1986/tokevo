import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { expect } from '@playwright/test';
import type { Seen } from './provider';

export type Json = Record<string, any>;

function env(name: string): string {
  const value = process.env[name];
  if (!value) throw new Error(`${name} is not set: start this suite with qa/install/run.sh`);
  return value;
}

export const BASE = env('QA_BASE_URL');
export const CONSOLE = env('QA_CONSOLE_URL');
export const PROVIDER = env('QA_PROVIDER_URL');
export const STATE = env('QA_INSTALL_STATE');

export interface Person {
  id: string;
  email: string;
  password: string;
  token: string;
  refresh: string;
}

export interface Install {
  owner: Person;
  member: Person;
  key: string;
  model: string;
  organization: number;
}

export const SMALL = 'small';
export const LARGE = 'large';
export const JUDGE = 'judge';
export const FAILS = 'fails';
export const AUTO = 'tokevo/auto';

export function install(): Install {
  return JSON.parse(readFileSync(STATE, 'utf8')) as Install;
}

export function up(): Json {
  return JSON.parse(readFileSync(env('QA_INSTALL_UP'), 'utf8')) as Json;
}

export interface Reply {
  status: number;
  headers: Headers;
  text: string;
  body: any;
}

export async function call(method: string, path: string, token: string | null, data?: unknown, headers: Record<string, string> = {}): Promise<Reply> {
  const response = await fetch(path.startsWith('http') ? path : BASE + path, {
    method,
    headers: {
      ...(token ? { authorization: `Bearer ${token}` } : {}),
      ...(data === undefined ? {} : { 'content-type': 'application/json' }),
      ...headers,
    },
    body: data === undefined ? undefined : JSON.stringify(data),
  });
  const text = await response.text();
  let body: unknown = null;
  try {
    body = JSON.parse(text);
  } catch {
    body = null;
  }
  return { status: response.status, headers: response.headers, text, body };
}

export async function ok(method: string, path: string, token: string | null, data?: unknown, headers?: Record<string, string>): Promise<any> {
  let r = await call(method, path, token, data, headers);
  for (let n = 0; r.status === 429 && r.body?.error === 'rate_limited' && n < 10; n++) {
    await new Promise((resolve) => setTimeout(resolve, 1000 * Number(r.headers.get('retry-after') ?? 1)));
    r = await call(method, path, token, data, headers);
  }
  expect(r.status, `${method} ${path}: ${r.text.slice(0, 400)}`).toBeLessThan(300);
  return r.body;
}

export function cli(args: string[], options: { env?: Record<string, string>; input?: string; cwd?: string } = {}): { code: number; out: string; json: any } {
  const run = spawnSync(env('QA_CLI'), args, {
    encoding: 'utf8',
    input: options.input,
    cwd: options.cwd,
    timeout: 60_000,
    env: { ...process.env, HOME: env('QA_CLI_HOME'), ...options.env },
  });
  let json: unknown = null;
  try {
    json = JSON.parse(run.stdout);
  } catch {
    json = null;
  }
  return { code: run.status ?? -1, out: run.stdout + run.stderr, json };
}

export async function seen(): Promise<Seen[]> {
  return (await (await fetch(`${PROVIDER}/seen`)).json()) as Seen[];
}

export const APIS = ['chat/completions', 'messages', 'responses'] as const;
export type Api = (typeof APIS)[number];

export function ask(api: Api, model: string, text: string, extra: Json = {}): Json {
  const messages = [{ role: 'user', content: text }];
  if (api === 'responses') return { model, input: messages, ...extra };
  return { model, max_tokens: 200, messages, ...extra };
}

export async function complete(api: Api, model: string, text: string, extra: Json = {}, headers: Record<string, string> = {}, key = install().key): Promise<Reply> {
  return call('POST', `/v1/${api}`, key, ask(api, model, text, extra), headers);
}

export function events(text: string): Json[] {
  return [...text.matchAll(/^data: (\{.*\})$/gm)].map((m) => JSON.parse(m[1]) as Json);
}

export function textOf(api: Api, r: Reply): string {
  if (r.body) {
    if (api === 'chat/completions') return r.body.choices[0].message.content ?? '';
    if (api === 'messages') return r.body.content.map((c: Json) => c.text ?? '').join('');
    return r.body.output.flatMap((o: Json) => o.content ?? []).map((c: Json) => c.text ?? '').join('');
  }
  const all = events(r.text);
  if (api === 'chat/completions') return all.map((e) => e.choices?.[0]?.delta?.content ?? '').join('');
  if (api === 'messages') return all.map((e) => e.delta?.text ?? '').join('');
  return all.filter((e) => e.type === 'response.output_text.delta').map((e) => e.delta).join('');
}

export async function eventually<T>(what: string, read: () => Promise<T>, good: (value: T) => boolean, seconds = 40, every = 0.5): Promise<T> {
  const end = Date.now() + seconds * 1000;
  for (;;) {
    const value = await read();
    if (good(value)) return value;
    if (Date.now() > end) throw new Error(`${what} did not happen in ${seconds} s; last seen: ${JSON.stringify(value).slice(0, 600)}`);
    await new Promise((resolve) => setTimeout(resolve, every * 1000));
  }
}
