import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";

import { GoogleLinkError, exchangeCodeForTokens, linkGoogleAccount, refreshKeycloakToken } from "./oauth";

const okJson = (body: unknown) =>
  ({
    ok: true,
    status: 200,
    json: async () => body,
    text: async () => JSON.stringify(body),
  }) as unknown as Response;

let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(() => {
  fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function lastCall() {
  const [url, init] = fetchMock.mock.calls.at(-1) as [string, RequestInit];
  return { url, init, body: JSON.parse(String(init.body)) };
}

describe("exchangeCodeForTokens", () => {
  it("posts the authorization_code grant to Tokevo's own token proxy", async () => {
    fetchMock.mockResolvedValue(okJson({ access_token: "at", refresh_token: "rt" }));

    const tokens = await exchangeCodeForTokens("the-code", "the-verifier");

    expect(tokens.access_token).toBe("at");
    expect(fetchMock).toHaveBeenCalledTimes(1);

    const { url, init, body } = lastCall();
    expect(url).toBe("/v1/auth/oidc/token");
    expect(init.method).toBe("POST");
    expect(body).toEqual({
      grant_type: "authorization_code",
      code: "the-code",
      code_verifier: "the-verifier",
    });
  });

  it("never calls the Keycloak token endpoint directly", async () => {
    fetchMock.mockResolvedValue(okJson({ access_token: "at" }));

    await exchangeCodeForTokens("c", "v");

    for (const [url] of fetchMock.mock.calls as [string][]) {
      expect(url).not.toMatch(/openid-connect\/token/);
      expect(url).not.toMatch(/^https?:\/\//);
    }
  });

  it("does not send client_id or redirect_uri — the server owns those", async () => {
    fetchMock.mockResolvedValue(okJson({ access_token: "at" }));

    await exchangeCodeForTokens("c", "v");

    const { body } = lastCall();
    expect(body).not.toHaveProperty("client_id");
    expect(body).not.toHaveProperty("redirect_uri");
  });

  it("keeps provider failure bodies out of client errors", async () => {
    fetchMock.mockResolvedValue({
      ok: false,
      status: 400,
      text: async () => '{"error":"invalid_grant","code":"secret"}',
    } as unknown as Response);

    const error = await exchangeCodeForTokens("stale", "v").then(
      () => { throw new Error("expected the token exchange to fail"); },
      (value: unknown) => value as Error,
    );
    expect(error).toBeInstanceOf(Error);
    expect(error.message).toBe("Token exchange failed (400)");
    expect(error.message).not.toMatch(/invalid_grant|secret/);
  });

  it("makes exactly one request, so a code is never spent twice", async () => {
    fetchMock.mockResolvedValue(okJson({ access_token: "at" }));

    await exchangeCodeForTokens("c", "v");

    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});

describe("refreshKeycloakToken", () => {
  it("posts the refresh_token grant to the same proxy", async () => {
    fetchMock.mockResolvedValue(okJson({ access_token: "at2" }));

    const tokens = await refreshKeycloakToken("rt");

    expect(tokens.access_token).toBe("at2");
    const { url, body } = lastCall();
    expect(url).toBe("/v1/auth/oidc/token");
    expect(body).toEqual({ grant_type: "refresh_token", refresh_token: "rt" });
  });

  it("surfaces the upstream status and body on failure", async () => {
    fetchMock.mockResolvedValue({
      ok: false,
      status: 401,
      text: async () => "expired",
    } as unknown as Response);

    await expect(refreshKeycloakToken("rt")).rejects.toThrow(
      "Token refresh failed (401)",
    );
  });
});

describe("linkGoogleAccount", () => {
  it("asks for the authenticator code when the password alone is not enough", async () => {
    fetchMock.mockResolvedValue(okJson({ status: "second_factor", challenge: "c1", expires_in: 300 }));
    const held = await linkGoogleAccount("pw").catch((e) => e);
    expect(held).toBeInstanceOf(GoogleLinkError);
    expect(held.codeRequired).toBe(true);
    expect(lastCall().body).toEqual({ password: "pw" });

    fetchMock.mockResolvedValue({ ok: false, status: 400, json: async () => ({ code: "invalid_code" }) } as Response);
    expect((await linkGoogleAccount("pw", "000000").catch((e) => e)).codeRequired).toBe(true);

    fetchMock.mockResolvedValue(okJson({ access_token: "at" }));
    expect(await linkGoogleAccount("pw", "123456")).toEqual({ access_token: "at" });
    expect(lastCall().body).toEqual({ password: "pw", code: "123456" });
  });

  it("sends an administrator who must set one up back to the password sign-in", async () => {
    fetchMock.mockResolvedValue(okJson({ status: "second_factor_setup", challenge: "s1", expires_in: 900 }));
    const held = await linkGoogleAccount("pw").catch((e) => e);
    expect(held).toBeInstanceOf(GoogleLinkError);
    expect(held.codeRequired).toBe(false);
  });
});
