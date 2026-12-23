import { test } from '@e2e-dev/web';
import { expect } from 'e2e';
import { ownerBearer, whoami } from './_api.js';

test.setup('owner session from a bearer', { sessions: ['owner'] }, async ({ app, browser, session }) => {
  const bearer = await ownerBearer();
  const me = await whoami(bearer);
  expect(me.email, 'the bearer identifies an owner').toBeTruthy();

  await browser.addInitScript(
    (s: { user: { id: string; name: string; email: string; pro: boolean }; accessToken: string }) => {
      window.localStorage.setItem(
        'auth-storage',
        JSON.stringify({
          state: { user: s.user, isAuthenticated: true, accessToken: s.accessToken, refreshToken: null, isImpersonating: false, originalAdmin: null },
          version: 0,
        }),
      );
    },
    { user: { id: me.id, name: me.name ?? me.email, email: me.email, pro: false }, accessToken: bearer },
  );
  await app.open('/account');
  await expect(browser).toHaveURL('/account');
  await expect(browser.locator('a[href="/people"]').first()).toBeVisible();
  await session.save('owner');
});
