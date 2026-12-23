export function parseNumber(value: string | number | null | undefined): number {
  if (value == null) return 0;
  const n = typeof value === "number" ? value : Number.parseFloat(value);
  return Number.isFinite(n) ? n : 0;
}

export function formatCompact(n: number): string {
  const abs = Math.abs(n);
  if (abs >= 1e12) return `${trimZeros((n / 1e12).toFixed(abs >= 1e13 ? 0 : 1))}T`;
  if (abs >= 1e9) return `${trimZeros((n / 1e9).toFixed(abs >= 1e10 ? 0 : 1))}B`;
  if (abs >= 1e6) return `${trimZeros((n / 1e6).toFixed(abs >= 1e7 ? 0 : 1))}M`;
  if (abs >= 1e3) return `${trimZeros((n / 1e3).toFixed(abs >= 1e4 ? 0 : 1))}K`;
  return Number.isInteger(n) ? n.toLocaleString("en-US") : trimZeros(n.toFixed(1));
}

function trimZeros(s: string): string {
  return s.includes(".") ? s.replace(/\.?0+$/, "") : s;
}

export function formatInt(n: number): string {
  return Math.round(n).toLocaleString("en-US");
}

export function formatCount(n: number, noun: string, plural = `${noun}s`): string {
  const rounded = Math.round(n);
  return `${formatInt(rounded)} ${rounded === 1 ? noun : plural}`;
}

export function formatCurrency(value: string | number | null | undefined): string {
  const n = parseNumber(value);
  if (n === 0) return "$0.00";
  const abs = Math.abs(n);
  if (abs < 0.0001) return n < 0 ? ">-$0.0001" : "<$0.0001";
  if (abs < 0.01) return `${n < 0 ? "-" : ""}$${abs.toFixed(4)}`;
  if (abs < 1) return `${n < 0 ? "-" : ""}$${abs.toFixed(3)}`;
  return `${n < 0 ? "-" : ""}$${abs.toLocaleString("en-US", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
}

export function formatCurrencyCompact(value: string | number | null | undefined): string {
  const n = parseNumber(value);
  if (n === 0) return "$0";
  const abs = Math.abs(n);
  if (abs >= 1000) return `${n < 0 ? "-" : ""}$${formatCompact(abs)}`;
  if (abs < 0.0001) return n < 0 ? ">-$0.0001" : "<$0.0001";
  if (abs < 0.01) return `${n < 0 ? "-" : ""}$${abs.toFixed(4)}`;
  if (abs < 1) return `${n < 0 ? "-" : ""}$${abs.toFixed(2)}`;
  return `${n < 0 ? "-" : ""}$${trimZeros(abs.toFixed(2))}`;
}

export function formatPercent(rate: number | null | undefined, digits = 1): string {
  if (rate == null || !Number.isFinite(rate)) return "—";
  return `${(rate * 100).toFixed(digits)}%`;
}

export function formatDuration(ms: number | null | undefined): string {
  if (ms == null || !Number.isFinite(ms)) return "—";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(2)} s`;
  return `${(ms / 60_000).toFixed(1)} min`;
}

export type DeltaDirection = "up" | "down" | "flat" | "new";

export interface Delta {
  ratio: number | null;
  direction: DeltaDirection;
}

export function computeDelta(current: number, previous: number): Delta {
  if (previous === 0) {
    return { ratio: null, direction: current === 0 ? "flat" : "new" };
  }
  const ratio = (current - previous) / previous;
  if (Math.abs(ratio) < 0.0005) return { ratio: 0, direction: "flat" };
  return { ratio, direction: ratio > 0 ? "up" : "down" };
}

export function formatDelta(delta: Delta): string {
  if (delta.direction === "new") return "new";
  if (delta.ratio == null) return "—";
  const pct = Math.abs(delta.ratio * 100);
  const text = pct >= 100 ? `${Math.round(pct)}%` : `${pct.toFixed(1)}%`;
  if (delta.direction === "flat") return "±0%";
  return `${delta.direction === "up" ? "+" : "−"}${text}`;
}

export function tokensPerRequest(totalTokens: number, requests: number): number {
  return requests > 0 ? totalTokens / requests : 0;
}

export function share(part: number, whole: number): number {
  return whole > 0 ? part / whole : 0;
}

export function formatDateTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString("en-US", {
    month: "short",
    day: "numeric",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });
}

export function formatDate(iso: string, now: Date = new Date()): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const opts: Intl.DateTimeFormatOptions = { month: "short", day: "numeric" };
  if (d.getUTCFullYear() !== now.getUTCFullYear()) opts.year = "numeric";
  return d.toLocaleDateString("en-US", { ...opts, timeZone: "UTC" });
}

export function formatRelative(iso: string, now: Date = new Date()): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const diff = Math.max(0, now.getTime() - d.getTime());
  const min = Math.floor(diff / 60_000);
  if (min < 1) return "just now";
  if (min < 60) return `${min}m ago`;
  const hours = Math.floor(min / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days}d ago`;
  return formatDate(iso, now);
}

export function shortModelName(model: string, max = 28): string {
  const tail = model.includes("/") ? model.slice(model.lastIndexOf("/") + 1) : model;
  return tail.length > max ? `${tail.slice(0, max - 1)}…` : tail;
}

export function agentIdentityLabel(key: string): string {
  switch (key) {
    case "claude_code":
      return "Claude Code";
    case "codex":
      return "Codex";
    case "opencode":
      return "OpenCode";
    default:
      return key.startsWith("custom:") ? `Custom agent (${key.slice("custom:".length, "custom:".length + 8)})` : key;
  }
}

export function shortId(id: string): string {
  return id.length > 13 ? `${id.slice(0, 8)}…${id.slice(-4)}` : id;
}
