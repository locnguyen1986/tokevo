import type { Person, PersonActivity } from "@/services/people-service";

export const ONLINE_WINDOW_MS = 10 * 60 * 1000;

export const IDLE_DAYS = 14;

export const ERROR_RATE_THRESHOLD = 0.25;

export type PersonStatus =
  | "online"
  | "enabled"
  | "idle"
  | "never_logged_in"
  | "disabled";

export interface StatusBadge {
  status: PersonStatus;
  label: string;
  tone: "ok" | "warn" | "bad" | "muted";
}

function parse(at?: string): number | null {
  if (!at) return null;
  const ms = Date.parse(at);
  return Number.isNaN(ms) ? null : ms;
}

export function lastSeenAt(person: Person): number | null {
  const candidates = [
    parse(person.last_activity?.at),
    parse(person.last_login_at),
    parse(person.usage?.last_request_at),
    parse(person.keys?.last_used_at),
  ].filter((v): v is number => v !== null);
  return candidates.length ? Math.max(...candidates) : null;
}

export function personStatus(person: Person, now: number = Date.now()): StatusBadge {
  if (!person.enabled) {
    return { status: "disabled", label: "Disabled", tone: "bad" };
  }

  const seen = lastSeenAt(person);
  const everLoggedIn = Boolean(person.last_login_at) || person.login_count > 0;

  if (seen !== null && now - seen <= ONLINE_WINDOW_MS) {
    return { status: "online", label: "Online", tone: "ok" };
  }
  if (!everLoggedIn && seen === null) {
    return { status: "never_logged_in", label: "Never logged in", tone: "warn" };
  }

  const reference = seen ?? parse(person.created_at);
  if (reference !== null) {
    const days = Math.floor((now - reference) / 86_400_000);
    if (days >= IDLE_DAYS) {
      return { status: "idle", label: `Idle ${days}d`, tone: "warn" };
    }
  }
  return { status: "enabled", label: "Enabled", tone: "ok" };
}

export function hasErrorFault(person: Person): boolean {
  return (
    person.errors?.failed > 0 && person.errors.rate >= ERROR_RATE_THRESHOLD
  );
}

export function orgLabel(person: Person): { label: string; individual: boolean } {
  const company = person.memberships?.find((m) => !m.is_personal);
  if (company) {
    return { label: company.name, individual: false };
  }
  if (person.primary_org && !person.primary_org_is_personal) {
    return { label: person.primary_org, individual: false };
  }
  return { label: "Individual", individual: true };
}

export function relativeTime(at?: string | null, now: number = Date.now()): string {
  const ms = typeof at === "string" ? parse(at) : null;
  if (ms === null) return "—";

  const diff = now - ms;
  if (diff < 0) return "just now";
  const minutes = Math.floor(diff / 60_000);
  if (minutes < 1) return "just now";
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} h ago`;
  const days = Math.floor(hours / 24);
  if (days === 1) return "Yesterday";
  if (days < 30) return `${days} d ago`;
  const months = Math.floor(days / 30);
  if (months < 12) return `${months} mo ago`;
  return `${Math.floor(months / 12)} y ago`;
}

export function activityLabel(activity?: PersonActivity): string {
  if (!activity?.kind) return "";
  const kind =
    activity.kind === "request"
      ? "request"
      : activity.kind === "login"
        ? "login"
        : activity.kind === "session"
          ? "session"
          : String(activity.kind);
  return activity.client ? `${kind} · ${activity.client}` : kind;
}

export function compactNumber(value: number): string {
  if (!Number.isFinite(value)) return "0";
  const abs = Math.abs(value);
  if (abs >= 1_000_000_000) return `${(value / 1_000_000_000).toFixed(1)}B`;
  if (abs >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (abs >= 1_000) return `${(value / 1_000).toFixed(1)}K`;
  return value.toLocaleString();
}

export function formatCost(value: number): string {
  if (!Number.isFinite(value) || value === 0) return "$0";
  if (Math.abs(value) < 0.01) return "<$0.01";
  return `$${value.toFixed(2)}`;
}

export function formatErrorRate(errors?: {
  total: number;
  rate: number;
}): string {
  if (!errors || errors.total === 0) return "—";
  return `${Math.round(errors.rate * 100)}%`;
}
