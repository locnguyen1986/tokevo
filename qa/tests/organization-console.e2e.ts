import { test } from '@e2e-dev/web';
import { expect } from 'e2e';

const PAGES = [
  { name: 'Overview', path: '/admin/organization/overview', destination: '/', heading: /^Good (morning|afternoon|evening)/ },
  { name: 'API keys', path: '/admin/organization/api-keys', destination: '/account/api-keys', heading: 'Your API keys' },
  { name: 'Members', path: '/admin/organization/members', destination: '/people/members', heading: 'People' },
  { name: 'Teams', path: '/admin/organization/teams', destination: '/people/teams', heading: 'People' },
  { name: 'Settings', path: '/admin/organization/settings', destination: '/admin/organization/settings', heading: 'Organization settings' },
];

test.describe('Organization console', { session: 'owner', tags: ['console'] }, () => {
  test('the customer navigation groups working journeys', async ({ app, browser }) => {
    await app.open('/admin/organization/overview');
    for (const [name, href] of Object.entries({
      Home: '/', Analytics: '/analytics', People: '/people', Agents: '/agents',
      'Budgets & limits': '/admin/organization/limits', 'Billing & credits': '/settings/billing', Settings: '/admin/organization/settings',
    })) {
      const link = browser.locator(`a[href="${href}"]`).first();
      await expect(link).toBeVisible();
      await expect(link).toContainText(new RegExp(name.replace(/ /g, '\\s+'), 'i'));
    }
  });

  for (const p of PAGES) {
    test(`${p.name} renders without server errors`, async ({ app, browser, screen }) => {
      await app.open(p.path);
      await expect(browser).toHaveURL(p.destination);
      await expect(screen.getByRole('heading', p.heading).first()).toBeVisible();
    });
  }

  test('the retired path redirects', async ({ app, browser, screen }) => {
    await app.open('/admin/organization/general');
    await expect(browser).toHaveURL('/admin/organization/settings');
    await expect(screen.getByRole('heading', 'Organization settings').first()).toBeVisible();
  });

  test('an owner reaches People from the navigation', async ({ app, browser, screen }) => {
    await app.open('/');
    await browser.locator('a[href="/people"]').first().click();
    await expect(browser).toHaveURL(/\/people/);
    await expect(screen.getByRole('heading', 'People', { level: 1 }).first()).toBeVisible();
  });
});
