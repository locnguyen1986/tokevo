import { useAdminStore } from "@/stores/admin-store";
import { useCatalogAdminStore } from "@/stores/catalog-admin-store";
import { usePlatformRbacStore } from "@/stores/platform-rbac-store";

export function resetIdentityScopedStores(): void {
  useAdminStore.getState().clearAdminStatus();
  usePlatformRbacStore.getState().reset();
  useCatalogAdminStore.getState().reset();
}
