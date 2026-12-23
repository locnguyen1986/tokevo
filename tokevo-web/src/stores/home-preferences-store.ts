import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

interface HomePreferencesState {
  setupDismissed: Record<string, true>;
  noticesSnoozed: Record<string, string>;
  dismissSetup: (orgId: number) => void;
  snoozeNotice: (key: string, now?: Date) => void;
}

const NOTICE_SNOOZE_MS = 24 * 60 * 60 * 1000;

export const useHomePreferences = create<HomePreferencesState>()(
  persist(
    (set) => ({
      setupDismissed: {},
      noticesSnoozed: {},
      dismissSetup: (orgId) =>
        set((s) => ({ setupDismissed: { ...s.setupDismissed, [String(orgId)]: true } })),
      snoozeNotice: (key, now = new Date()) =>
        set((s) => ({ noticesSnoozed: { ...s.noticesSnoozed, [key]: now.toISOString() } })),
    }),
    {
      name: "home-preferences-storage",
      storage: createJSONStorage(() => localStorage),
      partialize: (s) => ({ setupDismissed: s.setupDismissed, noticesSnoozed: s.noticesSnoozed }),
    },
  ),
);

export function noticeSnoozed(snoozed: Record<string, string>, key: string, now: Date = new Date()): boolean {
  const at = snoozed[key];
  if (!at) return false;
  const t = Date.parse(at);
  return Number.isFinite(t) && now.getTime() - t < NOTICE_SNOOZE_MS;
}
