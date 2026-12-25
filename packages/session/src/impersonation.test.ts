import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { fetchWithAuth, ImpersonationEndedError } from "./api-client";
import { useAuth } from "./auth-store";

import type { User } from "./types";

const token = (secondsLeft: number) => {
  const part = (v: object) => btoa(JSON.stringify(v));
  return `${part({ alg: "none" })}.${part({ exp: Math.floor(Date.now() / 1000) + secondsLeft })}.x`;
};

const operator = { id: "1", name: "Op", email: "op@example.com" } as User;

describe("an impersonation session that runs out", () => {
  const fetchMock = vi.fn();
  let own: string;

  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("fetch", fetchMock);
    own = token(3 * 3600);
    useAuth.setState({
      user: operator, isAuthenticated: true, accessToken: own, refreshToken: "own-refresh",
      isImpersonating: false, originalAdmin: null,
    });
    useAuth.getState().startImpersonation({ access_token: token(3600) }, { id: "42" });
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    fetchMock.mockReset();
  });

  it("returns the operator to their own session without repeating the request as them", async () => {
    fetchMock.mockResolvedValue({ status: 401, ok: false });
    await expect(fetchWithAuth("http://api/v1/x")).rejects.toBeInstanceOf(ImpersonationEndedError);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const state = useAuth.getState();
    expect(state.isAuthenticated).toBe(true);
    expect(state.isImpersonating).toBe(false);
    expect(state.user?.id).toBe("1");
    expect(state.accessToken).toBe(own);
    expect(state.refreshToken).toBe("own-refresh");
  });

  it("signs the operator's own session out", async () => {
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ status: "logged out" }), { status: 200 }));
    await useAuth.getState().logout();
    expect(fetchMock.mock.calls[0][0]).toContain("auth/logout");
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({ refresh_token: "own-refresh" });
    expect(useAuth.getState().isAuthenticated).toBe(false);
  });

  it("ends before the access token does, on the impersonated token's clock", async () => {
    await vi.advanceTimersByTimeAsync(57 * 60 * 1000);
    expect(useAuth.getState().isImpersonating).toBe(true);
    await vi.advanceTimersByTimeAsync(2 * 60 * 1000);
    expect(useAuth.getState().isImpersonating).toBe(false);
    expect(useAuth.getState().user?.id).toBe("1");
  });
});
