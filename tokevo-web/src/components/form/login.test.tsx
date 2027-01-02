// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({ login: vi.fn(), bootstrap: vi.fn(), fetch: vi.fn() }));
vi.mock("@tanstack/react-router", () => ({ useRouter: () => ({ navigate: vi.fn() }) }));
vi.mock("@/stores/auth-store", () => ({
  useAuth: (select: (store: unknown) => unknown) => select({ loginWithOAuth: mocks.login }),
}));
vi.mock("@/lib/post-login", () => ({ bootstrapLogin: mocks.bootstrap }));
vi.mock("@tokevo/session/auth-config", async (original) => ({
  ...await original<typeof import("@tokevo/session/auth-config")>(),
  getAuthConfig: async () => ({ login_methods: ["password"] }),
}));

import { field, fill, mount, press, shows, unmount } from "@/test/dom";
import { LoginForm } from "./login";

const answer = (path: string, status: number, body: unknown) =>
  answers.set(path, new Response(JSON.stringify(body), { status }));
let answers: Map<string, Response>;

beforeEach(async () => {
  vi.clearAllMocks();
  answers = new Map();
  vi.stubGlobal("fetch", mocks.fetch);
  mocks.fetch.mockImplementation(async (url: string) =>
    answers.get(url)?.clone() ?? new Response("{}", { status: 200 }));
  mocks.bootstrap.mockResolvedValue(undefined);
  await mount(<LoginForm presentation="inline" />);
  await field("Password");
  await fill("Email", "ann@example.com");
  await fill("Password", "a long password");
});
afterEach(async () => {
  await unmount();
  vi.unstubAllGlobals();
});

it("asks for the code and signs in only once it is accepted", async () => {
  answer("/auth/password/login", 200, { status: "second_factor", challenge: "c1", expires_in: 300 });
  answer("/auth/password/login/second-factor", 400, { code: "invalid_code", error: "That code is not right." });
  await press("Sign in");
  await field("Authenticator code");
  expect(mocks.bootstrap).not.toHaveBeenCalled();
  await fill("Authenticator code", "000000");
  await press("Sign in");
  await shows("That code is not right.");
  expect(mocks.login).not.toHaveBeenCalled();
  answer("/auth/password/login/second-factor", 200, { access_token: "at" });
  await fill("Authenticator code", "123456");
  await press("Sign in");
  await vi.waitFor(() => expect(mocks.login).toHaveBeenCalledWith({ access_token: "at" }));
});

it("shows the recovery codes of a required set-up before it signs in", async () => {
  answer("/auth/password/login", 200, { status: "second_factor_setup", challenge: "s1", expires_in: 900 });
  answer("/auth/password/login/second-factor/setup", 200, { secret: "ABCD", otpauth_uri: "otpauth://totp/x" });
  answer("/auth/password/login/second-factor/confirm", 200, { access_token: "at", recovery_codes: ["CODE-1"] });
  await press("Sign in");
  await press("Set up an authenticator");
  await shows("ABCD");
  await fill("Authenticator code", "123456");
  await press("Turn on and sign in");
  await shows("CODE-1");
  expect(mocks.login).not.toHaveBeenCalled();
  await press("I saved my codes");
  await vi.waitFor(() => expect(mocks.login).toHaveBeenCalledWith({ access_token: "at" }));
});

it("goes back to the password from the code", async () => {
  answer("/auth/password/login", 200, { status: "second_factor", challenge: "c1", expires_in: 300 });
  await press("Sign in");
  await press("Back to sign in");
  expect((await field("Password")).value).toBe("");
});

it("has Tok look away while a password is typed", async () => {
  const mood = () => document.querySelector("[data-slot=tok]")!.getAttribute("data-state");
  const focus = async (label: string) => act(async () => (await field(label)).focus());
  await focus("Password");
  expect(mood()).toBe("shy");
  await focus("Email");
  expect(mood()).toBe("idle");
});
