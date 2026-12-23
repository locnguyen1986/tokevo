import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import type { BreakdownRow, Totals } from "@tokevo/analytics";

import { MembersTable } from "./members-table";

vi.mock("@tanstack/react-router", async (original) => ({
  ...await original<typeof import("@tanstack/react-router")>(),
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}));

const member = (id: number, name: string, disabled_at: string | null = null) => ({ user_id: id, name, email: "", role: "member", disabled_at, teams: [] }) as unknown as OrganizationMember;
const usage = (key: string) => [key, { key, request_count: 3, total_tokens: 10, estimated_cost_usd: "2" } as unknown as BreakdownRow] as const;
const render = (directory: OrganizationMember[], rows: Map<string, BreakdownRow>) => {
  const html = renderToStaticMarkup(
  <MembersTable
    members={[member(1, "Ada")]} directory={directory} canViewUsage usageByUser={rows} usageLoading={false} usageError={false} usageComplete
    totals={{ request_count: 6, estimated_cost_usd: "4" } as unknown as Totals} top10 onToggleTop10={() => {}} advanced={false} linkSearch={{}}
  />,
  );
  return html.slice(html.indexOf("Not in the directory"), html.indexOf("Usage recorded for principals"));
};

it("does not report a disabled member's usage as someone outside the directory", () => {
  const rows = new Map([usage("1"), usage("2")]);
  expect(render([member(1, "Ada")], rows)).toContain("$2.00 · 3 requests");
  expect(render([member(1, "Ada"), member(2, "Bo", "2026-11-20T00:00:00Z")], rows)).toContain("$0.00 · 0 requests");
});
