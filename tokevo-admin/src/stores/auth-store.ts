import { configureSession } from "@tokevo/session/config";
import { ROUTE } from "@/constants";
import { resetIdentityScopedStores } from "@/stores/identity-reset";

export const adminCallbackUri = () => `${window.location.origin}${ROUTE.AUTH_CALLBACK}`;

configureSession({ onIdentityChange: resetIdentityScopedStores, callbackUri: adminCallbackUri });

export { useAuth } from "@tokevo/session/auth-store";
