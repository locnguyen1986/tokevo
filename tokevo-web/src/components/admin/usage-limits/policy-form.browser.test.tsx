// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { UsageLimitScopedService } from "@/services/usage-limits-service";
import { PolicyForm } from "./policy-form";

vi.mock("@tokevo/session/api-client", async (original) => ({
  ...await original<typeof import("@tokevo/session/api-client")>(),
  fetchJsonWithAuth: async () => ({ data: [] }),
}));
vi.mock("@/components/providers/byok-hooks", () => ({ useByokAccess: () => ({}) }));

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

it("opens the advanced fields when one of them stops the budget", async () => {
  const service = { allowedScopes: ["organization"], getEffective: async () => null } as unknown as UsageLimitScopedService;
  const policy = {
    scope_kind: "organization", scope_id: 42, allocation: "shared", window_kind: "calendar_month", window_seconds: 86_400,
    time_zone: "UTC", name: "Team budget", limit_usd: 10, limit_requests: -5, enabled: true, enforcement_mode: "block",
  } as unknown as UsageLimitPolicy;
  await act(async () => root.render(
    <PolicyForm service={service} loadScopeTargets={async () => []} scopeLabels={new Map()} onSaved={() => {}} initialPolicy={policy} />,
  ));
  expect(host.querySelector('[name="limit_requests"]')).toBeNull();
  await act(async () => {
    host.querySelector("form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await new Promise((r) => setTimeout(r, 50));
  });
  expect(host.querySelector('[name="limit_requests"]')).not.toBeNull();
  await vi.waitFor(() => expect(document.activeElement).toBe(host.querySelector('[name="limit_requests"]')));
});
