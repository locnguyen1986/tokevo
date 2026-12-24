import {
  TRAFFIC_SCOPES,
  type TrafficEnforcement,
  type TrafficLimit,
  type TrafficPolicy,
  type TrafficPolicyBounds,
  type TrafficScope,
} from "@/services/traffic-policy-service";

export type Dimension = "concurrent" | "rpm" | "tpm";

export const DIMENSIONS: Dimension[] = ["concurrent", "rpm", "tpm"];

export const DIMENSION_LABEL: Record<Dimension, string> = {
  concurrent: "Concurrent",
  rpm: "Requests / min",
  tpm: "Tokens / min",
};

export const SCOPE_LABEL: Record<TrafficScope, string> = {
  organization: "Organization",
  team: "Team",
  user: "User",
  key: "API key",
  account: "Account",
  provider: "Provider",
};

export const SCOPE_HINT: Record<TrafficScope, string> = {
  organization: "Everything one customer organization has in flight.",
  team: "One team inside an organization.",
  user: "One signed-in person, across all of their keys.",
  key: "A single API key.",
  account: "One upstream provider account (a credential Tokevo calls with).",
  provider: "All traffic Tokevo sends to one upstream provider.",
};

export type DraftLimit = Record<Dimension, string>;

export interface DraftOverride {
  rowId: string;
  scope: TrafficScope;
  target: string;
  limit: DraftLimit;
}

export const REFUSALS = ["cooldown", "concurrency", "rate"] as const;

export type Refusal = (typeof REFUSALS)[number];

export const REFUSAL_FIELD: Record<Refusal, keyof TrafficEnforcement> = {
  cooldown: "disable_cooldown",
  concurrency: "disable_concurrency",
  rate: "disable_rate",
};

export const REFUSAL_LABEL: Record<Refusal, string> = {
  cooldown: "Upstream cooldown",
  concurrency: "Concurrency limits",
  rate: "Rate limits",
};

export const REFUSAL_CODE: Record<Refusal, string> = {
  cooldown: "upstream_cooldown",
  concurrency: "concurrency_limit",
  rate: "rate_limit",
};

export const REFUSAL_HINT: Record<Refusal, string> = {
  cooldown:
    "Refuse callers while an upstream 429 still has the provider parked. Turning this off is how you end a cooldown the router is inflicting on itself.",
  concurrency: "Refuse callers over the concurrent-lease limits above.",
  rate: "Refuse callers over the requests- and tokens-per-minute limits above.",
};

export type DraftEnforcement = Record<Refusal, boolean>;

export interface Draft {
  scopes: Record<TrafficScope, DraftLimit>;
  overrides: DraftOverride[];
  enforce: DraftEnforcement;
  cooldownSeconds: string;
}

export function limitToDraft(limit: TrafficLimit): DraftLimit {
  return {
    concurrent: String(limit.concurrent ?? 0),
    rpm: String(limit.rpm ?? 0),
    tpm: String(limit.tpm ?? 0),
  };
}

export function splitOverrideKey(key: string): {
  scope: TrafficScope;
  target: string;
} {
  const at = key.indexOf(":");
  const kind = at === -1 ? "" : key.slice(0, at);
  const target = at === -1 ? key : key.slice(at + 1);
  const scope = (TRAFFIC_SCOPES as readonly string[]).includes(kind)
    ? (kind as TrafficScope)
    : "organization";
  return { scope, target: at === -1 ? key : target };
}

let rowCounter = 0;
function nextRowId(): string {
  rowCounter += 1;
  return `row-${rowCounter}`;
}

export function enforcementToDraft(
  enforce: TrafficEnforcement | undefined,
): DraftEnforcement {
  const out = {} as DraftEnforcement;
  for (const refusal of REFUSALS) {
    out[refusal] = !(enforce?.[REFUSAL_FIELD[refusal]] ?? false);
  }
  return out;
}

export function draftToEnforcement(draft: DraftEnforcement): TrafficEnforcement {
  return {
    disable_cooldown: !draft.cooldown,
    disable_concurrency: !draft.concurrency,
    disable_rate: !draft.rate,
  };
}

export function policyToDraft(
  policy: TrafficPolicy,
  cooldownSeconds: number,
): Draft {
  const scopes = {} as Record<TrafficScope, DraftLimit>;
  for (const scope of TRAFFIC_SCOPES) {
    scopes[scope] = limitToDraft(policy[scope] ?? { concurrent: 0, rpm: 0, tpm: 0 });
  }
  const overrides = Object.entries(policy.overrides ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([key, limit]) => ({
      rowId: nextRowId(),
      ...splitOverrideKey(key),
      limit: limitToDraft(limit),
    }));
  return {
    scopes,
    overrides,
    cooldownSeconds: String(cooldownSeconds ?? 0),
    enforce: enforcementToDraft(policy.enforce),
  };
}

export function emptyOverrideRow(): DraftOverride {
  return {
    rowId: nextRowId(),
    scope: "organization",
    target: "",
    limit: { concurrent: "0", rpm: "0", tpm: "0" },
  };
}

const MAX_BY_DIMENSION = (
  bounds: TrafficPolicyBounds,
): Record<Dimension, number> => ({
  concurrent: bounds.max_concurrent,
  rpm: bounds.max_rpm,
  tpm: bounds.max_tpm,
});

export function fieldError(
  raw: string,
  dimension: Dimension,
  bounds: TrafficPolicyBounds,
): string | null {
  const text = raw.trim();
  if (text === "") return "Required — enter 0 for unlimited";
  if (!/^\d+$/.test(text)) return "Whole numbers only";
  const value = Number(text);
  if (!Number.isSafeInteger(value)) return "Too large";
  const max = MAX_BY_DIMENSION(bounds)[dimension];
  if (value > max) return `At most ${max.toLocaleString()}`;
  return null;
}

export function cooldownError(
  raw: string,
  bounds: TrafficPolicyBounds,
): string | null {
  const text = raw.trim();
  if (text === "") return "Required";
  if (!/^\d+$/.test(text)) return "Whole seconds only";
  const value = Number(text);
  if (!Number.isSafeInteger(value)) return "Too large";
  if (value < bounds.min_cooldown_seconds) {
    return `At least ${bounds.min_cooldown_seconds.toLocaleString()} second${bounds.min_cooldown_seconds === 1 ? "" : "s"}`;
  }
  if (value > bounds.max_cooldown_seconds) {
    return `At most ${bounds.max_cooldown_seconds.toLocaleString()} seconds — longer is clamped by the router`;
  }
  return null;
}

export function formatCooldown(seconds: number): string {
  const parts: string[] = [];
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const rest = seconds % 60;
  if (hours > 0) parts.push(`${hours}h`);
  if (minutes > 0) parts.push(`${minutes}m`);
  if (rest > 0 || parts.length === 0) parts.push(`${rest}s`);
  return parts.join(" ");
}

export function diffCooldown(from: number, to: number): PolicyChange | null {
  if (from === to) return null;
  return {
    label: "Upstream 429 cooldown · maximum",
    from: formatCooldown(from),
    to: formatCooldown(to),
  };
}

function looksLikeAWholeKey(target: string): boolean {
  return TRAFFIC_SCOPES.some((scope) => target.startsWith(`${scope}:`));
}

export type DraftErrors = Record<string, string>;

export interface ValidationResult {
  errors: DraftErrors;
  policy?: TrafficPolicy;
  cooldownSeconds?: number;
}

export function validateDraft(
  draft: Draft,
  bounds: TrafficPolicyBounds,
): ValidationResult {
  const errors: DraftErrors = {};
  const scopes = {} as Record<TrafficScope, TrafficLimit>;

  for (const scope of TRAFFIC_SCOPES) {
    const limit = { concurrent: 0, rpm: 0, tpm: 0 };
    for (const dimension of DIMENSIONS) {
      const raw = draft.scopes[scope][dimension];
      const error = fieldError(raw, dimension, bounds);
      if (error) errors[`${scope}.${dimension}`] = error;
      else limit[dimension] = Number(raw.trim());
    }
    scopes[scope] = limit;
  }

  const overrides: Record<string, TrafficLimit> = {};
  const seen = new Set<string>();
  for (const row of draft.overrides) {
    const target = row.target.trim();
    if (target === "") {
      errors[`${row.rowId}.target`] = "Required";
    } else if (looksLikeAWholeKey(target)) {
      errors[`${row.rowId}.target`] = "Enter the id only, without the scope prefix";
    } else if (`${row.scope}:${target}`.length > 256) {
      errors[`${row.rowId}.target`] = "Too long";
    } else if (seen.has(`${row.scope}:${target}`)) {
      errors[`${row.rowId}.target`] = "Duplicate — this scope and id already has a row";
    } else {
      seen.add(`${row.scope}:${target}`);
    }

    const limit = { concurrent: 0, rpm: 0, tpm: 0 };
    for (const dimension of DIMENSIONS) {
      const error = fieldError(row.limit[dimension], dimension, bounds);
      if (error) errors[`${row.rowId}.${dimension}`] = error;
      else limit[dimension] = Number(row.limit[dimension].trim());
    }
    if (target !== "" && !errors[`${row.rowId}.target`]) {
      overrides[`${row.scope}:${target}`] = limit;
    }
  }

  if (draft.overrides.length > bounds.max_overrides) {
    errors["overrides"] = `At most ${bounds.max_overrides} overrides`;
  }

  const cooldownMessage = cooldownError(draft.cooldownSeconds, bounds);
  if (cooldownMessage) errors["cooldown"] = cooldownMessage;

  if (Object.keys(errors).length > 0) return { errors };

  const policy = { ...scopes } as TrafficPolicy;
  if (Object.keys(overrides).length > 0) policy.overrides = overrides;
  policy.enforce = draftToEnforcement(draft.enforce);
  return {
    errors,
    policy,
    cooldownSeconds: Number(draft.cooldownSeconds.trim()),
  };
}

export function draftFingerprint(draft: Draft): string {
  const scopes = TRAFFIC_SCOPES.map(
    (scope) =>
      `${scope}=${DIMENSIONS.map((d) => draft.scopes[scope][d].trim()).join("/")}`,
  ).join("|");
  const overrides = draft.overrides
    .map(
      (row) =>
        `${row.scope}:${row.target.trim()}=${DIMENSIONS.map((d) => row.limit[d].trim()).join("/")}`,
    )
    .sort()
    .join("|");
  const enforce = REFUSALS.map((r) => `${r}=${draft.enforce[r]}`).join("|");
  return `${scopes}#${overrides}#${draft.cooldownSeconds.trim()}#${enforce}`;
}

export interface PolicyChange {
  label: string;
  from: string;
  to: string;
}

export function formatLimitValue(value: number): string {
  return value === 0 ? "Unlimited" : value.toLocaleString();
}

export function diffPolicy(
  current: TrafficPolicy,
  next: TrafficPolicy,
): PolicyChange[] {
  const changes: PolicyChange[] = [];

  for (const scope of TRAFFIC_SCOPES) {
    for (const dimension of DIMENSIONS) {
      const from = current[scope]?.[dimension] ?? 0;
      const to = next[scope]?.[dimension] ?? 0;
      if (from !== to) {
        changes.push({
          label: `${SCOPE_LABEL[scope]} · ${DIMENSION_LABEL[dimension]}`,
          from: formatLimitValue(from),
          to: formatLimitValue(to),
        });
      }
    }
  }

  const before = enforcementToDraft(current.enforce);
  const after = enforcementToDraft(next.enforce);
  const switched = REFUSALS.filter((r) => before[r] !== after[r]).map((r) => ({
    label: `${REFUSAL_LABEL[r]} — enforcement`,
    from: before[r] ? "Enforced" : `Off (no ${REFUSAL_CODE[r]})`,
    to: after[r] ? "Enforced" : `Off (no ${REFUSAL_CODE[r]})`,
  }));
  changes.unshift(...switched);

  const currentOverrides = current.overrides ?? {};
  const nextOverrides = next.overrides ?? {};
  const keys = [
    ...new Set([...Object.keys(currentOverrides), ...Object.keys(nextOverrides)]),
  ].sort();

  for (const key of keys) {
    const before = currentOverrides[key];
    const after = nextOverrides[key];
    if (!before) {
      changes.push({
        label: `Override ${key}`,
        from: "—",
        to: summariseLimit(after),
      });
      continue;
    }
    if (!after) {
      changes.push({
        label: `Override ${key} (removed)`,
        from: summariseLimit(before),
        to: "Scope default",
      });
      continue;
    }
    for (const dimension of DIMENSIONS) {
      if (before[dimension] !== after[dimension]) {
        changes.push({
          label: `Override ${key} · ${DIMENSION_LABEL[dimension]}`,
          from: formatLimitValue(before[dimension]),
          to: formatLimitValue(after[dimension]),
        });
      }
    }
  }

  return changes;
}

export function summariseLimit(limit: TrafficLimit): string {
  return DIMENSIONS.map(
    (d) => `${DIMENSION_LABEL[d]} ${formatLimitValue(limit[d])}`,
  ).join(", ");
}
