import type { Meta, StoryObj } from "@storybook/react";

import { BrandLogo } from "./brand-logo";

const meta: Meta<typeof BrandLogo> = {
  title: "Components/BrandLogo",
  component: BrandLogo,
  parameters: { layout: "padded" },
  tags: ["autodocs"],
};

export default meta;
type Story = StoryObj<typeof BrandLogo>;

export const Default: Story = {
  render: () => <BrandLogo />,
};

export const WithProduct: Story = {
  render: () => <BrandLogo product="Admin" />,
};

export const MarkOnly: Story = {
  render: () => <BrandLogo wordmark={null} size="lg" />,
};

export const Sizes: Story = {
  render: () => (
    <div className="flex flex-col gap-4">
      <BrandLogo size="sm" />
      <BrandLogo size="md" />
      <BrandLogo size="lg" />
    </div>
  ),
};
