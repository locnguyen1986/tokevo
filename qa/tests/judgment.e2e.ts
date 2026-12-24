import { test } from '@e2e-dev/web';

test('the Home page reads as a signed-in workspace', { session: 'owner', tags: ['judgment'] }, async ({ app, agent }) => {
  await app.open('/');
  await agent.assert('the page greets a signed-in user and offers a navigation rail with Home, Analytics, People and Agents');
});
