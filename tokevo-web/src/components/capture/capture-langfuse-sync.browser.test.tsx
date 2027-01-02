// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { captureService, type CaptureOverview, type LangfuseSync } from "@/services/capture-service";
import { sentToSentence, syncState, syncSummary } from "./capture-langfuse-model";
import { LangfuseSyncPanel } from "./capture-langfuse-sync";

const sync: LangfuseSync = {
  base_url: "https://cloud.langfuse.com", public_key: "pk-lf-1", project_name: "Research", content: "full", people: "names", scope: {}, state: "on",
  sent_today: 4218, sent: 9000, waiting: 6, failed: 0,
};
const overview = (mode: string, cipher = true) => ({ settings: { mode }, cipher_available: cipher }) as CaptureOverview;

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

const show = (mode = "full", cipher = true) => act(async () => root.render(<LangfuseSyncPanel orgId={1} overview={overview(mode, cipher)} disabled={false} />));
const button = (name: string) => [...document.querySelectorAll("button")].find((b) => b.textContent === name);
const click = (name: string) => act(async () => button(name)!.click());
const type = (selector: string, value: string) =>
  act(async () => {
    const el = document.querySelector<HTMLInputElement>(selector)!;
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(el, value);
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });

it("connects with everything by default, and shows why Langfuse refused", async () => {
  vi.spyOn(captureService, "getLangfuseSync").mockResolvedValue(null);
  const connect = vi.spyOn(captureService, "connectLangfuse").mockRejectedValueOnce(new Error("Langfuse refused the key.")).mockResolvedValue(sync);
  await show();
  await click("Connect Langfuse…");
  expect(button("Test and turn on")!.disabled).toBe(true);
  await type("[aria-label='Public key']", "pk-lf-1");
  await type("#sync-secret", "sk-lf-secret");
  await click("Test and turn on");
  expect(document.querySelector("[role=alert]")!.textContent).toBe("Langfuse refused the key.");
  await click("Test and turn on");
  expect(connect.mock.calls[1][0]).toEqual({ base_url: "https://cloud.langfuse.com", public_key: "pk-lf-1", secret_key: "sk-lf-secret", content: "full", people: "names", scope: {}, past_days: 0 });
  expect(document.querySelector("#sync-secret")).toBeNull();
});

it("shows the counts, pauses, and keeps the stored key for the same project", async () => {
  vi.spyOn(captureService, "getLangfuseSync").mockResolvedValue({ ...sync, failed: 2, failed_error: "Langfuse did not accept the data." });
  const state = vi.spyOn(captureService, "setLangfuseState").mockResolvedValue({ ...sync, state: "paused" });
  const retry = vi.spyOn(captureService, "retryLangfuse").mockResolvedValue(2);
  await show("metadata_only");
  for (const text of ["4,218", "9,000", "did not accept", "records metadata only"]) expect(host.textContent).toContain(text);
  await click("Try again");
  expect(retry).toHaveBeenCalled();
  await click("Pause");
  expect(state).toHaveBeenCalledWith("paused");
  await click("Change…");
  expect(button("Test and save")!.disabled).toBe(false);
  await type("#sync-address", "https://elsewhere.example");
  expect(button("Test and save")!.disabled).toBe(true);
});

it("needs capture and a cipher", async () => {
  vi.spyOn(captureService, "getLangfuseSync").mockResolvedValue(null);
  await show("off");
  expect(button("Connect Langfuse…")!.disabled).toBe(true);
  await show("full", false);
  expect(host.textContent).toContain("no secret cipher");
});

it("says in words what is sent", () => {
  expect(syncSummary({ ...sync, content: "figures", people: "codes", scope: { tags: ["eval"] } })).toBe("cloud.langfuse.com · figures only · people as codes · chosen calls only");
  expect(syncState({ ...sync, error: "Langfuse did not answer." }).label).toBe("Waiting");
  expect(sentToSentence("Acme", { address: "https://cloud.langfuse.com", content: "full", people: "names" })).toBe(
    "Acme also sends these requests with their text to Langfuse at cloud.langfuse.com, under your name.",
  );
});
