import { describe, expect, it } from "vitest";

import { apiOrigin, apiUrl } from "./api-origin";

describe("apiOrigin", () => {
  it("resolves a relative base to an absolute URL with a trailing slash", () => {
    const origin = apiOrigin();
    expect(origin).toMatch(/^https?:\/\/[^/]+\/$/);
    expect(origin).toBe("http://localhost/");
  });

  it("never yields a foreign origin on a local page", () => {
    expect(apiOrigin()).not.toContain("api.example.com");
  });
});

describe("apiUrl", () => {
  it("joins a path whether or not it carries a leading slash", () => {
    const a = apiUrl("v1/models");
    const b = apiUrl("/v1/models");
    expect(a).toBe(b);
    expect(a.endsWith("/v1/models")).toBe(true);
    expect(a).not.toContain("//v1");
  });
});
