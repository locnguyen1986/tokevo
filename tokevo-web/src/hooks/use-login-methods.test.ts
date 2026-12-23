import { describe, expect, it } from "vitest";
import { soleIdentityProvider } from "./use-login-methods";

describe("soleIdentityProvider", () => {
  it("allows a one-click jump only when one provider is the only option", () => {
    expect(soleIdentityProvider(["google"])).toBe("google");
    expect(soleIdentityProvider(["microsoft"])).toBe("microsoft");
    expect(soleIdentityProvider(["google", "microsoft"])).toBeNull();
    expect(soleIdentityProvider(["password", "google"])).toBeNull();
    expect(soleIdentityProvider(["password"])).toBeNull();
    expect(soleIdentityProvider(["email_code"])).toBeNull();
    expect(soleIdentityProvider(null)).toBeNull();
  });
});
