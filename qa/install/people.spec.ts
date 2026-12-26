import { test, expect } from '@playwright/test';
import { call, eventually, install, ok, type Json } from './install';

const { owner, member, organization } = install();
const INVITES = '/v1/admin/active-org/invites';
const invite = async (token: string, email: string) => (await ok('POST', INVITES, token, { email, role: 'member' })).data.invite_token as string;

test('an invited person creates an account and is at work', async ({ page }) => {
  const token = await invite(owner.token, 'new.person@example.com');
  await page.goto(`/invites/${token}`);
  await expect(page.getByText('You are invited as new.person@example.com.')).toBeVisible();
  await page.getByLabel('Your name').fill('New Person');
  await page.getByLabel('Password').fill('short');
  await page.getByRole('button', { name: 'Create account and join' }).click();
  await expect(page.getByRole('alert')).toContainText('at least');
  await page.getByLabel('Password').fill('a long enough password');
  await page.getByRole('button', { name: 'Create account and join' }).click();
  await expect(page, 'one form, then at work').toHaveURL(/\/setup/, { timeout: 40_000 });
  await expect(page.getByRole('dialog')).toHaveCount(0);
  const session = await ok('POST', '/auth/password/login', null, { email: 'new.person@example.com', password: 'a long enough password' });
  const orgs = (await ok('GET', '/v1/me/organizations', session.access_token)).data as Json[];
  expect(orgs.find((o) => o.id === organization)?.role).toBe('member');
});

test('an invitation from an organization admin cannot create an account', async ({ page }) => {
  await ok('PUT', `/v1/admin/active-org/members/${member.id}`, owner.token, { role: 'admin' });
  const token = await eventually('the member became an admin', () => call('POST', INVITES, member.token, { email: 'other@example.com', role: 'member' }), (r) => r.status < 300)
    .then((r) => r.body.data.invite_token as string);
  const refused = await call('POST', '/auth/password/invitation', null, { token, name: 'x', password: 'a long enough password' });
  expect([refused.status, refused.body.code]).toEqual([403, 'administrator_required']);
  await page.goto(`/invites/${token}`);
  await expect(page.getByRole('heading', { name: 'One more step' })).toBeVisible();
  await ok('PUT', `/v1/admin/active-org/members/${member.id}`, owner.token, { role: 'member' });
  await eventually('the member is a member again', () => call('GET', INVITES, member.token), (r) => r.status === 403);
});

test('someone who has an account signs in instead', async ({ page }) => {
  const token = await invite(owner.token, 'known@example.com');
  await ok('POST', '/auth/password/invitation', null, { token, name: 'Known', password: 'a long enough password' });
  await page.goto(`/invites/${token}`);
  await expect(page).toHaveURL(/login/);
});

test('teams have members, and only administrators make them', async () => {
  const TEAMS = '/v1/admin/active-org/teams';
  expect((await call('POST', TEAMS, member.token, { name: 'Mine' })).status).toBe(403);
  const team = await ok('POST', TEAMS, owner.token, { name: 'Platform' });
  const id = team.internal_id;
  await ok('PUT', `${TEAMS}/${id}/members/${member.id}`, owner.token, { role: 'member' });
  expect(JSON.stringify(await ok('GET', `${TEAMS}/${id}/members`, owner.token))).toContain(member.email);
  await ok('DELETE', `${TEAMS}/${id}/members/${member.id}`, owner.token);
  await ok('POST', `${TEAMS}/${id}/archive`, owner.token);
});

test('a person can sign out, and the wrong password is refused', async () => {
  expect((await call('POST', '/auth/password/login', null, { email: member.email, password: 'not the password' })).status).toBe(401);
  const session = await ok('POST', '/auth/password/login', null, { email: member.email, password: member.password });
  const next = await ok('POST', '/api/auth/refresh-token', null, { refresh_token: session.refresh_token });
  expect((await call('GET', '/v1/me/identity', next.access_token)).status).toBe(200);

  const phone = await ok('POST', '/auth/password/login', null, { email: member.email, password: member.password });
  expect((await call('GET', '/v1/me/identity', session.access_token)).status, 'a refresh does not sign out').toBe(200);
  await ok('POST', '/api/auth/logout', null, { refresh_token: next.refresh_token });
  for (const token of [session.access_token, next.access_token]) {
    for (const path of ['/v1/me/identity', '/api/auth/identity', '/v1/models']) {
      expect((await call('GET', path, token)).status, `${path} after sign-out`).toBe(401);
    }
  }
  expect((await call('POST', '/api/auth/refresh-token', null, { refresh_token: next.refresh_token })).status).toBe(401);
  expect((await call('GET', '/v1/me/identity', phone.access_token)).status, 'the other browser stays signed in').toBe(200);
});

test('an administrator can end a person\'s sessions', async () => {
  const token = await invite(owner.token, 'visitor@example.com');
  const session = await ok('POST', '/auth/password/invitation', null, { token, name: 'Visitor', password: 'a long enough password' });
  const { id } = await ok('GET', '/v1/me/identity', session.access_token);
  await ok('POST', `/v1/admin/users/${id}/sessions/revoke`, owner.token);
  expect((await call('GET', '/v1/me/identity', session.access_token)).status).toBe(401);
});

test('a person who is disabled is locked out until enabled', async () => {
  const token = await invite(owner.token, 'leaver@example.com');
  const session = await ok('POST', '/auth/password/invitation', null, { token, name: 'Leaver', password: 'a long enough password' });
  await ok('POST', `/v1/invites/${token}/accept`, session.access_token);
  const { id } = await ok('GET', '/v1/me/identity', session.access_token);
  const works = () => call('GET', '/v1/models', session.access_token);
  await ok('POST', `/v1/admin/active-org/members/${id}/disable`, owner.token);
  await eventually('the person is locked out of the organization',
    () => call('PUT', '/v1/me/active-organization', session.access_token, { organization_id: organization }), (r) => r.status === 403);
  await ok('POST', `/v1/admin/active-org/members/${id}/enable`, owner.token);
  await eventually('the person is back',
    () => call('PUT', '/v1/me/active-organization', session.access_token, { organization_id: organization }), (r) => r.status < 300);
  expect((await works()).status).toBe(200);
});
