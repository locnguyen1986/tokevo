import { expect, test, type Page } from '@playwright/test';

type Person = 'administrator' | 'member' | 'newcomer';

const usd = (input: number, output: number) => ({ lines: [
  { unit: 'per_1k_prompt_tokens', amount_micro_usd: input, currency: 'USD' },
  { unit: 'per_1k_completion_tokens', amount_micro_usd: output, currency: 'USD' },
] });

async function fixture(page: Page, person: Person, models: string[] = []) {
  const state = { models, requests: [] as object[], sent: [] as { path: string; body: Record<string, unknown> }[] };
  await page.addInitScript((welcome) => {
    localStorage.setItem('auth-storage', JSON.stringify({ state: { user: { id: '7', name: 'Sam', email: 'sam@acme-labs.invalid', pro: false }, isAuthenticated: true, accessToken: 'synthetic-test-session', refreshToken: null }, version: 0 }));
    if (welcome) localStorage.setItem('organization-welcome', JSON.stringify({ state: { pendingFor: '7' }, version: 0 }));
  }, person === 'newcomer');
  const org = person === 'newcomer' ? { id: 7, name: 'Personal', is_personal: true, role: 'owner' } : { id: 5, name: 'Acme', is_personal: false, role: person === 'member' ? 'member' : 'owner' };
  await page.route('**/*', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (url.origin !== 'http://127.0.0.1:3127') return route.abort();
    if (!url.pathname.startsWith('/v1/') && !url.pathname.startsWith('/auth/')) return route.continue();
    const send = (data: unknown, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(data) });
    const path = url.pathname;
    const post = request.method() !== 'GET';
    const body = (post && request.postData() ? request.postDataJSON() : {}) as Record<string, unknown>;
    if (path === '/auth/me') return send({ id: '7', name: 'Sam', email: 'sam@acme-labs.invalid', enabled: true, roles: [] });
    if (path === '/v1/auth-config') return send({ auth_mode: 'oauth' });
    if (path === '/v1/me/identity') return send({ id: '7', name: 'Sam', email: 'sam@acme-labs.invalid' });
    if (path === '/v1/me/organizations') return send({ data: [{ ...org, public_id: 'org', active: true }] });
    if (path === '/v1/me/bootstrap') return send({ ok: true, user_id: 7, onboarding_eligible: true, personal_org: { state: 'active', organization_id: 7 } });
    if (path === '/v1/me/org-features') return send({ organization_id: org.id, features: {} });
    if (path === '/v1/me/permissions') return send({ data: { assignments: [], permissions: person === 'administrator'
      ? { 'platform:': { 'admin.models.manage': true, 'admin.workspace.manage': true, 'admin.settings.manage': true }, 'org:5': { 'org.admin': true, 'org.members.invite': true, 'org.usage_limits.manage': true } }
      : {} } });
    if (path === '/v1/models') return send({ data: state.models.map((id) => ({ id })) });
    if (path === '/v1/usage/me/requests') return send({ data: state.requests });
    if (post) state.sent.push({ path, body });
    if (path === '/v1/admin/config/CLI_COMMAND') return body.value === 'claude' ? send({ error: 'claude is already the name of another command' }, 400) : send({ config_value: body.value });
    if (path === '/v1/admin/providers' && !post) return send({ data: [] });
    if (path === '/v1/admin/providers') return send({ id: 'prov_1' });
    if (path === '/v1/admin/providers/preview-models') return send({ data: [
      { provider_original_model_id: 'priced', suggested: true, recommended: true, pricing: usd(3000, 15000) },
      { provider_original_model_id: 'closed', recommended: true, pricing: usd(1000, 2000) },
      { provider_original_model_id: 'unpriced', left_out: 'no_price', pricing: { lines: null } },
    ] });
    if (path === '/v1/admin/providers/check-models') return send({ data: (body.model_ids as string[]).map((id) => ({ model_id: id, result: id === 'closed' ? 'refused' : 'ready', message: id === 'closed' ? 'Your plan does not include this model.' : undefined })) });
    if (path === '/v1/admin/models/manage/publish') {
      const models = body.models as { model_id: string }[];
      state.models = models.map((model) => `acme/${model.model_id}`);
      return send({ data: models.map((model) => ({ model_id: model.model_id, public_id: `acme/${model.model_id}` })) });
    }
    if (path === '/v1/admin/models/routing-setup') return send({ groups: [{ id: 'tokevo/best', change: 'not_possible', models: [], reason: 'It needs two models.' }] });
    if (path === '/v1/admin/organizations/5/insights-setup') return send({ writer: 'acme/priced', writer_change: 'added', insights: true, summaries: body.summaries });
    if (path === '/v1/admin/active-org/usage-limits/policies' && !post) return send({ policies: [] });
    if (path === '/v1/admin/active-org/usage-limits/policies') return send({ id: 1, ...body });
    if (path === '/v1/admin/active-org/invites') return send({ data: { id: 3, email: body.email, role: 'member', status: 'pending', delivery_status: 'not_configured', accept_url: '/invites/synthetic' } });
    return send({ message: 'Outside this fixture.' }, 503);
  });
  return state;
}

test('an administrator adds priced models and sees the first request arrive', async ({ page }) => {
  const state = await fixture(page, 'administrator');
  await page.goto('/setup');
  await expect(page.getByRole('heading', { name: 'Get your team working' })).toBeVisible();
  const models = page.getByTestId('setup-models');
  await models.getByRole('button', { name: 'Find models' }).click();
  await expect(models.getByRole('alert')).toHaveText('Paste a key from your model provider.');
  await models.getByLabel('API key').fill('synthetic');
  await models.getByRole('button', { name: 'Find models' }).click();
  await expect(models.getByRole('alert')).toHaveText('Choose the provider this key is from.');
  await models.getByLabel('API key').fill('sk-or-synthetic');
  await expect(models.getByLabel('Provider, recognised from the key')).toHaveValue('openrouter');
  await models.getByRole('button', { name: 'Find models' }).click();

  await expect(models.getByText('OpenRouter works. 3 models checked.')).toBeVisible();
  await models.getByRole('checkbox', { name: /unpriced/ }).click();
  await expect(models.getByRole('button', { name: 'Set up 3 models' })).toBeDisabled();
  await models.getByRole('checkbox', { name: /unpriced/ }).click();
  await models.getByRole('button', { name: 'Set up 2 models' }).click();
  await expect(models.getByText('1 model ready')).toBeVisible();
  const outcome = page.getByTestId('setup-outcome');
  await expect(outcome).toContainText('closed: Your plan does not include this model.');
  await expect(outcome).toContainText('acme/priced');
  expect(state.sent.find((call) => call.path.endsWith('/insights-setup'))?.body, 'reading prompts needs its own yes').toEqual({ summaries: false });
  expect(state.sent.find((call) => call.path === '/v1/admin/providers')?.body).toMatchObject({ vendor: 'openrouter', api_key: 'sk-or-synthetic', selected_model_ids: ['priced'] });

  const receipt = page.getByTestId('setup-receipt');
  await expect(receipt).toContainText('Waiting for your first request');
  state.requests = [{ model: 'acme/priced', source: 'codex', status: 200, prompt_tokens: 1240, completion_tokens: 86, cache_read_tokens: 0, cache_creation_tokens: 0, estimated_cost_usd: '0.00501', created_at: new Date().toISOString() }];
  await expect(receipt).toContainText('Acme is connected');
  await expect(receipt).toContainText('$0.00501');
});

test('advanced mode takes another provider, its address, headers and typed model IDs', async ({ page }) => {
  const state = await fixture(page, 'administrator');
  await page.goto('/setup');
  const models = page.getByTestId('setup-models');
  await models.getByRole('switch', { name: /Advanced/ }).click();
  await models.getByLabel('Provider', { exact: true }).selectOption('custom');
  await models.getByLabel('API address').fill('api.example.invalid');
  await models.getByRole('button', { name: 'Find models' }).click();
  await expect(models.getByRole('alert')).toContainText('starting with http:// or https://');
  await models.getByLabel('API address').fill('https://api.example.invalid/v1/');
  await models.getByLabel(/Model IDs/).fill('priced');
  await models.getByRole('button', { name: 'Add header' }).click();
  const header = models.getByTestId('byok-upstream-headers').locator('input');
  await header.nth(0).fill('X-Team');
  await header.nth(1).fill('acme');
  await models.getByRole('button', { name: 'Find models' }).click();
  await expect(models.getByText('api.example.invalid works.')).toBeVisible();
  expect(state.sent.at(-1)?.body).toMatchObject({ vendor: 'custom', base_url: 'https://api.example.invalid/v1', upstream_headers: { 'X-Team': 'acme' }, metadata: { manual_model_ids: 'priced' } });
});

test('invitations save the monthly limit first and offer links to copy', async ({ page }) => {
  const state = await fixture(page, 'administrator', ['acme/priced']);
  await page.goto('/setup');
  const people = page.getByTestId('setup-people');
  await people.getByLabel('Email addresses').fill('Maya <maya@acme.invalid>');
  await people.getByRole('button', { name: 'Send invitations' }).click();
  await expect(people.getByRole('button', { name: 'Copy the link for maya@acme.invalid' })).toBeVisible();
  const calls = state.sent.filter((call) => call.path.startsWith('/v1/admin/'));
  expect(calls.map((call) => call.path)).toEqual(['/v1/admin/active-org/usage-limits/policies', '/v1/admin/active-org/invites']);
  expect(calls[0].body).toMatchObject({ allocation: 'per_user', limit_usd: '50', enforcement_mode: 'block' });
});

test('an invited member sees only the tool to connect, on a phone too', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await fixture(page, 'member', ['anthropic/claude-sonnet']);
  await page.goto('/setup');
  await expect(page.getByRole('heading', { name: 'Welcome to Acme' })).toBeVisible();
  await expect(page.getByTestId('setup-command')).toContainText('launch claude');
  await expect(page.getByTestId('setup-people')).toHaveCount(0);
  await expect(page.getByTestId('setup-team')).toHaveCount(0);
  await expect(page.getByRole('button', { name: /provider/i })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('a first sign-in on Home continues on the setup page', async ({ page }) => {
  await fixture(page, 'newcomer');
  await page.goto('/');
  await page.getByRole('button', { name: 'Get started' }).click();
  await expect(page).toHaveURL('http://127.0.0.1:3127/setup');
  await expect(page.getByLabel('Team or company name')).toHaveValue('Acme Labs');
  await expect(page.getByRole('dialog')).toHaveCount(0);
});

test('an administrator gives the command a name of its own', async ({ page }) => {
  await fixture(page, 'administrator', ['acme/claude-sonnet']);
  await page.goto('/setup');
  const connect = page.getByTestId('setup-connect');
  await expect(connect.getByTestId('setup-command')).toContainText('tokevo launch claude');
  await connect.getByRole('button', { name: 'Use your own name' }).click();
  await connect.getByLabel('Command name').fill('claude');
  await connect.getByRole('button', { name: 'Save' }).click();
  await expect(connect.getByRole('alert')).toContainText('already the name of another command');
  await connect.getByLabel('Command name').fill('Acme');
  await connect.getByRole('button', { name: 'Save' }).click();
  await expect(connect.getByTestId('setup-command')).toContainText(`--command-name 'acme'`);
  await expect(connect.getByTestId('setup-command')).toContainText('acme launch claude');
});

test('a member uses the name and cannot change it', async ({ page }) => {
  await fixture(page, 'member', ['acme/claude-sonnet']);
  await page.route('**/v1/auth-config', (route) => route.fulfill({ json: { auth_mode: 'oauth', cli_command: 'acme' } }));
  await page.goto('/setup');
  await expect(page.getByTestId('setup-command')).toContainText('acme launch claude');
  await expect(page.getByRole('button', { name: 'Use your own name' })).toHaveCount(0);
});
