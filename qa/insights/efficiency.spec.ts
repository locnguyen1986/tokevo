import { expect, test } from '@playwright/test';

import { serveWeek } from './week-fixture';

test('Efficiency explains a change and shows what to look at', async ({ page }, info) => {
  const asked = await serveWeek(page);
  await page.setViewportSize({ width: 1440, height: 1500 });
  await page.goto('/insights');
  await page.getByRole('link', { name: 'Look at: $112.00 went to requests marked “Sent again”' }).click();
  await expect(page).toHaveURL(/view=efficiency/);
  const main = page.getByTestId('insights-week');
  for (const text of ['$1,404.00', '$186.00', '$248.00', '91.0% of input was cached', '$5,370.00', '10,000 requests before, 12,000 requests now', '+$216.00', '+$72.00', '+$36.00', 'Sent again', 'Kofi Mensah', 'December ends at', 'Dec 10']) await expect(main).toContainText(text);
  await expect(main).not.toContainText('Cache savings');
  for (const path of ['/analytics/waste', '/analytics/cache', '/analytics/forecast']) expect(asked.filter((u) => u.pathname.endsWith(path)), path).toHaveLength(1);
  await page.getByRole('radio', { name: 'Advanced' }).click();
  await expect(main).toContainText('Costs more than it saves');
  for (const width of [390, 820, 1440]) {
    await page.setViewportSize({ width, height: 2300 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth), `width ${width}`).toBeLessThanOrEqual(width);
    await page.screenshot({ path: info.outputPath(`efficiency-${width}.png`), animations: 'disabled' });
  }
  await page.getByRole('button', { name: /See what caused Dec 10/ }).click();
  await expect(page).toHaveURL(/\/analytics\?.*start=2026-12-10/);
});

test('a first week has no explanation and no forecast, and one failed report stays alone', async ({ page }) => {
  await serveWeek(page, { empty: true, features: { insights: false }, fail: ['/analytics/cache'] });
  await page.goto('/insights?view=efficiency');
  const main = page.getByTestId('insights-week');
  for (const text of ['when both weeks have requests', 'Needs seven days of use', 'Nothing stands out', 'Could not be loaded']) await expect(main).toContainText(text);
});
