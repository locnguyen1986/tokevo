export type HomeSeverity = "crit" | "warn" | "info";

export type HomeRoute = "/settings/usage" | "/admin/organization/limits" | "/settings/billing" | "/agents" | "/cli" | "/people/members";

export interface HomeMeter {
  key: string;
  label: string;
  scope: UsageLimitScopeKind;
  scopeId: number | null;
  used: number;
  limit: number;
  remaining: number;
  pct: number;
  windowEnd: string;
  blocking: boolean;
}

export function num(value: string | number | undefined | null): number {
  if (value === undefined || value === null) return 0;
  const n = typeof value === "number" ? value : Number(value);
  return Number.isFinite(n) ? n : 0;
}

export function budgetMeters(
  status: UsageLimitStatus | null | undefined,
  names: { you: string; organization: string; teams: Record<number, string> },
): HomeMeter[] {
  if (!status) return [];
  const meters: HomeMeter[] = [];
  for (const d of status.decisions ?? []) {
    const limit = num(d.limit?.cost_usd);
    if (limit <= 0) continue;
    const cents = (n: number) => Math.round(n * 100) / 100;
    const used = cents(num(d.used?.cost_usd) + num(d.reserved?.cost_usd));
    const remaining = cents(Math.max(0, d.remaining?.cost_usd != null ? num(d.remaining.cost_usd) : limit - used));
    const scope = d.policy.scope_kind;
    const scopeId = d.policy.scope_id ?? null;
    const label =
      scope === "user"
        ? names.you
        : scope === "team"
          ? (scopeId != null && names.teams[scopeId]) || "Your team"
          : scope === "organization"
            ? names.organization
            : "Platform";
    meters.push({
      key: `${scope}:${scopeId ?? 0}:${d.policy.id}`,
      label,
      scope,
      scopeId,
      used,
      limit,
      remaining,
      pct: Math.min(100, Math.round((used / limit) * 100)),
      windowEnd: d.window.window_end,
      blocking: d.policy.enforcement_mode === "block",
    });
  }
  return meters.sort((a, b) => b.pct - a.pct);
}

export function daysUntil(iso: string, now: Date = new Date()): number {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return 0;
  return Math.max(0, Math.ceil((t - now.getTime()) / 86_400_000));
}

export function runwayDays(available: string | number, spendPerDay: number): number | null {
  if (!Number.isFinite(spendPerDay) || spendPerDay <= 0) return null;
  return Math.floor(num(available) / spendPerDay);
}

export interface HomeAction {
  key: string;
  severity: HomeSeverity;
  title: string;
  detail: string;
  to: HomeRoute;
  label: string;
}

interface NeedsYouInput {
  meters: HomeMeter[];
  wallet?: { available: string | number; burnPerDay: number } | null;
  unattributedShare?: number | null;
  canManageLimits: boolean;
  now?: Date;
}

export const money = (n: number): string =>
  `$${n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;

export function needsYou(input: NeedsYouInput): HomeAction[] {
  const now = input.now ?? new Date();
  const out: HomeAction[] = [];
  for (const m of input.meters) {
    if (m.pct < 85) continue;
    const crit = m.pct >= 95 && m.blocking;
    const days = daysUntil(m.windowEnd, now);
    out.push({
      key: `meter:${m.key}`,
      severity: crit ? "crit" : "warn",
      title: `${m.label} budget is at ${m.pct}%`,
      detail: `${money(m.remaining)} left of ${money(m.limit)}${days > 0 ? ` until it resets in ${days} day${days === 1 ? "" : "s"}` : ""}.${crit ? " Requests stop at the cap." : ""}`,
      to: input.canManageLimits ? "/admin/organization/limits" : "/settings/usage",
      label: input.canManageLimits ? "Review limit" : "See budget",
    });
  }
  if (input.wallet) {
    const days = runwayDays(input.wallet.available, input.wallet.burnPerDay);
    if (days !== null && days < 30) {
      out.push({
        key: "wallet:runway",
        severity: days < 14 ? "crit" : "warn",
        title: `Wallet runway is ${days} day${days === 1 ? "" : "s"}`,
        detail: `${money(num(input.wallet.available))} left at the last 7 days' burn of ${money(input.wallet.burnPerDay)} a day. Every request is refused at zero.`,
        to: "/settings/billing",
        label: "Add credit",
      });
    }
  }
  if (input.unattributedShare != null && input.unattributedShare >= 0.5) {
    out.push({
      key: "agents:unattributed",
      severity: "info",
      title: `${Math.round(input.unattributedShare * 100)}% of your usage has no agent`,
      detail: "Assign an agent to the keys you use so the spend is attributed. It applies to future requests only.",
      to: "/agents",
      label: "Assign agents",
    });
  }
  const rank: Record<HomeSeverity, number> = { crit: 0, warn: 1, info: 2 };
  return out.sort((a, b) => rank[a.severity] - rank[b.severity]).slice(0, 4);
}

export function homeNotice(actions: HomeAction[]): HomeAction | null {
  return actions.find((a) => a.severity !== "info") ?? null;
}

interface SetupStep {
  key: string;
  title: string;
  detail: string;
  done: boolean;
  to: HomeRoute;
}

interface SetupFacts {
  requests: number | null;
  sessions: number | null;
  insights: boolean | null;
  budgets: number | null;
  owner: boolean;
  members: number | null;
  orgPolicies: number | null;
}

export function setupSteps(f: SetupFacts): SetupStep[] {
  const steps: SetupStep[] = [
    { key: "request", title: "Make your first request", detail: "Point a tool at Tokevo with your API key.", done: (f.requests ?? 0) > 0, to: "/cli" },
  ];
  if (f.insights !== false) {
    steps.push({ key: "launch", title: "Launch a coding tool through Tokevo", detail: "tokevo launch records the session, so Home can show your day.", done: (f.sessions ?? 0) > 0, to: "/cli" });
  }
  steps.push({ key: "budget", title: "Know your budgets", detail: "See which limits apply to your requests.", done: (f.budgets ?? 0) > 0, to: "/settings/usage" });
  if (f.owner) {
    steps.push(
      { key: "org-budget", title: "Set a budget", detail: "A spending limit on the organization or a team.", done: (f.orgPolicies ?? 0) > 0, to: "/admin/organization/limits" },
      { key: "invite", title: "Invite teammates", detail: "Usage is attributed to people from their first request.", done: (f.members ?? 0) > 1, to: "/people/members" },
    );
  }
  return steps;
}

export function resetText(windowEnd: string, now: Date = new Date()): string {
  const days = daysUntil(windowEnd, now);
  return days > 0 ? `resets in ${days} day${days === 1 ? "" : "s"}` : "";
}

export function greeting(now: Date, name: string | undefined | null): string {
  const h = now.getHours();
  const part = h < 5 ? "evening" : h < 12 ? "morning" : h < 18 ? "afternoon" : "evening";
  const first = (name ?? "").trim().split(/\s+/)[0];
  return first ? `Good ${part}, ${first}` : `Good ${part}`;
}

export function dailyBurn(points: { estimated_cost_usd: string | number }[], days: number): number {
  if (days <= 0) return 0;
  return points.reduce((acc, p) => acc + num(p.estimated_cost_usd), 0) / days;
}

export function formatHours(seconds: number | null | undefined): string {
  if (seconds == null || !Number.isFinite(seconds) || seconds <= 0) return "0m";
  const total = Math.round(seconds / 60);
  const h = Math.floor(total / 60);
  const m = total % 60;
  return h > 0 ? `${h}h ${String(m).padStart(2, "0")}m` : `${m}m`;
}

export function unattributedShare(rows: { key: string; estimated_cost_usd: string | number }[] | undefined): number | null {
  if (!rows) return null;
  const total = rows.reduce((acc, r) => acc + num(r.estimated_cost_usd), 0);
  if (total <= 0) return null;
  const none = rows.filter((r) => r.key === "none" || r.key === "" || r.key === "0").reduce((acc, r) => acc + num(r.estimated_cost_usd), 0);
  return none / total;
}
