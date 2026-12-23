import type { UsageLimitDimension, UsageLimitWindowKind } from "./types";

export function parseOptionalNumber(raw: string): number | undefined {
  const trimmed = raw.trim();
  if (trimmed === "") return undefined;
  const value = Number(trimmed);
  return Number.isFinite(value) ? value : undefined;
}

export function parseOptionalInteger(raw: string): number | undefined {
  const value = parseOptionalNumber(raw);
  if (value === undefined) return undefined;
  return Math.trunc(value);
}

export function positiveIntegerString(
  value: string | number | null | undefined,
): string | null {
  if (value === null || value === undefined) return null;
  const raw = String(value).trim();
  if (!/^\d+$/.test(raw)) return null;
  const parsed = Number(raw);
  return Number.isSafeInteger(parsed) && parsed > 0 ? String(parsed) : null;
}

export function amountNumber(
  value: string | number | undefined | null,
): number {
  if (value === undefined || value === null) return 0;
  const parsed = typeof value === "number" ? value : Number(value);
  return Number.isFinite(parsed) ? parsed : 0;
}

export function formatCurrency(
  value: string | number | undefined | null,
  precision = 4,
): string {
  const amount = amountNumber(value);
  const minimum = 10 ** -precision;
  if (amount > 0 && amount < minimum) return `<$${minimum.toFixed(precision)}`;
  return new Intl.NumberFormat("en-US", {
    style: "currency",
    currency: "USD",
    maximumFractionDigits: precision,
  }).format(amount);
}

export function formatCount(value: number | undefined | null): string {
  return new Intl.NumberFormat("en-US").format(value ?? 0);
}

export function formatReset(value?: string): string {
  if (!value) return "No active window";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "No active window";
  return new Intl.DateTimeFormat("en-US", {
    hour: "numeric",
    minute: "2-digit",
    month: "short",
    day: "numeric",
  }).format(date);
}

/** Humanizes a rolling-window length: 18000 -> "5h", 90 -> "90s". */
export function formatWindow(
  seconds: number,
  kind?: UsageLimitWindowKind,
): string {
  // No zone suffix: callers such as the effective-limits preview know the
  // kind but not the budget's time zone, so naming one would be a guess.
  if (kind === "calendar_month") return "calendar month";
  if (kind === "calendar_week") return "calendar week";
  if (kind === "calendar_quarter") return "calendar quarter";
  if (kind === "calendar_year") return "calendar year";
  if (kind === "rolling") return "rolling period";
  if (kind === "date_range") return "date range";
  if (seconds === 86400) return "24 hours";
  if (seconds % 86400 === 0) return `${seconds / 86400} days`;
  if (seconds % 3600 === 0) return `${seconds / 3600} hours`;
  if (seconds % 60 === 0) return `${seconds / 60} minutes`;
  return `${seconds} seconds`;
}

export function formatDimensionLimit(
  dimension: UsageLimitDimension,
  limit: string | number,
): string {
  switch (dimension) {
    case "usd":
      return formatCurrency(limit, 6);
    case "requests":
      return `${formatCount(amountNumber(limit))} req`;
    default:
      return `${formatCount(amountNumber(limit))} tok`;
  }
}
