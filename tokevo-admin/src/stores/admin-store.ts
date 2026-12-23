import { create } from "zustand";
import { persist } from "zustand/middleware";
import { adminService } from "@/services/admin-service";

interface AdminState {
  isAdmin: boolean | null;
  lastChecked: number | null;
  checkAdminStatus: (forceCheck?: boolean) => Promise<boolean>;
  clearAdminStatus: () => void;
}

const CACHE_DURATION = 15 * 1000;

const INVALIDATE_KEY = "admin-storage-invalidated-at";

let running: Promise<boolean> | null = null;

export const useAdminStore = create<AdminState>()(
  persist(
    (set, get) => ({
      isAdmin: null,
      lastChecked: null,

      checkAdminStatus: (forceCheck = false) => {
        if (running) return running;

        const { isAdmin, lastChecked } = get();
        if (
          !forceCheck &&
          isAdmin !== null &&
          lastChecked &&
          Date.now() - lastChecked < CACHE_DURATION
        ) {
          return Promise.resolve(isAdmin);
        }

        const run: Promise<boolean> = adminService
          .checkIsAdmin()
          .then((result) => {
            if (running === run) set({ isAdmin: result, lastChecked: Date.now() });
            return result;
          })
          .finally(() => {
            if (running === run) running = null;
          });
        running = run;
        return run;
      },

      clearAdminStatus: () => {
        running = null;
        set({ isAdmin: null, lastChecked: null });
      },
    }),
    {
      name: "admin-storage",
      partialize: (state) => ({
        isAdmin: state.isAdmin,
        lastChecked: state.lastChecked,
      }),
    },
  ),
);

export function notifyAdminWriteOccurred(): void {
  useAdminStore.getState().clearAdminStatus();
  if (typeof window !== "undefined") {
    try {
      window.localStorage.setItem(INVALIDATE_KEY, String(Date.now()));
    } catch {
    }
  }
}

let invalidatorsInstalled = false;
function installAdminStatusInvalidators(): void {
  if (invalidatorsInstalled || typeof window === "undefined") return;
  invalidatorsInstalled = true;

  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) {
      useAdminStore.getState().checkAdminStatus().catch(() => {});
    }
  });

  window.addEventListener("storage", (event) => {
    if (event.key === INVALIDATE_KEY) {
      const store = useAdminStore.getState();
      store.clearAdminStatus();
      store.checkAdminStatus(true).catch(() => {});
    }
  });
}

installAdminStatusInvalidators();
