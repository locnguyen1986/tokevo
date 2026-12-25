import {
  createRootRoute,
  redirect,
  Outlet,
  useLocation,
  useRouter,
} from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { Dialog, DialogContent } from "@tokevo/ui";
import { OrganizationSetup, OrganizationWelcome } from "@/components/organization-welcome";
import { bootstrapLogin, bootstrapWarning, hasCompletedBootstrap, isExcludedBootstrap, adoptBootstrap, recallBootstrap, rememberBootstrap } from "@/lib/post-login";
import { LoginForm } from "@/components/form/login";
import { InviteRequestForm } from "@/components/form/invite-request";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";
import { ThemeProvider } from "@/components/themes/theme-provider";
import { Toaster } from "@tokevo/ui";
import {
  URL_PARAM,
  URL_PARAM_VALUE,
} from "@/constants";
import { previewLogin } from "@tokevo/session/oauth";
import { isInternalPath } from "@tokevo/session/redirects";
import { accessAfterFailure, isPlatformAdminPath, type AccessResult } from "@/lib/admin-route-guard";
import { legacyRedirect } from "@/lib/legacy-redirects";
import { loginReturnTarget } from "@/lib/mcp-consent-redirect";
import { userManagementService } from "@/services/admin-service";
import { invitedAccount, needsNoSignIn } from "@/services/invite-service";
import { getAuthConfig } from "@tokevo/session/auth-config";
import { Button } from "@tokevo/ui";
import {
  LogOut,
  Shield,
} from "lucide-react";

function AccessDenied({ onLogout, onRetry }: { onLogout: () => void; onRetry: () => void }) {
  return (
    <div className="min-h-screen flex items-center justify-center bg-background">
      <div className="text-center max-w-md p-8">
        <div className="rounded-full bg-destructive/10 p-4 w-20 h-20 mx-auto mb-6 flex items-center justify-center">
          <Shield className="w-10 h-10 text-destructive" />
        </div>
        <h1 className="text-2xl font-bold mb-2">Could not load your account</h1>
        <p className="text-muted-foreground mb-6">
          Your session could not be verified. Retry, or sign in again if your session has expired.
        </p>
        <Button onClick={onRetry} className="mr-2">Retry</Button>
        <Button onClick={onLogout} variant="outline" className="gap-2">
          <LogOut className="w-4 h-4" />
          Sign Out
        </Button>
      </div>
    </div>
  );
}

function RootLayout() {
  const location = useLocation();
  const router = useRouter();
  const accessToken = useAuth((state) => state.accessToken);
  const isAuthenticated = useAuth((state) => state.isAuthenticated);
  const user = useAuth((state) => state.user);
  const logout = useAuth((state) => state.logout);
  const loginWithOAuth = useAuth((state) => state.loginWithOAuth);
  const [accessResult, setAccessResult] = useState<AccessResult | null>(null);
  const [accessRetry, setAccessRetry] = useState(0);
  const accessIdentity = String(user?.id ?? "");
  const hasAccess = accessResult?.identity === accessIdentity && accessResult.token === accessToken ? accessResult.allowed : null;
  const [authMode, setAuthMode] = useState<"oauth" | "preview_local" | null>(null);
  const [previewBootstrap, setPreviewBootstrap] = useState<
    "idle" | "pending" | "failed"
  >("idle");
  const previewBootstrapStartedRef = useRef(false);
  const [repairPending, setRepairPending] = useState<string | null>(null);
  const [repairError, setRepairError] = useState<{ token: string; message: string } | null>(null);
  const repairRun = useRef(0);
  const needsAuthConfig = !isAuthenticated
    || new URLSearchParams(location.searchStr).get(URL_PARAM.MODAL) === URL_PARAM_VALUE.LOGIN;
  useEffect(() => {
    if (!needsAuthConfig) return;
    let cancelled = false;

    void getAuthConfig()
      .then((cfg) => {
        if (!cancelled) {
          setAuthMode(cfg.auth_mode);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setAuthMode("oauth");
        }
      });

    return () => {
      cancelled = true;
    };
  }, [needsAuthConfig]);

  useEffect(() => {
    if (authMode !== "preview_local") {
      return;
    }
    if (isAuthenticated || previewBootstrapStartedRef.current) {
      return;
    }

    previewBootstrapStartedRef.current = true;
    setPreviewBootstrap("pending");
    void previewLogin()
      .then(async (tokens) => {
        await bootstrapLogin(tokens.access_token, { returnTo: window.location.pathname + window.location.search });
        loginWithOAuth(tokens);
        setPreviewBootstrap("idle");
      })
      .catch(() => {
        previewBootstrapStartedRef.current = false;
        setPreviewBootstrap("failed");
      });
  }, [authMode, isAuthenticated, loginWithOAuth]);

  const isProtectedPath = (path: string) => {
    if (path === "/login") {
      return false;
    }

    const publicPrefixes = ["/auth", "/docs"];
    if (publicPrefixes.some((prefix) => path.startsWith(prefix))) {
      return false;
    }

    if (path === "/") {
      return false;
    }

    const protectedPrefixes = [
      "/account",
      "/activities",
      "/analytics",
      "/agents",
      "/admin",
      "/cli",
      "/insights",
      "/invites",
      "/mcp",
      "/people",
      "/settings",
      "/setup",
      "/organizations",
    ];

    return protectedPrefixes.some((prefix) => path.startsWith(prefix));
  };

  const requiresActiveOrganization = (path: string) => {
    if (path === "/") {
      return true;
    }
    return isProtectedPath(path);
  };

  const redirectToLogin = () => {
    const redirectUrl = loginReturnTarget(window.location.href);
    const params = new URLSearchParams();
    params.set(URL_PARAM.REDIRECT, redirectUrl);
    router.navigate({ to: `/login?${params.toString()}` });
  };

  useEffect(() => {
    if (!isAuthenticated || !accessToken || !accessIdentity) return;
    let cancelled = false;
    void userManagementService.getMe().then(() => {
      if (!cancelled) setAccessResult({ identity: accessIdentity, token: accessToken, allowed: true });
    }).catch((error: unknown) => {
      if (!cancelled) setAccessResult((previous) => accessAfterFailure(previous, accessIdentity, accessToken, error));
    });
    return () => { cancelled = true; };
  }, [isAuthenticated, accessIdentity, accessToken, accessRetry]);

  useEffect(() => {
    if (!isProtectedPath(location.pathname)) {
      return;
    }

    if (authMode === null) {
      return;
    }

    if (!isAuthenticated) {
      if (authMode === "preview_local" && previewBootstrap !== "failed") {
        return;
      }
      const invitation = /^\/invites\/([^/]+)$/.exec(location.pathname)?.[1];
      if (!invitation) {
        redirectToLogin();
        return;
      }
      let cancelled = false;
      void invitedAccount(decodeURIComponent(invitation)).then((invited) => {
        if (!cancelled && !needsNoSignIn(invited)) redirectToLogin();
      });
      return () => { cancelled = true; };
    }
  }, [authMode, isAuthenticated, location.pathname, previewBootstrap]);

  const organizations = useOrganizationStore((state) => state.organizations);
  const organizationsLoaded = useOrganizationStore(
    (state) => state.organizationsLoaded,
  );
  const organizationsError = useOrganizationStore((state) => state.lastError);
  const fetchOrganizations = useOrganizationStore(
    (state) => state.fetchOrganizations,
  );

  useEffect(() => {
    if (!isAuthenticated || hasAccess !== true || !accessToken) return;
    const controller = new AbortController();
    const run = ++repairRun.current;
    const unsubscribe = useAuth.subscribe((state) => {
      if (!state.isAuthenticated || state.accessToken !== accessToken || String(state.user?.id ?? "") !== accessIdentity) controller.abort();
    });
    const current = () => !controller.signal.aborted
      && useAuth.getState().accessToken === accessToken
      && String(useAuth.getState().user?.id ?? "") === accessIdentity;
    setRepairPending(accessToken);
    setRepairError(null);
    void (async () => {
      await fetchOrganizations(false, controller.signal);
      if (!current()) return;
      const organizationState = useOrganizationStore.getState();
      if (accessRetry === 0 && !hasCompletedBootstrap(accessToken) && organizationState.organizationsLoaded) {
        const recalled = recallBootstrap(accessIdentity);
        if (recalled && (organizationState.organizations.length > 0 || recalled.excluded)) adoptBootstrap(accessToken, recalled);
      }
      if (hasCompletedBootstrap(accessToken) && accessRetry === 0) {
        rememberBootstrap(accessIdentity, accessToken);
        const warning = bootstrapWarning(accessToken);
        if (warning) setRepairError({ token: accessToken, message: warning });
        return;
      }
      const result = await bootstrapLogin(accessToken, {
        signal: controller.signal,
        returnTo: window.location.pathname + window.location.search,
        previousOrganizationId: organizationState.organizationsLoaded ? organizationState.activeOrganizationId : undefined,
        ...(organizationState.organizationsLoaded && organizationState.lastError === null
          ? { knownOrganizations: organizationState.organizations, workspaceOnly: organizationState.workspaceOnly }
          : {}),
      });
      if (!current()) return;
      rememberBootstrap(accessIdentity, accessToken);
      setRepairError(result.warning ? { token: accessToken, message: result.warning } : null);
      if (result.activeOrganizationChanged) window.location.reload();
      else if (result.organizations) useOrganizationStore.getState().adoptOrganizations(result.organizations);
      else await fetchOrganizations(true, controller.signal);
    })().catch((error: unknown) => {
      if (current()) setRepairError({ token: accessToken, message: error instanceof Error ? error.message : "Account setup is unavailable." });
    }).finally(() => {
      if (current() && repairRun.current === run) setRepairPending(null);
    });
    return () => { unsubscribe(); controller.abort(); };
  }, [isAuthenticated, hasAccess, fetchOrganizations, accessToken, accessIdentity, accessRetry]);

  const setupBypass = isPlatformAdminPath(location.pathname)
    || location.pathname.startsWith("/invites/")
    || location.pathname === "/organizations/create";
  const needsSetup = isAuthenticated && hasAccess === true && (organizationsLoaded || organizationsError !== null)
    && organizations.length === 0 && !setupBypass && requiresActiveOrganization(location.pathname);

  const searchParams = new URLSearchParams(location.searchStr);
  const isLoginRoute = location.pathname === "/login";
  const suppressLoginModal = authMode === "preview_local";

  const isLoginModal = !suppressLoginModal && (
    !isLoginRoute && searchParams.get(URL_PARAM.MODAL) === URL_PARAM_VALUE.LOGIN
  );
  const isInviteRequestModal =
    searchParams.get(URL_PARAM.MODAL) === URL_PARAM_VALUE.INVITE_REQUEST;
  const handleCloseModal = (redirectUrl?: string) => {
    if (isInternalPath(redirectUrl)) {
      router.navigate({ to: redirectUrl });
      return;
    }

    if (location.pathname === "/login") {
      router.navigate({ to: "/" });
      return;
    }

    const url = new URL(window.location.href);
    url.searchParams.delete(URL_PARAM.MODAL);
    url.searchParams.delete(URL_PARAM.REDIRECT);
    router.navigate({ to: url.pathname + url.search });
  };

  const handleLogout = async () => {
    await logout();
    router.navigate({ to: "/" });
  };

  const showAccessDenied = isAuthenticated && hasAccess === false;
  const retryAccountSetup = () => {
    setRepairError(null);
    setAccessRetry((value) => value + 1);
  };

  return (
    <ThemeProvider forcedTheme={location.pathname === "/" && !isAuthenticated ? "light" : undefined}>
        {hasAccess === true && repairError?.token === accessToken && <div role="alert" className="sticky top-0 z-20 flex flex-wrap items-center gap-3 border-b bg-background p-4">
          <span>{repairError.message}</span>
          {!needsSetup && <Button variant="outline" onClick={retryAccountSetup} disabled={repairPending === accessToken}>Retry account setup</Button>}
        </div>}

        {showAccessDenied ? (
          <AccessDenied onLogout={handleLogout} onRetry={() => setAccessRetry((n) => n + 1)} />
        ) : (
          <div data-testid="root-main-content">
            {needsSetup ? <OrganizationSetup key={accessIdentity} initialPending={repairPending === accessToken} excluded={accessToken !== null && isExcludedBootstrap(accessToken)} onRetry={retryAccountSetup} /> : <Outlet />}
          </div>
        )}

        {isAuthenticated && hasAccess === true && !setupBypass && location.pathname !== "/setup" && !location.pathname.startsWith("/auth") && location.pathname !== "/login" && <OrganizationWelcome key={accessIdentity} />}

        <Dialog
          open={isLoginModal}
          onOpenChange={(open: boolean) => !open && handleCloseModal()}
        >
          <DialogContent>
            <LoginForm onSuccess={handleCloseModal} />
          </DialogContent>
        </Dialog>

        <Dialog
          open={isInviteRequestModal}
          onOpenChange={(open: boolean) => !open && handleCloseModal()}
        >
          <DialogContent>
            <InviteRequestForm onSuccess={handleCloseModal} />
          </DialogContent>
        </Dialog>

        <Toaster richColors position="top-center" />
    </ThemeProvider>
  );
}

export const Route = createRootRoute({
  beforeLoad: ({ location }) => {
    const href = legacyRedirect(location.pathname, location.searchStr, location.hash);
    if (href) throw redirect({ href, replace: true });
  },
  component: RootLayout,
});
