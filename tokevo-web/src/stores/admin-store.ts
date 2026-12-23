import { useAuth } from "@/stores/auth-store";
import { usePlatformRbacStore } from "@/stores/platform-rbac-store";

// Keeps the cached permissions (platform-rbac-store) of every open tab in step
// with changes made in this one, and with changes made elsewhere while a tab
// was in the background.
const INVALIDATE_KEY = "admin-storage-invalidated-at";
/** Returning to a tab reads the permissions again at most this often. */
const FOCUS_INTERVAL_MS = 60_000;

function revalidate(): void {
  if (useAuth.getState().isAuthenticated) void usePlatformRbacStore.getState().revalidate();
}

// notifyAdminWriteOccurred must be called from any code path that writes
// through the centralized RBAC engine. It reads the caller's permissions again
// here and, through the `storage` event, in every other open tab.
export function notifyAdminWriteOccurred(): void {
  revalidate();
  try {
    window.localStorage.setItem(INVALIDATE_KEY, String(Date.now()));
  } catch {
    // Without storage only this tab is told.
  }
}

if (typeof window !== "undefined") {
  document.addEventListener("visibilitychange", () => {
    // A revoked session surfaces here too: its 401 ends the session.
    if (!document.hidden && Date.now() - (usePlatformRbacStore.getState().lastCheckedAt ?? 0) >= FOCUS_INTERVAL_MS) revalidate();
  });
  window.addEventListener("storage", (event) => {
    if (event.key === INVALIDATE_KEY) revalidate();
  });
}
