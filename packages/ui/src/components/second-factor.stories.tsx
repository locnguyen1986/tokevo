import type { Meta, StoryObj } from "@storybook/react";

import { SecondFactorSignIn } from "./second-factor";

const meta: Meta<typeof SecondFactorSignIn> = {
  title: "Components/SecondFactorSignIn",
  component: SecondFactorSignIn,
  parameters: { layout: "centered" },
  tags: ["autodocs"],
  args: {
    onVerify: async () => {
      throw new Error("That code is not right, or it was already used.");
    },
    onStartSetup: async () => ({
      secret: "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP",
      otpauth_uri: "otpauth://totp/Tokevo:ann@example.com?secret=JBSWY3DPEHPK3PXP",
    }),
    onConfirmSetup: async () => ["ABCD-EFGH-IJKL-MNOP", "QRST-UVWX-YZ23-4567"],
    onSetupDone: () => {},
    onCancel: () => {},
  },
};
export default meta;
type Story = StoryObj<typeof SecondFactorSignIn>;

export const Code: Story = { args: { setupRequired: false } };
export const RequiredSetup: Story = { args: { setupRequired: true } };
