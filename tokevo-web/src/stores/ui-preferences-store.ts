import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

export type DetailMode = "simple" | "advanced";

interface UIPreferencesState {
  detailMode: DetailMode;
  setDetailMode: (mode: DetailMode) => void;
  toggleDetailMode: () => void;
}

export const useUIPreferences = create<UIPreferencesState>()(
  persist(
    (set) => ({
      detailMode: "simple",
      setDetailMode: (mode) => set({ detailMode: mode }),
      toggleDetailMode: () =>
        set((state) => ({ detailMode: state.detailMode === "simple" ? "advanced" : "simple" })),
    }),
    {
      name: "ui-preferences-storage",
      storage: createJSONStorage(() => localStorage),
      partialize: (state) => ({ detailMode: state.detailMode }),
    },
  ),
);

export function useAdvanced(): boolean {
  return useUIPreferences((s) => s.detailMode === "advanced");
}
