import { create } from "zustand";
import { persist } from "zustand/middleware";
import { decodeJWT, extractUserFromTokens, isSelfIssuedSession, refreshKeycloakToken, refreshLocalToken, TokenRefreshError } from "@/lib/oauth";
import { withSessionRefreshLock } from "@/lib/session-refresh-lock";
import { fetchJsonWithAuth, registerAuthStore } from "@/lib/api-client";
import { getAuthConfig } from "@/services/auth-config-service";
import { resetIdentityScopedStores } from "@/stores/organization-admin-reset";
import { hasSeenOrganizationWelcome, rememberOrganizationWelcome } from "@/lib/organization-welcome-memory";

declare const TOKEVO_API_BASE_URL: string;

const SESSION_KEY = "auth-storage";
/** How long to wait before asking again when the server could not answer a refresh. */
const REFRESH_RETRY_MS = 30_000;
/** How long signing out waits for a running refresh, so that the new token is the one revoked. */
const LOGOUT_WAIT_MS = 3_000;

let refreshTimer: ReturnType<typeof setTimeout> | null = null;
let runningRefresh: Promise<void> | null = null;

function cancelRefresh() {
  if (refreshTimer) clearTimeout(refreshTimer);
  refreshTimer = null;
}

function refreshIn(ms: number) {
  cancelRefresh();
  refreshTimer = setTimeout(() => {
    useAuth.getState().refreshAccessToken().catch(() => {});
  }, Math.max(0, ms));
}

/** Schedule a proactive token refresh 2 minutes before the access token expires. */
function scheduleProactiveRefresh(accessToken: string) {
  cancelRefresh();
  try {
    const exp = decodeJWT(accessToken).exp as number | undefined;
    if (!exp) return;
    refreshIn(exp * 1000 - Date.now() - 2 * 60 * 1000);
  } catch {
    // Ignore decode errors — reactive refresh still works as fallback
  }
}

type StoredSession = Pick<AuthState, "user" | "isAuthenticated" | "accessToken" | "refreshToken">;

const SIGNED_OUT = {
  user: null,
  isAuthenticated: false,
  accessToken: null,
  refreshToken: null,
  isImpersonating: false,
  originalAdmin: null,
} as const;

/** The session every tab shares, or null when storage has none or cannot be read. */
function storedSession(): StoredSession | null {
  try {
    const raw = localStorage.getItem(SESSION_KEY);
    return raw ? ((JSON.parse(raw) as { state?: StoredSession }).state ?? null) : null;
  } catch {
    return null;
  }
}

/** Takes over what another tab stored: newer tokens, another person, or a sign-out. */
function adoptStoredSession() {
  const stored = storedSession();
  const current = useAuth.getState();
  if (!stored || (stored.accessToken === current.accessToken && stored.refreshToken === current.refreshToken)) return;
  if (stored.user?.id !== current.user?.id) resetIdentityScopedStores();
  if (!stored.accessToken) cancelRefresh();
  void useAuth.persist.rehydrate();
}

function endSession() {
  cancelRefresh();
  resetIdentityScopedStores();
  useAuth.setState(SIGNED_OUT);
}

async function refreshSession(startedWith: string): Promise<void> {
  // The lock is shared by all tabs: the one before may have refreshed already.
  adoptStoredSession();
  const { refreshToken, accessToken } = useAuth.getState();
  if (refreshToken !== startedWith) return;
  // The answer belongs to the session that asked. Signing out or in meanwhile makes it void.
  const isCurrent = () => useAuth.getState().refreshToken === startedWith;
  try {
    // The session's own token decides where it refreshes: one deployment can
    // hold Keycloak sessions and Tokevo-issued ones (emailed-code sign-in) at
    // the same time.
    const selfIssued = isSelfIssuedSession(accessToken) ?? (await getAuthConfig()).auth_mode === "preview_local";
    const data = selfIssued ? await refreshLocalToken(startedWith) : await refreshKeycloakToken(startedWith);
    if (!isCurrent()) return;
    useAuth.setState({ accessToken: data.access_token, refreshToken: data.refresh_token });
    scheduleProactiveRefresh(data.access_token);
  } catch (error) {
    if (!isCurrent()) return;
    if (!(error instanceof TokenRefreshError && error.refused)) {
      // Offline, a restart or a rate limit says nothing about the session.
      refreshIn(REFRESH_RETRY_MS);
      throw error;
    }
    adoptStoredSession();
    if (!isCurrent()) return;
    endSession();
    throw error;
  }
}

interface OriginalAdminSession {
  user: User;
  accessToken: string;
  refreshToken: string;
}

interface AuthState {
  showOrganizationWelcome: boolean;
  dismissOrganizationWelcome: () => void;
  user: User | null;
  isAuthenticated: boolean;
  accessToken: string | null;
  refreshToken: string | null;
  isImpersonating: boolean;
  originalAdmin: OriginalAdminSession | null;
  login: (user: User) => void;
  loginWithOAuth: (tokens: OAuthTokenResponse) => void;
  logout: () => Promise<void>;
  /**
   * Renews the session, once for all tabs. Resolves when there is nothing left
   * to renew, which can also mean that another person signed in meanwhile.
   * Rejects when the server refused the token (the session has ended) or could
   * not be asked (the session is kept, and it is tried again).
   */
  refreshAccessToken: () => Promise<void>;
  startImpersonation: (tokens: { access_token: string; refresh_token: string }, targetUser: { id: string; email?: string; name?: string; picture?: string }) => void;
  stopImpersonation: () => void;
}

export const useAuth = create<AuthState>()(
  persist(
    (set, get) => ({
      showOrganizationWelcome: false,
      dismissOrganizationWelcome: () => {
        rememberOrganizationWelcome(get().user?.id);
        set({ showOrganizationWelcome: false });
      },
      user: null,
      isAuthenticated: false,
      accessToken: null,
      refreshToken: null,
      isImpersonating: false,
      originalAdmin: null,
      login: (user) => set({ user, isAuthenticated: true }),
      loginWithOAuth: (tokens) => {
        const userData = extractUserFromTokens(tokens);
        resetIdentityScopedStores();
        set({
          // Only the first sign-in on this device asks; afterwards the
          // remembered active organization opens directly.
          showOrganizationWelcome: !hasSeenOrganizationWelcome(userData.id),
          user: {
            id: userData.id,
            name: userData.name,
            email: userData.email,
            avatar: userData.avatar,
            pro: userData.pro,
          },
          isAuthenticated: true,
          accessToken: userData.accessToken,
          refreshToken: userData.refreshToken,
        });
        scheduleProactiveRefresh(userData.accessToken);
      },
      logout: async () => {
        set({ showOrganizationWelcome: false });
        cancelRefresh();
        if (runningRefresh) {
          await Promise.race([
            runningRefresh.catch(() => {}),
            new Promise((resolve) => setTimeout(resolve, LOGOUT_WAIT_MS)),
          ]);
        }
        const { refreshToken } = get();
        try {
          if (refreshToken) {
            await fetchJsonWithAuth<{ status: string }>(
              `${TOKEVO_API_BASE_URL}auth/logout`,
              {
                method: "POST",
                body: JSON.stringify({ refresh_token: refreshToken }),
                // Refreshing here would replace the token being revoked.
                skipAuthRefresh: true,
              },
            );
          }
        } catch {
          // Always clear local state, even if the API call failed
        }
        endSession();
      },
      refreshAccessToken: () => {
        const { refreshToken } = get();
        if (!refreshToken) {
          endSession();
          return Promise.reject(new Error("No refresh token available"));
        }
        const run = withSessionRefreshLock(() => refreshSession(refreshToken)).finally(() => {
          if (runningRefresh === run) runningRefresh = null;
        });
        runningRefresh = run;
        return run;
      },
      startImpersonation: (tokens, targetUser) => {
        const state = get();
        if (!state.user || !state.accessToken || !state.refreshToken) {
          return;
        }

        set({
          showOrganizationWelcome: false,
          originalAdmin: {
            user: state.user,
            accessToken: state.accessToken,
            refreshToken: state.refreshToken,
          },
          user: {
            id: targetUser.id,
            name: targetUser.name ?? "",
            email: targetUser.email ?? "",
            avatar: targetUser.picture,
            pro: false,
          },
          accessToken: tokens.access_token,
          refreshToken: tokens.refresh_token,
          isImpersonating: true,
        });
        // Identity changed without a page load: drop every cache keyed to the
        // previous one. Otherwise the org switcher lists the impersonator's
        // organizations and the Members page derives "can I edit this" from
        // their role rather than the owner's — the impersonated owner lands on
        // a read-only view of the org they own.
        void resetIdentityScopedStores();
      },
      stopImpersonation: () => {
        const state = get();
        if (!state.originalAdmin) {
          return;
        }

        set({
          user: state.originalAdmin.user,
          accessToken: state.originalAdmin.accessToken,
          refreshToken: state.originalAdmin.refreshToken,
          isImpersonating: false,
          originalAdmin: null,
        });
        // Same reason as startImpersonation, in the other direction: the
        // operator must not come back holding the impersonated org's caches.
        void resetIdentityScopedStores();
      },
    }),
    {
      name: SESSION_KEY,
      onRehydrateStorage: () => (state) => {
        if (state?.accessToken && state.isAuthenticated) {
          scheduleProactiveRefresh(state.accessToken);
        }
      },
    },
  ),
);

// Another tab refreshed, signed in or signed out.
if (typeof window !== "undefined") {
  window.addEventListener("storage", (event) => {
    if (event.key === SESSION_KEY) adoptStoredSession();
  });
}

// The API client reads the session through this store; see registerAuthStore.
registerAuthStore(useAuth);
