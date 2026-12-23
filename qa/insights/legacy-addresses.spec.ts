import { expect, test } from '@playwright/test';

// An old address must land on its new page before the login gate runs, so a
// signed-out visitor returns to the new page after signing in.
for (const [old, target] of [
  ['/usage/cost', '/analytics?scope=org'],
  ['/dashboard/api-keys#create-key', '/account/api-keys'],
  ['/admin/organization/teams', '/people/teams'],
  ['/settings/integrations/mcp?client_id=cli&state=0012', '/mcp/authorize?client_id=cli&state=0012'],
]) {
  test(`${old} moved to ${target}`, async ({ page }) => {
    await page.route('**/*', (route) => {
      const url = new URL(route.request().url());
      if (url.origin !== 'http://127.0.0.1:3127') return route.abort();
      return ['fetch', 'xhr'].includes(route.request().resourceType()) && !url.pathname.startsWith('/src/') ? route.fulfill({ status: 401, json: {} }) : route.continue();
    });
    await page.goto(old);
    await expect(page).toHaveURL((url) => url.pathname + url.search === target || url.searchParams.get('redirect')?.startsWith(target) === true);
  });
}
