// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { fakeBackend, installDomShims, jsonResponse, type SentRequest } from "@/test/dom";
import { useAuth } from "@/stores/auth-store";
import { useAdminStore } from "@/stores/admin-store";
import { RBACManagement } from "./rbac-management";

vi.mock("./rbac-diagram", () => ({
  default: ({ roles }: { roles: { Name: string }[] }) => (
    <p data-testid="diagram">{roles.map((r) => r.Name).join(",")}</p>
  ),
}));

const ann = { id: "11", name: "Ann", email: "ann@example.com" };
const ben = { id: "12", name: "Ben", email: "ben@example.com" };
const role = (ID: number, Name: string) => ({
  ID, Name, DisplayName: Name, Description: null, ScopeKind: "org", OrganizationID: null, IsSystem: true, PermissionIDs: [],
});
const assignment = (ID: number, PrincipalID: number, RoleName: string) => ({
  ID, PrincipalID, RoleName, PrincipalKind: "user", ScopeKind: "org", ScopeID: 7, RoleID: 1, GrantedAt: "2026-01-01T00:00:00Z", ExpiresAt: null, Reason: null,
});

let access: (person: string) => unknown;
let sent: SentRequest[];

beforeEach(() => {
  installDomShims();
  localStorage.clear();
  useAuth.setState({
    user: { id: "1", name: "Op", email: "op@example.com", pro: false, organization_id: 7 } as never,
    isAuthenticated: true,
    accessToken: "a1",
    refreshToken: "r1",
  });
  access = () => ({ data: [] });
  sent = fakeBackend(({ method, path }) => {
    if (method !== "GET") return { data: {} };
    const person = path.match(/principals\/user\/(\d+)\/assignments/);
    if (person) return access(person[1]);
    if (path.includes("/rbac/roles")) return { data: [role(1, "admin"), role(2, "billing_admin")] };
    if (path.includes("/me/permissions")) return { data: { assignments: [], permissions: {} } };
    if (path.includes("/users?")) return { data: [ann, ben], total: 2 };
    return { data: [] };
  });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const openAdvanced = () => fireEvent.click(screen.getByRole("button", { name: "Advanced" }));
const openTab = (name: string) =>
  fireEvent.mouseDown(screen.getByRole("tab", { name }), { button: 0 });

async function pick(email: string) {
  fireEvent.change(screen.getByPlaceholderText("Search people"), { target: { value: email } });
  fireEvent.click(await screen.findByRole("option", { name: new RegExp(email) }));
}

it("never shows one person's roles under another person's name", async () => {
  let answerAnn = (_: unknown) => {};
  access = (person) =>
    person === ann.id
      ? new Promise((resolve) => { answerAnn = resolve; })
      : { data: [assignment(2, 12, "member")] };
  render(<RBACManagement />);
  openAdvanced();
  openTab("People");
  await pick(ann.email);
  await waitFor(() => expect(sent.some((r) => r.path.includes("/user/11/"))).toBe(true));
  await pick(ben.email);
  expect(await screen.findByText("member")).toBeTruthy();

  answerAnn({ data: [assignment(1, 11, "owner")] });
  await new Promise((r) => setTimeout(r, 20));
  expect(screen.queryByText("owner")).toBeNull();
});

it("shows no roles when the next person's cannot be loaded, and names who loses a role", async () => {
  access = (person) =>
    person === ann.id ? { data: [assignment(1, 11, "owner")] } : jsonResponse({ message: "down" }, 500);
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
  render(<RBACManagement />);
  openAdvanced();
  openTab("People");
  await pick(ann.email);
  fireEvent.click(await screen.findByRole("button", { name: "Revoke" }));
  expect(confirm).toHaveBeenCalledWith("Revoke owner (Organization #7) from Ann?");
  await waitFor(() =>
    expect(sent.find((r) => r.method === "DELETE")?.path).toBe(
      "/v1/admin/rbac/assignments/1?principal_kind=user&principal_id=11",
    ),
  );

  await pick(ben.email);
  await screen.findByText("down");
  expect(screen.queryByText("owner")).toBeNull();
  expect(screen.queryByRole("button", { name: "Revoke" })).toBeNull();
});

it("grants a role to a person, by their id, and drops the cached admin answer", async () => {
  useAdminStore.setState({ isAdmin: true, lastChecked: Date.now() });
  render(<RBACManagement />);
  fireEvent.click((await screen.findAllByRole("button", { name: "Grant role" }))[0]);
  const dialog = await screen.findByRole("dialog");
  expect(dialog.textContent).not.toContain("API key");

  const [person, roleSelect] = Array.from(dialog.querySelectorAll("[role=combobox]"));
  fireEvent.click(person);
  fireEvent.click(await screen.findByText("Ben"));
  fireEvent.keyDown(roleSelect, { key: "ArrowDown" });
  fireEvent.click(await screen.findByRole("option", { name: /billing_admin/ }));
  fireEvent.click(screen.getByRole("button", { name: "Grant" }));

  await waitFor(() => expect(sent.some((r) => r.method === "POST")).toBe(true));
  expect(sent.find((r) => r.method === "POST")).toEqual({
    method: "POST",
    path: "/v1/admin/rbac/assignments",
    body: { principal_kind: "user", principal_id: 12, role_id: 2, scope_kind: "org", scope_id: 7 },
  });
  await waitFor(() => expect(useAdminStore.getState().lastChecked).toBeNull());
});

it("applies the role search to the diagram", async () => {
  render(<RBACManagement />);
  openAdvanced();
  expect((await screen.findByTestId("diagram")).textContent).toBe("admin,billing_admin");
  fireEvent.change(screen.getByPlaceholderText("Search by name or description"), { target: { value: "billing" } });
  expect(screen.getByTestId("diagram").textContent).toBe("billing_admin");
});
