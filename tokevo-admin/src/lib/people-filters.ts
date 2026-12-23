import type { PersonListParams } from "@/services/people-service";

export const ORG_ROLES = ["owner", "admin", "billing_admin", "member"] as const;
export type OrgRoleFilter = (typeof ORG_ROLES)[number];

export const ORG_ROLE_LABELS: Record<OrgRoleFilter, string> = {
  owner: "Owner",
  admin: "Admin",
  billing_admin: "Billing admin",
  member: "Member",
};

export const PLATFORM_ROLE_NONE = "none";

export const PLATFORM_STAFF_ROLES = ["owner", "admin"] as const;

export const ACTIVITY_FILTERS = [
  "active_today",
  "idle_14d",
  "never_logged_in",
  "never_requested",
  "errors_24h",
] as const;
export const SORT_KEYS = ["last_active", "requests", "created", "name"] as const;
export const WINDOW_KEYS = ["7d", "30d", "90d"] as const;

export interface PeopleSearch {
  q?: string;
  activity?: (typeof ACTIVITY_FILTERS)[number];
  status?: "enabled" | "suspended";
  individuals?: true;
  sort?: (typeof SORT_KEYS)[number];
  window?: (typeof WINDOW_KEYS)[number];
  page?: number;
  org?: string;
  team?: string;
  subteams?: true;
  org_role?: string;
  platform_role?: string;
  show_disabled?: true;
}

const ROLE_NAME = /^[a-z0-9_-]{1,64}$/;

function str(v: unknown): string | undefined {
  if (typeof v === "number" && Number.isFinite(v)) return String(v);
  if (typeof v !== "string") return undefined;
  const t = v.trim();
  return t === "" ? undefined : t;
}

function oneOf<T extends string>(v: unknown, allowed: readonly T[]): T | undefined {
  const s = str(v);
  return s !== undefined && (allowed as readonly string[]).includes(s) ? (s as T) : undefined;
}

function truthy(v: unknown): true | undefined {
  return v === true || v === "true" || v === "1" || v === 1 ? true : undefined;
}

export function splitList(v: unknown): string[] {
  const parts = Array.isArray(v) ? v : typeof v === "string" ? v.split(",") : [];
  const out: string[] = [];
  for (const p of parts) {
    if (typeof p !== "string") continue;
    const t = p.trim().toLowerCase();
    if (t && !out.includes(t)) out.push(t);
  }
  return out;
}

function joinList(values: readonly string[]): string | undefined {
  return values.length ? values.join(",") : undefined;
}

export const PEOPLE_QUERY_MAX = 200;

export function normalizePeopleQuery(v: string): string {
  return v.trim().slice(0, PEOPLE_QUERY_MAX).trim();
}

export function validatePeopleSearch(raw: Record<string, unknown>): PeopleSearch {
  const out: PeopleSearch = {};
  const q = normalizePeopleQuery(str(raw.q) ?? "");
  if (q) out.q = q;
  const activity = oneOf(raw.activity, ACTIVITY_FILTERS);
  if (activity) out.activity = activity;
  const status = oneOf(raw.status, ["enabled", "suspended"] as const);
  if (status) out.status = status;
  if (truthy(raw.individuals)) out.individuals = true;
  const sort = oneOf(raw.sort, SORT_KEYS);
  if (sort && sort !== "last_active") out.sort = sort;
  const win = oneOf(raw.window, WINDOW_KEYS);
  if (win && win !== "30d") out.window = win;
  const page = Number(raw.page);
  if (Number.isInteger(page) && page > 0) out.page = page;

  const org = str(raw.org);
  if (org) {
    out.org = org;
    const team = str(raw.team);
    if (team) {
      out.team = team;
      if (truthy(raw.subteams)) out.subteams = true;
    }
    if (truthy(raw.show_disabled)) out.show_disabled = true;
  }
  const orgRoles = splitList(raw.org_role).filter((r) =>
    (ORG_ROLES as readonly string[]).includes(r),
  );
  if (orgRoles.length) out.org_role = joinList(orgRoles);
  const platformRoles = splitList(raw.platform_role).filter((r) => ROLE_NAME.test(r));
  if (platformRoles.length) out.platform_role = joinList(platformRoles);
  return out;
}

export function toListParams(s: PeopleSearch, pageSize: number): PersonListParams {
  const page = s.page ?? 0;
  return {
    limit: pageSize,
    offset: page * pageSize,
    search: s.q,
    enabled: s.status === undefined ? undefined : s.status === "enabled",
    activity: s.activity,
    personalOnly: s.individuals,
    sort: s.sort ?? "last_active",
    window: s.window ?? "30d",
    orgId: s.org,
    teamId: s.org ? s.team : undefined,
    includeDescendants: s.org && s.team ? s.subteams : undefined,
    includeDisabled: s.org ? s.show_disabled : undefined,
    orgRoles: splitList(s.org_role),
    platformRoles: splitList(s.platform_role),
  };
}

export function patchSearch(current: PeopleSearch, patch: Partial<PeopleSearch>): PeopleSearch {
  const next: PeopleSearch = { ...current, ...patch };
  if (!("page" in patch)) delete next.page;
  if ("org" in patch && patch.org !== current.org) {
    delete next.team;
    delete next.subteams;
  }
  if (!next.team) delete next.subteams;
  for (const key of Object.keys(next) as (keyof PeopleSearch)[]) {
    const v = next[key];
    if (v === undefined || v === "") delete next[key];
  }
  return validatePeopleSearch(next as Record<string, unknown>);
}

export function sameSearch(a: PeopleSearch, b: PeopleSearch): boolean {
  const keys = new Set([...Object.keys(a), ...Object.keys(b)] as (keyof PeopleSearch)[]);
  for (const key of keys) {
    if (a[key] !== b[key]) return false;
  }
  return true;
}

export function hasAdvancedFilters(s: PeopleSearch): boolean {
  return Boolean(s.org || s.team || s.org_role || s.platform_role);
}

export function clearAdvancedFilters(s: PeopleSearch): PeopleSearch {
  return patchSearch(s, {
    org: undefined,
    team: undefined,
    subteams: undefined,
    show_disabled: undefined,
    org_role: undefined,
    platform_role: undefined,
  });
}

export function isFiltered(s: PeopleSearch): boolean {
  return Boolean(
    s.q || s.activity || s.status || s.individuals || hasAdvancedFilters(s),
  );
}

export function isPlatformStaff(s: PeopleSearch): boolean {
  const roles = splitList(s.platform_role);
  return (
    roles.length === PLATFORM_STAFF_ROLES.length &&
    PLATFORM_STAFF_ROLES.every((r) => roles.includes(r))
  );
}

export function togglePlatformStaff(s: PeopleSearch): PeopleSearch {
  return patchSearch(s, {
    platform_role: isPlatformStaff(s) ? undefined : joinList(PLATFORM_STAFF_ROLES),
  });
}

export function platformRoleLabel(role: string): string {
  if (role === PLATFORM_ROLE_NONE) return "No platform role";
  return role
    .split(/[_-]/)
    .map((w) => (w ? w[0].toUpperCase() + w.slice(1) : w))
    .join(" ");
}

export { joinList };
