import type { Page, Route } from '@playwright/test';

export const ORIGIN = 'http://127.0.0.1:3127';

export interface Answers { features?: Record<string, boolean>; permissions?: Record<string, boolean>; empty?: boolean; fail?: string[] }

const figures = (cost: string, requests: number, before: string, previous = 0) => ({ cost_usd: cost, requests, previous_cost_usd: before, previous_requests: previous });
const project = (id: string, name: string, tag: string, budget: string | null = null) => ({ id, name, monthly_budget_usd: budget, sources: [{ kind: 'tag', value: tag }], created_at: '', updated_at: '' });
const results = (over: Record<string, unknown> = {}) => ({ accepted: 0, reported: 0, pending: 0, rejected: 0, reverted: 0, cost_usd: '0', failed_cost_usd: '0', cost_per_result: null, cost_per_accepted: null, ...over });

const PROJECTS = [
  { project: project('prj_checkout', 'Agent checkout', 'repo:acme/checkout', '3000'), ...figures('674', 5600, '554', 4700), month_cost_usd: '1380', budget_state: 'under', outcomes: { merged_pull_requests: 41, closed_tickets: 4, cost_per_pull_request: '13.17', cost_per_ticket: '12' } },
  { project: project('prj_billing', 'Usage-based billing', 'repo:acme/billing'), ...figures('309', 2900, '322', 3000), month_cost_usd: '610', budget_state: 'none', outcomes: { merged_pull_requests: 24, closed_tickets: 3, cost_per_pull_request: '10', cost_per_ticket: '15' } },
  { project: project('prj_v1', 'API v1 clean-up', 'repo:acme/v1', '300'), ...figures('281', 2300, '64', 1200), month_cost_usd: '345', budget_state: 'over', outcomes: { merged_pull_requests: 5, closed_tickets: 0, cost_per_pull_request: '30', cost_per_ticket: null } },
  { project: project('prj_fraud', 'Fraud checks', 'repo:acme/fraud'), ...figures('140', 1200, '140', 1100), month_cost_usd: '290', budget_state: 'none', outcomes: { merged_pull_requests: 16, closed_tickets: 2, cost_per_pull_request: '6.25', cost_per_ticket: '14' } },
];

const WEEK = {
  start: '2026-12-07T00:00:00Z', end: '2026-12-14T00:00:00Z', total: figures('1404', 12000, '1080', 10000), change_usd: '324',
  explained: { requests_usd: '216', models_usd: '72', other_usd: '36' }, unassigned: figures('0', 0, '0'),
  grew: [{ id: 'prj_v1', name: 'API v1 clean-up', ...figures('281', 2300, '64', 1200), change_usd: '217', explained: null }, { id: 'prj_checkout', name: 'Agent checkout', ...figures('674', 5600, '554', 4700), change_usd: '120', explained: null }], shrank: [],
  budgets: [{ id: 'prj_v1', name: 'API v1 clean-up', monthly_budget_usd: '300', month_cost_usd: '345', state: 'over' }],
  projects: 4, email_admins: false, email_unusual_days: false, email_configured: true,
};
const EMPTY_WEEK = { ...WEEK, total: figures('12', 90, '0'), change_usd: '12', explained: null, unassigned: figures('12', 90, '0'), grew: [], budgets: [], projects: 0 };

const REPEATED = [{ key: 'repeated', requests: 186, cost_usd: '112' }, { key: 'failed', requests: 51, cost_usd: '34' }, { key: 'cancelled', requests: 28, cost_usd: '21' }, { key: 'cut_short', requests: 32, cost_usd: '19' }];
const WASTE = { spend_usd: '1404', requests: 12000, waste_usd: '186', waste_requests: 297, share: 0.1325, reasons: REPEATED,
  by_model: [{ key: 'claude-opus-5-6', requests: 190, cost_usd: '131' }, { key: 'claude-haiku-5-5', requests: 107, cost_usd: '55' }], by_client: [{ key: 'jan-agent', requests: 150, cost_usd: '96' }, { key: 'claude-code', requests: 106, cost_usd: '65' }], sessions_available: true,
  sessions: [{ client_session_id: 'c2f0aa91-test-agent', client_name: 'jan-agent', user_id: '9', waste_requests: 150, main_reason: 'repeated', waste_usd: '96', spend_usd: '104', last_at: '2026-12-10T06:40:00Z' }] };

const cacheRow = (key: string, net: string, note = '') => ({ key, note, requests: 5000, input_tokens: 9000000, cache_read_tokens: 8190000, cache_write_tokens: 200000, hit_rate: 0.91, spend_usd: '700', priced_spend_usd: '700', saved_on_reads_usd: '150', extra_on_writes_usd: '20', net_savings_usd: net });
const CACHE = { ...cacheRow('', '248'), requests: 12000, spend_usd: '1404', priced_spend_usd: '1390', saved_on_reads_usd: '286', extra_on_writes_usd: '38', by_model: [cacheRow('claude-opus-5-6', '254'), cacheRow('claude-haiku-5-5', '-6', 'costs_more')], by_client: [cacheRow('claude-code', '248')] };
const FORECAST = { month: '2026-12-01T00:00:00Z', spent_usd: '2850', forecast_usd: '5370', low_usd: '4900', high_usd: '5900', basis_days: 28, unusual_days: [{ day: '2026-12-10T00:00:00Z', cost_usd: '390', usual_usd: '120' }] };

const kind = (key: string, count: number, r: Record<string, unknown>) => ({ key, count, attributed_cost_usd: '0', attributed_tokens: 0, lines_changed: 0, cost_per_outcome: null, cost_per_kloc: null, results: results(r) });
const KINDS = [kind('pr_merged', 72, { accepted: 40, reported: 30, rejected: 2, cost_usd: '830', cost_per_result: '11.86' }), kind('pull_request', 20, { accepted: 16, pending: 3, reverted: 1, cost_usd: '200', cost_per_result: '12.5' }), kind('ticket_closed', 9, { reported: 9, cost_usd: '124', cost_per_result: '13.78' })];
const value = (kinds: unknown[]) => {
  const totals = { count: kinds.length, attributed: 0, attributed_cost_usd: '0', attributed_tokens: 0, attributed_requests: 0, attributed_share: null, spend_per_outcome: null, lines_changed: 0, spend_per_kloc: null, results: results(), failed_runs: 0 };
  return { outcomes: totals, previous_outcomes: totals, by_kind: kinds, by_workload_class: [], by_team: [], metrics: {}, recent: [] };
};

const run = (id: string, over: Record<string, unknown>) => ({ id, workload: 'factory', state: 'completed', started_at: '2026-12-10T09:00:00Z', budget_usd: '5', cost_usd: '4.2', requests: 128, budget_reached: false, models: ['claude-opus-5-6'], repository: 'acme/checkout', result: null, ...over });
const RUNS = [
  run('r1', { result: { kind: 'pr_merged', status: 'reported', title: 'Retry a payment without charging twice', url: 'https://github.com/acme/checkout/pull/418' } }),
  run('r2', { workload: 'nightly-fixes', state: 'failed', cost_usd: '5.03', requests: 211, budget_reached: true, models: ['claude-opus-5-6', 'claude-haiku-5-5'], repository: 'acme/v1' }),
  run('r3', { budget_usd: null, cost_usd: '1.12', requests: 34, repository: 'acme/billing', result: { kind: 'ticket_closed', status: 'reported', title: 'Usage export', url: 'javascript:alert(1)' } }),
  ...Array.from({ length: 7 }, (_, i) => run(`more${i}`, { cost_usd: '2', started_at: `2026-12-0${8 - (i % 2)}T09:00:00Z` })),
];

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const session = (id: string, user: number, name: string, repository: string, minutes: number, live = true) => ({
  id, user_id: user, user_name: name, user_email: `${name.split(' ')[0].toLowerCase()}@acme.example`, team_id: 3, team_name: 'Platform', client: 'claude-code', session_ref: id, models: ['claude-opus-5-6'], repository, duration_seconds: minutes * 60, live,
  started_at: ago(live ? minutes : minutes + 600), last_seen_at: ago(live ? 0 : 600), prompts: 14, api_requests: 62, api_errors: 1, tool_results: 40, tool_decisions: 4, lines_added: 220, lines_removed: 35, commits: 2, pull_requests: 1,
  reported_input_tokens: 90000, reported_output_tokens: 8000, reported_cache_read_tokens: 80000, reported_cache_creation_tokens: 0, reported_cost_usd: '4.10', active_seconds: minutes * 50, events: 90, source: 'telemetry', link_quality: 'exact',
  metered_requests: 62, metered_input_tokens: 90000, metered_output_tokens: 8000, metered_cache_read_tokens: 80000, metered_cache_creation_tokens: 0, metered_cost_usd: '4.21', attribution: { requests: 62, tokens: 98000, usage_cost_usd: '4.21', overlapping: false },
});
const member = (id: number, name: string, hours: number, live: boolean, doing: string, themes: string[]) => ({ user_id: id, name, email: `${name.split(' ')[0].toLowerCase()}@acme.example`, team_id: 3, team_name: 'Platform', live, last_seen_at: ago(live ? 0 : 900), sessions: 9, prompts: 120, api_requests: 400, api_errors: 3, active_seconds: hours * 3600, wall_seconds: hours * 4000, lines_added: 900, lines_removed: 200, commits: 8, pull_requests: 4, reported_cost_usd: '80', attributed_cost_usd: '82.40', attribution_overlapping: false, models: ['claude-opus-5-6'], working_on: doing, themes, daily_active_seconds: [3600, 7200, 0, 5400, 9000, 1800, 0], previous_active_seconds: 20000 });
const MEMBERS = [member(7, 'Mara Lind', 14, true, 'Double-entry tables for the payments ledger, and a hold before each payment.', ['Payments ledger']), member(8, 'Ines Costa', 11, true, 'Idempotency keys, so a retry no longer charges twice.', ['Checkout retries']), member(9, 'Kofi Mensah', 6, false, 'A daily limit for each AI agent.', ['Agent limits'])];
const DAYS = ['2026-12-07', '2026-12-08', '2026-12-09', '2026-12-10', '2026-12-11', '2026-12-12', '2026-12-13'];
const point = (date: string, i: number) => ({ date, active_seconds: [14000, 21000, 18000, 26000, 9000, 0, 0][i], sessions: [6, 8, 7, 9, 2, 0, 0][i], prompts: 40 });
const DIGEST = { organization_id: 42, scope_kind: 'org', scope_id: 0, period: { start_date: WEEK.start, end_date: WEEK.end }, headline: 'The team finished agent checkout, with retries that cannot charge twice, and moved two old endpoints out of API v1.', summary: '',
  highlights: [{ title: 'Checkout retries', detail: 'Idempotency keys make a second request harmless.', who: ['Ines Costa'], days: ['2026-12-09'] }, { title: 'Payments ledger', detail: 'Double-entry tables, with a hold before a payment.', who: ['Mara Lind'], days: ['2026-12-08'] }],
  themes: [{ label: 'Checkout retries', sessions: 9 }, { label: 'Usage metering', sessions: 7 }, { label: 'API migration', sessions: 5 }], by_day: [], sessions: 32, prompts: 410, summarised_sessions: 26, model: 'writer', generated_at: '2026-12-14T06:00:00Z', fresh: true, warnings: [] };

export async function serveWeek(page: Page, answers: Answers = {}) {
  const asked: URL[] = [];
  const features = answers.features ?? { insights: true, insights_prompt_summaries: true };
  const permissions = answers.permissions ?? { 'org.admin': true, 'org.members.view': true, 'org.usage_limits.manage': true };
  await page.addInitScript(() => localStorage.setItem('auth-storage', JSON.stringify({ state: { user: { id: '7', name: 'Mara Lind', email: 'mara@acme.example' }, isAuthenticated: true, accessToken: 'synthetic-session', refreshToken: null }, version: 0 })));
  await page.route('**/*', async (route: Route) => {
    const url = new URL(route.request().url());
    if (url.origin !== ORIGIN) return route.abort();
    if (!url.pathname.startsWith('/v1/') && !url.pathname.startsWith('/auth/')) return route.continue();
    asked.push(url);
    const send = (data: unknown, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(data) });
    const ends = (path: string) => url.pathname.endsWith(path);
    if (answers.fail?.some(ends)) return send({ error: 'Not today' }, 500);
    if (ends('/me/active-organization')) return send({ active_organization_id: 42 });
    if (ends('/me/bootstrap')) return send({ onboarding_eligible: false });
    if (url.pathname === '/auth/me') return send({ id: '7', name: 'Mara Lind', email: 'mara@acme.example', enabled: true });
    if (ends('/auth-config')) return send({ auth_mode: 'oauth' });
    if (ends('/me/organizations')) return send({ data: [{ id: 42, public_id: 'acme', name: 'Acme Payments', active: true, role: 'owner' }] });
    if (ends('/me/permissions')) return send({ data: { assignments: [], permissions: { 'org:42': permissions } } });
    if (ends('/me/org-features')) return send({ organization_id: 42, features });
    if (ends('/weekly-summary/settings')) return send(route.request().postDataJSON());
    if (ends('/weekly-summary')) return send(answers.empty ? EMPTY_WEEK : WEEK);
    if (ends('/workload-runs')) return send(answers.empty ? { runs: [], total: 0, cost_usd: '0', stopped: 0, next_offset: null } : { runs: RUNS, total: RUNS.length, cost_usd: '24.35', stopped: 1, next_offset: null });
    if (ends('/projects/costs')) return send({ start: WEEK.start, end: WEEK.end, previous_start: '2026-11-30T00:00:00Z', total: WEEK.total, unassigned: WEEK.unassigned, projects: PROJECTS });
    if (/\/projects\/prj_[a-z0-9]+\/costs$/.test(url.pathname)) return send({ project: PROJECTS[2].project, total: figures('281', 2300, '64', 1200), teams: [{ name: 'Platform', ...figures('281', 2300, '64', 1200) }], models: [{ name: 'claude-opus-5-6', ...figures('240', 1500, '40', 700) }, { name: 'claude-haiku-5-5', ...figures('41', 800, '24', 500) }] });
    if (ends('/analytics/value')) return send(value(answers.empty ? [] : KINDS));
    if (ends('/analytics/waste')) return send(answers.empty ? { ...WASTE, waste_usd: '0', waste_requests: 0, share: 0, reasons: [], by_model: [], by_client: [], sessions: [] } : WASTE);
    if (ends('/analytics/cache')) return send(answers.empty ? { ...CACHE, requests: 0, priced_spend_usd: '0', spend_usd: '0', hit_rate: null, by_model: [], by_client: [] } : CACHE);
    if (ends('/analytics/forecast')) return send(answers.empty ? { ...FORECAST, forecast_usd: null, low_usd: null, high_usd: null, unusual_days: [] } : FORECAST);
    if (ends('/active-org/members')) return send({ data: [{ user_id: 7, name: 'Mara Lind', email: 'mara@acme.example', role: 'admin', is_owner: true }, { user_id: 9, name: 'Kofi Mensah', email: 'kofi@acme.example', role: 'member' }] });
    if (ends('/integrations/github')) return send({ organization_id: 42, configured: true, data: [{ installation_id: 1, organization_id: 42, reporter_ns: 'user:7', required_checks: ['build'] }] });
    if (ends('/integrations/github/evidence')) return send({ organization_id: 42, data: [
      { installation_id: 1, repository: 'acme/checkout', pr_number: 418, state: 'accepted', head_sha: 'a', ci_green: true, merged_at: '2026-12-10T10:00:00Z', reverted_at: null, refreshed_at: '2026-12-14T00:00:00Z', outcome_id: 3 },
      { installation_id: 1, repository: 'acme/v1', pr_number: 77, state: 'reverted', head_sha: 'b', ci_green: true, merged_at: '2026-12-08T10:00:00Z', reverted_at: '2026-12-09T09:00:00Z', refreshed_at: '2026-12-14T00:00:00Z', outcome_id: 4 },
    ] });
    if (ends('/activity/summary')) return send({ period: { start_date: WEEK.start, end_date: WEEK.end }, generated_at: WEEK.end, sessions: 32, live_now: 2, prompts: 410, api_requests: 900, active_seconds: 90000, lines_added: 0, lines_removed: 0, commits: 0, pull_requests: 0, members_with_telemetry: 6, members_in_scope: 8, telemetry_coverage: 0.75, by_client: [], members_without_telemetry: [], warnings: [], reconciliation: { usage_sessions: 30, usage_without_telemetry: 3, telemetry_sessions: 29, telemetry_without_usage: 2 } });
    if (ends('/activity/digest')) return send(DIGEST);
    if (ends('/sessions')) return send(url.searchParams.get('live') ? { sessions: [session('s1', 7, 'Mara Lind', 'acme/payments', 28), session('s2', 8, 'Ines Costa', 'acme/checkout', 17)], total: 2, next_offset: null, warnings: [] } : { sessions: [session('s3', 9, 'Kofi Mensah', 'acme/limits', 95, false), session('s4', 8, 'Ines Costa', 'acme/checkout', 40, false)], total: 2, next_offset: null, warnings: [] });
    if (ends('/activity/members')) return send({ members: MEMBERS, sort: 'active', warnings: [] });
    if (ends('/activity/series')) return send({ current: DAYS.map(point), previous: DAYS.map((d, i) => point(d, 6 - i)), warnings: [] });
    if (ends('/activity/insights')) return send({ reported_tokens: { input: 0, output: 0, cache_read: 0, cache_creation: 0 }, by_team: [], by_model: [], by_tool: [], reliability: {}, length_distribution: [], prompts_distribution: [], warnings: [] });
    if (ends('/activity/heatmap')) return send({ grain: url.searchParams.get('grain'), cells: url.searchParams.get('grain') === 'day' ? DAYS.map((date, i) => ({ date, hour: 0, sessions: point(date, i).sessions, active_minutes: 100, share: 0.5 })) : [], members: [], max_active_minutes: 100, total_sessions: 32, warnings: [] });
    return send({ data: [], items: [], assignments: [], permissions: {} });
  });
  return asked;
}
