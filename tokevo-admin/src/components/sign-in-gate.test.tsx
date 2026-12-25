// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { fakeBackend, jsonResponse } from "@/test/dom";
import { useAdminStore } from "@/stores/admin-store";
import { useAuth } from "@/stores/auth-store";
import { SignInGate } from "./sign-in-gate";

vi.mock("@tokevo/session/auth-config", async (original) => ({
  ...await original<typeof import("@tokevo/session/auth-config")>(),
  getAuthConfig: async () => ({ login_methods: ["password"] }),
}));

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

const jwt = `h.${btoa(JSON.stringify({ sub: "alice", email: "alice@example.com", exp: Math.floor(Date.now() / 1000) + 3600 }))}.s`;
const signOutFirst = () => useAuth.setState({ user: null, isAuthenticated: false, accessToken: null, refreshToken: null });
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

async function passwordStep(answers: Record<string, unknown>) {
  signOutFirst();
  sent = fakeBackend(({ path }) => {
    if (path.startsWith("/auth/me")) return { is_admin: true };
    return answers[path] ?? {};
  });
  page();
  await screen.findByLabelText("Password");
  type("Email", "alice@example.com");
  type("Password", "a long password");
  fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
}

it("asks for the code before it opens a session", async () => {
  await passwordStep({
    "/auth/password/login": { status: "second_factor", challenge: "c1", expires_in: 300 },
    "/auth/password/login/second-factor": { access_token: jwt, refresh_token: "r2" },
  });
  await screen.findByLabelText("Authenticator code");
  expect(useAuth.getState().isAuthenticated).toBe(false);
  type("Authenticator code", "123456");
  fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await waitFor(() => expect(useAuth.getState().isAuthenticated).toBe(true));
  expect(sent.find((r) => r.path.endsWith("/second-factor"))?.body).toEqual({ challenge: "c1", code: "123456" });
});

it("takes an administrator who must have an authenticator through the set-up", async () => {
  await passwordStep({
    "/auth/password/login": { status: "second_factor_setup", challenge: "s1", expires_in: 900 },
    "/auth/password/login/second-factor/setup": { secret: "ABCD", otpauth_uri: "otpauth://totp/x" },
    "/auth/password/login/second-factor/confirm": { access_token: jwt, refresh_token: "r2", recovery_codes: ["CODE-1"] },
  });
  fireEvent.click(await screen.findByRole("button", { name: "Set up an authenticator" }));
  await screen.findByLabelText("Authenticator key");
  type("Authenticator code", "123456");
  fireEvent.click(screen.getByRole("button", { name: "Turn on and sign in" }));
  await screen.findByText("CODE-1");
  expect(useAuth.getState().isAuthenticated).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "I saved my codes" }));
  await waitFor(() => expect(useAuth.getState().isAuthenticated).toBe(true));
});
