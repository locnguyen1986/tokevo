import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { SecondFactorForm, SecondFactorSignIn } from "./second-factor";

const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

function signIn(setupRequired: boolean) {
  const props = {
    onVerify: vi.fn(async () => {}),
    onStartSetup: vi.fn(async () => ({ secret: "ABCDEFGH", otpauth_uri: "otpauth://totp/x" })),
    onConfirmSetup: vi.fn(async () => ["AAAA-1", "BBBB-2"]),
    onSetupDone: vi.fn(async () => {}),
    onCancel: vi.fn(),
  };
  render(<SecondFactorSignIn setupRequired={setupRequired} {...props} />);
  return props;
}

describe("SecondFactorSignIn", () => {
  it("takes a six-digit code or a recovery code and nothing shorter", async () => {
    const { onVerify } = signIn(false);
    const submit = screen.getByRole("button", { name: "Sign in" }) as HTMLButtonElement;
    type("Authenticator code", "12345");
    expect(submit.disabled).toBe(true);
    type("Authenticator code", "ABCD-EFGH-IJKL-MNOP");
    expect(submit.disabled).toBe(false);
    type("Authenticator code", " 123 456 ");
    fireEvent.click(submit);
    await vi.waitFor(() => expect(onVerify).toHaveBeenCalledWith("123 456"));
  });

  it("shows why a code was refused and empties the field", async () => {
    const { onVerify } = signIn(false);
    onVerify.mockRejectedValueOnce(new Error("That code is not right."));
    type("Authenticator code", "123456");
    click("Sign in");
    expect((await screen.findByRole("alert")).textContent).toBe("That code is not right.");
    expect((screen.getByLabelText("Authenticator code") as HTMLInputElement).value).toBe("");
  });

  it("walks through a required set-up and finishes after the recovery codes", async () => {
    const props = signIn(true);
    expect(props.onStartSetup).not.toHaveBeenCalled();
    click("Set up an authenticator");
    expect((await screen.findByLabelText("Authenticator key")).textContent).toBe("ABCD EFGH");
    type("Authenticator code", "123456");
    click("Turn on and sign in");
    expect(await screen.findByText("BBBB-2")).toBeTruthy();
    expect(props.onSetupDone).not.toHaveBeenCalled();
    click("I saved my codes");
    await vi.waitFor(() => expect(props.onSetupDone).toHaveBeenCalledOnce());
  });
});

describe("SecondFactorForm", () => {
  it("needs both the password and the code when it asks for both", () => {
    render(<SecondFactorForm submitLabel="Turn off" askPassword onSubmit={async () => {}} />);
    const submit = screen.getByRole("button", { name: "Turn off" }) as HTMLButtonElement;
    type("Authenticator code", "123456");
    expect(submit.disabled).toBe(true);
    type("Password", "secret");
    expect(submit.disabled).toBe(false);
  });
});
