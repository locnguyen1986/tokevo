import { configureSession } from "@tokevo/session/config";
import { resetIdentityScopedStores } from "@/stores/organization-admin-reset";
import { useOrganizationWelcomeStore } from "@/stores/organization-welcome-store";

configureSession({
  onIdentityChange: resetIdentityScopedStores,
  onSignIn: (userId) => useOrganizationWelcomeStore.getState().ask(userId),
});

export { useAuth } from "@tokevo/session/auth-store";
