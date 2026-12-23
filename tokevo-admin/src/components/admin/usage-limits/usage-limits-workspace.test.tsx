// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { TooltipProvider } from "@tokevo/ui";
import { platformUsageLimitService } from "@/services/usage-limits-service";
import { fakeBackend, installDomShims } from "@/test/dom";
import { UsageLimitsWorkspace } from "./usage-limits-workspace";

beforeEach(installDomShims);
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("lists an organization's agent budget with its real period", async () => {
  const policy = {
    id: 9, scope_kind: "agent", scope_id: 42, allocation: "shared", window_kind: "calendar_week", window_seconds: 18000,
    limit_usd: "5", enabled: true, enforcement_mode: "block",
  };
  fakeBackend(({ path }) => (path === "/v1/admin/usage-limits/policies" ? { policies: [policy], data: [policy] } : { data: [], groups: [] }));
  render(
    <TooltipProvider>
      <UsageLimitsWorkspace title="Limits" description="" service={platformUsageLimitService} loadScopeTargets={async () => []} />
    </TooltipProvider>,
  );
  expect(await screen.findByText("Agent 42")).toBeTruthy();
  expect(screen.getByText("calendar week")).toBeTruthy();
});
