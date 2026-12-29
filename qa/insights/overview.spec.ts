import { expect, test } from '@playwright/test';

import { serveWeek } from './week-fixture';

const WIDTHS = [390, 820, 1440];

test('Overview shows what a week cost and what it was for', async ({ page }, info) => {
  const asked = await serveWeek(page);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.setViewportSize({ width: 1440, height: 1100 });
  await page.goto('/insights?view=overview');
  const main = page.getByTestId('insights-week');
  for (const text of ['Dec 7 – Dec 13', '$1,404.00', '86', '$11.98 each, from linked work', '$186.00', '32 sessions', '30% more than the week before', 'The team finished agent checkout', 'API v1 clean-up is over its monthly budget', '2 sessions']) await expect(main).toContainText(text);
  await expect(main.getByText('See more on this page')).toHaveCount(0);

  const reads = (path: string) => asked.filter((u) => u.pathname.endsWith(path));
  for (const path of ['/analytics/value', '/analytics/waste', '/activity/summary']) {
    expect(reads(path), path).toHaveLength(1);
    expect(reads(path)[0].searchParams.get('start_date')).toBe('2026-12-07');
    expect(reads(path)[0].searchParams.get('end_date')).toBe('2026-12-13');
  }
  const digest = reads('/activity/digest');
  expect(digest).toHaveLength(1);
  expect(digest[0].searchParams.get('end_date')).toBe('2026-12-13T23:59:59Z');
  expect(digest[0].searchParams.get('tz_offset')).toBe('0');

  await page.getByRole('button', { name: /^Agent checkout/ }).click();
  await expect(page.getByRole('dialog')).toContainText('claude-opus-5-6');
  await page.keyboard.press('Escape');
  expect(errors).toEqual([]);
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 1100 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth), `width ${width}`).toBeLessThanOrEqual(width);
    await page.screenshot({ path: info.outputPath(`overview-${width}.png`), fullPage: true, animations: 'disabled' });
  }
});

test('filters of the team activity never narrow the week, and come back with it', async ({ page }) => {
  const asked = await serveWeek(page);
  await page.goto('/insights?scope=org&range=30d&model=claude-opus-5-6');
  const tabs = page.getByRole('navigation', { name: 'Insights sections' });
  await expect(tabs.getByRole('link', { name: 'Team activity' })).toHaveAttribute('aria-current', 'page');
  asked.length = 0;
  await tabs.getByRole('link', { name: 'Overview' }).click();
  await expect(page.getByTestId('insights-week')).toContainText('$1,404.00');
  await expect(page.getByTestId('insights-week')).toContainText('$11.98 each');
  await expect(page.getByTestId('insights-week')).toContainText('$186.00');
  const reports = asked.filter((u) => /weekly-summary|costs|value|waste/.test(u.pathname));
  expect(reports.length).toBeGreaterThan(3);
  expect(reports.map((u) => u.search).filter((q) => q.includes('model'))).toEqual([]);
  await page.reload();
  await tabs.getByRole('link', { name: 'Team activity' }).click();
  await expect(page).toHaveURL(/model=claude-opus-5-6/);
  await expect(page).toHaveURL(/range=30d/);
});

test('costs need no Insights switch, and a new team sees what to do next', async ({ page }, info) => {
  const asked = await serveWeek(page, { features: { insights: false }, empty: true });
  await page.goto('/insights?view=overview');
  const main = page.getByTestId('insights-week');
  for (const text of ['$12.00', 'nothing to compare', 'Insights is switched off', 'Create a project', 'Read the guide', 'Nothing stands out']) await expect(main).toContainText(text);
  expect(asked.filter((u) => /activity|sessions/.test(u.pathname))).toEqual([]);
  await page.screenshot({ path: info.outputPath('overview-first-day.png'), fullPage: true, animations: 'disabled' });
});

test('one failed report leaves the rest of the page', async ({ page }) => {
  await serveWeek(page, { fail: ['/analytics/waste', '/activity/digest', '/projects/costs'] });
  await page.goto('/insights?view=overview');
  const main = page.getByTestId('insights-week');
  await expect(main).toContainText('$11.98 each');
  await expect(main).toContainText('The digest could not be loaded');
  await expect(main).toContainText('Could not load the projects');
  await expect(main).toContainText('Agent checkout cost $120.00 more');
});

test('a member without administration sees no cost', async ({ page }) => {
  const asked = await serveWeek(page, { permissions: { 'org.members.view': true } });
  await page.goto('/insights?view=overview');
  await expect(page.getByText('Insights is an administrator view')).toBeVisible();
  expect(asked.filter((u) => /admin/.test(u.pathname))).toEqual([]);
});

test('Insights opens with the week, and the old weekly summary leads there', async ({ page }) => {
  await serveWeek(page, { features: { insights: false } });
  await page.goto('/projects/week');
  await expect(page).toHaveURL(/\/insights\?view=overview/);
  await expect(page.getByTestId('insights-week')).toContainText('$1,404.00');
  await page.goto('/projects');
  await page.getByRole('link', { name: 'Insights', exact: true }).click();
  await expect(page.getByTestId('insights-week')).toContainText('$345.00 of $300.00');
  await expect(page.getByRole('link', { name: 'Activities', exact: true })).toHaveCount(0);
});

test('Advanced explains the movers, and the emails are set on the page', async ({ page }, info) => {
  await serveWeek(page);
  await page.setViewportSize({ width: 1440, height: 2600 });
  await page.goto('/insights');
  await page.getByRole('radio', { name: 'Advanced' }).click();
  const main = page.getByTestId('insights-week');
  for (const text of ['Grew most', 'Shrank most', '3 of 30 sessions']) await expect(main).toContainText(text);
  const saved = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/weekly-summary/settings'));
  await page.getByRole('switch', { name: 'Email owners and admins every Monday' }).click();
  expect((await saved).postDataJSON()).toEqual({ email_admins: true, email_unusual_days: false });
  await page.screenshot({ path: info.outputPath('overview-advanced.png'), animations: 'disabled' });
});
