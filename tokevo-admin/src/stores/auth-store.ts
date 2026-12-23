import { configureSession } from "@tokevo/session/config";
import { ROUTE } from "@/constants";
import { resetIdentityScopedStores } from "@/stores/identity-reset";

/**
 * The callback this console is sent back to, from the origin it is served from.
 * It is not the deployment's `oauth_redirect_uri`: that one is the customer
 * app's, and using it completes the sign-in on the wrong origin, which leaves
 * the console signed out. The address must be registered in Keycloak and in
 * `OAUTH_REDIRECT_URIS_EXTRA`; both refuse any other.
 */
export const adminCallbackUri = () => `${window.location.origin}${ROUTE.AUTH_CALLBACK}`;

configureSession({ onIdentityChange: resetIdentityScopedStores, callbackUri: adminCallbackUri });

export { useAuth } from "@tokevo/session/auth-store";
