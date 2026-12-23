import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const auth = vi.hoisted(() => ({
  accessToken: "session" as string | null,
  user: { id: "alice" } as { id: string } | null,
  refreshAccessToken: vi.fn(),
  logout: vi.fn(),
}));
vi.mock("@/stores/auth-store", () => ({ useAuth: { getState: () => auth } }));

import { fetchJsonWithAuth, fetchWithAuth } from "./api-client";

const request = vi.fn();
beforeEach(() => {
  request.mockReset();
  auth.accessToken = "session";
  auth.user = { id: "alice" };
  auth.refreshAccessToken.mockReset();
  auth.logout.mockReset();
  vi.stubGlobal("fetch", request);
});
afterEach(() => vi.unstubAllGlobals());

describe("a request the server answers with 401", () => {
  it("is repeated once with the new token", async () => {
    auth.refreshAccessToken.mockImplementation(async () => { auth.accessToken = "new"; });
    request.mockResolvedValueOnce(new Response(null, { status: 401 })).mockResolvedValueOnce(new Response("{}"));
    await fetchWithAuth("/v1/admin/config");
    expect(request.mock.calls[1][1].headers.Authorization).toBe("Bearer new");
  });

  it("keeps the session when the server cannot be reached", async () => {
    auth.refreshAccessToken.mockRejectedValue(new TypeError("offline"));
    request.mockResolvedValue(new Response(null, { status: 401 }));
    await expect(fetchWithAuth("/v1/admin/config")).rejects.toMatchObject({ status: 503, code: "session_refresh_unavailable" });
    expect(auth.logout).not.toHaveBeenCalled();
  });

  it("is never repeated with another person's token", async () => {
    auth.refreshAccessToken.mockImplementation(async () => { auth.accessToken = "bobs"; auth.user = { id: "bob" }; });
    request.mockResolvedValue(new Response(null, { status: 401 }));
    await expect(fetchWithAuth("/v1/admin/config")).rejects.toMatchObject({ status: 401 });
    expect(request).toHaveBeenCalledOnce();
  });
});

describe("an error answer", () => {
  const failure = (body: string, status: number, statusText = "") => {
    request.mockResolvedValue(new Response(body, { status, statusText }));
    return fetchJsonWithAuth("/v1/admin/config").catch((e: unknown) => e);
  };

  it("gives Tokevo's message and code", async () => {
    expect(await failure(JSON.stringify({ code: "c1", message: "No such key" }), 404)).toMatchObject({ message: "No such key", code: "c1" });
  });

  it("gives plain text, and names the status for a proxy's page or an empty body", async () => {
    expect(await failure("upstream timed out", 504)).toMatchObject({ message: "upstream timed out" });
    expect(await failure("<html>bad gateway</html>", 502, "Bad Gateway")).toMatchObject({ message: "The server answered 502 Bad Gateway" });
    expect(await failure("", 500)).toMatchObject({ message: "The server answered 500" });
  });
});
