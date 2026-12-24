import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchJsonWithAuth = vi.fn();
vi.mock("@tokevo/session/api-client", () => ({
  fetchJsonWithAuth: (...args: unknown[]) => fetchJsonWithAuth(...args),
  fetchWithAuth: vi.fn(),
}));

import { apiKeyService } from "./admin-service";

declare const TOKEVO_API_BASE_URL: string;

beforeEach(() => {
  fetchJsonWithAuth.mockReset().mockResolvedValue({});
});

describe("apiKeyService.bindApiKey", () => {
  it("sends the organization id in the body when it is given", async () => {
    await apiKeyService.bindApiKey("key_1", 7);

    const [url, init] = fetchJsonWithAuth.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(`${TOKEVO_API_BASE_URL}auth/api-keys/key_1/bind`);
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body as string)).toEqual({ organization_id: 7 });
  });

  it("sends an empty body when the caller names no organization", async () => {
    await apiKeyService.bindApiKey("key_1");
    const [, init] = fetchJsonWithAuth.mock.calls[0] as [string, RequestInit];
    expect(JSON.parse(init.body as string)).toEqual({});
  });

  it("escapes the key id rather than interpolating it raw", async () => {
    await apiKeyService.bindApiKey("key/../../admin", 7);
    const [url] = fetchJsonWithAuth.mock.calls[0] as [string];
    expect(url).not.toContain("../");
  });
});
