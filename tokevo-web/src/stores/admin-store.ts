import { useAuth } from "@/stores/auth-store";
import { usePlatformRbacStore } from "@/stores/platform-rbac-store";

const INVALIDATE_KEY = "admin-storage-invalidated-at";
const FOCUS_INTERVAL_MS = 60_000;

function revalidate(): void {
  if (useAuth.getState().isAuthenticated) void usePlatformRbacStore.getState().revalidate();
}

export function notifyAdminWriteOccurred(): void {
  revalidate();
  try {
    window.localStorage.setItem(INVALIDATE_KEY, String(Date.now()));
  } catch {
  }
}

if (typeof window !== "undefined") {
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && Date.now() - (usePlatformRbacStore.getState().lastCheckedAt ?? 0) >= FOCUS_INTERVAL_MS) revalidate();
  });
  window.addEventListener("storage", (event) => {
    if (event.key === INVALIDATE_KEY) revalidate();
  });
}
