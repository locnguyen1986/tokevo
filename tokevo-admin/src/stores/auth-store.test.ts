// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const encode = (value: object) => btoa(JSON.stringify(value)).replace(/=/g, "");
let issued = 0;
const token = (sub: string, seconds = 3600) =>
  `${encode({ alg: "HS256" })}.${encode({ sub, exp: Math.floor(Date.now() / 1000) + seconds, n: ++issued })}.signature`;

const request = vi.fn<(url: string, init: RequestInit) => Promise<Response>>();

/** One browser tab: its own module instances over the shared localStorage. */
async function openTab() {
  vi.resetModules();
  return (await import("./auth-store")).useAuth;
}
const signIn = (tab: Awaited<ReturnType<typeof openTab>>, sub: string, refresh: string) =>
  tab.getState().loginWithOAuth({ access_token: token(sub), refresh_token: refresh } as OAuthTokenResponse);

beforeEach(() => {
  localStorage.clear();
  request.mockReset();
  vi.stubGlobal("fetch", request);
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("a sign-in", () => {
  it("keeps nothing of the person before, nor of a borrowed session", async () => {
    const tab = await openTab();
    signIn(tab, "alice", "r1");
    tab.getState().startImpersonation({ access_token: token("owner") }, { id: "owner" });
    const { usePlatformRbacStore } = await import("./platform-rbac-store");
    usePlatformRbacStore.setState({ permissions: new Set(["admin.settings.manage"]), lastCheckedAt: 1 });
    signIn(tab, "bob", "b1");
    expect(usePlatformRbacStore.getState()).toMatchObject({ permissions: new Set(), lastCheckedAt: null });
    expect(tab.getState()).toMatchObject({ user: { id: "bob" }, isImpersonating: false, originalAdmin: null });
  });
});
