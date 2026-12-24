// @vitest-environment jsdom
import { afterEach, beforeAll, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { fakeBackend, installDomShims } from "@/test/dom";
import { ConnectedComputers } from "./connected-computers";

beforeAll(installDomShims);
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const computer = (name: string, online: boolean) => ({
  id: `cmp-${name}`,
  name,
  organization_id: 1,
  user_id: 2,
  models: ["qwen3"],
  base_url: `http://cmp-${name}.connect.tokevo.internal/v1`,
  online,
  created_at: "2026-01-01T00:00:00Z",
  last_seen_at: "2026-01-01T00:00:00Z",
});

it("offers only an online computer that no provider uses", async () => {
  const [fresh, used, away] = [computer("fresh", true), computer("used", true), computer("away", false)];
  fakeBackend(() => ({ data: [fresh, used, away] }));
  const onAdd = vi.fn();
  render(<ConnectedComputers providerAddresses={[used.base_url]} onAdd={onAdd} />);
  await screen.findByText("fresh");
  const [first, last] = screen.getAllByRole("button", { name: "Add as provider" });
  expect((last as HTMLButtonElement).disabled).toBe(true);
  await userEvent.setup().click(first);
  expect(onAdd).toHaveBeenCalledWith(fresh);
  expect(screen.getByText("Added as a provider")).toBeTruthy();
});

it("removes a computer after a confirmation", async () => {
  const sent = fakeBackend(({ method }) => (method === "GET" ? { data: [computer("old", false)] } : {}));
  render(<ConnectedComputers providerAddresses={[]} onAdd={() => undefined} />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Remove old" }));
  expect(sent.some((r) => r.method === "DELETE")).toBe(false);
  await user.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(sent.some((r) => r.method === "DELETE" && r.path.endsWith("/computers/cmp-old"))).toBe(true));
});

it("shows nothing when no computer ever connected", async () => {
  const sent = fakeBackend(() => ({ data: [] }));
  const { container } = render(<ConnectedComputers providerAddresses={[]} onAdd={() => undefined} />);
  await waitFor(() => expect(sent.length).toBe(1));
  expect(container.textContent).toBe("");
});
