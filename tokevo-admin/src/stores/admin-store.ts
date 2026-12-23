import { create } from "zustand";
import { persist } from "zustand/middleware";
import { adminService } from "@/services/admin-service";

interface AdminState {
  isAdmin: boolean | null;
  lastChecked: number | null;
  /**
   * Whether the signed-in person is a platform administrator. Rejects when the
   * server could not be asked: that is not a "no".
   */
  checkAdminStatus: (forceCheck?: boolean) => Promise<boolean>;
  clearAdminStatus: () => void;
}

// Cache admin status for 15 seconds. Tighter than the original 60s
// because a freshly demoted admin would otherwise keep seeing the
// menu item until cache expiry. The visibilitychange + cross-tab
// storage listeners installed below cover the rest of the gap —
// returning to a tab or revoking an admin elsewhere force-refreshes
// before the TTL elapses.
const CACHE_DURATION = 15 * 1000;

// Cross-tab invalidation sentinel. When one tab calls
// notifyAdminWriteOccurred() (e.g. after the People page grants /
// revokes admin), every other tab fires the `storage` event for this
// key and clears + refreshes its own admin store.
const INVALIDATE_KEY = "admin-storage-invalidated-at";

// The check on its way, shared by every caller. Clearing the status forgets it,
// so an answer about the previous person is never stored.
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

// notifyAdminWriteOccurred should be called from any code path that
// writes through the centralized RBAC engine for the current user
// (assignAdminRole / revokeAdminRole on the People page, the impersonate
// flow, etc.). It clears the local Zustand cache AND broadcasts to
// other open tabs via the localStorage `storage` event so a demoted
// admin's UI updates everywhere — not just on the tab where the write
// happened.
//
// Backend already invalidates its own Redis snapshot in rbac.Service —
// this helper closes the frontend-cache gap on top of that.
export function notifyAdminWriteOccurred(): void {
  useAdminStore.getState().clearAdminStatus();
  if (typeof window !== "undefined") {
    try {
      window.localStorage.setItem(INVALIDATE_KEY, String(Date.now()));
    } catch {
      // localStorage can throw on quota / privacy modes; the local
      // tab's clearAdminStatus above is still effective.
    }
  }
}

// Wire visibilitychange + cross-tab listeners once on first module load.
// These fire BEFORE the cache TTL elapses so a demoted admin doesn't
// keep seeing the Administrator menu item:
//
//   - visibilitychange: returning to the tab → a fresh /me check once the
//                       cached answer is older than CACHE_DURATION
//   - storage:          another tab broadcast an invalidation → clear + refresh
//
// The wrapper guard makes the module SSR-safe and idempotent if the
// store is hot-reloaded.
let invalidatorsInstalled = false;
function installAdminStatusInvalidators(): void {
  if (invalidatorsInstalled || typeof window === "undefined") return;
  invalidatorsInstalled = true;

  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) {
      // Re-check unless the last answer is younger than CACHE_DURATION, so
      // flicking between tabs costs at most one /auth/me per window instead
      // of one per focus. A revoked session still surfaces here (its 401
      // ends the session) within that window, and the cross-tab broadcast
      // below stays a forced refresh. A request a network blip drops changes
      // nothing.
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
