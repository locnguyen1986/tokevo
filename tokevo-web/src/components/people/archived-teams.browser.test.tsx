// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { OrgTeam } from "@/services/admin-service";
import { ArchivedTeams, blockingNames } from "./archived-teams";

const mocks = vi.hoisted(() => ({
  list: vi.fn(), unarchive: vi.fn(), deleteImpact: vi.fn(), remove: vi.fn(), success: vi.fn(), error: vi.fn(),
}));
vi.mock("@/services/admin-service", async (original) => ({
  ...await original<typeof import("@/services/admin-service")>(),
  organizationTeamsService: { list: mocks.list, unarchive: mocks.unarchive, deleteImpact: mocks.deleteImpact, remove: mocks.remove },
}));
vi.mock("@tokevo/ui", async (original) => ({
  ...await original<typeof import("@tokevo/ui")>(),
  toast: { success: mocks.success, error: mocks.error },
}));

const team = (id: number, name: string, archived: boolean) => ({ internal_id: id, name, archived }) as OrgTeam;
const live: OrgTeam[] = [team(1, "Engineering", false)];
const impact = (children: { internal_id: number; name: string; slug: string; archived?: boolean }[]) => ({
  team_id: 2, name: "Research", children, direct_members: 1, descendant_members: 1, attributed_keys_unknown: true, blocked: children.length > 0,
});

let host: HTMLElement;
let root: Root;
const changed = vi.fn();

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.clearAllMocks();
  mocks.list.mockResolvedValue({ data: [...live, team(2, "Research", true)] });
  mocks.unarchive.mockResolvedValue({});
  mocks.remove.mockResolvedValue(undefined);
  host = document.body.appendChild(document.createElement("div"));
  root = createRoot(host);
});
afterEach(() => {
  act(() => root.unmount());
  host.remove();
  vi.unstubAllGlobals();
});

const render = () => act(async () => root.render(<ArchivedTeams teams={live} organizationId={42} onChanged={changed} />));
const click = (label: string) => act(async () => host.querySelector<HTMLButtonElement>(`[aria-label="${label}"]`)!.click());

it("lists archived teams only and brings one back", async () => {
  await render();
  expect(mocks.list).toHaveBeenCalledWith({ includeArchived: true });
  expect(host.textContent).toContain("Archived teams (1)");
  expect(host.textContent).not.toContain("Engineering");
  await click("Unarchive Research");
  expect(mocks.unarchive).toHaveBeenCalledWith(2);
  expect(changed).toHaveBeenCalledOnce();
});

it("deletes after confirmation, and names what blocks a delete", async () => {
  const confirm = vi.fn(() => false);
  vi.stubGlobal("confirm", confirm);
  mocks.deleteImpact.mockResolvedValue(impact([]));
  await render();
  await click("Delete Research");
  expect(mocks.remove).not.toHaveBeenCalled();
  confirm.mockReturnValue(true);
  await click("Delete Research");
  expect(mocks.remove).toHaveBeenCalledWith(2);
  expect(changed).toHaveBeenCalledOnce();

  mocks.deleteImpact.mockResolvedValue(impact([{ internal_id: 3, name: "Vision", slug: "vision", archived: true }]));
  await click("Delete Research");
  expect(mocks.remove).toHaveBeenCalledOnce();
  expect(mocks.error).toHaveBeenCalledWith(expect.stringContaining("Vision (archived)"));
});

it("shows nothing without archived teams", async () => {
  mocks.list.mockResolvedValue({ data: live });
  await render();
  expect(host.textContent).toBe("");
  expect(blockingNames(impact([{ internal_id: 4, name: "Infra", slug: "infra" }]))).toBe("Infra");
});
