import { test, expect, type Page } from '@playwright/test';
import { BASE, LARGE, call, complete, eventually, install, ok, type Json } from './install';

const { owner, organization } = install();
const WEEK = '/v1/admin/active-org/weekly-summary';
const DAY = 86_400_000;
const FEATURES = `/v1/admin/organizations/${organization}/features`;

const date = (ms: number) => new Date(ms).toISOString().slice(0, 10);
const TODAY = Date.parse(date(Date.now()));

async function signIn(page: Page): Promise<string[]> {
  const problems: string[] = [];
  page.on('pageerror', (e) => problems.push(String(e.message)));
  page.on('response', (r) => {
    const { pathname } = new URL(r.url());
    if (r.status() >= 400 && /\/v1\//.test(pathname)) problems.push(`${r.request().method()} ${pathname} ${r.status()}`);
  });
  await page.route(`**${WEEK}`, async (route) => {
    const response = await route.fetch();
    const [start, end] = [`${date(TODAY - 6 * DAY)}T00:00:00Z`, `${date(TODAY + DAY)}T00:00:00Z`];
    const costs = await ok('GET', `/v1/admin/active-org/projects/costs?start_date=${start.slice(0, 10)}&end_date=${date(TODAY)}`, owner.token);
    await route.fulfill({ response, json: { ...(await response.json()), start, end, total: costs.total, unassigned: costs.unassigned, projects: costs.projects.length } });
  });
  await page.goto(BASE);
  await page.getByLabel(/email/i).first().fill(owner.email);
  await page.locator('input[type=password]').first().fill(owner.password);
  await page.locator('input[type=password]').first().press('Enter');
  await expect(page.locator('input[type=password]')).toHaveCount(0, { timeout: 30_000 });
  await page.getByRole('button', { name: 'Continue with current organization' }).click();
  problems.length = 0;
  return problems;
}

async function setInsights(on: boolean): Promise<void> {
  await ok('PATCH', FEATURES, owner.token, { features: { insights: on } });
}

test('the weekly tabs show the live figures, with and without the Insights feature', async ({ page }) => {
  test.setTimeout(180_000);
  const before = (await ok('GET', FEATURES, owner.token)).data.features.insights as boolean;
  const project = await ok('POST', '/v1/admin/active-org/projects', owner.token, { name: 'Weekly tabs', sources: [{ kind: 'tag', value: 'app:weekly-tabs' }] });
  for (const n of [1, 2]) {
    const sent = await complete('chat/completions', LARGE, `hello ${n}`, {}, { 'x-tokevo-tag': 'app:weekly-tabs' });
    const execution = sent.headers.get('x-tokevo-execution-id')!;
    await eventually('the result is linked', () => call('POST', '/v1/outcomes', install().key, { kind: 'pr_merged', external_id: `github:acme/weekly#${n}`, occurred_at: new Date().toISOString(), execution_ids: [execution] }), (r) => r.status === 201);
  }
  const row = await eventually('the project has its results', async () => ((await ok('GET', '/v1/admin/active-org/projects/costs', owner.token)).projects as Json[]).find((p) => p.project.id === project.id), (p) => p?.outcomes.merged_pull_requests === 2);
  expect(Number(row!.outcomes.cost_per_pull_request), 'only the linked cost').toBeCloseTo(0.00027, 9);

  await setInsights(false);
  const problems = await signIn(page);
  await page.goto(`${BASE}/projects/week`);
  const main = page.getByTestId('insights-week');
  await expect(main).toContainText('last full week');
  await expect(main).toContainText('Insights is switched off');
  await expect(main.getByRole('button', { name: /^Weekly tabs/ })).toBeVisible();
  const sections = page.getByRole('navigation', { name: 'Insights sections' });
  await sections.getByRole('link', { name: 'Delivery' }).click();
  await expect(page.getByTestId('week-projects').getByRole('listitem').filter({ hasText: 'Weekly tabs' })).toContainText('2');
  await expect(page.getByTestId('week-results')).toContainText('Reported, not checked');
  await sections.getByRole('link', { name: 'Efficiency' }).click();
  await expect(main).toContainText('What changed');
  await expect(main).toContainText('A forecast needs seven complete days of use');
  expect(problems, 'without the feature').toEqual([]);

  await setInsights(true);
  await page.goto(`${BASE}/insights`);
  await expect(page.getByRole('heading', { name: /Live now/ })).toBeVisible();
  await page.getByRole('radio', { name: 'Advanced' }).click();
  await expect(main).toContainText('Session reconciliation');
  await sections.getByRole('link', { name: 'Team activity' }).click();
  await page.getByRole('button', { name: 'Last full week' }).click();
  await expect(page.getByTestId('insights-people')).toBeVisible();
  await page.waitForLoadState('networkidle');
  expect(problems.filter((p) => !p.includes('/activity/digest')), 'with the feature').toEqual([]);
  await setInsights(before);
  await ok('PUT', `/v1/admin/active-org/projects/${project.id}`, owner.token, { name: project.name, sources: [] });
});
