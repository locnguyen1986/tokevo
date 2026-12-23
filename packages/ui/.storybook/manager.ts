import { addons } from "storybook/manager-api";
import { create } from "storybook/theming";

const tokevoTheme = create({
  base: "light",

  brandTitle: "Tokevo Design System",
  brandUrl: "https://github.com/locnguyen1986/tokevo",
  brandTarget: "_blank",

  colorPrimary: "#FF5C00",
  colorSecondary: "#FF5C00",

  appBg: "#FFFDF5",
  appContentBg: "#FFFFFF",
  appPreviewBg: "#FFFDF5",
  appBorderColor: "rgba(31, 29, 24, 0.08)",
  appBorderRadius: 8,

  textColor: "#1f1d18",
  textInverseColor: "#FFFFFF",
  textMutedColor: "#6a6659",

  barTextColor: "#6a6659",
  barSelectedColor: "#FF5C00",
  barHoverColor: "#FF5C00",
  barBg: "#FFFFFF",

  inputBg: "#FFFFFF",
  inputBorder: "rgba(31, 29, 24, 0.12)",
  inputTextColor: "#1f1d18",
  inputBorderRadius: 6,

  buttonBg: "#FFFFFF",
  buttonBorder: "rgba(31, 29, 24, 0.10)",
  booleanBg: "rgba(31, 29, 24, 0.06)",
  booleanSelectedBg: "#FF5C00",

  fontBase:
    '"Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
  fontCode:
    '"SF Mono", "JetBrains Mono", ui-monospace, SFMono-Regular, monospace',
});

addons.setConfig({
  theme: tokevoTheme,
  sidebar: {
    showRoots: true,
  },
  toolbar: {
    title: { hidden: false },
    zoom: { hidden: false },
    eject: { hidden: false },
    copy: { hidden: false },
    fullscreen: { hidden: false },
  },
});
