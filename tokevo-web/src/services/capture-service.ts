import { fetchJsonWithAuth, fetchWithAuth } from "@tokevo/session/api-client";
import { apiOrigin } from "@/lib/api-origin";

declare const TOKEVO_API_BASE_URL: string;

const ADMIN = `${TOKEVO_API_BASE_URL}v1/admin/active-org`;
const CAPTURES = `${ADMIN}/captures`;
const ME = `${TOKEVO_API_BASE_URL}v1/me/captures`;

export type CaptureMode = "off" | "metadata_only" | "full";
export type CaptureImages = "sidecar" | "inline" | "drop";

export interface CaptureScope {
  api_key_ids?: string[];
  models?: string[];
  user_ids?: string[];
  team_ids?: number[];
  tags?: string[];
}

export interface CaptureRule extends CaptureScope {
  name?: string;
  record: CaptureMode;
}

export interface CaptureRules {
  items: CaptureRule[];
  rest?: CaptureMode;
  sample_percent: number;
}

export interface CaptureRulesPreview {
  days: number;
  calls: number;
  full: number;
  figures: number;
  not_recorded: number;
  approx_bytes: number;
  bytes_known: boolean;
  models: string[];
}

export interface CaptureStorage {
  used_bytes: number;
  limit_bytes: number;
  state: "ok" | "near" | "full";
}

export interface CaptureSettings {
  organization_id: number;
  mode: CaptureMode;
  images: CaptureImages;
  raw_sse: boolean;
  retention_days: number;
  member_opt_out_allowed: boolean;
  member_self_export: boolean;
  require_tag: boolean;
  redact: boolean;
  default_tags: string[];
  rules?: CaptureRules;
  storage_limit_bytes?: number;
  dropped_count: number;
  updated_at: string;
}

export type CaptureSettingsPatch = Partial<
  Pick<CaptureSettings, "mode" | "images" | "raw_sse" | "retention_days" | "member_opt_out_allowed" | "member_self_export" | "require_tag" | "redact" | "default_tags" | "rules" | "storage_limit_bytes">
>;

export interface CaptureDestination {
  bucket: string;
  region: string;
  endpoint: string;
  prefix: string;
  path_style: boolean;
  access_key_id: string;
  secret_set: boolean;
  verified_at?: string | null;
  last_error?: string | null;
  updated_at: string;
}

export interface CaptureDestinationInput {
  bucket: string;
  region: string;
  endpoint: string;
  prefix: string;
  path_style: boolean;
  access_key_id: string;
  secret_access_key: string;
}

export interface CaptureStats {
  records_24h: number;
  records_7d: number;
  stored_bytes_7d: number;
  staged: number;
  oldest_staged_seconds: number;
  dead_letters: number;
  last_dead_letter_error?: string | null;
  dropped: number;
  last_upload_at?: string | null;
  total_records: number;
}

export interface CaptureOverview {
  available: boolean;
  feature_enabled: boolean;
  settings: CaptureSettings;
  destination: CaptureDestination | null;
  destination_kind: "platform" | "org";
  platform_bucket: { bucket: string; prefix: string; quota_bytes: number } | null;
  stats: CaptureStats;
  storage?: CaptureStorage;
  cipher_available: boolean;
}

export type CaptureSource = "tokevo" | "langfuse";

export interface CaptureRow {
  execution_id: string;
  created_at: string;
  user_id: string;
  user_email: string;
  user_name: string;
  team_id: number | null;
  model_requested: string;
  model_upstream: string;
  provider: string;
  client_name: string;
  tags: string[];
  status: number;
  upstream_status: number;
  error_class: string;
  finish_reason: string;
  stream: boolean;
  partial: boolean;
  truncated: boolean;
  content_omitted: boolean;
  prompt_tokens: number;
  completion_tokens: number;
  cache_read_tokens: number;
  cache_creation_tokens: number;
  duration_ms: number;
  ttft_ms: number;
  cost_usd: string | null;
  session_key: string;
  client_session_id: string;
  launch_id: string;
  preview: string;
  capture_mode: CaptureMode;
  storage_provider: string;
  bucket?: string;
  object_key?: string;
  redactions: number;
  source: CaptureSource;
}

export interface CaptureSummary {
  records: number;
  sessions: number;
  prompt_tokens: number;
  completion_tokens: number;
  cost_usd: string;
  failed: number;
}

interface CapturePage {
  rows: CaptureRow[];
  nextCursor: string | null;
  summary: CaptureSummary | null;
}

export type CaptureEnvelope = Record<string, unknown>;

export interface CaptureDetail {
  record: CaptureRow;
  envelope: CaptureEnvelope;
  raw_url: string;
}

export type LabelSource = "tests" | "user" | "llm_judge" | "heuristic";

export interface SessionRow {
  session_key: string;
  user_id: string;
  user_email: string;
  user_name: string;
  client_name: string;
  tags: string[];
  labels: string[];
  resolved: boolean | null;
  reward: number | null;
  label_source: LabelSource | null;
  note: string | null;
  label_time: string | null;
  record_count: number;
  first_at: string;
  last_at: string;
  prompt_tokens: number;
  completion_tokens: number;
  cost_usd: string | null;
  models: string[];
  title: string;
  source: CaptureSource;
}

export interface SessionTelemetry {
  prompts: number;
  tool_decisions: number;
  tool_results: number;
  api_errors: number;
  pull_requests: number;
  lines_added: number;
  lines_removed: number;
  commits: number;
  active_minutes: number;
  repository: string;
}

export interface SessionDetail {
  session: SessionRow;
  records: CaptureRow[];
  telemetry: SessionTelemetry | null;
}

interface SessionLabelsInput {
  labels: string[];
  resolved: boolean | null;
  reward: number | null;
  label_source: LabelSource;
  note: string;
}

export type ExportFormat = "atif" | "trl" | "sharegpt" | "lerobot" | "native";
export type ExportMedia = "ref" | "inline" | "omit";
export type ExportState = "queued" | "running" | "done" | "failed";
export type ExportScope = "org" | "self";

export interface ExportFilters {
  resolved_only: boolean;
  max_turns: number;
  max_tokens: number;
  drop_limit_exits: boolean;
  one_per_task: boolean;
  strip_ephemeral_system: boolean;
}

export interface ExportRequest {
  from: string;
  to: string;
  tags: string[];
  user_ids: string[];
  api_key_ids?: string[];
  models?: string[];
  team_ids?: number[];
  session_keys?: string[];
  format: ExportFormat;
  filters: ExportFilters;
  media: ExportMedia;
  annotations: boolean;
}

export interface CaptureExport {
  id: string;
  format: ExportFormat;
  state: ExportState;
  sessions: number;
  steps: number;
  skipped: number;
  bytes: number;
  error: string | null;
  request: ExportRequest;
  object_prefix: string;
  scope?: ExportScope;
  created_by_email?: string;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
}

export interface CaptureExportDetail extends CaptureExport {
  files: { name: string; bytes: number; url: string }[];
}

export interface ExportPreview {
  sessions: number;
  steps: number;
  labelled: number;
  approx_bytes: number;
  upper_bound?: boolean;
  metadata_only?: number;
}

export interface LangfuseImportInput {
  base_url: string;
  public_key?: string;
  project_id?: string;
  secret_key: string;
  from: string;
  to: string;
}

export interface CaptureImportPreview {
  from: string;
  to: string;
  read_from: string;
  count: number;
  count_complete: boolean;
  expired: number;
  expired_complete: boolean;
  retention_days: number;
  mode: CaptureMode;
  redact: boolean;
  max_records: number;
}

export type CaptureImportState = "running" | "done" | "failed" | "cancelled" | "interrupted";

export interface CaptureImport {
  id: string;
  source: CaptureSource;
  base_url: string;
  from: string;
  to: string;
  read_from: string;
  state: CaptureImportState;
  imported: number;
  already_stored: number;
  content_too_large: number;
  skipped_retention: number;
  skipped_unreadable: number;
  limit_reached: boolean;
  error_code?: string;
  error?: string;
  created_by_email?: string;
  created_at: string;
  waiting_until?: string | null;
  finished_at?: string | null;
}

export interface SelfCaptureCounts {
  sessions: number;
  records: number;
  content_records: number;
  active_exports: number;
}

export type LangfuseContent = "full" | "figures";
export type LangfusePeople = "names" | "codes";

export interface LangfuseSync {
  base_url: string;
  public_key?: string;
  project_id?: string;
  project_name: string;
  content: LangfuseContent;
  people: LangfusePeople;
  scope: CaptureScope;
  state: "on" | "paused";
  error_code?: string;
  error?: string;
  retry_at?: string;
  sent_today: number;
  sent: number;
  waiting: number;
  failed: number;
  failed_error?: string;
  last_sent_at?: string;
}

export interface LangfuseSyncInput {
  base_url: string;
  public_key?: string;
  project_id?: string;
  secret_key: string;
  content: LangfuseContent;
  people: LangfusePeople;
  scope: CaptureScope;
  past_days: number;
}

export interface SelfCaptureSummary {
  sent_to?: { address: string; content: LangfuseContent; people: LangfusePeople } | null;
  enabled: boolean;
  mode: CaptureMode;
  member_export: boolean;
  can_export: boolean;
  retention_days: number;
  redact: boolean;
  from: string;
  to: string;
  counts: SelfCaptureCounts | null;
}

export interface CaptureListQuery {
  q?: string;
  tags?: string[];
  user_id?: string;
  model?: string;
  client?: string;
  session?: string;
  status?: "ok" | "error";
  from?: string;
  to?: string;
  cursor?: string | null;
  limit?: number;
}

interface SessionListQuery {
  q?: string;
  tags?: string[];
  user_id?: string;
  from?: string;
  to?: string;
  cursor?: string | null;
}

type QueryValue = string | number | boolean | string[] | null | undefined;

export function buildQuery(params: Record<string, QueryValue>): string {
  const out = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null) continue;
    if (Array.isArray(v)) {
      const items = v.map((s) => s.trim()).filter(Boolean);
      if (items.length) out.set(k, items.join(","));
      continue;
    }
    if (typeof v === "string" && v.trim() === "") continue;
    out.set(k, typeof v === "string" ? v.trim() : String(v));
  }
  const s = out.toString();
  return s ? `?${s}` : "";
}

export function exportPreviewQuery(req: ExportRequest): string {
  return buildQuery({
    from: req.from,
    to: req.to,
    tags: req.tags,
    user_ids: req.user_ids,
    api_key_ids: req.api_key_ids,
    models: req.models,
    team_ids: req.team_ids?.map(String),
    session_keys: req.session_keys,
    format: req.format,
    media: req.media,
    annotations: req.annotations,
    resolved_only: req.filters.resolved_only,
    max_turns: req.filters.max_turns || undefined,
    max_tokens: req.filters.max_tokens || undefined,
    drop_limit_exits: req.filters.drop_limit_exits,
    one_per_task: req.filters.one_per_task,
    strip_ephemeral_system: req.filters.strip_ephemeral_system,
  });
}

const seg = (s: string) => encodeURIComponent(s);

const SEG = String.raw`(?:[A-Za-z0-9\-._~!$&'()*+,;=:@]|%[0-9A-Fa-f]{2})+`;

const SERVED_ROUTES: Record<ServedLinkKind, RegExp> = {
  admin_export_file: new RegExp(`^v1/admin/active-org/captures/exports/${SEG}/files/${SEG}(?:/${SEG})*$`),
  self_export_file: new RegExp(`^v1/me/captures/exports/${SEG}/files/${SEG}(?:/${SEG})*$`),
  record_raw: new RegExp(`^v1/admin/active-org/captures/records/${SEG}/raw$`),
};

type ServedLinkKind = "admin_export_file" | "self_export_file" | "record_raw";

export function servedLinkKind(url: string | undefined | null): ServedLinkKind | null {
  const resolved = resolveServedLink(url);
  return resolved ? resolved.kind : null;
}

function resolveServedLink(url: string | undefined | null): { kind: ServedLinkKind; href: string } | null {
  if (!url || typeof url !== "string") return null;
  if (/%(?:2e|2f|5c)/i.test(url)) return null;
  if (url.split("/").some((s) => s === "." || s === "..")) return null;
  const kind = (Object.keys(SERVED_ROUTES) as ServedLinkKind[]).find((k) => SERVED_ROUTES[k].test(url));
  if (!kind) return null;
  let base: URL;
  let resolved: URL;
  try {
    base = new URL(apiOrigin());
    resolved = new URL(url, base);
  } catch {
    return null;
  }
  if (resolved.origin !== base.origin) return null;
  if (resolved.pathname !== base.pathname + url) return null;
  if (resolved.search || resolved.hash) return null;
  return { kind, href: resolved.href };
}

export function isServedLink(url: string | undefined | null): url is string {
  return servedLinkKind(url) !== null;
}

type DownloadLinkKind = "served" | "presigned" | "unavailable";

export function downloadLinkKind(url: string | undefined | null): DownloadLinkKind {
  if (isServedLink(url)) return "served";
  if (!url || !/^https?:\/\//i.test(url)) return "unavailable";
  try {
    const u = new URL(url);
    return (u.protocol === "https:" || u.protocol === "http:") && u.host ? "presigned" : "unavailable";
  } catch {
    return "unavailable";
  }
}

export function downloadName(name: string): string {
  const base = name.split("/").filter(Boolean).pop();
  return base || "download";
}

export async function fetchServedFile(url: string): Promise<Blob> {
  const served = resolveServedLink(url);
  if (!served) throw new Error("not a served capture link");
  const res = await fetchWithAuth(served.href);
  if (!res.ok) {
    let message = `Download failed (${res.status})`;
    try {
      const body = (await res.json()) as { error?: string; message?: string };
      message = body.message || body.error || message;
    } catch {
    }
    throw new Error(message);
  }
  return res.blob();
}

export async function downloadServedFile(url: string, filename: string): Promise<void> {
  const blob = await fetchServedFile(url);
  const href = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = href;
  a.download = downloadName(filename);
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(href), 1000);
}

async function data<T>(url: string, init?: { method: string; body?: unknown }): Promise<T> {
  const res = await fetchJsonWithAuth<{ data: T } | undefined>(url, init ? { method: init.method, ...(init.body !== undefined ? { body: JSON.stringify(init.body) } : {}) } : undefined);
  return res?.data as T;
}

function unwrap<T>(res: unknown): T {
  if (res && typeof res === "object" && "data" in res && (res as { data: unknown }).data && typeof (res as { data: unknown }).data === "object" && !Array.isArray((res as { data: unknown }).data)) {
    return (res as { data: T }).data;
  }
  return res as T;
}

interface CaptureFacets {
  users: { id: string; email: string; name: string }[];
  models: string[];
  clients: string[];
  tags: string[];
}

export const captureService = {
  facets: (from?: string, to?: string) =>
    data<CaptureFacets>(`${ADMIN}/captures/facets${from || to ? `?${new URLSearchParams({ ...(from ? { from } : {}), ...(to ? { to } : {}) })}` : ""}`),
  getOverview: () => data<CaptureOverview>(`${ADMIN}/capture-settings`),
  updateSettings: (patch: CaptureSettingsPatch) => data<CaptureSettings>(`${ADMIN}/capture-settings`, { method: "PUT", body: patch }),
  previewRules: (rules: CaptureRules) => data<CaptureRulesPreview>(`${ADMIN}/capture-settings/rules-preview`, { method: "POST", body: { rules } }),
  saveDestination: (input: CaptureDestinationInput) => data<CaptureDestination>(`${ADMIN}/capture-destination`, { method: "PUT", body: input }),
  deleteDestination: async (): Promise<void> => {
    await fetchJsonWithAuth<void>(`${ADMIN}/capture-destination`, { method: "DELETE" });
  },
  verifyDestination: async (): Promise<{ destination: CaptureDestination; ok: boolean; error?: string }> => {
    const res = await fetchJsonWithAuth<{ data: CaptureDestination; ok: boolean; error?: string }>(`${ADMIN}/capture-destination/verify`, { method: "POST" });
    return { destination: res.data, ok: res.ok, error: res.error };
  },
  retryDeadLetters: async (): Promise<number> => {
    const res = await fetchJsonWithAuth<unknown>(`${CAPTURES}/dead-letters/retry`, { method: "POST" });
    return unwrap<{ requeued?: number }>(res)?.requeued ?? 0;
  },
  purge: async (from: string, to: string, userId?: string): Promise<number> => {
    const res = await fetchJsonWithAuth<unknown>(`${CAPTURES}/purge`, { method: "POST", body: JSON.stringify({ from, to, ...(userId ? { user_id: userId } : {}) }) });
    return unwrap<{ deleted?: number }>(res)?.deleted ?? 0;
  },

  list: async (query: CaptureListQuery): Promise<CapturePage> => {
    const res = await fetchJsonWithAuth<{ data: CaptureRow[] | null; next_cursor: string | null; summary?: CaptureSummary }>(
      `${CAPTURES}${buildQuery({ ...query, limit: query.limit ?? 50 })}`,
    );
    return { rows: res.data ?? [], nextCursor: res.next_cursor ?? null, summary: res.summary ?? null };
  },
  get: async (executionId: string): Promise<CaptureDetail> => unwrap<CaptureDetail>(await fetchJsonWithAuth<unknown>(`${CAPTURES}/records/${seg(executionId)}`)),
  listSessions: async (query: SessionListQuery): Promise<{ rows: SessionRow[]; nextCursor: string | null }> => {
    const res = await fetchJsonWithAuth<{ data: SessionRow[] | null; next_cursor: string | null }>(`${CAPTURES}/sessions${buildQuery({ ...query })}`);
    return { rows: res.data ?? [], nextCursor: res.next_cursor ?? null };
  },
  getSession: async (sessionKey: string): Promise<SessionDetail> => {
    const detail = unwrap<SessionDetail>(await fetchJsonWithAuth<unknown>(`${CAPTURES}/sessions/${seg(sessionKey)}`));
    return { ...detail, records: detail.records ?? [], telemetry: detail.telemetry ?? null };
  },
  saveLabels: (sessionKey: string, input: SessionLabelsInput) => data<SessionRow>(`${CAPTURES}/sessions/${seg(sessionKey)}/labels`, { method: "POST", body: input }),

  previewImport: (input: LangfuseImportInput) => data<CaptureImportPreview>(`${CAPTURES}/imports/preview`, { method: "POST", body: input }),
  createImport: (input: LangfuseImportInput) => data<CaptureImport>(`${CAPTURES}/imports`, { method: "POST", body: input }),
  listImports: async (): Promise<CaptureImport[]> => (await data<CaptureImport[] | null>(`${CAPTURES}/imports`)) ?? [],
  getLangfuseSync: () => data<LangfuseSync | null>(`${CAPTURES}/langfuse-sync`),
  connectLangfuse: (input: LangfuseSyncInput) => data<LangfuseSync>(`${CAPTURES}/langfuse-sync`, { method: "PUT", body: input }),
  setLangfuseState: (state: LangfuseSync["state"]) => data<LangfuseSync>(`${CAPTURES}/langfuse-sync/state`, { method: "POST", body: { state } }),
  retryLangfuse: async (): Promise<number> => (await data<{ requeued: number }>(`${CAPTURES}/langfuse-sync/retry`, { method: "POST" })).requeued,
  disconnectLangfuse: () => fetchJsonWithAuth<void>(`${CAPTURES}/langfuse-sync`, { method: "DELETE" }),
  cancelImport: (id: string) => data<CaptureImport>(`${CAPTURES}/imports/${seg(id)}/cancel`, { method: "POST" }),

  createExport: (req: ExportRequest) => data<CaptureExport>(`${CAPTURES}/exports`, { method: "POST", body: req }),
  listExports: async (): Promise<CaptureExport[]> => (await data<CaptureExport[] | null>(`${CAPTURES}/exports`)) ?? [],
  getExport: async (id: string): Promise<CaptureExportDetail> => {
    const detail = await data<CaptureExportDetail>(`${CAPTURES}/exports/${seg(id)}`);
    return { ...detail, files: detail.files ?? [] };
  },
  previewExport: async (req: ExportRequest): Promise<ExportPreview> => unwrap<ExportPreview>(await fetchJsonWithAuth<unknown>(`${CAPTURES}/exports/preview${exportPreviewQuery(req)}`)),
};

export const selfCaptureService = {
  summary: (from?: string, to?: string) =>
    data<SelfCaptureSummary>(`${ME}/summary${from || to ? `?${new URLSearchParams({ ...(from ? { from } : {}), ...(to ? { to } : {}) })}` : ""}`),
  createExport: (req: ExportRequest) => data<CaptureExport>(`${ME}/exports`, { method: "POST", body: selfExportRequest(req) }),
  listExports: async (): Promise<CaptureExport[]> => (await data<CaptureExport[] | null>(`${ME}/exports`)) ?? [],
  getExport: async (id: string): Promise<CaptureExportDetail> => {
    const detail = await data<CaptureExportDetail>(`${ME}/exports/${seg(id)}`);
    return { ...detail, files: detail.files ?? [] };
  },
  previewExport: async (req: ExportRequest): Promise<ExportPreview> =>
    unwrap<ExportPreview>(await fetchJsonWithAuth<unknown>(`${ME}/exports/preview${exportPreviewQuery(selfExportRequest(req))}`)),
};

function selfExportRequest(req: ExportRequest): ExportRequest {
  return { ...req, user_ids: [], annotations: false };
}

export const CAPTURE_MODE_LABEL: Record<CaptureMode, string> = {
  off: "Off",
  metadata_only: "Metadata only",
  full: "Full",
};

export const EXPORT_FORMAT_LABEL: Record<ExportFormat, string> = {
  atif: "ATIF v1.8",
  trl: "TRL / OpenAI",
  lerobot: "LeRobot parquet",
  sharegpt: "ShareGPT",
  native: "Native",
};
