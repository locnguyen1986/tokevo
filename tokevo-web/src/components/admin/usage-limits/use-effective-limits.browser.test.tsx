// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { UsageLimitScopedService } from "@/services/usage-limits-service";
import { useEffectiveLimits } from "./use-effective-limits";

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

it("stops loading and forgets the error when the target is cleared", async () => {
  const getEffective = vi.fn((_kind: string, id?: number) => (id === 1 ? Promise.reject(new Error("no")) : new Promise(() => {})));
  const service = { getEffective } as unknown as UsageLimitScopedService;
  function Probe({ id }: { id: string }) {
    const { isLoading, error } = useEffectiveLimits(service, "user", id);
    return <p>{`${isLoading ? "loading" : "idle"} ${error ? "failed" : "ok"}`}</p>;
  }
  const render = (id: string) => act(async () => root.render(<Probe id={id} />));
  await render("1");
  expect(host.textContent).toBe("idle failed");
  await render("");
  expect(host.textContent).toBe("idle ok");
  await render("2");
  expect(host.textContent).toBe("loading ok");
  await render("");
  expect(host.textContent).toBe("idle ok");
});
