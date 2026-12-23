import type { Meta, StoryObj } from "@storybook/react";

import { Card, CardDescription, CardHeader, CardTitle } from "./card";

const meta: Meta = {
  title: "Foundations/Utilities",
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component: "Utility classes from `tokens.css` that a caller puts on any element through `className`.",
      },
    },
  },
};

export default meta;
type Story = StoryObj;

// `text-eyebrow` typography utility across multiple surfaces.
// Use for above-headline small-caps section labels.
export const TextEyebrow: Story = {
  render: () => (
    <div className="space-y-6">
      <div>
        <p className="text-eyebrow mb-1">Account settings</p>
        <h3 className="text-base font-semibold">Profile</h3>
        <p className="text-muted-foreground text-sm">
          Standard "eyebrow" above a heading on a settings page.
        </p>
      </div>

      <Card className="w-72">
        <CardHeader>
          <CardTitle className="text-eyebrow">Robot status</CardTitle>
          <CardDescription>
            Card titles can opt into the eyebrow treatment for dense
            operator-console aesthetics.
          </CardDescription>
        </CardHeader>
      </Card>

      <div className="flex gap-6 text-sm">
        <span className="text-eyebrow">Sidebar group label</span>
        <span className="text-eyebrow">Table section</span>
        <span className="text-eyebrow">Empty state</span>
      </div>
    </div>
  ),
};
