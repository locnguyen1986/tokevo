// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { ApiError } from "@tokevo/session/api-client";
import { secondFactor, type SecondFactorStatus } from "@tokevo/session/password-auth";
import { button, fill, mount, pageText, press, shows, unmount } from "@/test/dom";
import { AuthenticatorSettings } from "./authenticator-settings";

vi.mock("@tokevo/session/password-auth", () => ({
  secondFactor: { status: vi.fn(), setup: vi.fn(), confirm: vi.fn(), newRecoveryCodes: vi.fn(), disable: vi.fn() },
}));

const off: SecondFactorStatus = { available: true, enabled: false, required: false, recovery_codes_left: 0 };
const on: SecondFactorStatus = { ...off, enabled: true, recovery_codes_left: 10 };

beforeEach(() => {
  vi.resetAllMocks();
});
afterEach(unmount);

it("turns an authenticator on with the password, the key and a code", async () => {
  vi.mocked(secondFactor.status).mockResolvedValueOnce(off).mockResolvedValue(on);
  vi.mocked(secondFactor.setup).mockResolvedValue({ secret: "ABCDEFGH", otpauth_uri: "otpauth://totp/x" });
  vi.mocked(secondFactor.confirm).mockResolvedValue(["CODE-1"]);
  await mount(<AuthenticatorSettings />);
  await press("Set up an authenticator");
  await fill("Password", "secret");
  await press("Continue");
  await shows("ABCD EFGH");
  expect(secondFactor.setup).toHaveBeenCalledWith("secret");
  await fill("Authenticator code", "123456");
  await press("Turn on");
  await shows("CODE-1");
  await press("I saved my codes");
  await shows("10 recovery codes left");
  expect(pageText()).not.toContain("CODE-1");
});

it("needs the password and a code to turn it off", async () => {
  vi.mocked(secondFactor.status).mockResolvedValueOnce(on).mockResolvedValue(off);
  vi.mocked(secondFactor.disable).mockResolvedValue();
  await mount(<AuthenticatorSettings />);
  await press("Turn off");
  await fill("Password", "secret");
  await fill("Authenticator code", "123456");
  await press("Turn off");
  await shows("Set up an authenticator");
  expect(secondFactor.disable).toHaveBeenCalledWith("secret", "123456");
});

it("offers no way to turn it off while the deployment requires it", async () => {
  vi.mocked(secondFactor.status).mockResolvedValue({ ...on, required: true });
  await mount(<AuthenticatorSettings />);
  await shows("New recovery codes");
  expect(button("Turn off")).toBeUndefined();
});

it("explains an account whose password Tokevo does not check, and retries an outage", async () => {
  vi.mocked(secondFactor.status)
    .mockRejectedValueOnce(new ApiError(503, "Try again shortly."))
    .mockRejectedValueOnce(new ApiError(404, "not supported"));
  await mount(<AuthenticatorSettings />);
  await shows("Try again shortly.");
  await press("Try again");
  await shows("Tokevo does not check a password for this account");
});
