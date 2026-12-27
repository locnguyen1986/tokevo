// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ProjectsPage } from "./projects-page";
import { WeekPage } from "./week-page";

const mocks = vi.hoisted(() => ({
  access: { orgId: 42 as number | undefined, isAdmin: true, ready: true, rbacError: null, retryRbac: () => {} },
  waste: vi.fn(),
  service: { list: vi.fn(), costs: vi.fn(), suggestions: vi.fn(), create: vi.fn(), setArchived: vi.fn(), mine: vi.fn(), week: vi.fn(), setEmails: vi.fn() },
}));
vi.mock("@/components/admin/usage-reports-access", () => ({ useReportsAccess: () => mocks.access }));
vi.mock("@/components/guardrails/guardrail-data", () => ({ useOrgKeys: () => ({ data: [], loading: false, error: null, reload: () => {} }) }));
vi.mock("@/services/project-service", () => ({ projectService: mocks.service }));
vi.mock("@/services/analytics-service", () => ({ orgAnalyticsSource: () => ({ key: "week", waste: mocks.waste }) }));
vi.mock("@tanstack/react-router", () => ({ Link: ({ to, children }: { to: string; children: React.ReactNode }) => <a href={to}>{children}</a> }));

const figures = (cost: string, requests: number, before = "0") => ({ cost_usd: cost, requests, previous_cost_usd: before, previous_requests: 1 });
const web = { id: "prj_web", name: "Web shop", monthly_budget_usd: "500", sources: [{ kind: "tag", value: "repo:acme/web" }], created_at: "", updated_at: "" };

let host: HTMLElement;
let root: Root;
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.clearAllMocks();
  mocks.access = { ...mocks.access, orgId: 42, isAdmin: true, ready: true };
  mocks.service.list.mockResolvedValue([web]);
  mocks.service.suggestions.mockResolvedValue([{ tag: "repo:acme/new", requests: 2, cost_usd: "3" }]);
  mocks.service.costs.mockResolvedValue({
    total: figures("30", 9), unassigned: figures("12", 4),
    projects: [{ project: web, ...figures("18", 5, "9"), month_cost_usd: "430", budget_state: "near", outcomes: { merged_pull_requests: 3, closed_tickets: 0, cost_per_pull_request: "4.1", cost_per_ticket: null } }],
  });
  host = document.body.appendChild(document.createElement("div"));
  root = createRoot(host);
});
afterEach(() => {
  act(() => root.unmount());
  host.remove();
});

const render = (page: React.ReactNode) => act(async () => root.render(page));
const labelled = (label: string) => document.querySelector<HTMLElement>(`[aria-label="${label}"]`)!;

it("shows cost, budget and outcomes, and what is in no project", async () => {
  await render(<ProjectsPage />);
  for (const text of ["Web shop", "$18.00", "+100%", "$430.00 of $500.00", "Near budget", "3 merged pull requests · $4.10 each", "Not in a project", "$12.00", "repo:acme/new"]) {
    expect(host.textContent).toContain(text);
  }
  expect(mocks.service.mine).not.toHaveBeenCalled();
});

it("creates a project from a repository in two clicks", async () => {
  mocks.service.create.mockResolvedValue({ ...web, name: "new" });
  await render(<ProjectsPage />);
  await act(async () => labelled("Create a project for repo:acme/new").click());
  await act(async () => document.querySelector<HTMLButtonElement>('form button[type="submit"]')!.click());
  expect(mocks.service.create).toHaveBeenCalledWith({ name: "new", monthly_budget_usd: null, sources: [{ kind: "tag", value: "repo:acme/new" }] });
  expect(mocks.service.list).toHaveBeenCalledTimes(2);
});

it("says how to start when there is no project", async () => {
  mocks.service.list.mockResolvedValue([]);
  mocks.service.suggestions.mockResolvedValue([]);
  await render(<ProjectsPage />);
  expect(host.textContent).toContain("tokevo launch from a repository");
});

it("gives a member their own part only", async () => {
  mocks.access.isAdmin = false;
  mocks.service.mine.mockResolvedValue([{ id: "prj_web", name: "Web shop", cost_usd: "18", requests: 5, own_cost_usd: "2", own_requests: 1 }]);
  await render(<ProjectsPage />);
  expect(host.textContent).toContain("$2.00");
  expect(host.textContent).toContain("Whole project");
  expect(host.textContent).not.toContain("Weekly summary");
  expect(mocks.service.costs).not.toHaveBeenCalled();
  await render(<WeekPage />);
  expect(host.textContent).toContain("for administrators");
  expect(mocks.service.week).not.toHaveBeenCalled();
});

it("leaves the whole project out where the organization does not share it", async () => {
  mocks.access.isAdmin = false;
  mocks.service.mine.mockResolvedValue([{ id: "prj_web", name: "Web shop", own_cost_usd: "2", own_requests: 1 }]);
  await render(<ProjectsPage />);
  expect(host.textContent).toContain("$2.00");
  expect(host.textContent).not.toContain("Whole project");
});

it("asks nothing before permissions are known", async () => {
  mocks.access.ready = false;
  await render(<ProjectsPage />);
  expect(host.textContent).toContain("Checking access");
  expect(mocks.service.costs).not.toHaveBeenCalled();
  expect(mocks.service.mine).not.toHaveBeenCalled();
});

it("explains the week and turns the email on", async () => {
  mocks.service.week.mockResolvedValue({
    start: "2026-09-28T00:00:00Z", end: "2026-10-05T00:00:00Z", total: figures("30", 9, "20"), change_usd: "10",
    explained: { requests_usd: "6", models_usd: "4", other_usd: "0" }, unassigned: figures("15", 3),
    grew: [{ id: "prj_web", name: "Web shop", ...figures("18", 5, "9"), change_usd: "9", explained: null }], shrank: [],
    budgets: [{ id: "prj_web", name: "Web shop", monthly_budget_usd: "500", month_cost_usd: "510", state: "over" }],
    projects: 1, email_admins: false, email_unusual_days: false, email_configured: true,
  });
  mocks.service.setEmails.mockImplementation(async (emails) => emails);
  mocks.waste.mockResolvedValue({ waste_usd: "3", waste_requests: 2, share: 0.1 });
  await render(<WeekPage />);
  expect(mocks.waste.mock.calls[0][0]).toEqual({ window: { start: "2026-09-28", end: "2026-10-04" }, filters: {} });
  for (const text of ["Spend worth a look", "$3.00", "Sep 28 – Oct 4", "+$10.00", "+$6.00 from more requests, +$4.00 from dearer models", "50% of the week", "Over budget", "No project cost less"]) {
    expect(host.textContent).toContain(text);
  }
  await act(async () => labelled("Email owners and admins every Monday").click());
  expect(mocks.service.setEmails).toHaveBeenCalledWith({ email_admins: true, email_unusual_days: false });
  expect(labelled("Email owners and admins every Monday").getAttribute("aria-checked")).toBe("true");
  await act(async () => labelled("Email owners and admins about unusual spending").click());
  expect(mocks.service.setEmails).toHaveBeenLastCalledWith({ email_admins: true, email_unusual_days: true });
});
