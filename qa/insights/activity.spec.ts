import { expect, test } from '@playwright/test';

import { serveWeek } from './week-fixture';

test.use({ timezoneId: 'Asia/Ho_Chi_Minh' });

test('a person and back again keeps the filters', async ({ page }) => {
  await serveWeek(page);
  await page.goto('/insights?view=people&scope=org&client=claude-code&range=30d&q=mara');
  await page.getByTestId('insights-people-row').filter({ hasText: 'Mara Lind' }).click();
  await expect(page).toHaveURL(/\/insights\/members\/7/);
  await page.getByRole('radio', { name: '90 days' }).click();
  await page.reload();
  await page.getByRole('link', { name: 'Back to Insights' }).click();
  await expect(page).toHaveURL(/client=claude-code/);
  await expect(page).toHaveURL(/range=30d/);
  await expect(page).toHaveURL(/q=mara/);
  await page.goto('/insights');
  await page.getByTestId('insights-live-card').first().getByRole('button', { name: /Mara Lind/ }).click();
  await page.getByRole('link', { name: 'Back to Insights' }).click();
  await expect(page.getByTestId('insights-week')).toBeVisible();
});

test('the last full week and one day of it are a click away', async ({ page }) => {
  const asked = await serveWeek(page);
  await page.goto('/insights?view=people&scope=org&client=claude-code');
  await page.getByRole('radio', { name: 'Advanced' }).click();
  const button = page.getByRole('button', { name: 'Last full week' });
  await button.click();
  await expect(button).toHaveAttribute('aria-pressed', 'true');
  asked.length = 0;
  await page.getByLabel('Sessions of').selectOption('2026-12-10');
  await expect(page).toHaveURL(/\/activities/);
  await expect(page.getByTestId('insights-session-row').first()).toBeVisible();
  const list = asked.find((u) => u.pathname.endsWith('/sessions') && !u.searchParams.get('live') && u.searchParams.get('start_date')?.startsWith('2026-12-09T17:00'));
  expect(list?.searchParams.get('end_date')).toBe('2026-12-10T17:00:00.000Z');
  expect(list?.searchParams.get('client')).toBe('claude-code');
});

test('people and sessions fit a phone', async ({ page }, info) => {
  await serveWeek(page);
  await page.setViewportSize({ width: 390, height: 2400 });
  await page.goto('/insights?view=people&scope=org');
  await page.getByRole('radio', { name: 'Advanced' }).click();
  for (const [path, table, row] of [['', 'insights-people-table', 'insights-people-row'], ['/activities?scope=org', 'insights-sessions-table', 'insights-session-row']]) {
    if (path) await page.goto(path);
    await expect(page.getByTestId(row).first()).toBeVisible();
    const box = await page.getByTestId(table).evaluate((el) => [el.scrollWidth, el.clientWidth]);
    expect(box[0], table).toBeLessThanOrEqual(box[1]);
    const details = (await page.getByTestId(row).first().getByRole('button', { name: 'Details' }).boundingBox())!;
    expect(details.x).toBeGreaterThan(0);
    expect(details.x + details.width).toBeLessThanOrEqual(390);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    await page.getByTestId(table).screenshot({ path: info.outputPath(`${table}.png`), animations: 'disabled' });
  }
});
