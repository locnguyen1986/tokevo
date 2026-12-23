// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const encode = (value: object) => btoa(JSON.stringify(value)).replace(/=/g, "");
let issued = 0;
const token = (sub: string, seconds = 3600) =>
  `${encode({ alg: "HS256" })}.${encode({ sub, exp: Math.floor(Date.now() / 1000) + seconds, n: ++issued })}.signature`;

const request = vi.fn<(url: string, init: RequestInit) => Promise<Response>>();
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const refreshCalls = () => request.mock.calls.filter(([url]) => url.endsWith("auth/refresh-token"));

/** An auth service whose refresh tokens work once. */
function singleUseServer(delay = 5) {
  const live = new Set(["r1"]);
  request.mockImplementation(async (url, init) => {
    if (!url.endsWith("auth/refresh-token")) return json({ status: "logged out" });
    const { refresh_token: used } = JSON.parse(String(init.body)) as { refresh_token: string };
    const valid = live.delete(used);
    await new Promise((resolve) => setTimeout(resolve, delay));
    if (!valid) return json({ error: "invalid" }, 401);
    const next = `r${live.size + 2}`;
    live.add(next);
    return json({ access_token: token("alice"), refresh_token: next });
  });
}

/** One browser tab: its own module instances over the shared localStorage. */
async function openTab() {
  vi.resetModules();
  return (await import("./auth-store")).useAuth;
}
const stored = () => JSON.parse(localStorage.getItem("auth-storage") ?? "{}").state;
const signIn = (tab: Awaited<ReturnType<typeof openTab>>, sub: string, refresh: string) =>
  tab.getState().loginWithOAuth({ access_token: token(sub), refresh_token: refresh } as OAuthTokenResponse);

/** Navigator.locks as browsers implement it, for one lock name. */
function webLocks() {
  let tail: Promise<unknown> = Promise.resolve();
  return { request: vi.fn((_name: string, run: () => Promise<unknown>) => {
    const result = tail.then(run);
    tail = result.catch(() => {});
    return result;
  }) };
}

beforeEach(() => {
  localStorage.clear();
  request.mockReset();
  vi.stubGlobal("fetch", request);
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, "locks");
});

describe("a session shared by several tabs", () => {
  it.each([["with Web Locks", true], ["without Web Locks", false]])("is refreshed once %s", async (_name, supported) => {
    if (supported) Object.defineProperty(navigator, "locks", { value: webLocks(), configurable: true });
    singleUseServer();
    const one = await openTab();
    signIn(one, "alice", "r1");
    const two = await openTab();
    expect(two.getState().refreshToken).toBe("r1");

    await Promise.all([one.getState().refreshAccessToken(), two.getState().refreshAccessToken()]);

    expect(refreshCalls()).toHaveLength(1);
    for (const tab of [one, two]) expect(tab.getState()).toMatchObject({ isAuthenticated: true, refreshToken: "r2" });
    expect(stored()).toMatchObject({ isAuthenticated: true, refreshToken: "r2" });
  });

  it("takes a newer token over instead of signing out when its own was refused", async () => {
    const tab = await openTab();
    signIn(tab, "alice", "r1");
    request.mockImplementation(async () => {
      const value = JSON.parse(localStorage.getItem("auth-storage")!);
      value.state = { ...value.state, accessToken: token("alice"), refreshToken: "from-another-tab" };
      localStorage.setItem("auth-storage", JSON.stringify(value));
      return json({ error: "invalid" }, 401);
    });
    await tab.getState().refreshAccessToken();
    expect(tab.getState()).toMatchObject({ isAuthenticated: true, refreshToken: "from-another-tab" });
  });

  it("follows a sign-out and a sign-in of another tab", async () => {
    const one = await openTab();
    signIn(one, "alice", "r1");
    const two = await openTab();
    singleUseServer();
    await two.getState().logout();
    window.dispatchEvent(new StorageEvent("storage", { key: "auth-storage" }));
    expect(one.getState()).toMatchObject({ isAuthenticated: false, accessToken: null, user: null });
    signIn(two, "bob", "b1");
    window.dispatchEvent(new StorageEvent("storage", { key: "auth-storage" }));
    expect(one.getState()).toMatchObject({ isAuthenticated: true, refreshToken: "b1", user: { id: "bob" } });
  });
});

describe("a refresh that answers late", () => {
  async function pendingRefresh() {
    const tab = await openTab();
    signIn(tab, "alice", "r1");
    let answer!: (response: Response) => void;
    request.mockImplementation((url) => url.endsWith("auth/refresh-token")
      ? new Promise((resolve) => { answer = resolve; })
      : Promise.resolve(json({ status: "logged out" })));
    const refresh = tab.getState().refreshAccessToken();
    await vi.waitFor(() => expect(refreshCalls()).toHaveLength(1));
    return { tab, refresh, answer };
  }

  it.each([["succeeds", 200], ["is refused", 401]])("does not touch the next person's session when it %s", async (_name, status) => {
    const { tab, refresh, answer } = await pendingRefresh();
    signIn(tab, "bob", "b1");
    const bob = tab.getState().accessToken;
    answer(json({ access_token: token("alice"), refresh_token: "r2" }, status));
    await refresh;
    expect(tab.getState()).toMatchObject({ isAuthenticated: true, accessToken: bob, refreshToken: "b1", user: { id: "bob" } });
  });

  it("does not bring a session back after signing out, and the new token is revoked", async () => {
    const { tab, refresh, answer } = await pendingRefresh();
    const logout = tab.getState().logout();
    answer(json({ access_token: token("alice"), refresh_token: "r2" }));
    await Promise.all([refresh, logout]);
    expect(tab.getState()).toMatchObject({ isAuthenticated: false, accessToken: null, refreshToken: null });
    expect(stored()).toMatchObject({ isAuthenticated: false, refreshToken: null });
    expect(JSON.parse(String(request.mock.calls.at(-1)![1].body))).toEqual({ refresh_token: "r2" });
  });
});

describe("a refresh that fails", () => {
  it.each([
    ["the network is down", () => Promise.reject(new TypeError("offline"))],
    ["the service restarts", () => Promise.resolve(json({}, 503))],
    ["the service limits requests", () => Promise.resolve(json({}, 429))],
  ])("keeps the session and tries again when %s", async (_name, fail) => {
    const tab = await openTab();
    signIn(tab, "alice", "r1");
    vi.useFakeTimers();
    request.mockImplementation(fail);
    const outcome = expect(tab.getState().refreshAccessToken()).rejects.toThrow();
    await vi.advanceTimersByTimeAsync(1_000);
    await outcome;
    expect(tab.getState()).toMatchObject({ isAuthenticated: true, refreshToken: "r1" });
    singleUseServer();
    await vi.advanceTimersByTimeAsync(31_000);
    expect(tab.getState()).toMatchObject({ isAuthenticated: true, refreshToken: "r2" });
  });

  it.each([400, 401, 403])("ends the session when the server refuses the token with %i", async (status) => {
    const tab = await openTab();
    signIn(tab, "alice", "r1");
    request.mockResolvedValue(json({}, status));
    await expect(tab.getState().refreshAccessToken()).rejects.toThrow();
    expect(tab.getState()).toMatchObject({ isAuthenticated: false, accessToken: null });
  });
});

describe("a borrowed session", () => {
  it("is not renewed: the operator returns to their own session", async () => {
    const tab = await openTab();
    signIn(tab, "alice", "r1");
    tab.getState().startImpersonation({ access_token: token("owner") }, { id: "owner" });
    await expect(tab.getState().refreshAccessToken()).rejects.toThrow("impersonation session has ended");
    expect(refreshCalls()).toHaveLength(0);
    expect(tab.getState()).toMatchObject({
      isAuthenticated: true, isImpersonating: false, refreshToken: "r1", user: { id: "alice" }, originalAdmin: null,
    });
  });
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

describe("a stored session", () => {
  it("that has already expired is refreshed once the page has loaded", async () => {
    signIn(await openTab(), "alice", "r1");
    const saved = JSON.parse(localStorage.getItem("auth-storage")!);
    saved.state.accessToken = token("alice", -60);
    localStorage.setItem("auth-storage", JSON.stringify(saved));
    singleUseServer();
    const tab = await openTab();
    await vi.waitFor(() => expect(tab.getState().refreshToken).not.toBe("r1"));
    expect(refreshCalls()).toHaveLength(1);
    expect(tab.getState().isAuthenticated).toBe(true);
  });
});
