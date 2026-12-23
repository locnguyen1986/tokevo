import { afterEach, expect, it, vi } from "vitest";
import { sessionConfig } from "@tokevo/session/config";
import { adminCallbackUri } from "./auth-store";

afterEach(() => vi.unstubAllGlobals());

it("returns to the origin the console is served from, not to the customer app", () => {
  vi.stubGlobal("window", { location: { origin: "https://admin-dev.example.com" } });
  expect(adminCallbackUri()).toBe("https://admin-dev.example.com/auth/callback");
  expect(sessionConfig().callbackUri).toBe(adminCallbackUri);
});
