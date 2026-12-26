import { existsSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { test, expect } from '@playwright/test';
import { call, install, ok, type Json } from './install';

const here = path.dirname(fileURLToPath(import.meta.url));
const services = path.join(here, '..', '..', 'tokevo-services', 'services');
const { owner, member, organization } = install();

interface Operation {
  method: string;
  path: string;
  tag: string;
  query: string[];
}

const operations: Operation[] = ['core', 'auth'].flatMap((name) => {
  const spec = JSON.parse(readFileSync(path.join(services, name, 'swagger', 'swagger.json'), 'utf8')) as Json;
  return Object.entries(spec.paths as Record<string, Record<string, Json>>).flatMap(([route, methods]) =>
    Object.entries(methods).map(([method, op]) => ({
      method: method.toUpperCase(),
      path: name === 'auth' && route.startsWith('/auth/') ? `/api${route}` : route,
      tag: op.tags?.[0] ?? '',
      query: ((op.parameters ?? []) as Json[]).filter((p) => p.required && p.in === 'query').map((p) => p.name as string),
    })));
});

const PUBLIC = new Set([
  'POST /api/auth/cli/sessions', 'POST /api/auth/cli/sessions/token', 'POST /api/auth/preview-login', 'POST /api/auth/refresh-token', 'POST /api/auth/logout', 'POST /api/auth/service-tokens/validate',
  'GET /healthz', 'GET /readyz', 'GET /v1/auth-config', 'POST /v1/auth/oidc/token', 'GET /v1/healthz', 'GET /v1/readyz', 'GET /v1/status', 'GET /v1/version',
]);

const COVERED_BY: Record<string, string> = {
  'inference.spec.ts': 'Chat Completions API,Anthropic Messages API,Responses API,Model API,Admin Model API,Admin Model Catalog API,Admin Provider API,Server API',
  'guardrails.spec.ts': 'Guardrails',
  'routing.spec.ts': 'System One API',
  'spending.spec.ts': 'Usage,Prompts API',
  'projects.spec.ts': 'Projects API',
  'whole-setup.spec.ts': 'Admin Setup API',
  'billing/billing.spec.ts': 'Billing',
  'people.spec.ts': 'Admin,Admin Organization,Admin People,admin,admin-rbac,rbac,auth',
  'cli.spec.ts': 'Connect API,Outcomes,Usage reports',
  'contract.spec.ts': 'Audio API,Images API,Realtime API,Web API,Platform status,ops',
};

const url = (op: Operation, fill = '1') => op.path.replace(/\{[^}]+\}/g, fill);

test('every part of the API has a suite', () => {
  const covered = new Set(Object.entries(COVERED_BY).flatMap(([file, tags]) => {
    expect(existsSync(path.join(here, file)), file).toBe(true);
    return tags.split(',');
  }));
  const tags = new Set(operations.map((op) => op.tag));
  expect([...tags].filter((tag) => !covered.has(tag)), 'write a test for this part, then name its suite in COVERED_BY').toEqual([]);
  expect(operations.length).toBeGreaterThan(200);
});

test('nothing answers without a credential, except what is public', async () => {
  const open: string[] = [];
  for (const op of operations) {
    if (PUBLIC.has(`${op.method} ${op.path}`)) continue;
    const r = await call(op.method, url(op), null, op.method === 'GET' ? undefined : {});
    if (![401, 403, 404].includes(r.status)) open.push(`${op.method} ${op.path}: ${r.status} ${r.text.slice(0, 120)}`);
  }
  expect(open).toEqual([]);
});

test('a member cannot use the platform administration', async () => {
  const open: string[] = [];
  for (const op of operations) {
    if (!op.path.startsWith('/v1/admin/') || op.path.startsWith('/v1/admin/active-org')) continue;
    const r = await call(op.method, url(op, '999999'), member.token, op.method === 'GET' ? undefined : {});
    if (![401, 403, 404].includes(r.status)) open.push(`${op.method} ${op.path}: ${r.status} ${r.text.slice(0, 120)}`);
  }
  expect(open).toEqual([]);
});

test('a member cannot change the organization', async () => {
  const open: string[] = [];
  for (const op of operations) {
    if (!op.path.startsWith('/v1/admin/active-org') || op.method === 'GET') continue;
    const r = await call(op.method, `${url(op, '999999')}?expected_organization_id=${organization}`, member.token, {});
    if (![401, 403, 404].includes(r.status)) open.push(`${op.method} ${op.path}: ${r.status} ${r.text.slice(0, 120)}`);
  }
  expect(open).toEqual([]);
});

test('an administrator\'s inference key cannot administer', async () => {
  test.setTimeout(240_000);
  const key = await ok('POST', '/api/auth/api-keys', owner.token, { organization_id: organization, name: 'pasted-into-a-tool' });
  const open: string[] = [];
  let refused = 0;
  for (const op of operations) {
    if (!/^\/v1\/admin\/|^(\/api)?\/auth\/(admin|rbac|service-tokens|service-accounts)(\/|$)/.test(op.path)) continue;
    if (op.path.endsWith('/rbac/snapshot') || op.path.endsWith('/service-tokens/validate')) continue;
    let r = await call(op.method, url(op, '999999'), key.key, op.method === 'GET' ? undefined : {});
    while (r.status === 429) {
      await new Promise((resolve) => setTimeout(resolve, 5000));
      r = await call(op.method, url(op, '999999'), key.key, op.method === 'GET' ? undefined : {});
    }
    if (r.status === 403 && r.text.includes('inference_key_on_management_route')) refused++;
    else open.push(`${op.method} ${op.path}: ${r.status} ${r.text.slice(0, 120)}`);
  }
  expect(open).toEqual([]);
  expect(refused).toBeGreaterThan(100);
  expect((await call('GET', '/v1/usage/me', key.key)).status, 'it still reads its own usage').toBe(200);
  expect((await call('GET', '/v1/models', key.key)).status).toBe(200);
});

test('every read answers the administrator without a server error', async () => {
  test.setTimeout(240_000);
  const broken: string[] = [];
  let answered = 0;
  for (const op of operations.filter((o) => o.method === 'GET')) {
    const known = op.path.replace('{id}', op.path.includes('/organizations/') ? String(organization) : owner.id).replace('{user_id}', owner.id);
    const query = op.query.length ? `?${op.query.map((name) => `${name}=1`).join('&')}` : '';
    let r = await call('GET', url({ ...op, path: known }) + query, owner.token);
    if (r.status === 429) {
      await new Promise((resolve) => setTimeout(resolve, 1000 * Number(r.headers.get('retry-after') ?? 2)));
      r = await call('GET', url({ ...op, path: known }) + query, owner.token);
    }
    if (r.status < 300) answered += 1;
    if ((r.status >= 500 && r.status !== 503) || r.status === 401) broken.push(`GET ${op.path}: ${r.status} ${r.text.slice(0, 160)}`);
  }
  expect(broken).toEqual([]);
  expect(answered).toBeGreaterThan(60);
});

test('what needs its own provider says so', async () => {
  const { key } = install();
  for (const [route, body] of [
    ['/v1/audio/speech', { model: 'small', input: 'hello', voice: 'a' }],
    ['/v1/web_search', { query: 'tokevo' }],
  ] as const) {
    const r = await call('POST', route, key, body);
    expect(r.status, `${route}: ${r.text.slice(0, 200)}`).toBeGreaterThanOrEqual(400);
    expect(r.status, `${route}: ${r.text.slice(0, 200)}`).not.toBe(500);
    expect(r.body, route).toBeTruthy();
  }
  expect((await ok('GET', '/v1/status', null))).toBeTruthy();
});
