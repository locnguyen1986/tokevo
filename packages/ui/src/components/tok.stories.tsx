import type { Meta, StoryObj } from "@storybook/react";

import { TOK_STATES } from "../tok/pose";
import { Tok } from "./tok";

const meta: Meta<typeof Tok> = {
  title: "Components/Tok",
  component: Tok,
  parameters: { layout: "padded" },
  tags: ["autodocs"],
};

export default meta;
type Story = StoryObj<typeof Tok>;

export const Default: Story = { args: { state: "idle" } };

export const States: Story = {
  render: () => (
    <div className="flex flex-wrap gap-12 pt-12">
      {TOK_STATES.map((state) => (
        <figure key={state} className="space-y-2 text-center text-sm">
          <Tok state={state} level={0.5} />
          <figcaption>{state}</figcaption>
        </figure>
      ))}
    </div>
  ),
};
