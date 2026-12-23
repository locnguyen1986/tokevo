import { useEffect } from "react";

import { usePlatformRbacStore } from "@/stores/platform-rbac-store";
import { useAuth } from "@/stores/auth-store";

// SidebarAccessLoader renders nothing. It loads the permission snapshot that
// the rail filters its items against.
export function SidebarAccessLoader() {
  const isLoggedIn = useAuth((state) => !!state.user);
  const loadPlatformAccess = usePlatformRbacStore((s) => s.loadPlatformAccess);
  const resetPlatformAccess = usePlatformRbacStore((s) => s.reset);

  useEffect(() => {
    if (isLoggedIn) void loadPlatformAccess();
    else resetPlatformAccess();
  }, [isLoggedIn, loadPlatformAccess, resetPlatformAccess]);

  return null;
}
