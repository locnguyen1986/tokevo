import type { CaptureExport, CaptureRow, ExportScope, SelfCaptureSummary } from "@/services/capture-service";

export type CaptureRange = "24h" | "7d" | "30d" | "90d" | "all";
export const CAPTURE_RANGES: { value: CaptureRange; label: string }[] = [
  { value: "24h", label: "Last 24 hours" },
  { value: "7d", label: "Last 7 days" },
  { value: "30d", label: "Last 30 days" },
  { value: "90d", label: "Last 90 days" },
  { value: "all", label: "Everything kept" },
];

const RANGE_MS: Record<CaptureRange, number> = { "24h": 86_400_000, "7d": 7 * 86_400_000, "30d": 30 * 86_400_000, "90d": 90 * 86_400_000, all: 731 * 86_400_000 };

export function parseRange(raw: string | undefined): CaptureRange {
  return CAPTURE_RANGES.find((r) => r.value === raw)?.value ?? "24h";
}

export function rangeWindow(range: CaptureRange, now: number = Date.now()): { from: string; to: string } {
  const end = Math.floor(now / 60_000) * 60_000 + 60_000;
  return { from: new Date(end - RANGE_MS[range]).toISOString(), to: new Date(end).toISOString() };
}

export function formatBytes(n: number | null | undefined): string {
  if (!n || !Number.isFinite(n) || n <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const i = Math.min(units.length - 1, Math.floor(Math.log(n) / Math.log(1024)));
  return `${(n / 1024 ** i).toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export function formatMs(ms: number | null | undefined): string {
  if (ms == null || !Number.isFinite(ms)) return "—";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (Math.round(ms / 100) < 600) return `${(ms / 1000).toFixed(1)} s`;
  const total = Math.round(ms / 1000);
  return `${Math.floor(total / 60)}m ${total % 60}s`;
}

export function clockTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

export function shortDateTime(iso: string | null | undefined): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const year = d.getFullYear() === new Date().getFullYear() ? undefined : "numeric";
  return d.toLocaleString("en-US", { year, month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
}

export function captureTimeFormat(range: CaptureRange): (iso: string) => string {
  return range === "24h" ? clockTime : shortDateTime;
}

export type Tone = "success" | "warning" | "destructive" | "info" | "muted";

export function statusTone(status: number): Tone {
  if (status >= 200 && status < 300) return "success";
  if (status >= 500) return "destructive";
  if (status >= 400) return "warning";
  return "muted";
}

export function stopLabel(row: Pick<CaptureRow, "status" | "finish_reason" | "error_class">): string {
  if (row.status >= 200 && row.status < 300) return row.finish_reason || "—";
  return row.error_class || row.finish_reason || "—";
}

export function rowMarkers(row: Pick<CaptureRow, "partial" | "truncated" | "content_omitted">): string[] {
  const out: string[] = [];
  if (row.partial) out.push("partial");
  if (row.truncated) out.push("truncated");
  if (row.content_omitted) out.push("omitted");
  return out;
}

export function isImported(row: { source?: string }): boolean {
  return row.source === "langfuse";
}

export function personLabel(row: { user_name?: string; user_email?: string; user_id?: string; source?: string }): string {
  if (isImported(row)) return "Imported from Langfuse";
  return row.user_email || row.user_name || (row.user_id ? `user ${row.user_id}` : "Unknown");
}

export function initials(label: string): string {
  const parts = label.replace(/@.*/, "").split(/[\s._-]+/).filter(Boolean);
  return ((parts[0]?.[0] ?? "?") + (parts[1]?.[0] ?? "")).toUpperCase();
}

const DIALECT_LABEL: Record<string, string> = {
  anthropic_messages: "Anthropic messages",
  openai_chat: "OpenAI chat",
  openai_responses: "OpenAI responses",
  systemone: "SystemOne",
  image_generation: "Image generation",
};

export function dialectLabel(dialect: string | undefined): string {
  return dialect && dialect !== "unknown" ? DIALECT_LABEL[dialect] ?? dialect : "unknown dialect";
}

export function normalizeTag(raw: string): string {
  return raw.trim().toLowerCase().replace(/\s+/g, "-");
}

export function parseTagList(raw: string | undefined): string[] {
  return (raw ?? "").split(",").map((t) => t.trim()).filter(Boolean);
}

export type ScopeFilter = "all" | ExportScope;

export function scopeOf(exp: CaptureExport): ExportScope {
  return exp.scope === "self" ? "self" : "org";
}

export function filterByScope(rows: CaptureExport[], filter: ScopeFilter): CaptureExport[] {
  return filter === "all" ? rows : rows.filter((e) => scopeOf(e) === filter);
}

export function anyActive(rows: CaptureExport[] | null | undefined): boolean {
  return (rows ?? []).some((e) => e.state === "queued" || e.state === "running");
}

export function selfExportBlocker(summary: SelfCaptureSummary | null | undefined): string | null {
  if (!summary) return "Checking whether you can export…";
  if (!summary.enabled || summary.mode === "off") return "This organization is not recording requests.";
  if (!summary.member_export) return "Your organization's administrators have not turned on member exports.";
  if (summary.mode !== "full") return "This organization records metadata only, so there is no content to export.";
  if (summary.counts && summary.counts.active_exports > 0) return "Your export is still running. Start another once it finishes.";
  return null;
}
