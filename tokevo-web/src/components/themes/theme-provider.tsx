import type { ReactNode } from "react";
import { ThemeProvider as TokevoThemeProvider, useTheme } from "@tokevo/ui";

import { LOCAL_STORAGE_KEY } from "@/constants";

export function ThemeProvider({ children, forcedTheme }: { children: ReactNode; forcedTheme?: "light" | "dark" }) {
  return (
    <TokevoThemeProvider
      storageKey={LOCAL_STORAGE_KEY.THEME}
      forcedTheme={forcedTheme}
      legacyValues={{ "high-contrast": "dark", sepia: "light", forest: "light" }}
    >
      {children}
    </TokevoThemeProvider>
  );
}

export { useTheme };
