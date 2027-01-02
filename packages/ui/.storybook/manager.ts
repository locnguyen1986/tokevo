import { addons } from "storybook/manager-api";
import { create } from "storybook/theming";

const tokevoTheme = create({
  base: "light",

  brandTitle: "Tokevo Design System",
  brandUrl: "https://github.com/locnguyen1986/tokevo",
  brandTarget: "_blank",

  colorPrimary: "#8A1F66",
  colorSecondary: "#8A1F66",

  appBg: "#FBF8FB",
  appContentBg: "#FFFFFF",
  appPreviewBg: "#FBF8FB",
  appBorderColor: "rgba(29, 10, 23, 0.08)",
  appBorderRadius: 8,

  textColor: "#1D0A17",
  textInverseColor: "#FFFFFF",
  textMutedColor: "#665562",

  barTextColor: "#665562",
  barSelectedColor: "#8A1F66",
  barHoverColor: "#8A1F66",
  barBg: "#FFFFFF",

  inputBg: "#FFFFFF",
  inputBorder: "rgba(29, 10, 23, 0.12)",
  inputTextColor: "#1D0A17",
  inputBorderRadius: 6,

  buttonBg: "#FFFFFF",
  buttonBorder: "rgba(29, 10, 23, 0.10)",
  booleanBg: "rgba(29, 10, 23, 0.06)",
  booleanSelectedBg: "#8A1F66",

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
