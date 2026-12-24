import type { VirtualModel, VirtualModelInput } from "@/services/virtual-models-service";

export const MAX_CANDIDATES = 8;
export const MIN_PANEL = 2;
export const MAX_PANEL = 4;
export const DEFAULT_FALLBACK_ON = [429, 500, 502, 503, 504, 529];
export const ALLOWED_FALLBACK_ON: { status: number; label: string }[] = [
  { status: 429, label: "429 rate limited" },
  { status: 529, label: "529 overloaded" },
  { status: 500, label: "500 server error" },
  { status: 502, label: "502 bad gateway / unreachable" },
  { status: 503, label: "503 unavailable" },
  { status: 504, label: "504 timeout" },
  { status: 401, label: "401 key rejected" },
  { status: 403, label: "403 forbidden" },
  { status: 404, label: "404 model not found" },
];
const ID_PATTERN = /^[a-z0-9][a-z0-9._-]*\/[a-z0-9][a-z0-9._/-]*$/;

export function emptyDraft(): VirtualModelInput {
  return { id: "", display_name: "", description: "", enabled: true, candidates: [], fallback_on: [...DEFAULT_FALLBACK_ON], max_attempts: 0, judge: "" };
}

export function draftOf(vm: VirtualModel): VirtualModelInput {
  return {
    id: vm.id,
    display_name: vm.display_name,
    description: vm.description,
    enabled: vm.enabled,
    candidates: [...vm.candidates],
    fallback_on: [...vm.fallback_on],
    max_attempts: vm.max_attempts === vm.candidates.length ? 0 : vm.max_attempts,
    judge: vm.judge ?? "",
  };
}

export function moveCandidate(list: string[], index: number, delta: -1 | 1): string[] {
  const to = index + delta;
  if (index < 0 || index >= list.length || to < 0 || to >= list.length) return list;
  const next = [...list];
  [next[index], next[to]] = [next[to], next[index]];
  return next;
}

export function draftError(draft: VirtualModelInput, creating: boolean, fuses = draft.judge !== ""): string | null {
  const id = (draft.id ?? "").trim().toLowerCase();
  if (creating) {
    if (!id) return "An id is required.";
    if (!ID_PATTERN.test(id)) return "The id needs a namespace, for example acme/high: lowercase letters, digits, . _ - and /.";
    if (id === "tokevo/auto") return "tokevo/auto is the auto router's id.";
  }
  if (fuses) {
    if (draft.candidates.length < MIN_PANEL || draft.candidates.length > MAX_PANEL) return `Choose ${MIN_PANEL} to ${MAX_PANEL} models that answer.`;
    if (!draft.judge) return "Choose the judge that writes the reply.";
  }
  if (draft.candidates.length === 0) return "Add at least one candidate model.";
  if (draft.candidates.length > MAX_CANDIDATES) return `At most ${MAX_CANDIDATES} candidate models.`;
  if (new Set(draft.candidates).size !== draft.candidates.length) return "A candidate is listed twice.";
  if (draft.fallback_on.length === 0) return "Choose at least one status to fall back on.";
  if (draft.max_attempts < 0 || draft.max_attempts > MAX_CANDIDATES) return `Max attempts must be between 0 (all) and ${MAX_CANDIDATES}.`;
  return null;
}
