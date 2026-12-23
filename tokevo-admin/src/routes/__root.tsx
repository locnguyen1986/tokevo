import { createRootRoute, Outlet, useRouterState } from "@tanstack/react-router";
import { ThemeProvider, Toaster } from "@tokevo/ui";

import { AdminShell } from "@/components/admin-shell";
import { SignInGate } from "@/components/sign-in-gate";
import { ImpersonationBanner } from "@/components/impersonation-banner";
import { ROUTE } from "@/constants";

function RootLayout() {
  const isOAuthCallback = useRouterState({
    select: (s) => s.location.pathname === ROUTE.AUTH_CALLBACK,
  });

  if (isOAuthCallback) {
    return (
      <ThemeProvider storageKey="tokevo-admin-theme">
        <Outlet />
      </ThemeProvider>
    );
  }

  return (
    <ThemeProvider storageKey="tokevo-admin-theme">
      <SignInGate>
        <ImpersonationBanner />
        <AdminShell>
          <Outlet />
        </AdminShell>
        <Toaster richColors position="top-center" />
      </SignInGate>
    </ThemeProvider>
  );
}

export const Route = createRootRoute({
  component: RootLayout,
});
