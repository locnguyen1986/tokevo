import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState } from "react";
import { useAuth } from "@/stores/auth-store";
import { URL_PARAM, URL_PARAM_VALUE, ROUTE } from "@/constants";
import { buildIdpAuthUrl } from "@tokevo/session/oauth";
import { isInternalPath } from "@tokevo/session/redirects";
import { getAuthConfig, loginMethodsOf, type LoginMethod } from "@tokevo/session/auth-config";
import { soleIdentityProvider } from "@/hooks/use-login-methods";
import { LoginForm } from "@/components/form/login";

export const Route = createFileRoute("/login")({
  component: LoginRoute,
});

function LoginRoute() {
  const navigate = useNavigate();
  const isAuthenticated = useAuth((state) => state.isAuthenticated);
  const hasInitiatedOAuthRef = useRef(false);
  const [authMode, setAuthMode] = useState<string | null>(null);
  const [methods, setMethods] = useState<LoginMethod[]>(["google"]);

  useEffect(() => {
    let cancelled = false;
    getAuthConfig()
      .then((cfg) => {
        if (cancelled) return;
        setMethods(loginMethodsOf(cfg));
        setAuthMode(cfg.auth_mode || "oauth");
      })
      .catch(() => {
        if (!cancelled) setAuthMode("oauth");
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const loginType = useMemo(
    () => new URL(window.location.href).searchParams.get("type"),
    [],
  );
  const redirectUrl = useMemo(
    () => new URL(window.location.href).searchParams.get(URL_PARAM.REDIRECT),
    [],
  );

  useEffect(() => {
    const soleProvider = soleIdentityProvider(methods);
    if (
      loginType === URL_PARAM_VALUE.CLI &&
      !isAuthenticated &&
      authMode !== null &&
      authMode !== "preview_local" &&
      soleProvider !== null &&
      !hasInitiatedOAuthRef.current
    ) {
      hasInitiatedOAuthRef.current = true;
      buildIdpAuthUrl(soleProvider, ROUTE.AUTH_CLI_CALLBACK)
        .then((authUrl) => {
          window.location.href = authUrl;
        })
        .catch(() => {
          hasInitiatedOAuthRef.current = false;
        });
      return;
    }

    if (!isAuthenticated) {
      return;
    }

    if (loginType === URL_PARAM_VALUE.CLI) {
      navigate({ to: ROUTE.AUTH_CLI_CALLBACK });
      return;
    }

    navigate({ to: isInternalPath(redirectUrl) ? redirectUrl : "/" });
  }, [isAuthenticated, navigate, loginType, redirectUrl, authMode, methods]);

  if (isAuthenticated || authMode === "preview_local") return null;

  return (
    <main className="min-h-dvh bg-background text-foreground flex items-center justify-center p-4 sm:p-8">
      <section className="w-full max-w-md rounded-2xl border bg-card p-6 sm:p-8 shadow-sm">
        <LoginForm presentation="inline" />
      </section>
    </main>
  );
}
