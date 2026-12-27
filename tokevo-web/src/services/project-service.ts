import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

const ADMIN = `${TOKEVO_API_BASE_URL}v1/admin/active-org/projects`;
const WEEK = `${TOKEVO_API_BASE_URL}v1/admin/active-org/weekly-summary`;
const MINE = `${TOKEVO_API_BASE_URL}v1/usage/active-org/projects`;

export interface ProjectSource {
  kind: "tag" | "api_key";
  value: string;
  label?: string;
}

export interface Project {
  id: string;
  name: string;
  monthly_budget_usd: string | null;
  sources: ProjectSource[];
  archived_at?: string;
  created_at: string;
  updated_at: string;
}

export interface ProjectDraft {
  name: string;
  monthly_budget_usd: string | null;
  sources: ProjectSource[];
}

export interface Figures {
  cost_usd: string;
  requests: number;
  previous_cost_usd: string;
  previous_requests: number;
}

export type BudgetState = "none" | "under" | "near" | "over";

export interface ProjectCost extends Figures {
  project: Project;
  month_cost_usd: string;
  budget_state: BudgetState;
  outcomes: { merged_pull_requests: number; closed_tickets: number; cost_per_pull_request: string | null; cost_per_ticket: string | null };
}

export interface ProjectCosts {
  start: string;
  end: string;
  previous_start: string;
  total: Figures;
  unassigned: Figures;
  projects: ProjectCost[];
}

export interface BreakdownRow extends Figures {
  name: string;
}

export interface ProjectBreakdown {
  project: Project;
  total: Figures;
  teams: BreakdownRow[];
  models: BreakdownRow[];
}

export interface TagSuggestion {
  tag: string;
  requests: number;
  cost_usd: string;
}

export interface MemberProject {
  id: string;
  name: string;
  cost_usd?: string;
  requests?: number;
  own_cost_usd: string;
  own_requests: number;
}

export interface Explanation {
  requests_usd: string;
  models_usd: string;
  other_usd: string;
}

export interface ProjectChange extends Figures {
  id: string;
  name: string;
  change_usd: string;
  explained: Explanation | null;
}

export interface BudgetStatus {
  id: string;
  name: string;
  monthly_budget_usd: string;
  month_cost_usd: string;
  state: BudgetState;
}

export interface WeekSummary {
  start: string;
  end: string;
  total: Figures;
  change_usd: string;
  explained: Explanation | null;
  unassigned: Figures;
  grew: ProjectChange[];
  shrank: ProjectChange[];
  budgets: BudgetStatus[];
  projects: number;
  email_admins: boolean;
  email_unusual_days: boolean;
  email_configured: boolean;
}

export type EmailSettings = Pick<WeekSummary, "email_admins" | "email_unusual_days">;

export interface ProjectWindow {
  start: string;
  end: string;
}

const between = (w: ProjectWindow) => `?${new URLSearchParams({ start_date: w.start, end_date: w.end })}`;
const at = (id: string, rest = "") => `${ADMIN}/${encodeURIComponent(id)}${rest}`;

function send<T>(url: string, method: "POST" | "PUT", body?: unknown): Promise<T> {
  return fetchJsonWithAuth<T>(url, { method, ...(body === undefined ? {} : { body: JSON.stringify(body) }) });
}

export const projectService = {
  list: () => fetchJsonWithAuth<{ data: Project[] }>(ADMIN).then((r) => r.data ?? []),
  create: (draft: ProjectDraft) => send<Project>(ADMIN, "POST", draft),
  update: (id: string, draft: ProjectDraft) => send<Project>(at(id), "PUT", draft),
  setArchived: (id: string, archived: boolean) => send<Project>(at(id, archived ? "/archive" : "/unarchive"), "POST"),
  costs: (window: ProjectWindow) => fetchJsonWithAuth<ProjectCosts>(`${ADMIN}/costs${between(window)}`),
  breakdown: (id: string, window: ProjectWindow) => fetchJsonWithAuth<ProjectBreakdown>(at(id, `/costs${between(window)}`)),
  suggestions: () => fetchJsonWithAuth<{ data: TagSuggestion[] }>(`${ADMIN}/suggestions`).then((r) => r.data ?? []),
  mine: (window: ProjectWindow) => fetchJsonWithAuth<{ projects: MemberProject[] }>(`${MINE}${between(window)}`).then((r) => r.projects ?? []),
  week: () => fetchJsonWithAuth<WeekSummary>(WEEK),
  setEmails: (emails: EmailSettings) => send<EmailSettings>(`${WEEK}/settings`, "PUT", emails),
};
