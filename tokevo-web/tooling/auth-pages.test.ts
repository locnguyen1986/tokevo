import { readdirSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

import { AUTH_PAGES, isAuthPage } from "./auth-pages";

describe("auth pages of the dev server", () => {
  it("lists every page under src/routes/auth", () => {
    const routes = readdirSync(resolve(process.cwd(), "src/routes/auth")).filter((f) => f.endsWith(".tsx")).map((f) => f.replace(/\.tsx$/, ""));
    expect([...AUTH_PAGES].sort()).toEqual(routes.sort());
  });

  it("matches a page with a query, and leaves auth's API to the gateway", () => {
    expect(isAuthPage("/auth/reset-password?token=x")).toBe(true);
    expect(isAuthPage("/auth/callback/")).toBe(true);
    expect(isAuthPage("/auth/refresh-token")).toBe(false);
    expect(isAuthPage("/auth/callback-other")).toBe(false);
    expect(isAuthPage(undefined)).toBe(false);
  });
});
