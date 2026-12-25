// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { captureService, type CaptureImport, type CaptureImportPreview, type CaptureOverview } from "@/services/capture-service";
import { ImportPanel, importResult } from "./capture-import";
import { importInput, previewWarnings } from "./capture-import-dialog";

vi.mock("@tanstack/react-router", () => ({ Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a> }));

const answer: CaptureImportPreview = {
  from: "2026-01-01T00:00:00Z", to: "2026-02-01T00:00:00Z", read_from: "2026-01-10T00:00:00Z", count: 1200, count_complete: true,
  expired: 34, expired_complete: true, retention_days: 90, mode: "full", redact: true, max_records: 100_000,
};
const item: CaptureImport = {
  id: "cim_1", source: "langfuse", base_url: "https://cloud.langfuse.com", from: answer.from, to: answer.to, read_from: answer.read_from, state: "running",
  imported: 5, already_stored: 0, content_too_large: 0, skipped_retention: 0, skipped_unreadable: 0, limit_reached: false, created_at: answer.to,
};
const overview = { settings: { mode: "full" } } as CaptureOverview;

let root: Root;
let host: HTMLDivElement;
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  vi.restoreAllMocks();
});

const button = (name: string) => [...document.querySelectorAll("button")].find((b) => b.textContent === name);
const click = (name: string) => act(async () => button(name)!.click());
const type = (selector: string, value: string) =>
  act(async () => {
    const el = document.querySelector<HTMLInputElement>(selector)!;
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(el, value);
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });

it("previews, starts, shows progress and cancels, and forgets the key when it closes", async () => {
  const list = vi.spyOn(captureService, "listImports").mockResolvedValue([]);
  const preview = vi.spyOn(captureService, "previewImport").mockRejectedValueOnce(new Error("Langfuse refused the key.")).mockResolvedValue(answer);
  const create = vi.spyOn(captureService, "createImport").mockResolvedValue(item);
  const cancel = vi.spyOn(captureService, "cancelImport").mockResolvedValue({ ...item, state: "cancelled" });
  await act(async () => root.render(<ImportPanel orgId={1} overview={overview} disabled={false} onFinished={() => {}} />));
  await click("Import from Langfuse…");
  expect(button("Preview")!.disabled).toBe(true);
  await type("[aria-label='Public key']", "pk-lf-1");
  await type("#import-secret", "sk-lf-secret");
  await type("#import-from", "2026-01-01");
  await type("#import-to", "2026-01-31");
  await click("Preview");
  expect(document.querySelector("[role=alert]")!.textContent).toBe("Langfuse refused the key.");
  await click("Preview");
  expect(preview.mock.calls[1][0]).toMatchObject({ base_url: "https://cloud.langfuse.com", public_key: "pk-lf-1", secret_key: "sk-lf-secret" });
  expect(document.body.textContent).toContain("1,200 model calls");
  expect(document.body.textContent).toContain("34 older calls are left out");
  list.mockResolvedValue([item]);
  await click("Start import");
  expect(create).toHaveBeenCalledTimes(1);
  expect(document.body.textContent).toContain("5 calls imported");
  expect(document.body.innerHTML).not.toContain("sk-lf-secret");
  expect(button("Import from Langfuse…")!.disabled).toBe(true);
  list.mockResolvedValue([{ ...item, state: "cancelled" }]);
  await click("Cancel import");
  expect(cancel).toHaveBeenCalledWith("cim_1");
  expect(document.body.textContent).toContain("Cancelled");
  await click("Import from Langfuse…");
  expect(document.querySelector<HTMLInputElement>("#import-secret")!.value).toBe("");
});

it("does not offer an import while capture is off", async () => {
  vi.spyOn(captureService, "listImports").mockResolvedValue([]);
  await act(async () => root.render(<ImportPanel orgId={1} overview={{ settings: { mode: "off" } } as CaptureOverview} disabled={false} onFinished={() => {}} />));
  expect(button("Import from Langfuse…")!.disabled).toBe(true);
  expect(document.body.textContent).toContain("Turn capture on first");
});

it("sends one kind of id and includes the last day", () => {
  const input = importInput({ address: " https://a.example ", kind: "project_id", id: " p1 ", secret: " s ", from: "2026-01-01", to: "2026-01-01" });
  expect(input).toMatchObject({ base_url: "https://a.example", project_id: "p1", secret_key: "s" });
  expect(input).not.toHaveProperty("public_key");
  expect(Date.parse(input.to) - Date.parse(input.from)).toBe(86_400_000);
});

it("warns about what will be missing", () => {
  expect(previewWarnings({ ...answer, expired: 0 })).toEqual([]);
  expect(previewWarnings({ ...answer, expired: 0, expired_complete: false })[0]).toContain("Older calls may be left out");
  expect(previewWarnings({ ...answer, expired: 0, mode: "metadata_only", redact: false })).toHaveLength(1);
  expect(previewWarnings({ ...answer, expired: 0, redact: false })[0]).toContain("Redaction is off");
  expect(previewWarnings({ ...answer, expired: 0, count_complete: false })[0]).toContain("at most 100,000");
  expect(importResult({ ...item, imported: 1, already_stored: 2, content_too_large: 1 })).toEqual(["1 call imported", "2 calls already here", "1 call too large, read without their text"]);
});
