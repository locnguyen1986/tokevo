import { expect, test } from '@playwright/test';

import { serveWeek } from './week-fixture';

test('Delivery shows what each project and each result cost', async ({ page }, info) => {
  await serveWeek(page);
  await page.setViewportSize({ width: 1440, height: 1700 });
  await page.goto('/insights?view=delivery');
  await page.getByRole('radio', { name: 'Advanced' }).click();
  const main = page.getByTestId('insights-week');
  for (const text of ['86', '$11.98 each', '$1,030.00', '3 rejected or reverted', '$13.78 each', '$124.00', 'counts twice', '$345.00 of $300.00', 'acme/v1 #77', 'Reverted Dec 9']) await expect(main).toContainText(text);
  const rows = page.getByTestId('week-projects').getByRole('listitem');
  await expect(rows.first()).toContainText('Agent checkout');
  await page.getByRole('combobox', { name: 'Sort projects' }).click();
  await page.getByRole('option', { name: 'Largest increase' }).click();
  await expect(rows.first()).toContainText('API v1 clean-up');
  await expect(rows.first()).toContainText('$30.00 each');
  for (const width of [390, 820, 1440]) {
    await page.setViewportSize({ width, height: 1900 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth), `width ${width}`).toBeLessThanOrEqual(width);
    await page.screenshot({ path: info.outputPath(`delivery-${width}.png`), animations: 'disabled' });
  }
  await rows.first().getByRole('button').click();
  const sheet = page.getByRole('dialog');
  for (const text of ['$64.00 the week before', '5 merged pull requests, $30.00 each', 'repo:acme/v1', 'Over budget', 'claude-haiku-5-5']) await expect(sheet).toContainText(text);
  await page.screenshot({ path: info.outputPath('delivery-project.png'), animations: 'disabled' });
  await page.keyboard.press('Escape');
  await expect(rows.first().getByRole('button')).toBeFocused();
});

test('without projects or results Delivery says how to start', async ({ page }) => {
  const asked = await serveWeek(page, { empty: true, features: { insights: false } });
  await page.goto('/insights?view=delivery');
  const main = page.getByTestId('insights-week');
  for (const text of ['No projects yet', 'Nothing was reported in this week', 'None reported yet']) await expect(main).toContainText(text);
  expect(asked.filter((u) => u.pathname.endsWith('/projects/costs'))).toEqual([]);
});

test('a failed results report does not hide the projects', async ({ page }) => {
  await serveWeek(page, { fail: ['/analytics/value'] });
  await page.goto('/insights?view=delivery');
  await expect(page.getByTestId('week-projects')).toContainText('$13.17 each');
  await expect(page.getByTestId('week-results')).toContainText('could not be loaded');
});
