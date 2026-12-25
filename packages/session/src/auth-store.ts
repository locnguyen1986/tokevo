import { create } from "zustand";
import { persist } from "zustand/middleware";
import { decodeJWT, extractUserFromTokens, isSelfIssuedSession, refreshKeycloakToken, refreshLocalToken, TokenRefreshError } from "./oauth";
import { withSessionRefreshLock } from "./refresh-lock";
import { fetchJsonWithAuth, ImpersonationEndedError, registerAuthStore } from "./api-client";
import { getAuthConfig } from "./auth-config";
import { sessionConfig } from "./config";
import type { OAuthTokenResponse, User } from "./types";

declare const TOKEVO_API_BASE_URL: string;

const SESSION_KEY = "auth-storage";
const REFRESH_RETRY_MS = 30_000;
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

function scheduleProactiveRefresh(accessToken: string) {
  cancelRefresh();
  try {
    const exp = decodeJWT(accessToken).exp as number | undefined;
    if (!exp) return;
    refreshIn(exp * 1000 - Date.now() - 2 * 60 * 1000);
  } catch {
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

function storedSession(): StoredSession | null {
  try {
    const raw = localStorage.getItem(SESSION_KEY);
    return raw ? ((JSON.parse(raw) as { state?: StoredSession }).state ?? null) : null;
  } catch {
    return null;
  }
}

function adoptStoredSession() {
  const stored = storedSession();
  const current = useAuth.getState();
  if (!stored || (stored.accessToken === current.accessToken && stored.refreshToken === current.refreshToken)) return;
  if (stored.user?.id !== current.user?.id) sessionConfig().onIdentityChange();
  if (!stored.accessToken) cancelRefresh();
  void useAuth.persist.rehydrate();
}

function endSession() {
  cancelRefresh();
  sessionConfig().onIdentityChange();
  useAuth.setState(SIGNED_OUT);
}

async function refreshSession(startedWith: string): Promise<void> {
  adoptStoredSession();
  const { refreshToken, accessToken } = useAuth.getState();
  if (refreshToken !== startedWith) return;
  const isCurrent = () => useAuth.getState().refreshToken === startedWith;
  try {
    const selfIssued = isSelfIssuedSession(accessToken) ?? (await getAuthConfig()).auth_mode === "preview_local";
    const data = selfIssued ? await refreshLocalToken(startedWith) : await refreshKeycloakToken(startedWith);
    if (!isCurrent()) return;
    useAuth.setState({ accessToken: data.access_token, refreshToken: data.refresh_token });
    scheduleProactiveRefresh(data.access_token);
  } catch (error) {
    if (!isCurrent()) return;
    if (!(error instanceof TokenRefreshError && error.refused)) {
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
  user: User | null;
  isAuthenticated: boolean;
  accessToken: string | null;
  refreshToken: string | null;
  isImpersonating: boolean;
  originalAdmin: OriginalAdminSession | null;
  loginWithOAuth: (tokens: OAuthTokenResponse) => void;
  logout: () => Promise<void>;
  refreshAccessToken: () => Promise<void>;
  startImpersonation: (tokens: { access_token: string }, targetUser: { id: string; email?: string; name?: string; picture?: string }) => void;
  stopImpersonation: () => void;
}

export const useAuth = create<AuthState>()(
  persist(
    (set, get) => ({
      user: null,
      isAuthenticated: false,
      accessToken: null,
      refreshToken: null,
      isImpersonating: false,
      originalAdmin: null,
      loginWithOAuth: (tokens) => {
        const userData = extractUserFromTokens(tokens);
        sessionConfig().onIdentityChange();
        set({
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
          isImpersonating: false,
          originalAdmin: null,
        });
        scheduleProactiveRefresh(userData.accessToken);
        sessionConfig().onSignIn?.(userData.id);
      },
      logout: async () => {
        cancelRefresh();
        if (runningRefresh) {
          await Promise.race([
            runningRefresh.catch(() => {}),
            new Promise((resolve) => setTimeout(resolve, LOGOUT_WAIT_MS)),
          ]);
        }
        const refreshToken = get().refreshToken ?? get().originalAdmin?.refreshToken;
        try {
          if (refreshToken) {
            await fetchJsonWithAuth<{ status: string }>(
              `${TOKEVO_API_BASE_URL}auth/logout`,
              {
                method: "POST",
                body: JSON.stringify({ refresh_token: refreshToken }),
                skipAuthRefresh: true,
              },
            );
          }
        } catch {
        }
        endSession();
      },
      refreshAccessToken: () => {
        if (get().isImpersonating && get().originalAdmin) {
          get().stopImpersonation();
          return Promise.reject(new ImpersonationEndedError());
        }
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
          refreshToken: null,
          isImpersonating: true,
        });
        scheduleProactiveRefresh(tokens.access_token);
        sessionConfig().onIdentityChange();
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
        scheduleProactiveRefresh(state.originalAdmin.accessToken);
        sessionConfig().onIdentityChange();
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

registerAuthStore(useAuth);

if (typeof window !== "undefined") {
  window.addEventListener("storage", (event) => {
    if (event.key === SESSION_KEY) adoptStoredSession();
  });
}
