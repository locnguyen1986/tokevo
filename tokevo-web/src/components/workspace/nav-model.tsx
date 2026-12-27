import {
  Activity,
  BookOpen,
  ListChecks,
  BarChart3,
  Bot,
  CreditCard,
  DatabaseZap,
  FileText,
  FolderKanban,
  Gauge,
  KeyRound,
  LayoutGrid,
  Plug,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Terminal,
  UserCircle,
  Users,
  type LucideIcon,
  Rocket,
} from "lucide-react";
import type { WorkspaceBreadcrumb } from "@tokevo/ui";
import { PlatformPermissions } from "@/stores/platform-rbac-store";

export const BILLING_HREF = "/settings/billing";
export const ACCOUNT_HREF = "/account";
export const API_KEYS_HREF = "/account/api-keys";
export const CAPTURED_DATA_HREF = "/account/captured-data";
export const ACCOUNT_APPLICATIONS_HREF = "/account/applications";
export const ORGANIZATION_SETTINGS_HREF = "/admin/organization/settings";
const DATA_CAPTURE_SETTINGS_HREF = "/admin/organization/data-capture";
export const USAGE_REPORTS_HREF = "/admin/organization/reports";
export const MCP_SETTINGS_HREF = "/admin/organization/mcp";
const APPLICATIONS_HREF = "/admin/organization/applications";
const CAPTURES_HREF = "/insights/captures";
export const GUARDRAILS_HREF = "/admin/organization/guardrails";
interface SettingsTab {
  id: string;
  label: string;
  to: string;
  feature?: string;
}
export const ORGANIZATION_SETTINGS_TABS: SettingsTab[] = [
  { id: "general", label: "General", to: ORGANIZATION_SETTINGS_HREF },
  { id: "mcp", label: "MCP", to: MCP_SETTINGS_HREF },
  { id: "applications", label: "Applications", to: APPLICATIONS_HREF },
  { id: "data-capture", label: "Data capture", to: DATA_CAPTURE_SETTINGS_HREF },
  { id: "reports", label: "Reports", to: USAGE_REPORTS_HREF },
  { id: "guardrails", label: "Guardrails", to: GUARDRAILS_HREF, feature: "guardrails" },
];

export function visibleSettingsTabs(
  features: Readonly<Record<string, boolean>> | undefined,
): SettingsTab[] {
  return ORGANIZATION_SETTINGS_TABS.filter((t) => featureOn(features, t.feature));
}
export const PEOPLE_HREF = "/people";
export const AGENTS_HREF = "/agents";
const PROMPTS_HREF = "/prompts";
const PROJECTS_HREF = "/projects";
export const PROVIDERS_HREF = "/admin/organization/providers";

interface NavItem {
  id: string;
  title: string;
  href: string;
  icon: LucideIcon;
  search?: Record<string, string>;
  hint?: string;
  keywords?: string[];
  permissions?: string[];
  feature?: string;
  aliases?: string[];
  external?: boolean;
  billing?: boolean;
}
interface NavSection { id: string; label: string; items: NavItem[] }

const navSections: NavSection[] = [{
  id: "workspace", label: "Workspace", items: [
    { id: "home", title: "Home", href: "/", icon: LayoutGrid, hint: "Cost, requests, exceptions and setup" },
    { id: "analytics", title: "Analytics", href: "/analytics", icon: BarChart3, hint: "Overview, costs, tokenomics, reliability and requests", keywords: ["usage", "cost", "spend", "tokenomics", "forecast", "waste", "cache savings", "reliability", "requests"] },
    { id: "insights", title: "Insights", href: "/insights", icon: Activity, hint: "Who is coding right now, and when your teams work", keywords: ["live", "sessions", "activity", "heat map", "heatmap", "claude code", "codex", "telemetry"], permissions: [PlatformPermissions.OrgAdmin], feature: "insights" },
    { id: "activities", title: "Activities", href: "/activities", icon: ListChecks, hint: "Every coding session in range, newest first", keywords: ["sessions", "activity", "timeline", "claude code", "codex", "history"], permissions: [PlatformPermissions.OrgAdmin], feature: "insights" },
    { id: "projects", title: "Projects", href: PROJECTS_HREF, icon: FolderKanban, hint: "What each repository or application costs, and what changed last week", keywords: ["project", "repository", "repo", "cost", "budget", "week", "weekly summary"] },
    { id: "people", title: "People", href: PEOPLE_HREF, icon: Users, hint: "Members, invitations, roles and teams", keywords: ["team", "member", "roster", "invite", "role", "access"], permissions: [PlatformPermissions.OrgMembersView] },
    { id: "agents", title: "Agents", href: AGENTS_HREF, icon: Bot, hint: "Agents your organization owns: their keys, owner and usage", keywords: ["claude code", "codex", "opencode", "api key", "attribution", "service account", "bot", "ci"] },
    { id: "prompts", title: "Prompts", href: PROMPTS_HREF, icon: FileText, hint: "Prompts your applications read by name, with versions and rollback", keywords: ["prompt", "system prompt", "template", "version", "rollback"] },
  ],
}, {
  id: "organization", label: "Organization", items: [
    { id: "limits", title: "Budgets & limits", href: "/settings/usage", icon: Gauge, hint: "Applicable limits and remaining budget", keywords: ["budget", "limit", "quota", "policy"], aliases: ["/settings/usage", "/admin/organization/limits", "/settings/economics", "/settings/runs"] },
    { id: "billing", title: "Billing & credits", href: BILLING_HREF, icon: CreditCard, hint: "Organization credit, payments and receipts", keywords: ["credit", "payment", "receipt", "top up", "card"], permissions: [PlatformPermissions.OrgBillingView], billing: true },
    { id: "providers", title: "Providers", href: PROVIDERS_HREF, icon: KeyRound, hint: "Your own provider keys, their models and internal prices", keywords: ["byok", "bring your own key", "anthropic", "openai", "provider key", "internal price"], feature: "byok" },
    { id: "organization-settings", title: "Settings", href: ORGANIZATION_SETTINGS_HREF, icon: Settings, hint: "Enrollment domains, MCP connections, GitHub delivery evidence, data capture, monthly reports and guardrails", keywords: ["organization", "mcp", "applications", "example-app", "directory token", "delegation", "integrations", "oauth", "service token", "domain", "enrollment", "github", "data capture", "recording", "s3", "bucket", "retention", "report", "monthly report", "usage report", "export", "pdf", "csv", "guardrails", "pii", "secrets", "redact", "mask", "cloak", "block"], permissions: [PlatformPermissions.OrgAdmin], aliases: [MCP_SETTINGS_HREF, APPLICATIONS_HREF, DATA_CAPTURE_SETTINGS_HREF, USAGE_REPORTS_HREF, GUARDRAILS_HREF] },
  ],
}, {
  id: "help", label: "Help", items: [
    { id: "team-setup", title: "Set up your team", href: "/setup", icon: Rocket, hint: "Models, tools and invitations on one page", keywords: ["onboarding", "start", "provider", "invite", "connect"] },
    { id: "setup", title: "Setup guide", href: "/cli", icon: Terminal, hint: "Connect an application or coding tool", keywords: ["install", "sdk", "curl", "cli"] },
    { id: "docs", title: "Documentation", href: "/docs", icon: BookOpen, hint: "Guides and reference, in a new tab", keywords: ["docs", "help", "guide", "reference"], external: true },
  ],
}];

interface AccountSection {
  id: string;
  title: string;
  href: string;
  icon: LucideIcon;
  hint: string;
  feature?: string;
}

export const accountSections: AccountSection[] = [
  { id: "profile", title: "Profile", href: ACCOUNT_HREF, icon: UserCircle, hint: "The account you are signed in with" },
  { id: "api-keys", title: "API keys", href: API_KEYS_HREF, icon: KeyRound, hint: "Your keys in every organization, their payer and their agent" },
  { id: "security", title: "Security", href: "/account/security", icon: ShieldCheck, hint: "The authenticator that confirms your password sign-in" },
  { id: "preferences", title: "Preferences", href: "/account/preferences", icon: SlidersHorizontal, hint: "Theme and detail level on this device" },
  { id: "applications", title: "Connected applications", href: ACCOUNT_APPLICATIONS_HREF, icon: Plug, hint: "Applications such as Example app that may read Tokevo as you, and your consent to them" },
  { id: "captured-data", title: "Captured data", href: CAPTURED_DATA_HREF, icon: DatabaseZap, hint: "What this organization recorded from your requests, and your own exports", feature: "data_capture" },
];

export function visibleAccountSections(features?: Readonly<Record<string, boolean>>): AccountSection[] {
  return accountSections.filter((section) => featureOn(features, section.feature));
}

function allowed(permissions: ReadonlySet<string>, required?: string[]): boolean {
  return !required || required.every((p) => permissions.has(p));
}

function featureOn(features: Readonly<Record<string, boolean>> | undefined, feature?: string): boolean {
  return !feature || features?.[feature] === true;
}

export function visibleSections({ permissions, features, billingEnabled = true }: { permissions: ReadonlySet<string>; features?: Readonly<Record<string, boolean>>; billingEnabled?: boolean }): NavSection[] {
  return navSections.map((section) => ({
    ...section,
    items: section.items.filter((item) => allowed(permissions, item.permissions) && featureOn(features, item.feature) && (billingEnabled || !item.billing))
      .map((item) => item.id === "limits" && permissions.has(PlatformPermissions.OrgUsageLimits)
        ? { ...item, href: "/admin/organization/limits", hint: "Set budgets and review effective limits" } : item),
  })).filter((section) => section.items.length > 0);
}

function pathMatches(pathname: string, href: string, exact: boolean): boolean {
  if (exact) return pathname === href || pathname === `${href}/`;
  return pathname === href || pathname.startsWith(`${href}/`);
}

export function isNavActive(pathname: string, href: string, search?: Record<string, string>, locationSearch: Record<string, unknown> = {}, aliases: string[] = []): boolean {
  const matches = pathMatches(pathname, href, href === "/") || aliases.some((alias) => pathMatches(pathname, alias, false));
  return matches && (!search || Object.entries(search).every(([k, v]) => String(locationSearch[k] ?? "") === v));
}

const INSIGHTS_SCOPES: Record<string, string> = { me: "My sessions", team: "Team", org: "Organization" };
const PEOPLE_TABS: Record<string, string> = { teams: "Teams", members: "Members" };
const PROVIDERS_TABS: Record<string, string> = { keys: "Keys", prices: "Models & prices", activity: "Activity", routing: "Routing" };
const ANALYTICS_TABS: Record<string, string> = { overview: "Overview", costs: "Costs", breakdown: "Breakdown", reliability: "Reliability", requests: "Requests", value: "Value", tools: "Tools", leaderboard: "Leaderboard", tokenomics: "Tokenomics", efficiency: "Tokenomics", policies: "Budgets & policies" };

export function breadcrumbsFor(pathname: string, orgName: string | null | undefined, sections: NavSection[], locationSearch: Record<string, unknown> = {}): WorkspaceBreadcrumb[] {
  if (pathMatches(pathname, ACCOUNT_HREF, false)) {
    const section = accountSections.find((s) => pathMatches(pathname, s.href, s.href === ACCOUNT_HREF));
    const label = section?.title ?? "Profile";
    return [{ label: "Account", href: ACCOUNT_HREF }, { label }];
  }
  const root = { label: orgName ?? "Workspace", href: "/" };
  const item = sections.flatMap((s) => s.items).find((i) => isNavActive(pathname, i.href, i.search, locationSearch, i.aliases));
  if (!item || item.href === "/") return [root];
  const crumbs: WorkspaceBreadcrumb[] = [root, { label: item.title, href: item.href }];
  if (item.id === "limits") {
    if (pathMatches(pathname, "/settings/economics", false)) crumbs.push({ label: "Workload efficiency" });
    else if (pathMatches(pathname, "/settings/runs", false)) crumbs.push({ label: "Workload efficiency", href: "/settings/economics" }, { label: "Run" });
  } else if (item.id === "organization-settings" && pathMatches(pathname, MCP_SETTINGS_HREF, false)) {
    crumbs.push({ label: "MCP" });
  } else if (item.id === "organization-settings" && pathMatches(pathname, DATA_CAPTURE_SETTINGS_HREF, false)) {
    crumbs.push({ label: "Data capture" });
  } else if (item.id === "organization-settings" && pathMatches(pathname, USAGE_REPORTS_HREF, false)) {
    crumbs.push({ label: "Reports" });
  } else if (item.id === "organization-settings" && pathMatches(pathname, GUARDRAILS_HREF, false)) {
    const policy = pathname.replace(/\/+$/, "").split("/")[4];
    crumbs.push({ label: "Guardrails", href: GUARDRAILS_HREF });
    if (policy) crumbs.push({ label: policy === "new" ? "New guardrail" : "Policy" });
  } else if (item.id === "people") {
    const parts = pathname.replace(/\/+$/, "").split("/");
    const segment = parts[2] ?? "members";
    crumbs.push({ label: PEOPLE_TABS[segment] ?? "Members" });
    if (segment === "teams" && parts[4] === "settings") crumbs.push({ label: "Settings" });
  } else if (item.id === "providers") {
    const tab = typeof locationSearch.tab === "string" ? locationSearch.tab : undefined;
    if (tab && tab !== "keys" && PROVIDERS_TABS[tab]) crumbs.push({ label: PROVIDERS_TABS[tab] });
  } else if (item.id === "analytics") {
    if (pathname.startsWith("/analytics/members/")) crumbs.push({ label: "Member details" });
    else if (locationSearch.view === "credential-source") crumbs.push({ label: "Credential source" });
    else {
      const tab = String(locationSearch.tab ?? "overview");
      crumbs.push({ label: ANALYTICS_TABS[tab] ?? "Overview" });
    }
  } else if (item.id === "insights" && pathMatches(pathname, CAPTURES_HREF, false)) {
    const parts = pathname.replace(/\/+$/, "").split("/");
    crumbs.push({ label: "Captured data", href: CAPTURES_HREF });
    if (parts[3] === "sessions") {
      crumbs.push({ label: "Sessions", href: `${CAPTURES_HREF}/sessions` });
      if (parts[4]) crumbs.push({ label: `Session ${parts[4].slice(0, 6)}…` });
    } else if (parts[3] === "exports") crumbs.push({ label: "Exports" });
  } else if (item.id === "insights") {
    const scope = typeof locationSearch.scope === "string" ? locationSearch.scope : undefined;
    if (scope) crumbs.push({ label: INSIGHTS_SCOPES[scope] ?? "Organization" });
  } else if (item.id === "agents" && pathname.replace(/\/+$/, "").split("/").length > 2) {
    crumbs.push({ label: "Agent" });
  } else if (item.id === "projects") {
    if (pathname.replace(/\/+$/, "") === `${PROJECTS_HREF}/week`) crumbs.push({ label: "Weekly summary" });
  } else if (item.id === "prompts") {
    const name = pathname.split("/")[2];
    if (name) crumbs.push({ label: decodeURIComponent(name) });
  }
  const last = crumbs[crumbs.length - 1];
  crumbs[crumbs.length - 1] = { label: last.label };
  return crumbs;
}
