// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { GitHubEconomics } from "./github-economics";
import { useOrganizationStore } from "@/stores/organization-store";

const mocks = vi.hoisted(() => ({ mappings: vi.fn(), evidence: vi.fn() }));
vi.mock("@/services/economics-service", () => ({ economicsService: mocks }));
vi.mock("@/stores/platform-rbac-store", async (original) => ({
  ...await original<typeof import("@/stores/platform-rbac-store")>(),
  useOrgPermission: () => true,
}));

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

const render = () => {
  useOrganizationStore.setState({ organizations: [{ id: 42, public_id: "org_example", name: "Acme", active: true }], activeOrganizationId: 42 });
  return act(async () => root.render(<GitHubEconomics />));
};

it("does not call the connection unconfigured before it knows", async () => {
  mocks.evidence.mockResolvedValue({ organization_id: 42, data: [] });
  mocks.mappings.mockReturnValue(new Promise(() => {}));
  await render();
  expect(host.textContent).toContain("Loading GitHub evidence");
  expect(host.textContent).not.toMatch(/not (configured|connected|enabled)/i);
});

it("shows only the error when the load fails", async () => {
  mocks.evidence.mockResolvedValue({ organization_id: 42, data: [] });
  mocks.mappings.mockRejectedValue(new Error("down"));
  await render();
  expect(host.textContent).toContain("Could not load GitHub evidence.");
  expect(host.textContent).not.toMatch(/not (configured|connected|enabled)/i);
});
