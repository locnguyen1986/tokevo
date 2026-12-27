import { spawnSync } from 'node:child_process';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { test, expect } from '@playwright/test';
import { LARGE, SMALL, call, cli, complete, eventually, install, ok, type Json } from './install';

const { owner, member, organization } = install();
const PROJECTS = '/v1/admin/active-org/projects';
const MINE = '/v1/usage/active-org/projects';
const WEEK = '/v1/admin/active-org/weekly-summary';

async function newKey(token: string, name: string): Promise<Json> {
  return ok('POST', '/api/auth/api-keys', token, { organization_id: organization, kind: 'inference', name });
}

async function send(tags: string, key?: string, model = LARGE): Promise<void> {
  expect((await complete('chat/completions', model, 'hello', {}, { 'x-tokevo-tag': tags }, key)).status).toBe(200);
}

const costOf = async (id: string): Promise<Json | undefined> =>
  ((await ok('GET', `${PROJECTS}/costs`, owner.token)).projects as Json[]).find((row) => row.project.id === id);

test('a project costs what its tags and keys cost, each request once', async () => {
  const machine = await newKey(owner.token, 'project-machine');
  await send('repo:acme/shop');
  await send('repo:acme/shop,app:shop', machine.key);
  await send('exp-7', machine.key);
  const suggested = await eventually('the repository is suggested', async () =>
    ((await ok('GET', `${PROJECTS}/suggestions`, owner.token)).data as Json[]).find((s) => s.tag === 'repo:acme/shop' && s.requests === 2), Boolean);
  expect(Number(suggested!.cost_usd)).toBeCloseTo(0.00054, 9);

  const shop = await ok('POST', PROJECTS, owner.token, {
    name: 'Shop', monthly_budget_usd: '0.01',
    sources: [{ kind: 'tag', value: 'Repo:Acme/Shop' }, { kind: 'tag', value: 'app:shop' }, { kind: 'api_key', value: machine.id, label: 'project-machine' }],
  });
  expect(shop.sources.map((s: Json) => s.value)).toContain('repo:acme/shop');
  const row = await eventually('three requests are in the project', () => costOf(shop.id), (r) => r?.requests === 3);
  expect(Number(row!.cost_usd)).toBeCloseTo(0.00081, 9);
  expect(row!.budget_state).toBe('under');

  const all = await ok('GET', `${PROJECTS}/costs`, owner.token);
  expect(Number(all.total.cost_usd)).toBeCloseTo(Number(all.unassigned.cost_usd) + 0.00081, 6);
  const split = await ok('GET', `${PROJECTS}/${shop.id}/costs`, owner.token);
  expect(split.models.map((m: Json) => m.name)).toEqual([LARGE]);
  expect(((await ok('GET', `${PROJECTS}/suggestions`, owner.token)).data as Json[]).map((s) => s.tag)).not.toContain('repo:acme/shop');

  const taken = await call('POST', PROJECTS, owner.token, { name: 'Other', sources: [{ kind: 'tag', value: 'app:shop' }] });
  expect(taken.status).toBe(409);
  expect(taken.text).toContain('Shop');
  expect((await call('POST', PROJECTS, owner.token, { name: 'Other', sources: [{ kind: 'tag', value: 'two words' }] })).status).toBe(400);
  expect((await call('GET', `${PROJECTS}/costs?start_date=2020-01-01&end_date=2021-01-01`, owner.token)).status).toBe(400);

  const archived = await ok('POST', `${PROJECTS}/${shop.id}/archive`, owner.token);
  expect(archived.archived_at).toBeTruthy();
  expect((await costOf(shop.id))!.project.archived_at, 'its past cost stays visible').toBeTruthy();
  await ok('POST', `${PROJECTS}/${shop.id}/unarchive`, owner.token);
});

test('a request in two projects counts in both and once in the total', async () => {
  const one = await ok('POST', PROJECTS, owner.token, { name: 'One', sources: [{ kind: 'tag', value: 'app:one' }] });
  const two = await ok('POST', PROJECTS, owner.token, { name: 'Two', sources: [{ kind: 'tag', value: 'app:two' }] });
  const before = (await ok('GET', `${PROJECTS}/costs`, owner.token)).total.requests as number;
  await send('app:one,app:two');
  await eventually('both projects have it', async () => [(await costOf(one.id))?.requests, (await costOf(two.id))?.requests], ([a, b]) => a === 1 && b === 1);
  expect((await ok('GET', `${PROJECTS}/costs`, owner.token)).total.requests).toBe(before + 1);
});

test('a member sees only the projects they worked on, and changes none', async () => {
  const team = await ok('POST', PROJECTS, owner.token, { name: 'Team work', monthly_budget_usd: '7', sources: [{ kind: 'tag', value: 'app:team' }] });
  await ok('POST', PROJECTS, owner.token, { name: 'Private work', sources: [{ kind: 'tag', value: 'app:private' }] });
  const theirs = await newKey(member.token, 'project-member');
  await send('app:private');
  await send('app:team');
  await send('app:team', theirs.key, SMALL);
  const mine = await eventually('the member has a part', async () => (await ok('GET', MINE, member.token)).projects as Json[], (p) => p[0]?.own_requests === 1);
  expect(mine.map((p) => p.name)).toEqual(['Team work']);
  expect(mine[0].requests, 'the whole is not shared yet').toBeUndefined();
  const features = `/v1/admin/organizations/${organization}/features`;
  const shared = (await ok('GET', features, owner.token)).data.features.member_usage_transparency;
  await ok('PATCH', features, owner.token, { features: { member_usage_transparency: true } });
  const [whole] = await eventually('the whole project', async () => (await ok('GET', MINE, member.token)).projects as Json[], (p) => p[0]?.requests === 2);
  await ok('PATCH', features, owner.token, { features: { member_usage_transparency: shared } });
  expect([whole.requests, whole.own_requests]).toEqual([2, 1]);
  expect(Number(whole.own_cost_usd)).toBeLessThan(Number(whole.cost_usd));
  expect(JSON.stringify(mine)).not.toContain('budget');
  for (const [method, url, body] of [['GET', PROJECTS], ['GET', `${PROJECTS}/costs`], ['GET', WEEK], ['PUT', `${PROJECTS}/${team.id}`, { name: 'Mine' }], ['PUT', `${WEEK}/settings`, { email_admins: true }]] as [string, string, Json?][]) {
    expect((await call(method, url, member.token, body)).status, `${method} ${url}`).toBe(403);
  }
});

test('the weekly summary covers a whole week, and its email is off', async () => {
  const week = await ok('GET', WEEK, owner.token);
  expect(new Date(week.start).getUTCDay()).toBe(1);
  expect(Date.parse(week.end) - Date.parse(week.start)).toBe(7 * 86_400_000);
  expect(Date.parse(week.end)).toBeLessThanOrEqual(Date.now());
  expect([week.email_admins, week.email_unusual_days]).toEqual([false, false]);
  await ok('PUT', `${WEEK}/settings`, owner.token, { email_admins: false, email_unusual_days: true });
  await ok('PUT', `${WEEK}/settings`, owner.token, { email_admins: true });
  expect(await ok('GET', WEEK, owner.token), 'a setting that is left out stays as it is').toMatchObject({ email_admins: true, email_unusual_days: true });
  await ok('PUT', `${WEEK}/settings`, owner.token, { email_admins: false, email_unusual_days: false });
});

test('a launch names its repository, without what else is in the remote', () => {
  const dir = mkdtempSync(path.join(tmpdir(), 'tokevo-qa-repo-'));
  for (const args of [['init'], ['remote', 'add', 'origin', 'https://someone:hunter2@git.invalid/Acme/Shop.git']]) {
    expect(spawnSync('git', args, { cwd: dir }).status).toBe(0);
  }
  const launch = (env: Record<string, string> = {}) =>
    cli(['launch', 'codex', '--check', '--model', LARGE], { cwd: dir, env: { TOKEVO_TAG: '', ...env } }).out;
  expect(launch()).toContain('repo:acme/shop');
  expect(launch()).not.toMatch(/hunter2|git\.invalid/);
  expect(launch({ TOKEVO_REPO_TAG: 'off' })).not.toContain('repo:');
});
