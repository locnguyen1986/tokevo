import type { Preview } from "@storybook/react";
import { withThemeByClassName } from "@storybook/addon-themes";
import "./storybook.css";

const preview: Preview = {
  parameters: {
    backgrounds: {
      default: "light",
      values: [
        { name: "light", value: "oklch(0.993 0.008 88)" },
        { name: "dark", value: "#0c0b09" },
      ],
    },
    controls: {
      matchers: {
        color: /(background|color)$/i,
        date: /Date$/i,
      },
    },
    // `test: "error"` makes `test-storybook` fail on any axe violation, colour
    // contrast included; "todo" reports without failing and "off" disables it.
    // No workflow runs that command, so run it before changing this package.
    a11y: {
      test: "error",
    },
  },
  decorators: [
    withThemeByClassName({
      themes: {
        light: "",
        dark: "dark",
      },
      defaultTheme: "light",
      parentSelector: "html",
    }),
  ],
};

export default preview;
