// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const encode = (value: object) => btoa(JSON.stringify(value)).replace(/=/g, "");
let issued = 0;
const token = (sub: string, seconds = 3600) =>
  `${encode({ alg: "HS256" })}.${encode({ sub, exp: Math.floor(Date.now() / 1000) + seconds, n: ++issued })}.signature`;

const request = vi.fn<(url: string, init: RequestInit) => Promise<Response>>();
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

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

describe("a change of person", () => {
  it("drops the cached balance, cards, policies and features", async () => {
    vi.resetModules();
    const { useAuth } = await import("./auth-store");
    const billing = (await import("./billing-store")).useBillingStore;
    const account = (await import("./billing-account-store")).useBillingAccountStore;
    const guardrails = (await import("./guardrail-store")).useGuardrailStore;
    const features = (await import("./org-features-store")).useOrgFeaturesStore;
    request.mockResolvedValue(json({ status: "logged out" }));
    signIn(useAuth, "alice", "r1");
    billing.setState({ orgId: 7, creditsLoaded: true });
    account.setState({ orgId: 7, cardsLoaded: true });
    guardrails.setState({ orgId: 7 });
    features.setState({ byOrg: { 7: { organizationId: 7, features: { insights: true } } } });

    await useAuth.getState().logout();

    expect(billing.getState()).toMatchObject({ orgId: null, creditsLoaded: false });
    expect(account.getState()).toMatchObject({ orgId: null, cardsLoaded: false });
    expect(guardrails.getState().orgId).toBeNull();
    expect(features.getState().byOrg).toEqual({});
  });

  it("ignores feature switches that were still loading for the previous person", async () => {
    vi.resetModules();
    const { useOrgFeaturesStore: features } = await import("./org-features-store");
    let answer!: (response: Response) => void;
    request.mockImplementation(() => new Promise((resolve) => { answer = resolve; }));
    const load = features.getState().load(7);
    await vi.waitFor(() => expect(request).toHaveBeenCalled());
    features.getState().reset();
    answer(json({ organization_id: 7, features: { insights: true } }));
    await load;
    expect(features.getState().byOrg).toEqual({});
  });
});
