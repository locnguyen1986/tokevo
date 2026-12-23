import { afterEach, beforeEach, expect, it, vi } from "vitest";

vi.mock("./auth-config", () => ({
  getAuthConfig: async () => ({
    auth_mode: "oauth",
    auth_url: "https://id.example.com",
    auth_realm: "tokevo",
    auth_client_id: "client",
    oauth_redirect_uri: "https://app.example.com/auth/callback",
  }),
}));

import { configureSession } from "./config";
import { buildIdpAuthUrl, exchangeCodeForTokens } from "./oauth";

const own = "https://admin.example.com/auth/callback";
const request = vi.fn();
const sentBody = () => JSON.parse(String(request.mock.calls[0][1].body));

beforeEach(() => {
  request.mockReset().mockImplementation(async () => new Response(JSON.stringify({ access_token: "at" })));
  vi.stubGlobal("fetch", request);
  vi.stubGlobal("sessionStorage", { setItem: vi.fn() });
  vi.stubGlobal("localStorage", { removeItem: vi.fn() });
});
afterEach(() => {
  vi.unstubAllGlobals();
  configureSession({ onIdentityChange: () => {} });
});

it("uses the deployment's callback, and lets the backend fill it in at the exchange", async () => {
  expect(new URL(await buildIdpAuthUrl("microsoft")).searchParams.get("redirect_uri")).toBe("https://app.example.com/auth/callback");
  await exchangeCodeForTokens("c", "v");
  expect(sentBody()).toEqual({ grant_type: "authorization_code", code: "c", code_verifier: "v" });
});

// Keycloak refuses an exchange whose redirect_uri differs from the authorize request's.
it("uses an application's own callback in both steps", async () => {
  configureSession({ onIdentityChange: () => {}, callbackUri: () => own });
  expect(new URL(await buildIdpAuthUrl("microsoft")).searchParams.get("redirect_uri")).toBe(own);
  await exchangeCodeForTokens("c", "v");
  expect(sentBody()).toEqual({ grant_type: "authorization_code", code: "c", code_verifier: "v", redirect_uri: own });
});
