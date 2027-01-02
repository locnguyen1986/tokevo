// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { captureService, type CaptureOverview, type CaptureRulesPreview, type CaptureSettings } from "@/services/capture-service";
import { RulesPanel } from "./capture-rules";
import { previewSentence, scopeSentence, withValues } from "./capture-rules-model";
import { StoragePanel } from "./capture-storage";

const options = { api_key_ids: [{ value: "k1", label: "research key" }], team_ids: [{ value: "3", label: "Research" }] };
vi.mock("./use-scope-options", () => ({ useScopeOptions: () => options }));

const preview: CaptureRulesPreview = { days: 7, calls: 48000, full: 1200, figures: 6800, not_recorded: 40000, approx_bytes: 858993459, bytes_known: true, models: [] };
const settings = (patch: Partial<CaptureSettings> = {}) => ({ mode: "full", rules: { items: [], sample_percent: 100 }, ...patch }) as CaptureSettings;

let root: Root;
let host: HTMLDivElement;
beforeEach(() => {
  vi.useFakeTimers();
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  (globalThis as { ResizeObserver?: unknown }).ResizeObserver ??= class { observe() {} unobserve() {} disconnect() {} };
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  vi.restoreAllMocks();
  vi.useRealTimers();
});
const button = (name: string) => [...document.querySelectorAll("button")].filter((b) => b.textContent === name || b.getAttribute("aria-label") === name).pop();
const click = (name: string) => act(async () => button(name)!.click());
const settle = () => act(async () => vi.advanceTimersByTimeAsync(400));

it("shows what a rule would do before it is saved", async () => {
  const check = vi.spyOn(captureService, "previewRules").mockResolvedValue(preview);
  const save = vi.spyOn(captureService, "updateSettings").mockImplementation(async (p) => settings(p));
  const show = (s: CaptureSettings) => root.render(<RulesPanel orgId={1} settings={s} disabled={false} onSaved={show} />);
  await act(async () => show(settings({ rules: { items: [{ record: "off", team_ids: [3] }], sample_percent: 100 } })));
  await settle();
  expect(host.textContent).toContain("Team Research");
  expect(host.textContent).toContain("Of 48,000 calls in the last 7 days: 1,200 in full, 6,800 as figures, 40,000 not recorded. About 819.2 MB");
  expect(button("Save rules")).toBeUndefined();
  await click("Figures only");
  await settle();
  const want = { items: [{ record: "off", team_ids: [3] }], rest: "metadata_only", sample_percent: 100 };
  expect(check).toHaveBeenLastCalledWith(want);
  expect(save).not.toHaveBeenCalled();
  await click("Save rules");
  expect(save).toHaveBeenCalledWith({ rules: want });
  expect(button("Save rules")).toBeUndefined();
});

it("does not offer text when Tokevo records metadata only, and needs a condition", async () => {
  vi.spyOn(captureService, "previewRules").mockResolvedValue(preview);
  await act(async () => root.render(<RulesPanel orgId={1} settings={settings({ mode: "metadata_only" })} disabled={false} onSaved={() => undefined} />));
  expect(button("Record in full")).toBeUndefined();
  await click("Add rule…");
  expect(button("Add rule")!.disabled).toBe(true);
});

it("warns when the storage is full", async () => {
  const overview = { settings: settings({ storage_limit_bytes: 0 }), storage: { used_bytes: 53687091200, limit_bytes: 53687091200, state: "full" } } as CaptureOverview;
  await act(async () => root.render(<StoragePanel overview={overview} disabled={false} onSaved={() => undefined} />));
  for (const text of ["50.0 GB of 50.0 GB", "Requests still work", "The platform allows 50.0 GB"]) expect(host.textContent).toContain(text);
});

it("says a scope in words", () => {
  expect(scopeSentence({ api_key_ids: ["k1", "k2"], models: ["a", "b", "c", "d"] }, options)).toBe("API key research key or k2, and model a or b or c or 1 more");
  expect(withValues({ team_ids: [3] }, "team_ids", [])).toEqual({});
  expect(withValues({}, "team_ids", ["4"])).toEqual({ team_ids: [4] });
  expect(previewSentence({ ...preview, calls: 0 })).toContain("No calls");
});
