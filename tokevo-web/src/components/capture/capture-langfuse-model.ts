import type { LangfuseSync, LangfuseSyncInput, SelfCaptureSummary } from "@/services/capture-service";
import type { Tone } from "./capture-model";

export type KeyKind = "public_key" | "project_id";

export const PAST = [
  { value: "0", label: "From now on" },
  { value: "7", label: "Last 7 days" },
  { value: "30", label: "Last 30 days" },
  { value: "730", label: "Everything kept" },
] as const;

export const hostOf = (url: string) => url.replace(/^https?:\/\//, "");

export function syncState(s: LangfuseSync): { label: string; tone: Tone } {
  if (s.state === "paused") return { label: "Paused", tone: "muted" };
  if (s.error) return { label: "Waiting", tone: "warning" };
  return { label: "On", tone: "success" };
}

export function syncSummary(s: LangfuseSync): string {
  const parts = [hostOf(s.base_url), s.content === "full" ? "everything" : "figures only"];
  if (s.people === "codes") parts.push("people as codes");
  if (s.tags.length) parts.push(`tags ${s.tags.join(", ")}`);
  return parts.join(" · ");
}

export function syncInput(f: { address: string; kind: KeyKind; id: string; secret: string } & Pick<LangfuseSyncInput, "content" | "people" | "tags"> & { past: string }): LangfuseSyncInput {
  return {
    base_url: f.address.trim(),
    [f.kind]: f.id.trim(),
    secret_key: f.secret.trim(),
    content: f.content,
    people: f.people,
    tags: f.tags,
    past_days: Number(f.past),
  };
}

export function sentToSentence(orgName: string, to: NonNullable<SelfCaptureSummary["sent_to"]>): string {
  const what = to.content === "full" ? "these requests with their text" : "the figures of these requests, without their text,";
  const who = to.people === "names" ? "under your name" : "under a code instead of your name";
  return `${orgName} also sends ${what} to Langfuse at ${hostOf(to.address)}, ${who}.`;
}
