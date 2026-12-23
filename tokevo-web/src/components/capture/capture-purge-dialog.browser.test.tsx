// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { PurgeDialog } from "./capture-purge-dialog";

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
});

it("asks again for the days and the confirmation each time it opens", async () => {
  const render = (open: boolean) => act(async () => root.render(<PurgeDialog open={open} onOpenChange={() => {}} onPurged={() => {}} />));
  const field = () => document.querySelector<HTMLInputElement>("#purge-confirm");
  await render(true);
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field()!, "purge");
    field()!.dispatchEvent(new Event("input", { bubbles: true }));
  });
  expect(field()!.value).toBe("purge");
  await render(false);
  await vi.waitFor(() => expect(field()).toBeNull());
  await render(true);
  expect(field()!.value).toBe("");
});
