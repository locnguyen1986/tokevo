// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { fakeBackend, jsonResponse } from "@/test/dom";
import { useAdminStore } from "@/stores/admin-store";
import { useAuth } from "@/stores/auth-store";
import { SignInGate } from "./sign-in-gate";

let me: () => Response;
let sent: ReturnType<typeof fakeBackend>;
beforeEach(() => {
  localStorage.clear();
  useAdminStore.getState().clearAdminStatus();
  useAuth.setState({
    user: { id: "alice", name: "Alice", email: "alice@example.com", pro: false },
    isAuthenticated: true,
    accessToken: "a1",
    refreshToken: "r1",
  });
  sent = fakeBackend(({ path }) => (path.startsWith("/auth/me") ? me() : {}));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const page = () => render(<SignInGate><p>console</p></SignInGate>);

it("keeps the session through an outage and admits after a retry", async () => {
  me = () => jsonResponse({ message: "restarting" }, 502);
  page();
  await screen.findByText("Could not check your access");
  expect(useAuth.getState()).toMatchObject({ isAuthenticated: true, refreshToken: "r1" });
  expect(sent.some((r) => r.path.includes("logout"))).toBe(false);

  me = () => jsonResponse({ is_admin: true });
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(await screen.findByText("console")).toBeTruthy();
});

it.each([
  ["a profile without the role", () => jsonResponse({ is_admin: false })],
  ["a refusal", () => jsonResponse({}, 403)],
])("signs out on %s", async (_name, answer) => {
  me = answer;
  page();
  await screen.findByText(/That account is not a platform administrator/);
  await waitFor(() => expect(useAuth.getState().isAuthenticated).toBe(false));
});
